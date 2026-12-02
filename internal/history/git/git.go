// Package git is the history of a project that is kept in a git
// repository: a revision is a commit. It reads the repository and never
// writes it, and needs no git on the machine.
package git

import (
	"context"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"adfile.dev/adfile/internal/history"
)

// History is the commits of a repository that changed a project's files.
type History struct {
	repo *gogit.Repository

	// dir is the project's directory, and prefix its path in the
	// repository, with slashes: empty where it is the repository's own.
	dir    string
	prefix string

	// match reports whether a path in the project is a file of it, and
	// files returns those there are now.
	match func(name string) bool
	files func() ([]string, error)

	// mu has the repository read by one at a time.
	mu sync.Mutex
}

var _ history.History = (*History)(nil)

// OpenRequest says which project's history to open.
type OpenRequest struct {
	// Dir is the project's directory, which is the repository's or one
	// under it.
	Dir string

	// Match reports whether a path in the project, with slashes, is a
	// file of it. Nothing else of the repository is read or named.
	Match func(name string) bool

	// Files returns the files of the project there are now, by name.
	Files func() ([]string, error)
}

// Open returns the history of a project. The error is [history.ErrNone]
// where its directory is in no repository.
func Open(req OpenRequest) (*History, error) {
	repo, err := gogit.PlainOpenWithOptions(req.Dir, &gogit.PlainOpenOptions{
		DetectDotGit: true,
	})
	if errors.Is(err, gogit.ErrRepositoryNotExists) {
		return nil, history.ErrNone
	}
	if err != nil {
		return nil, err
	}
	wt, err := repo.Worktree()
	if errors.Is(err, gogit.ErrIsBareRepository) {
		return nil, history.ErrNone
	}
	if err != nil {
		return nil, err
	}
	// The two are compared as the files are, whatever links lead to
	// them.
	root, err := filepath.EvalSymlinks(wt.Filesystem.Root())
	if err != nil {
		return nil, err
	}
	dir, err := filepath.Abs(req.Dir)
	if err != nil {
		return nil, err
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil {
		return nil, err
	}
	prefix := filepath.ToSlash(rel)
	if prefix == "." {
		prefix = ""
	}
	return &History{
		repo:   repo,
		dir:    dir,
		prefix: prefix,
		match:  req.Match,
		files:  req.Files,
	}, nil
}

// name returns the name in the project of a path in the repository, and
// whether it is a file of the project.
func (h *History) name(p string) (string, bool) {
	if h.prefix != "" {
		rest, under := strings.CutPrefix(p, h.prefix+"/")
		if !under {
			return "", false
		}
		p = rest
	}
	return p, h.match(p)
}

// head returns the latest commit, nil where there is none yet.
func (h *History) head() (*object.Commit, error) {
	ref, err := h.repo.Head()
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return h.repo.CommitObject(ref.Hash())
}

// Revisions implements [history.History].
func (h *History) Revisions(ctx context.Context, req history.RevisionsRequest) ([]history.Revision, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	head, err := h.head()
	if err != nil || head == nil {
		return nil, err
	}
	commits, err := h.repo.Log(&gogit.LogOptions{
		From:  head.Hash,
		Order: gogit.LogOrderCommitterTime,
		PathFilter: func(p string) bool {
			name, ok := h.name(p)
			return ok && (req.Name == "" || name == req.Name)
		},
	})
	if err != nil {
		return nil, err
	}
	defer commits.Close()

	var revisions []history.Revision
	for len(revisions) < req.Limit {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		c, err := commits.Next()
		if err != nil {
			// The end of the commits is an error of the iterator's.
			break
		}
		files, err := h.changed(ctx, c)
		if err != nil {
			return nil, err
		}
		revisions = append(revisions, history.Revision{
			ID:      c.Hash.String(),
			Time:    c.Committer.When.UTC(),
			Author:  c.Author.Name,
			Message: strings.TrimSpace(c.Message),
			Files:   files,
		})
	}
	return revisions, nil
}

// changed returns the files of the project a commit changed, against the
// first of the commits before it.
func (h *History) changed(ctx context.Context, c *object.Commit) ([]string, error) {
	tree, err := c.Tree()
	if err != nil {
		return nil, err
	}
	var before *object.Tree
	if c.NumParents() > 0 {
		parent, err := c.Parent(0)
		if err != nil {
			return nil, err
		}
		before, err = parent.Tree()
		if err != nil {
			return nil, err
		}
	}
	changes, err := object.DiffTreeContext(ctx, before, tree)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, change := range changes {
		for _, p := range []string{change.From.Name, change.To.Name} {
			name, ok := h.name(p)
			if ok && !slices.Contains(files, name) {
				files = append(files, name)
			}
		}
	}
	slices.Sort(files)
	return files, nil
}

// Read implements [history.History].
func (h *History) Read(ctx context.Context, req history.ReadRequest) ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if !h.match(req.Name) {
		return nil, history.ErrNoFile
	}
	// An id is a commit's whole hash, as Revisions gave it.
	raw, err := hex.DecodeString(req.Revision)
	if err != nil || len(raw) != len(plumbing.ZeroHash) {
		return nil, history.ErrNoRevision
	}
	c, err := h.repo.CommitObject(plumbing.NewHash(req.Revision))
	if errors.Is(err, plumbing.ErrObjectNotFound) {
		return nil, history.ErrNoRevision
	}
	if err != nil {
		return nil, err
	}
	f, err := c.File(path.Join(h.prefix, req.Name))
	if errors.Is(err, object.ErrFileNotFound) {
		return nil, history.ErrNoFile
	}
	if err != nil {
		return nil, err
	}
	content, err := f.Contents()
	if err != nil {
		return nil, err
	}
	return []byte(content), nil
}

// Unsaved implements [history.History]. A file is compared by what it
// says, byte for byte, with what the latest commit has of it.
func (h *History) Unsaved(ctx context.Context) ([]string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	// What the latest commit has, by name.
	saved := make(map[string]plumbing.Hash)
	head, err := h.head()
	if err != nil {
		return nil, err
	}
	if head != nil {
		tree, err := head.Tree()
		if err != nil {
			return nil, err
		}
		if h.prefix != "" {
			tree, err = tree.Tree(h.prefix)
			if errors.Is(err, object.ErrDirectoryNotFound) {
				tree = nil
			} else if err != nil {
				return nil, err
			}
		}
		if tree != nil {
			err = tree.Files().ForEach(func(f *object.File) error {
				if h.match(f.Name) {
					saved[f.Name] = f.Hash
				}
				return ctx.Err()
			})
			if err != nil {
				return nil, err
			}
		}
	}
	// What is there now.
	now := make(map[string]plumbing.Hash)
	names, err := h.files()
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		if !h.match(name) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(h.dir, filepath.FromSlash(name)))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		now[name] = plumbing.ComputeHash(plumbing.BlobObject, data)
	}
	var unsaved []string
	for name, hash := range now {
		if saved[name] != hash {
			unsaved = append(unsaved, name)
		}
	}
	for name := range saved {
		if _, there := now[name]; !there {
			unsaved = append(unsaved, name)
		}
	}
	slices.Sort(unsaved)
	return unsaved, nil
}
