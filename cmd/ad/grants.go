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

	"go.yaml.in/yaml/v4"
)

// stateDir is the directory of a project that holds what `ad` keeps of
// it on this machine, beside the configuration file. Nothing in it is a
// credential, and nothing in it is committed: the directory ignores
// itself.
const stateDir = ".adfile"

// grantsFile is the file of [stateDir] the grants are kept in.
const grantsFile = "tunnel.yaml"

// grant is what a person gave an agent at a pairing: that it may reach
// one project of this machine through the tunnel. A relay's token names
// one by its id.
type grant struct {
	id string

	// clientID is the agent's, the address of the document it says who
	// it is in.
	clientID string

	// apply says the agent may also make the plan in the accounts, which
	// a person is asked of its own at the pairing.
	apply bool
}

// grantsDocument is the grants as their file has them.
type grantsDocument struct {
	// Grants are the agents' client ids, by the ids of their grants.
	Grants map[string]string `yaml:"grants"`

	// Apply are the ids of the grants that may apply. It is optional.
	//
	// Zero means none may.
	Apply []string `yaml:"apply,omitempty"`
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

// grants are the grants of one project, as its file keeps them. The
// file is no secret: a grant lets in only who has the token a relay
// signed for it and for this machine's key. It is not committed either,
// as a grant that was taken back would come back with an old revision.
type grants struct {
	// dir is the project's directory, and path the file.
	dir  string
	path string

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
// of. A project with no file of them has none.
func openGrants(file string) (*grants, error) {
	dir, err := projectPath(file)
	if err != nil {
		return nil, err
	}
	g := &grants{
		dir:  dir,
		path: filepath.Join(dir, stateDir, grantsFile),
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
	data, err := os.ReadFile(g.path)
	if errors.Is(err, fs.ErrNotExist) {
		g.list = nil
		g.read = fileStamp{}
		return nil
	}
	if err != nil {
		return err
	}
	var doc grantsDocument
	if err := yaml.Load(data, &doc); err != nil {
		return fmt.Errorf(
			"%s: %w",
			g.path, err,
		)
	}
	list := make([]grant, 0, len(doc.Grants))
	for _, id := range slices.Sorted(maps.Keys(doc.Grants)) {
		if id == "" || doc.Grants[id] == "" {
			return fmt.Errorf(
				"%s: a grant has an id and a client id",
				g.path,
			)
		}
		list = append(list, grant{
			id:       id,
			clientID: doc.Grants[id],
			apply:    slices.Contains(doc.Apply, id),
		})
	}
	g.list = list
	g.read = stamp
	return nil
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

// addRequest says what a new grant is.
type addRequest struct {
	// ClientID is the agent's.
	ClientID string

	// Apply says the agent may also make the plan in the accounts.
	Apply bool
}

// Add makes a grant of the project for an agent, saves it and returns
// its id.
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
		id:       rand.Text(),
		clientID: clientID,
		apply:    req.Apply,
	}
	list := append(slices.Clip(g.list), x)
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
// it whole or not at all, and keeps them. The directory is made where
// there is none, with what has git ignore all that is in it.
func (g *grants) save(list []grant) error {
	doc := grantsDocument{
		Grants: make(map[string]string, len(list)),
	}
	for _, x := range list {
		doc.Grants[x.id] = x.clientID
		if x.apply {
			doc.Apply = append(doc.Apply, x.id)
		}
	}
	slices.Sort(doc.Apply)
	data, err := yaml.Dump(doc)
	if err != nil {
		return err
	}
	dir := filepath.Dir(g.path)
	if err := makeStateDir(dir); err != nil {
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
