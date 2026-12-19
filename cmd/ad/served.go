package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gobwas/cli"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"adfile.dev/adfile/internal/age"
	"adfile.dev/adfile/internal/tunnel"
)

// served is what agents are given by one command: the projects, each
// with its tools, as one server of the protocol. A tool is told which
// project it is called of.
type served struct {
	// log is where each request and each call of a tool is logged, and
	// stderr what it writes to, where what a call did is shown under
	// its line.
	log    *slog.Logger
	stderr io.Writer

	// projects are the projects in the order of their names, which no
	// two share.
	projects []*tools

	// agent returns the grant of the agent a request is of, which is
	// zero where it has none. It is optional.
	//
	// Zero means no agent has a grant.
	agent func(ctx context.Context) grant
}

// servedFiles returns the configuration files of the projects a command
// serves: those of the directories --projects names, or the one the
// command works in where it names none. A directory is a path, or a
// pattern of paths as a shell has one, which is read here as an agent
// starts a command with no shell: of what a pattern matches, the
// directories that are projects are served. A path is from the
// directory the command works in.
func (c *config) servedFiles(args []string) ([]string, error) {
	if len(args) == 0 {
		return []string{c.file}, nil
	}
	base := filepath.Dir(c.file)
	var files []string
	for _, arg := range args {
		path := arg
		if !filepath.IsAbs(path) {
			path = filepath.Join(base, path)
		}
		if !strings.ContainsAny(arg, "*?[") {
			if info, err := os.Stat(path); err != nil || !info.IsDir() {
				return nil, cli.Exitf(2,
					"%s is not a directory: a project is one",
					arg,
				)
			}
			files = append(files, filepath.Join(path, defaultFile))
			continue
		}
		dirs, err := filepath.Glob(path)
		if err != nil {
			return nil, cli.Exitf(2,
				"%q is not a pattern of directories: %v",
				arg, err,
			)
		}
		n := len(files)
		for _, dir := range dirs {
			file := filepath.Join(dir, defaultFile)
			if info, err := os.Stat(dir); err != nil || !info.IsDir() {
				continue
			}
			// A directory beside the projects is not one for having
			// matched.
			if exists(file) {
				files = append(files, file)
			}
		}
		if len(files) == n {
			return nil, cli.Exitf(2,
				"no project matches %q: a project is a directory with"+
					" an adfile.yaml",
				arg,
			)
		}
	}
	return files, nil
}

