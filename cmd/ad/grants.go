package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"go.yaml.in/yaml/v4"
)

// pairingsFile is the file of [machineDir] that the grants are kept in:
// those of the machine's key, and of them those that may enter each
// project. What a project lets in is no file of the project's, where
// whoever works in the directory would write it: a project does not say
// who is trusted with it.
const pairingsFile = "tunnel.yaml"

// grant is what a person gave an agent at a pairing: that it may reach
// this machine through the tunnel, by the machine's key. A relay's
// token names one by its id. The machine keeps the grants of its key,
// and a project those that may enter it.
type grant struct {
	id string

	// clientID is the agent's, the address of the document it says who
	// it is in.
	clientID string

	// name is what the agent calls itself in that document, as it was
	// at the pairing. It is the agent's own word, and so is shown with
	// the client id and never in place of it. It is optional.
	//
	// Zero means it gave none.
	name string

	// allow are the tools the agent may call of those that are not
	// every agent's ([gatedTools]), by their names, in order: a person
	// is asked of each for each project. The machine's grant has none.
	allow []string
}

// allows reports whether the grant may call a tool.
func (g grant) allows(tool string) bool {
	return !gatedTools[tool] || slices.Contains(g.allow, tool)
}

// agent returns the agent of the grant as a person is told of it: its
// name where it has one, and its client id.
func (g grant) agent() string {
	if g.name == "" {
		return g.clientID
	}
	return g.name + " (" + g.clientID + ")"
}

// agentNameLen is how long a name of an agent is kept, in characters.
const agentNameLen = 64

// agentName returns the name an agent gave as it is kept and shown: a
// line of what can be printed, as the name is from a document of the
// agent's and is written to a terminal.
func agentName(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case !unicode.IsPrint(r):
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > agentNameLen {
		s = strings.TrimSpace(string(r[:agentNameLen]))
	}
	return s
}

// gatedTools are the tools an agent that was let in to a project may
// call only where its grant names them. Any other tool comes with
// being let in, so that a new one needs no grant written again.
var gatedTools = map[string]bool{
	applyTool: true,
}

// applyTool is the name of the tool that changes the accounts.
const applyTool = "apply"

// allowed returns what a grant is to name of [gatedTools], by what a
// person answered of each.
func allowed(apply bool) []string {
	if !apply {
		return nil
	}
	return []string{applyTool}
}

// grantsDocument is the grants as their file has them.
type grantsDocument struct {
	// Grants are the grants of the machine's key by their ids.
	Grants map[string]grantDocument `yaml:"grants"`

	// Projects are the projects that let any of them in, by their
	// directories. It is optional.
	//
	// Zero means no project lets an agent in.
	Projects map[string]projectDocument `yaml:"projects,omitempty"`
}

// projectDocument is what the file has of a project: who may enter it.
type projectDocument struct {
	// Name is the project's name as its configuration file had it when
	// the grants were given: a project of another name in the directory
	// is another project, and has none of them.
	Name string `yaml:"name"`

	// Grants are the grants that may enter the project, by their ids,
	// each with what is the project's of it: whose a grant is the
	// machine's grant of the id says.
	Grants map[string]entryDocument `yaml:"grants"`
}

// entryDocument is what a project has of a grant that may enter it.
type entryDocument struct {
	// Allow are the names of the tools the grant may call there beside
	// those every agent may. It is optional.
	//
	// Zero means none.
	Allow []string `yaml:"allow,omitempty"`
}

// grantDocument is a grant as its file has it.
type grantDocument struct {
	// Client is the agent's client id.
	Client string `yaml:"client"`

	// Name is what the agent called itself at the pairing. It is
	// optional.
	//
	// Zero means it gave no name.
	Name string `yaml:"name,omitempty"`

	// Allow are the names of the tools the grant may call beside those
	// every agent may. It is optional.
	//
	// Zero means none.
	Allow []string `yaml:"allow,omitempty"`
}

// projectPath returns the directory of the project a configuration
// file is of, as a person is shown it: whole, and with no link in it.
func projectPath(file string) (string, error) {
	dir, err := filepath.Abs(filepath.Dir(file))
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	return dir, nil
}

