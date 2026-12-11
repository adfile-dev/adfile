// Package git is the history of a project that is kept in a git
// repository: a revision is a commit. It reads the repository, and
// writes it only to save a revision, which is one commit of the
// project's files on the branch that is checked out: nothing is pushed,
// no hook is run and no commit is signed. It needs no git on the
// machine.
package git

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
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

	"adfile.dev/adfile"
)

// History is the commits of a repository that changed a project's files.
type History struct {
	trace Trace
	repo  *gogit.Repository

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

var _ adfile.History = (*History)(nil)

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

	// Trace is optional, and is told what the history does.
	//
	// Zero means nobody is told.
	Trace Trace
}

// Open returns the history of a project. The error is [adfile.ErrNoHistory]
// where its directory is in no repository.
func Open(req OpenRequest) (*History, error) {
	repo, err := gogit.PlainOpenWithOptions(req.Dir, &gogit.PlainOpenOptions{
		DetectDotGit: true,
	})
	if errors.Is(err, gogit.ErrRepositoryNotExists) {
		return nil, adfile.ErrNoHistory
	}
	if err != nil {
		return nil, err
	}
	wt, err := repo.Worktree()
	if errors.Is(err, gogit.ErrIsBareRepository) {
		return nil, adfile.ErrNoHistory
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
		trace:  req.Trace,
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

// Revisions implements [adfile.History].
func (h *History) Revisions(ctx context.Context, req adfile.RevisionsRequest) (revisions []adfile.Revision, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	done := h.trace.onRevisions(req.Name, req.Limit)
	defer func() {
		done(len(revisions), err)
	}()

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
		revisions = append(revisions, adfile.Revision{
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

// Read implements [adfile.History].
func (h *History) Read(ctx context.Context, req adfile.ReadRevisionRequest) (data []byte, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	done := h.trace.onRead(req.Revision, req.Name)
	defer func() {
		done(len(data), err)
	}()

	if !h.match(req.Name) {
		return nil, adfile.ErrNoRevisionFile
	}
	// An id is a commit's whole hash, as Revisions gave it.
	raw, err := hex.DecodeString(req.Revision)
	if err != nil || len(raw) != len(plumbing.ZeroHash) {
		return nil, adfile.ErrNoRevision
	}
	c, err := h.repo.CommitObject(plumbing.NewHash(req.Revision))
	if errors.Is(err, plumbing.ErrObjectNotFound) {
		return nil, adfile.ErrNoRevision
	}
	if err != nil {
		return nil, err
	}
	f, err := c.File(path.Join(h.prefix, req.Name))
	if errors.Is(err, object.ErrFileNotFound) {
		return nil, adfile.ErrNoRevisionFile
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

// Unsaved implements [adfile.History]. A file is compared by what it
// says, byte for byte, with what the latest commit has of it.
func (h *History) Unsaved(ctx context.Context) ([]string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	done := h.trace.onUnsaved()
	files, err := h.unsaved(ctx)
	done(files, err)
	return files, err
}

// CanSave implements [adfile.History]. A commit is of the whole index,
// so one of the project's files alone cannot be made while something
// else is staged, and it is made in the name git has for whoever
// commits: its configuration's, with the files that includes, or the
// environment's.
func (h *History) CanSave(ctx context.Context, req adfile.SaveRevisionRequest) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	done := h.trace.onCanSave()
	_, _, err := h.signatures()
	if err == nil {
		err = h.nothingElseStaged(req)
	}
	done(err)
	return err
}

// nothingElseStaged returns an error where a commit of the project's
// files, and of those a request names beside them, would take other
// changes with it.
func (h *History) nothingElseStaged(req adfile.SaveRevisionRequest) error {
	wt, err := h.repo.Worktree()
	if err != nil {
		return err
	}
	status, err := wt.Status()
	if err != nil {
		return err
	}
	var staged []string
	for p, s := range status {
		if s.Staging == gogit.Unmodified || s.Staging == gogit.Untracked {
			continue
		}
		if _, ours := h.name(p); ours || h.also(req, p) {
			continue
		}
		staged = append(staged, p)
	}
	if len(staged) > 0 {
		slices.Sort(staged)
		return fmt.Errorf(
			"other changes are staged in the repository, which a commit"+
				" would take with it: %s",
			strings.Join(staged, ", "),
		)
	}
	return nil
}

// also reports whether a path in the repository is one of the files a
// request names beside the project's own.
func (h *History) also(req adfile.SaveRevisionRequest, p string) bool {
	for _, name := range req.Also {
		if path.Join(h.prefix, name) == p {
			return true
		}
	}
	return false
}

// Save implements [adfile.History]: the project's files that are not
// as the latest commit has them are staged, with those the request
// names, and committed. No hook is run and the commit is not signed.
func (h *History) Save(ctx context.Context, req adfile.SaveRevisionRequest) (rev adfile.Revision, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	done := h.trace.onSave()
	defer func() {
		done(rev.ID, rev.Files, err)
	}()
	author, committer, err := h.signatures()
	if err != nil {
		return adfile.Revision{}, err
	}
	if err := h.nothingElseStaged(req); err != nil {
		return adfile.Revision{}, err
	}
	names, err := h.unsaved(ctx)
	if err != nil {
		return adfile.Revision{}, err
	}
	wt, err := h.repo.Worktree()
	if err != nil {
		return adfile.Revision{}, err
	}
	// A file that is gone is staged as gone.
	for _, name := range slices.Concat(names, req.Also) {
		if _, err := wt.Add(path.Join(h.prefix, name)); err != nil {
			return adfile.Revision{}, fmt.Errorf(
				"%s: %w",
				name, err,
			)
		}
	}
	hash, err := wt.Commit(req.Message, &gogit.CommitOptions{
		Author:    author,
		Committer: committer,
	})
	if errors.Is(err, gogit.ErrEmptyCommit) {
		return adfile.Revision{}, adfile.ErrRevisionUnchanged
	}
	if err != nil {
		return adfile.Revision{}, err
	}
	c, err := h.repo.CommitObject(hash)
	if err != nil {
		return adfile.Revision{}, err
	}
	files, err := h.changed(ctx, c)
	if err != nil {
		return adfile.Revision{}, err
	}
	return adfile.Revision{
		ID:      c.Hash.String(),
		Time:    c.Committer.When.UTC(),
		Author:  c.Author.Name,
		Message: strings.TrimSpace(c.Message),
		Files:   files,
	}, nil
}

// unsaved returns the files of the project that are not as the latest
// commit has them. It is called with the lock held.
func (h *History) unsaved(ctx context.Context) ([]string, error) {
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