// rememberedProfile returns the name of the profile a project
// remembers, found from its configuration file, empty where it
// remembers none.
func rememberedProfile(file string) (string, error) {
	data, err := os.ReadFile(profilePath(file))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

// profileOf returns the settings of the profile a project is worked on
// with, not read yet: the profile --profile names, or else the one the
// project remembers, or else the default. A project is found from its
// configuration file.
func (c *config) profileOf(file string) (*config, error) {
	name := c.profile
	remembered := false
	if !c.profileGiven {
		var err error
		name, err = rememberedProfile(file)
		if err != nil {
			return nil, err
		}
		remembered = name != ""
		if !remembered {
			name = defaultProfile
		}
		if !profileName.MatchString(name) {
			return nil, cli.Exitf(2,
				"%s: %q is no name of a profile",
				profilePath(file), name,
			)
		}
	}
	p, err := c.forProfile(name)
	if err != nil {
		return nil, err
	}
	p.file = file
	p.profileRemembered = remembered
	return p, nil
}

// passphrased reports whether a profile's settings are there and are
// opened with a passphrase.
func (c *config) passphrased() bool {
	data, err := os.ReadFile(c.path)
	return err == nil && age.IsEncrypted(data) && age.IsPassphrase(data)
}

// newServed returns what a command serves of the projects whose
// configuration files are given. Each is worked on with the profile
// that is its own, and the settings of every profile are opened here,
// before anything is served: a passphrase that is wrong is known now
// and not at an agent's first request. Two projects of one name are
// refused: the name is all an agent has of a project.
func newServed(ctx context.Context, cfg *config, files []string, log *slog.Logger) (*served, error) {
	sv := &served{
		log:    log,
		stderr: cfg.stderr,
	}
	// Two projects of one name are known before anybody is asked
	// anything.
	var (
		dirs     = make(map[string]string)
		names    = make(map[string]string)
		profiles = make(map[string]*config)
		order    []*config
		of       = make(map[string]*config)
	)
	for _, file := range files {
		dir, err := projectPath(file)
		if err != nil {
			return nil, err
		}
		// The name is the one the file has now: one that is changed
		// while the command serves is the project's when it is
		// started again.
		name, err := projectName(file)
		if err != nil {
			return nil, err
		}
		switch other, has := dirs[name]; {
		case has && other == dir:
			// The same directory, named twice.
			continue
		case has:
			return nil, cli.Exitf(2,
				"two projects are named %q, %s and %s: an agent tells"+
					" projects apart by their names, so change the name"+
					" of one in its adfile.yaml",
				name, other, dir,
			)
		}
		dirs[name] = dir
		names[file] = name
		p, err := cfg.profileOf(file)
		if err != nil {
			return nil, err
		}
		// Projects of one profile have its settings as one: they are
		// opened once, and a platform's token is fetched once.
		if had := profiles[p.profile]; had != nil {
			p = had
		} else {
			profiles[p.profile] = p
			order = append(order, p)
		}
		of[file] = p
	}
	// Each passphrase is asked for, and none is tried on another's
	// file. A key file asks nothing.
	var asked int
	for _, p := range order {
		if p.passphrase == "" && p.passphrased() {
			asked++
		}
	}
	if asked > 1 && cfg.term != nil {
		fmt.Fprintf(cfg.stderr,
			"The projects are worked on with %d profiles that are each"+
				" opened with a passphrase, asked for in turn. Settings"+
				" that are encrypted to an age key file are opened with"+
				" nothing asked: see --identity of `ad connect`.\n",
			asked,
		)
	}
	opened := make(map[*config]*settings)
	for _, p := range order {
		if _, err := p.load(ctx); err != nil {
			return nil, err
		}
		opened[p] = &settings{
			root:    cfg,
			config:  p,
			modTime: modTime(p.path),
			log:     log,
		}
	}
	for _, file := range files {
		p := of[file]
		if p == nil {
			continue
		}
		delete(of, file)
		// The settings are the profile's as they were opened, and the
		// project is this one.
		project := *p
		project.file = file
		t := &tools{
			config:   &project,
			settings: opened[p],
			name:     names[file],
			file:     file,
			log:      log,
		}
		t.settings.projects = append(t.settings.projects, t)
		sv.projects = append(sv.projects, t)
	}
	slices.SortFunc(sv.projects, func(a, b *tools) int {
		return strings.Compare(a.name, b.name)
	})
	return sv, nil
}

// settings is a profile's settings as a command that serves has them:
// they are read again once their file was written, as `ad connect`
// writes it, so that a command that runs need not be started again.
type settings struct {
	// root is the command's own settings, which a profile's are made
	// of.
	root *config

	// log is where it is said that the settings were read again, or
	// could not be.
	log *slog.Logger

	mu sync.Mutex

	// config is the profile's settings as they were last read, and
	// modTime when their file was written by then, zero where there
	// was none.
	config  *config
	modTime time.Time

	// projects are the projects that are worked on with the profile.
	projects []*tools
}

// modTime returns when a file was written, zero where there is none.
func modTime(path string) time.Time {
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

// refresh reads the settings again where their file was written since
// they were read, and gives them to the projects, each once no tool of
// it runs. Nobody is asked anything: a file that is not opened with
// what the one before it was is said in the log, and the settings stay
// as they were until it is written again.
func (s *settings) refresh(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()

	written := modTime(s.config.path)
	if written.IsZero() || written.Equal(s.modTime) {
		return
	}
	s.modTime = written
	n, err := s.read(ctx)
	if err != nil {
		s.log.LogAttrs(ctx, slog.LevelWarn, "settings were written and cannot be read again",
			slog.String("profile", s.config.profile),
			slog.String("error", err.Error()),
		)
		return
	}
	s.config = n
	for _, t := range s.projects {
		t.mu.Lock()
		// What the command made of a project's settings stays, and
		// the platforms are those that were read: each fetches its
		// token anew.
		project := *t.config
		project.google = n.google
		project.reddit = n.reddit
		project.openai = n.openai
		project.meta = n.meta
		project.flags = n.flags
		project.key = n.key
		t.config = &project
		t.mu.Unlock()
	}
	s.log.LogAttrs(ctx, slog.LevelInfo, "settings were written and are read again",
		slog.String("profile", s.config.profile),
	)
}

// read returns the profile's settings as their file has them now,
// opened with the passphrase the ones before were.
func (s *settings) read(ctx context.Context) (*config, error) {
	n, err := s.root.forProfile(s.config.profile)
	if err != nil {
		return nil, err
	}
	n.term = nil
	n.passphrase = s.config.passphrase
	n.profileRemembered = s.config.profileRemembered
	n.profileSaid = true
	if _, err := n.load(ctx); err != nil {
		return nil, err
	}
	return n, nil
}

// dirs returns the directories of the projects, each whole, as a person
// is told what is served.
func (sv *served) dirs() ([]string, error) {
	dirs := make([]string, len(sv.projects))
	for i, t := range sv.projects {
		dir, err := filepath.Abs(filepath.Dir(t.file))
		if err != nil {
			return nil, err
		}
		dirs[i] = dir
	}
	return dirs, nil
}

// allowed returns the projects the agent of a request was let in to.
func (sv *served) allowed(ctx context.Context) []*tools {
	var list []*tools
	for _, t := range sv.projects {
		if t.enters == nil || t.enters(ctx) {
			list = append(list, t)
		}
	}
	return list
}

// project returns the project a tool was called of, by the name it was
// given, which may be empty where the agent may use one project alone.
// The error is for a model to read.
func (sv *served) project(ctx context.Context, name string) (*tools, error) {
	allowed := sv.allowed(ctx)
	names := make([]string, len(allowed))
	for i, t := range allowed {
		if t.name == name {
			return t, nil
		}
		names[i] = strconv.Quote(t.name)
	}
	switch {
	case len(allowed) == 0:
		// An agent does not know its own host, which is what a person
		// is to type: the command is said whole.
		var host string
		if sv.agent != nil {
			host = tunnel.AgentHost(sv.agent(ctx).clientID)
		}
		if host != "" {
			return nil, fmt.Errorf(
				"This agent is let in to no project that is served now."+
					" The user lets it in by running this in the"+
					" project's directory:\n\n  ad tunnel allow %s\n\n"+
					"and serves the project with `ad tunnel serve`.",
				host,
			)
		}
		return nil, errors.New(
			"This agent is let in to no project that is served now. The" +
				" user lets it in by running `ad tunnel allow` with the" +
				" agent's host in the project's directory, and serves" +
				" the project with `ad tunnel serve`.",
		)
	case name == "" && len(allowed) == 1:
		return allowed[0], nil
	case name == "":
		return nil, fmt.Errorf(
			"project: several projects are served, so the name of one is"+
				" needed: %s",
			strings.Join(names, ", "),
		)
	}
	return nil, fmt.Errorf(
		"project: there is no project %q for this agent; there is %s",
		name, strings.Join(names, ", "),
	)
}

// allows reports whether the agent of a request that came through a
// tunnel may call a tool with the arguments it gave: whether its grant
// in the project they name allows the tool. A call that is of no
// project is let through, as the tool says what is wrong with it.
func (sv *served) allows(ctx context.Context, req tunnel.AllowsRequest) bool {
	var args projectArgument
	if len(req.Arguments) > 0 {
		// Arguments of another shape are the tool's to refuse.
		json.Unmarshal(req.Arguments, &args)
	}
	t, err := sv.project(ctx, args.Project)
	if err != nil || t.allows == nil {
		return true
	}
	return t.allows(ctx, req.Tool)
}

// route returns a tool of a project as the server has it: the tool is
// called of the project its arguments name.
func route[A interface{ projectName() string }](
	sv *served,
	tool func(*tools, context.Context, *mcp.CallToolRequest, A) (*mcp.CallToolResult, any, error),
) mcp.ToolHandlerFor[A, any] {
	return func(ctx context.Context, req *mcp.CallToolRequest, args A) (*mcp.CallToolResult, any, error) {
		t, err := sv.project(ctx, args.projectName())
		if err != nil {
			res := result(err.Error())
			res.IsError = true
			return res, nil, nil
		}
		t.settings.refresh(ctx)
		return tool(t, ctx, req, args)
	}
}

func (a projectArgument) projectName() string {
	return a.Project
}

// projectsOutput is what the list_projects tool says: the projects an
// agent may use.
type projectsOutput struct {
	Projects []projectOutput `json:"projects"`
}

// projectOutput is what is said of one project.
type projectOutput struct {
	// Project is the project's name, and no path: where it is on the
	// machine is not the agent's to know.
	Project string `json:"project"`

	// Profile is the profile of the credentials the project is worked
	// on with.
	Profile string `json:"profile"`

	Accounts []projectAccount `json:"accounts"`

	// Problem is why the configuration cannot be read, and so why no
	// account is named.
	Problem string `json:"problem,omitempty"`

	// Revisions says that revisions of the files are kept, and Apply
	// that this agent may change the accounts.
	Revisions bool `json:"revisions"`
	Apply     bool `json:"apply"`
}

// projectAccount is an account the configuration names, and the
// platforms it has a block of.
type projectAccount struct {
	Name      string   `json:"name"`
	Platforms []string `json:"platforms"`
}

func (sv *served) listProjects(ctx context.Context, _ *mcp.CallToolRequest, _ listProjectsArguments) (*mcp.CallToolResult, any, error) {
	out := projectsOutput{
		Projects: []projectOutput{},
	}
	for _, t := range sv.allowed(ctx) {
		p, err := t.describe(ctx)
		if err != nil {
			return nil, nil, err
		}
		out.Projects = append(out.Projects, p)
	}
	data, err := json.Marshal(out)
	if err != nil {
		return nil, nil, err
	}
	return result(string(data) + "\n"), nil, nil
}

// describe returns what is said of the project to the agent of a
// request.
func (t *tools) describe(ctx context.Context) (projectOutput, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	out := projectOutput{
		Project:   t.name,
		Profile:   t.config.profile,
		Accounts:  []projectAccount{},
		Revisions: t.history != nil,
	}
	if t.mayApply != nil {
		out.Apply = t.mayApply(ctx)
	}
	// A project with no file yet has no account and nothing wrong; one
	// whose files do not read is said to be so, and is still described.
	files, err := configFiles(t.file)
	if err != nil {
		return projectOutput{}, err
	}
	if len(files) > 0 {
		_, schemas := t.config.platforms()
		p, err := readProject(t.file, schemas)
		if err != nil {
			out.Problem = err.Error()
		}
		for _, name := range slices.Sorted(maps.Keys(p.config.Accounts)) {
			out.Accounts = append(out.Accounts, projectAccount{
				Name:      name,
				Platforms: slices.Sorted(maps.Keys(p.config.Accounts[name].Platforms)),
			})
		}
	}
	return out, nil
}