// grants are grants the machine's file keeps: those of the machine's
// key, or those of them that may enter one project. The file is no
// secret: a grant lets in only who has the token a relay signed for it
// and for the key's endpoint.
type grants struct {
	// dir is the project's directory, or the machine's, and path the
	// file.
	dir  string
	path string

	// name is the project's name, which its grants are kept with.
	name string

	// machine says the grants are those of the machine's key, and of no
	// project.
	machine bool

	mu   sync.Mutex
	list []grant

	// read is the file as it was when the grants were read from it:
	// another command may write it since.
	read fileStamp
}

// fileStamp is what tells a file that was written again from the one
// it was. Zero is a file that is not there.
type fileStamp struct {
	modTime time.Time
	size    int64
}

func stampOf(path string) fileStamp {
	info, err := os.Stat(path)
	if err != nil {
		return fileStamp{}
	}
	return fileStamp{
		modTime: info.ModTime(),
		size:    info.Size(),
	}
}

// openGrants returns the grants of the project a configuration file is
// of: those the machine's file has for its directory and its name. A
// project the file says nothing of has none, and so has one whose
// directory was another's, or was elsewhere, when they were given.
func openGrants(file string) (*grants, error) {
	name, err := projectName(file)
	if err != nil {
		return nil, err
	}
	dir, err := projectPath(file)
	if err != nil {
		return nil, err
	}
	g := &grants{
		dir:  dir,
		path: filepath.Join(machineDir(), pairingsFile),
		name: name,
	}
	if err := g.load(); err != nil {
		return nil, err
	}
	return g, nil
}

// openPairings returns the grants of the machine's key: the agents
// that were paired with it. A machine with no file of them has none.
func openPairings() (*grants, error) {
	dir := machineDir()
	g := &grants{
		dir:     dir,
		path:    filepath.Join(dir, pairingsFile),
		machine: true,
	}
	if err := g.load(); err != nil {
		return nil, err
	}
	return g, nil
}

// load reads the grants from their file. It is called with the lock
// held, or before the grants are shared.
func (g *grants) load() error {
	stamp := stampOf(g.path)
	doc, err := readGrants(g.path)
	if err != nil {
		return err
	}
	// A project has grants of the machine's, with what they may call
	// there: one the machine no longer has is no grant.
	var entries map[string]entryDocument
	if p := doc.Projects[g.dir]; !g.machine && p.Name == g.name {
		entries = p.Grants
	}
	list := make([]grant, 0, len(doc.Grants))
	for _, id := range slices.Sorted(maps.Keys(doc.Grants)) {
		x := doc.Grants[id]
		if id == "" || x.Client == "" {
			return fmt.Errorf(
				"%s: a grant has an id and a client id",
				g.path,
			)
		}
		allow := slices.Clone(x.Allow)
		if !g.machine {
			entry, ok := entries[id]
			if !ok {
				continue
			}
			allow = slices.Clone(entry.Allow)
		}
		slices.Sort(allow)
		list = append(list, grant{
			id:       id,
			clientID: x.Client,
			name:     agentName(x.Name),
			allow:    slices.Compact(allow),
		})
	}
	g.list = list
	g.read = stamp
	return nil
}

// readGrants reads the file of grants. One that is not there says
// nothing.
func readGrants(path string) (grantsDocument, error) {
	var doc grantsDocument
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return doc, nil
	}
	if err != nil {
		return doc, err
	}
	if err := yaml.Load(data, &doc); err != nil {
		return doc, fmt.Errorf(
			"%s: %w",
			path, err,
		)
	}
	return doc, nil
}

// documented returns the machine's grants as their file has them.
func documented(list []grant) map[string]grantDocument {
	kept := make(map[string]grantDocument, len(list))
	for _, x := range list {
		kept[x.id] = grantDocument{
			Client: x.clientID,
			Name:   x.name,
			Allow:  x.allow,
		}
	}
	return kept
}

// entered returns a project's grants as the file has them.
func entered(list []grant) map[string]entryDocument {
	kept := make(map[string]entryDocument, len(list))
	for _, x := range list {
		kept[x.id] = entryDocument{
			Allow: x.allow,
		}
	}
	return kept
}

// refresh reads the grants again where their file was written since
// they were read, as `ad tunnel pair` and `ad tunnel forget` do while a
// tunnel runs. A file that cannot be read leaves them as they are, to
// be read the next time. It is called with the lock held.
func (g *grants) refresh() {
	if stampOf(g.path) == g.read {
		return
	}
	g.load()
}

