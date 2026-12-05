package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/gobwas/cli"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"adfile.dev/adfile/internal/tunnel"
)

// served is what agents are given by one command: the projects, each
// with its tools, as one server of the protocol. A tool is told which
// project it is called of.
type served struct {
	// config is the settings the projects are worked on with.
	config *config

	// log is where each request and each call of a tool is logged.
	log *slog.Logger

	// projects are the projects in the order of their names, which no
	// two share.
	projects []*tools

	// agent names the agent a request is of, where it has a name. It
	// is optional.
	//
	// Zero means none has a name.
	agent func(ctx context.Context) string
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
			has, err := configFiles(file)
			if err != nil {
				return nil, err
			}
			if len(has) > 0 {
				files = append(files, file)
			}
		}
		if len(files) == n {
			return nil, cli.Exitf(2,
				"no project matches %q: a project is a directory with"+
					" an adfile.yaml or an adfile.d",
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

// settleProfile settles the profile the projects of some directories
// are served with, where --profile named none: the one they are all
// worked on with. The credentials of one profile are opened, so
// projects of two are not served by one command.
func (c *config) settleProfile(files []string) error {
	if c.profileGiven {
		return nil
	}
	var (
		name       string
		of         string
		remembered bool
	)
	for i, file := range files {
		n, err := rememberedProfile(file)
		if err != nil {
			return err
		}
		r := n != ""
		if !r {
			n = defaultProfile
		}
		if i > 0 && n != name {
			return cli.Exitf(2,
				"the projects are worked on with different profiles, %q"+
					" in %s and %q in %s: serve those of each profile"+
					" with a command of its own, or pass --profile",
				name, filepath.Dir(of), n, filepath.Dir(file),
			)
		}
		name, of, remembered = n, file, r
	}
	if name == c.profile {
		return nil
	}
	if !profileName.MatchString(name) {
		return cli.Exitf(2,
			"%s: %q is no name of a profile",
			profilePath(of), name,
		)
	}
	c.profile = name
	c.path = settingsPath(name)
	c.profileRemembered = remembered
	c.profileSaid = false
	return nil
}

// newServed returns what a command serves of the projects whose
// configuration files are given, with the settings that are open. Two
// projects of one name are refused: the name is all an agent has of a
// project.
func newServed(cfg *config, files []string, log *slog.Logger) (*served, error) {
	sv := &served{
		config: cfg,
		log:    log,
	}
	dirs := make(map[string]string)
	for _, file := range files {
		dir, err := projectPath(file)
		if err != nil {
			return nil, err
		}
		name := filepath.Base(dir)
		switch other, has := dirs[name]; {
		case has && other == dir:
			// The same directory, named twice.
			continue
		case has:
			return nil, cli.Exitf(2,
				"two projects are named %q, %s and %s: an agent tells"+
					" projects apart by the names of their directories,"+
					" so serve the two with a command each, or rename one",
				name, other, dir,
			)
		}
		dirs[name] = dir
		project := *cfg
		project.file = file
		sv.projects = append(sv.projects, &tools{
			config: &project,
			name:   name,
			file:   file,
			log:    log,
		})
	}
	slices.SortFunc(sv.projects, func(a, b *tools) int {
		return strings.Compare(a.name, b.name)
	})
	return sv, nil
}

// names returns the names of the projects, as a person is told them.
func (sv *served) names() string {
	names := make([]string, len(sv.projects))
	for i, t := range sv.projects {
		names[i] = strconv.Quote(t.name)
	}
	return strings.Join(names, ", ")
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
		return tool(t, ctx, req, args)
	}
}

func (a projectArgument) projectName() string {
	return a.Project
}

// projectsOutput is what the list_projects tool says: the projects an
// agent may use.
type projectsOutput struct {
	// Profile is the profile of the credentials the projects are
	// worked on with.
	Profile string `json:"profile"`

	// Agent is the agent as it is known here, where it has a name.
	Agent string `json:"agent,omitempty"`

	Projects []projectOutput `json:"projects"`
}

// projectOutput is what is said of one project.
type projectOutput struct {
	// Project is the name of the project's directory, and not its
	// path: where it is on the machine is not the agent's to know.
	Project string `json:"project"`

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
		Profile:  sv.config.profile,
		Projects: []projectOutput{},
	}
	if sv.agent != nil {
		out.Agent = sv.agent(ctx)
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
