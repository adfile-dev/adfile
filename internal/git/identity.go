package git

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-git/gcfg"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/filesystem"
)

// maxIncludes is how many files deep one may include another, so that
// files that include each other end.
const maxIncludes = 10

// signatures returns who a commit made now is by, as git would have it:
// the author and the committer, each a name and an email that are taken
// one by one from the environment (GIT_AUTHOR_NAME, GIT_AUTHOR_EMAIL,
// GIT_COMMITTER_NAME, GIT_COMMITTER_EMAIL), then from the configuration
// (author.name or committer.name, then user.name, and so the emails),
// and an email from EMAIL at last. Nothing is guessed of the machine:
// where a name or an email is in none of them, it is an error.
func (h *History) signatures() (author, committer *object.Signature, err error) {
	r, err := h.configReader()
	if err != nil {
		return nil, nil, err
	}
	done := h.trace.onIdentity(r.gitDirs[0], r.branch)
	defer func() {
		if err != nil {
			done("", "", err)
			return
		}
		done(written(author), written(committer), nil)
	}()
	values, err := r.identity()
	if err != nil {
		return nil, nil, err
	}
	now := time.Now()
	sign := func(role, env string) *object.Signature {
		name := first(
			os.Getenv("GIT_"+env+"_NAME"),
			values[role+".name"],
			values["user.name"],
		)
		email := first(
			os.Getenv("GIT_"+env+"_EMAIL"),
			values[role+".email"],
			values["user.email"],
			os.Getenv("EMAIL"),
		)
		if name == "" || email == "" {
			return nil
		}
		return &object.Signature{
			Name:  name,
			Email: email,
			When:  now,
		}
	}
	author = sign("author", "AUTHOR")
	committer = sign("committer", "COMMITTER")
	if author == nil || committer == nil {
		return nil, nil, errors.New(
			"git has no name and email to commit with:" +
				" set user.name and user.email",
		)
	}
	return author, committer, nil
}

// written returns a signature as git writes one, less its time: a name
// and an email.
func written(s *object.Signature) string {
	return s.Name + " <" + s.Email + ">"
}

// configReader returns what reads git's configuration for the
// repository: where its .git directory is and which branch is checked
// out, which a file may be included by.
func (h *History) configReader() (*configReader, error) {
	storage, ok := h.repo.Storer.(*filesystem.Storage)
	if !ok {
		return nil, errors.New("the repository is not kept in files")
	}
	gitDir, err := filepath.Abs(storage.Filesystem().Root())
	if err != nil {
		return nil, err
	}
	r := &configReader{
		trace:   h.trace,
		gitDirs: []string{gitDir},
		values:  make(map[string]string),
	}
	// The directory is matched as it is named and as it is with every
	// link resolved, which git does too.
	if real, err := filepath.EvalSymlinks(gitDir); err == nil && real != gitDir {
		r.gitDirs = append(r.gitDirs, real)
	}
	head, err := h.repo.Reference(plumbing.HEAD, false)
	if err == nil && head.Type() == plumbing.SymbolicReference && head.Target().IsBranch() {
		r.branch = head.Target().Short()
	}
	if home, err := os.UserHomeDir(); err == nil {
		r.home = home
	}
	return r, nil
}

// identity reads what git's configuration says of who commits: the
// values of the sections user, author and committer, by section and
// key, as "user.name". The files are the system's, the user's two and
// the repository's, in that order, with what each includes read where
// it is included, and a later value is over an earlier one.
func (r *configReader) identity() (map[string]string, error) {
	files := []string{"/etc/gitconfig"}
	if home := r.home; home != "" {
		xdg := os.Getenv("XDG_CONFIG_HOME")
		if xdg == "" {
			xdg = filepath.Join(home, ".config")
		}
		files = append(files,
			filepath.Join(xdg, "git", "config"),
			filepath.Join(home, ".gitconfig"),
		)
	}
	files = append(files, filepath.Join(r.gitDirs[0], "config"))
	for _, file := range files {
		if err := r.read(file, 0); err != nil {
			return nil, err
		}
	}
	return r.values, nil
}

// configReader reads git's configuration files for who commits, with
// the files they include.
type configReader struct {
	trace Trace

	// gitDirs is the repository's .git directory, by each of the paths
	// a condition may match it by: as it is named first.
	gitDirs []string

	// branch is the branch that is checked out, by its short name.
	//
	// Zero means none is.
	branch string

	// home is the user's home directory, which a path that starts with
	// a tilde is in.
	//
	// Zero means there is none, and such a path is of no file.
	home string

	// values is what was read, by section and key, in lower case.
	values map[string]string
}