// Has reports whether the project has a grant of an id, as its file
// has them now.
func (g *grants) Has(id string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.refresh()
	for _, x := range g.list {
		if x.id == id {
			return true
		}
	}
	return false
}

// Get returns the grant of an id, as the project's file has it now, and
// whether there is one.
func (g *grants) Get(id string) (grant, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.refresh()
	for _, x := range g.list {
		if x.id == id {
			return x, true
		}
	}
	return grant{}, false
}

// List returns the grants, as their file has them now.
func (g *grants) List() []grant {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.refresh()
	return slices.Clone(g.list)
}

// addRequest says what a grant to keep is.
type addRequest struct {
	// ID is the grant's, where it is one the machine has and a project is
	// to have too. It is optional.
	//
	// Zero means a new grant, whose id is made.
	ID string

	// ClientID is the agent's.
	ClientID string

	// Name is what the agent calls itself. It is optional.
	//
	// Zero means it gave no name.
	Name string

	// Allow are the tools the agent may call of [gatedTools]. It is
	// optional.
	//
	// Zero means none.
	Allow []string
}

// Add keeps a grant for an agent, in place of the one of its id where
// there is one, saves it and returns its id.
func (g *grants) Add(req addRequest) (string, error) {
	clientID := req.ClientID
	if strings.TrimSpace(clientID) == "" {
		return "", fmt.Errorf(
			"%q is not a client id",
			clientID,
		)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.refresh()
	x := grant{
		id:       req.ID,
		clientID: clientID,
		name:     agentName(req.Name),
		allow:    slices.Sorted(slices.Values(req.Allow)),
	}
	if x.id == "" {
		x.id = rand.Text()
	}
	list := slices.DeleteFunc(slices.Clone(g.list), func(old grant) bool {
		return old.id == x.id
	})
	list = append(list, x)
	if err := g.save(list); err != nil {
		return "", err
	}
	return x.id, nil
}

// Remove removes the grant of an id, as one a relay was not told of.
func (g *grants) Remove(id string) error {
	_, err := g.forget(func(x grant) bool {
		return x.id == id
	})
	return err
}

// Forget removes the grants of the agents match says, saves what is
// left and returns what was removed.
func (g *grants) Forget(match func(clientID string) bool) ([]grant, error) {
	return g.forget(func(x grant) bool {
		return match(x.clientID)
	})
}

func (g *grants) forget(match func(grant) bool) ([]grant, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.refresh()
	var kept, gone []grant
	for _, x := range g.list {
		if match(x) {
			gone = append(gone, x)
		} else {
			kept = append(kept, x)
		}
	}
	if len(gone) == 0 {
		return nil, nil
	}
	if err := g.save(kept); err != nil {
		return nil, err
	}
	return gone, nil
}

// save writes the grants to their file, which replaces the one before
// it whole or not at all, and keeps them: the file is read, and what it
// has of these grants is put in their place, so that what it has of the
// machine's and of other projects stays. What a project has of a grant
// the machine no longer has goes with it, so that a pairing that is
// forgotten is forgotten by every project. The directory is made where
// there is none.
func (g *grants) save(list []grant) error {
	doc, err := readGrants(g.path)
	if err != nil {
		return err
	}
	switch {
	case g.machine:
		doc.Grants = documented(list)
	case len(list) == 0:
		delete(doc.Projects, g.dir)
	default:
		if doc.Projects == nil {
			doc.Projects = make(map[string]projectDocument)
		}
		doc.Projects[g.dir] = projectDocument{
			Name:   g.name,
			Grants: entered(list),
		}
	}
	if doc.Grants == nil {
		doc.Grants = make(map[string]grantDocument)
	}
	for dir, p := range doc.Projects {
		for id := range p.Grants {
			if _, paired := doc.Grants[id]; !paired {
				delete(p.Grants, id)
			}
		}
		if len(p.Grants) == 0 {
			delete(doc.Projects, dir)
		}
	}
	data, err := yaml.Dump(doc)
	if err != nil {
		return err
	}
	dir := filepath.Dir(g.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tunnel-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), g.path); err != nil {
		return err
	}
	g.list = list
	g.read = stampOf(g.path)
	return nil
}