// read reads a file, and what it includes where it includes it. A file
// that is not there says nothing, as git has it.
func (r *configReader) read(name string, depth int) error {
	if depth > maxIncludes {
		return fmt.Errorf(
			"%s: included more than %d files deep",
			name, maxIncludes,
		)
	}
	f, err := os.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		r.trace.onConfigFile(name, false)
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	r.trace.onConfigFile(name, true)

	dir := filepath.Dir(name)
	// A section's name and a key are in any case, and a subsection's
	// name is as it is written.
	err = gcfg.ReadWithCallback(f, func(section, sub, key, value string, _ bool) error {
		if key == "" {
			return nil
		}
		section, key = strings.ToLower(section), strings.ToLower(key)
		switch {
		case section == "include" && sub == "" && key == "path":
			r.trace.onConfigInclude(value, "", true)
			return r.include(value, dir, depth)
		case section == "includeif" && key == "path":
			met := r.met(sub, dir)
			r.trace.onConfigInclude(value, sub, met)
			if !met {
				return nil
			}
			return r.include(value, dir, depth)
		case sub == "":
			r.values[section+"."+key] = value
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf(
			"%s: %w",
			name, err,
		)
	}
	return nil
}

// include reads the file a path names in a file of the directory dir:
// in the home directory where it starts with a tilde, and beside the
// file that includes it where it is relative.
func (r *configReader) include(value, dir string, depth int) error {
	name, ok := r.expand(value)
	if !ok || name == "" {
		return nil
	}
	if !filepath.IsAbs(name) {
		name = filepath.Join(dir, name)
	}
	return r.read(name, depth+1)
}

// expand returns a path with the home directory for the tilde it starts
// with, and whether it can be said: not where it has a tilde and there
// is no home directory.
func (r *configReader) expand(name string) (string, bool) {
	rest, tilde := strings.CutPrefix(name, "~/")
	if !tilde {
		return name, true
	}
	if r.home == "" {
		return "", false
	}
	return filepath.Join(r.home, rest), true
}

// met reports whether the condition of an includeIf section, in a file
// of the directory dir, is met: gitdir and gitdir/i, of where the
// repository's .git directory is, and onbranch, of the branch that is
// checked out. Any other is not met, hasconfig among them.
func (r *configReader) met(condition, dir string) bool {
	kind, pattern, ok := strings.Cut(condition, ":")
	if !ok {
		return false
	}
	switch kind {
	case "gitdir", "gitdir/i":
		// The slash a pattern ends with says what it matches, so it is
		// kept, which joining paths would not.
		if rest, tilde := strings.CutPrefix(pattern, "~/"); tilde {
			if r.home == "" {
				return false
			}
			pattern = strings.TrimSuffix(filepath.ToSlash(r.home), "/") + "/" + rest
		}
		if rest, beside := strings.CutPrefix(pattern, "./"); beside {
			pattern = filepath.ToSlash(dir) + "/" + rest
		} else if !strings.HasPrefix(pattern, "/") && !filepath.IsAbs(pattern) {
			pattern = "**/" + pattern
		}
		if strings.HasSuffix(pattern, "/") {
			pattern += "**"
		}
		// The pattern is matched as it is written and as it is with the
		// links of its directory resolved, as the directory is.
		for _, pattern := range []string{pattern, resolved(pattern)} {
			for _, gitDir := range r.gitDirs {
				gitDir = filepath.ToSlash(gitDir)
				if kind == "gitdir/i" {
					pattern, gitDir = strings.ToLower(pattern), strings.ToLower(gitDir)
				}
				if wildmatch(pattern, gitDir) {
					return true
				}
			}
		}
		return false
	case "onbranch":
		if r.branch == "" {
			return false
		}
		if strings.HasSuffix(pattern, "/") {
			pattern += "**"
		}
		return wildmatch(pattern, r.branch)
	}
	return false
}

// resolved returns a pattern of paths with the links resolved in the
// directory it starts with, which is its components before the first
// that has a wildcard. A pattern that starts with no directory there
// is, is returned as it is.
func resolved(pattern string) string {
	parts := strings.Split(pattern, "/")
	n := 0
	for n < len(parts) && !strings.ContainsAny(parts[n], `*?[\`) {
		n++
	}
	// The directory that is there may be a shorter one than is written.
	for ; n > 1; n-- {
		dir, err := filepath.EvalSymlinks(filepath.FromSlash(strings.Join(parts[:n], "/")))
		if err != nil {
			continue
		}
		rest := append([]string{filepath.ToSlash(dir)}, parts[n:]...)
		return strings.Join(rest, "/")
	}
	return pattern
}

// wildmatch reports whether a name with slashes matches a pattern as
// gitignore has one: a wildcard matches within one component of the
// name, and a component that is "**" matches any number of them, none
// too.
func wildmatch(pattern, name string) bool {
	return matchParts(strings.Split(pattern, "/"), strings.Split(name, "/"))
}

func matchParts(pattern, name []string) bool {
	for len(pattern) > 0 {
		if pattern[0] == "**" {
			for i := range len(name) + 1 {
				if matchParts(pattern[1:], name[i:]) {
					return true
				}
			}
			return false
		}
		if len(name) == 0 {
			return false
		}
		if ok, err := path.Match(pattern[0], name[0]); err != nil || !ok {
			return false
		}
		pattern, name = pattern[1:], name[1:]
	}
	return len(name) == 0
}

// first returns the first of the values that is not empty.
func first(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
