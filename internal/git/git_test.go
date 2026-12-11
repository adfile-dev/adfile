package git

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/google/go-cmp/cmp"

	"adfile.dev/adfile"
)

// TestRevisions holds that a revision is a commit that changed a file of
// the project, the latest first, and that a commit which changed
// nothing of it is none, wherever in the repository the project is.
func TestRevisions(t *testing.T) {
	for _, test := range []struct {
		name string

		// sub is the project's directory in the repository, empty for
		// the repository's own.
		sub string

		req adfile.RevisionsRequest

		// exp is the revisions, each by its message and files.
		exp []revision
	}{
		{
			name: "all of them",
			req: adfile.RevisionsRequest{
				Limit: 10,
			},
			exp: []revision{
				{
					message: "third",
					author:  "Ann",
					files:   []string{"adfile.d/a.yaml", "adfile.yaml"},
				},
				{
					message: "first",
					author:  "Ann",
					files:   []string{"adfile.yaml"},
				},
			},
		},
		{
			name: "those of a file",
			req: adfile.RevisionsRequest{
				Name:  "adfile.d/a.yaml",
				Limit: 10,
			},
			exp: []revision{
				{
					message: "third",
					author:  "Ann",
					files:   []string{"adfile.d/a.yaml", "adfile.yaml"},
				},
			},
		},
		{
			name: "no more than asked for",
			req: adfile.RevisionsRequest{
				Limit: 1,
			},
			exp: []revision{
				{
					message: "third",
					author:  "Ann",
					files:   []string{"adfile.d/a.yaml", "adfile.yaml"},
				},
			},
		},
		{
			name: "a project in a directory of the repository",
			sub:  "ads",
			req: adfile.RevisionsRequest{
				Limit: 10,
			},
			exp: []revision{
				{
					message: "third",
					author:  "Ann",
					files:   []string{"adfile.d/a.yaml", "adfile.yaml"},
				},
				{
					message: "first",
					author:  "Ann",
					files:   []string{"adfile.yaml"},
				},
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFixture(t, test.sub)
			revisions, err := f.history.Revisions(t.Context(), test.req)
			if err != nil {
				t.Fatal(err)
			}
			var act []revision
			for _, r := range revisions {
				act = append(act, revision{
					message: r.Message,
					author:  r.Author,
					files:   r.Files,
				})
			}
			opts := cmp.AllowUnexported(revision{})
			if !cmp.Equal(test.exp, act, opts) {
				t.Errorf(
					"revisions: %s",
					cmp.Diff(test.exp, act, opts),
				)
			}
			if len(revisions) > 0 {
				if act, exp := revisions[0].ID, f.ids["third"]; act != exp {
					t.Errorf("id: %q; want %q", act, exp)
				}
			}
		})
	}
}

func TestRead(t *testing.T) {
	for _, test := range []struct {
		name string
		sub  string

		// revision is the message of the commit to read at, or an id
		// as it is.
		revision string
		file     string

		exp    string
		expErr error
	}{
		{
			name:     "a file as it was",
			revision: "first",
			file:     "adfile.yaml",
			exp:      "one\n",
		},
		{
			name:     "a file as it was later",
			revision: "third",
			file:     "adfile.yaml",
			exp:      "two\n",
		},
		{
			name:     "a project in a directory of the repository",
			sub:      "ads",
			revision: "first",
			file:     "adfile.yaml",
			exp:      "one\n",
		},
		{
			name:     "a file the revision has not",
			revision: "first",
			file:     "adfile.d/a.yaml",
			expErr:   adfile.ErrNoRevisionFile,
		},
		{
			name:     "a file of the repository that is none of the project",
			revision: "first",
			file:     "notes.txt",
			expErr:   adfile.ErrNoRevisionFile,
		},
		{
			name:     "an id of no revision",
			revision: strings.Repeat("0", 40),
			file:     "adfile.yaml",
			expErr:   adfile.ErrNoRevision,
		},
		{
			name:     "what is no id",
			revision: "--output=/tmp/x",
			file:     "adfile.yaml",
			expErr:   adfile.ErrNoRevision,
		},
		{
			name:     "the name of a branch, which is no id",
			revision: "master",
			file:     "adfile.yaml",
			expErr:   adfile.ErrNoRevision,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFixture(t, test.sub)
			id := test.revision
			if known, is := f.ids[id]; is {
				id = known
			}
			act, err := f.history.Read(t.Context(), adfile.ReadRevisionRequest{
				Revision: id,
				Name:     test.file,
			})
			if !errors.Is(err, test.expErr) {
				t.Fatalf("error: %v; want %v", err, test.expErr)
			}
			if string(act) != test.exp {
				t.Errorf("file: %q; want %q", act, test.exp)
			}
		})
	}
}

func TestUnsaved(t *testing.T) {
	for _, test := range []struct {
		name string
		sub  string

		// write is the files written after the last commit, and remove
		// those removed.
		write  map[string]string
		remove []string

		exp []string
	}{
		{
			name: "all as the latest revision has them",
		},
		{
			name: "a file changed",
			write: map[string]string{
				"adfile.yaml": "three\n",
			},
			exp: []string{"adfile.yaml"},
		},
		{
			name: "a file written again with what it said",
			write: map[string]string{
				"adfile.yaml": "two\n",
			},
		},
		{
			name: "a new file, and one gone",
			write: map[string]string{
				"adfile.d/b.yaml": "b\n",
			},
			remove: []string{"adfile.d/a.yaml"},
			exp:    []string{"adfile.d/a.yaml", "adfile.d/b.yaml"},
		},
		{
			name: "a file that is none of the project",
			write: map[string]string{
				"notes.txt": "more\n",
			},
		},
		{
			name: "a project in a directory of the repository",
			sub:  "ads",
			write: map[string]string{
				"adfile.yaml": "three\n",
			},
			exp: []string{"adfile.yaml"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFixture(t, test.sub)
			for name, content := range test.write {
				f.write(t, name, content)
			}
			for _, name := range test.remove {
				if err := os.Remove(filepath.Join(f.dir, name)); err != nil {
					t.Fatal(err)
				}
			}
			act, err := f.history.Unsaved(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if !cmp.Equal(test.exp, act) {
				t.Errorf(
					"unsaved: %s",
					cmp.Diff(test.exp, act),
				)
			}
		})
	}
}

// TestOpen holds that a directory in no repository has no history, and
// that a repository with no commit yet has one with nothing in it.
func TestOpen(t *testing.T) {
	_, err := Open(OpenRequest{
		Dir:   t.TempDir(),
		Match: isFile,
	})
	if !errors.Is(err, adfile.ErrNoHistory) {
		t.Errorf("error: %v; want %v", err, adfile.ErrNoHistory)
	}

	dir := t.TempDir()
	if _, err := gogit.PlainInit(dir, false); err != nil {
		t.Fatal(err)
	}
	h, err := Open(OpenRequest{
		Dir:   dir,
		Match: isFile,
		Files: func() ([]string, error) {
			return nil, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	revisions, err := h.Revisions(t.Context(), adfile.RevisionsRequest{
		Limit: 10,
	})
	if err != nil || len(revisions) != 0 {
		t.Errorf("revisions: %v, %v; want none", revisions, err)
	}
	unsaved, err := h.Unsaved(t.Context())
	if err != nil || len(unsaved) != 0 {
		t.Errorf("unsaved: %v, %v; want none", unsaved, err)
	}
}

// revision is what a test expects of a revision.
type revision struct {
	message string
	author  string
	files   []string
}

// TestSave holds that a revision is saved of the project's files, as
// they are, and of those it is told to take with them; that nothing
// else of the repository goes into it; and that it is refused, with
// nothing done, where a commit would take what is staged beside them.
func TestSave(t *testing.T) {
	for _, test := range []struct {
		name string
		sub  string

		// write is the files written after the last commit, by their
		// names in the project, remove those removed, and stage a file
		// that is staged as git would have it.
		write  map[string]string
		remove []string
		stage  string

		req adfile.SaveRevisionRequest

		// exp is the files of the revision, and expErr what saving
		// fails with: [adfile.ErrRevisionUnchanged], or any error where
		// expRefused.
		exp        []string
		expErr     error
		expRefused bool
	}{
		{
			name: "a file changed and one new",
			write: map[string]string{
				"adfile.yaml":     "three\n",
				"adfile.d/b.yaml": "b\n",
				"notes.txt":       "not the project's\n",
			},
			exp: []string{"adfile.d/b.yaml", "adfile.yaml"},
		},
		{
			name: "the same in a project under the repository",
			sub:  "project",
			write: map[string]string{
				"adfile.yaml":     "three\n",
				"adfile.d/b.yaml": "b\n",
				"notes.txt":       "not the project's\n",
			},
			exp: []string{"adfile.d/b.yaml", "adfile.yaml"},
		},
		{
			name:   "a file that is gone",
			remove: []string{"adfile.d/a.yaml"},
			exp:    []string{"adfile.d/a.yaml"},
		},
		{
			name: "a file the project names, taken with it",
			write: map[string]string{
				"adfile.yaml":     "three\n",
				"assets/logo.png": "a logo\n",
			},
			req: adfile.SaveRevisionRequest{
				Also: []string{"assets/logo.png"},
			},
			exp: []string{"adfile.yaml"},
		},
		{
			name:   "nothing that differs",
			expErr: adfile.ErrRevisionUnchanged,
		},
		{
			name: "something else is staged",
			write: map[string]string{
				"adfile.yaml": "three\n",
				"notes.txt":   "staged\n",
			},
			stage:      "notes.txt",
			expRefused: true,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFixture(t, test.sub)
			for name, content := range test.write {
				f.write(t, name, content)
			}
			for _, name := range test.remove {
				if err := os.Remove(filepath.Join(f.dir, name)); err != nil {
					t.Fatal(err)
				}
			}
			wt, err := f.repo.Worktree()
			if err != nil {
				t.Fatal(err)
			}
			if test.stage != "" {
				if _, err := wt.Add(filepath.ToSlash(filepath.Join(f.sub, test.stage))); err != nil {
					t.Fatal(err)
				}
			}
			test.req.Message = "saved"
			before, err := f.repo.Head()
			if err != nil {
				t.Fatal(err)
			}
			cerr := f.history.CanSave(t.Context(), test.req)
			if refused := cerr != nil; refused != test.expRefused {
				t.Errorf("can save: %v; want refused: %t", cerr, test.expRefused)
			}
			rev, err := f.history.Save(t.Context(), test.req)
			switch {
			case test.expRefused:
				if err == nil {
					t.Errorf("saved %s; want it refused", rev.ID)
				}
			case !errors.Is(err, test.expErr):
				t.Fatalf("error: %v; want %v", err, test.expErr)
			}
			after, err := f.repo.Head()
			if err != nil {
				t.Fatal(err)
			}
			if test.expRefused || test.expErr != nil {
				if after.Hash() != before.Hash() {
					t.Errorf("a commit was made; want none")
				}
				return
			}
			if act, exp := rev.ID, after.Hash().String(); act != exp {
				t.Errorf("id: %q; want the latest commit's, %q", act, exp)
			}
			if act, exp := rev.Author, "Bob"; act != exp {
				t.Errorf("author: %q; want %q", act, exp)
			}
			if !cmp.Equal(test.exp, rev.Files) {
				t.Errorf(
					"files: %s",
					cmp.Diff(test.exp, rev.Files),
				)
			}
			// The commit has what was to be saved and nothing else: a
			// file beside the project's is as it was before.
			commit, err := f.repo.CommitObject(after.Hash())
			if err != nil {
				t.Fatal(err)
			}
			stats, err := commit.Stats()
			if err != nil {
				t.Fatal(err)
			}
			var act []string
			for _, s := range stats {
				act = append(act, s.Name)
			}
			exp := make([]string, 0, len(test.exp)+len(test.req.Also))
			for _, name := range append(test.exp, test.req.Also...) {
				exp = append(exp, filepath.ToSlash(filepath.Join(f.sub, name)))
			}
			slices.Sort(act)
			slices.Sort(exp)
			if !cmp.Equal(exp, act) {
				t.Errorf(
					"commit: %s",
					cmp.Diff(exp, act),
				)
			}
			unsaved, err := f.history.Unsaved(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if len(unsaved) > 0 {
				t.Errorf("unsaved after it: %q; want none", unsaved)
			}
		})
	}
}

// TestSaveIdentity holds that a revision is saved in the name git has
// for whoever commits: what its configuration says, in the files git
// reads and those they include, and what the environment says over it.
func TestSaveIdentity(t *testing.T) {
	const work = "[user]\n\tname = Carol at work\n\temail = carol@work.example\n"
	const own = "[user]\n\tname = Carol\n\temail = carol@example.com\n"
	type person struct {
		Name  string
		Email string
	}
	var (
		carol       = person{Name: "Carol", Email: "carol@example.com"}
		carolAtWork = person{Name: "Carol at work", Email: "carol@work.example"}
	)
	for _, test := range []struct {
		name string

		// home is the files of the home directory, in which {root} is
		// the repository's directory, local what the repository's own
		// configuration says, and env the environment.
		home  map[string]string
		local string
		env   map[string]string

		expAuthor    person
		expCommitter person
		expRefused   bool
	}{
		{
			name: "the user's configuration",
			home: map[string]string{
				".gitconfig": own,
			},
			expAuthor:    carol,
			expCommitter: carol,
		},
		{
			name: "the user's configuration where XDG has it",
			home: map[string]string{
				".config/git/config": own,
			},
			expAuthor:    carol,
			expCommitter: carol,
		},
		{
			name: "the repository's over the user's",
			home: map[string]string{
				".gitconfig": own,
			},
			local:        work,
			expAuthor:    carolAtWork,
			expCommitter: carolAtWork,
		},
		{
			name: "a file that is included, beside the one that includes it",
			home: map[string]string{
				".gitconfig":   "[include]\n\tpath = identity/own\n",
				"identity/own": own,
			},
			expAuthor:    carol,
			expCommitter: carol,
		},
		{
			name: "a file included where the repository is",
			home: map[string]string{
				".gitconfig": own +
					"[includeIf \"gitdir:{root}/\"]\n\tpath = ~/work\n",
				"work": work,
			},
			expAuthor:    carolAtWork,
			expCommitter: carolAtWork,
		},
		{
			name: "a file included for repositories that are elsewhere",
			home: map[string]string{
				".gitconfig": own +
					"[includeIf \"gitdir:~/elsewhere/\"]\n\tpath = ~/work\n",
				"work": work,
			},
			expAuthor:    carol,
			expCommitter: carol,
		},
		{
			name: "a file included on the branch",
			home: map[string]string{
				".gitconfig": own +
					"[includeIf \"onbranch:mas*\"]\n\tpath = work\n",
				"work": work,
			},
			expAuthor:    carolAtWork,
			expCommitter: carolAtWork,
		},
		{
			name: "what is after an include is over it",
			home: map[string]string{
				".gitconfig": "[include]\n\tpath = work\n" +
					"[user]\n\tname = Carol\n",
				"work": work,
			},
			expAuthor: person{
				Name:  "Carol",
				Email: "carol@work.example",
			},
			expCommitter: person{
				Name:  "Carol",
				Email: "carol@work.example",
			},
		},
		{
			name: "an included file that is not there",
			home: map[string]string{
				".gitconfig": own + "[include]\n\tpath = none\n",
			},
			expAuthor:    carol,
			expCommitter: carol,
		},
		{
			name: "an author of the configuration",
			home: map[string]string{
				".gitconfig": own + "[author]\n\tname = Dave\n",
			},
			expAuthor: person{
				Name:  "Dave",
				Email: "carol@example.com",
			},
			expCommitter: carol,
		},
		{
			name: "the environment over the configuration",
			home: map[string]string{
				".gitconfig": own,
			},
			env: map[string]string{
				"GIT_AUTHOR_NAME":     "Dave",
				"GIT_AUTHOR_EMAIL":    "dave@example.com",
				"GIT_COMMITTER_EMAIL": "robot@example.com",
			},
			expAuthor: person{
				Name:  "Dave",
				Email: "dave@example.com",
			},
			expCommitter: person{
				Name:  "Carol",
				Email: "robot@example.com",
			},
		},
		{
			name: "an email of the environment where there is no other",
			home: map[string]string{
				".gitconfig": "[user]\n\tname = Carol\n",
			},
			env: map[string]string{
				"EMAIL": "carol@example.com",
			},
			expAuthor:    carol,
			expCommitter: carol,
		},
		{
			name: "a name and no email",
			home: map[string]string{
				".gitconfig": "[user]\n\tname = Carol\n",
			},
			expRefused: true,
		},
		{
			name: "files that include each other",
			home: map[string]string{
				".gitconfig": own + "[include]\n\tpath = again\n",
				"again":      "[include]\n\tpath = .gitconfig\n",
			},
			expRefused: true,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFixture(t, "")
			// The repository says of who commits what the case has it
			// say, and nothing else.
			cfg, err := f.repo.Config()
			if err != nil {
				t.Fatal(err)
			}
			cfg.User.Name = ""
			cfg.User.Email = ""
			cfg.Raw.RemoveSection("user")
			if err := f.repo.SetConfig(cfg); err != nil {
				t.Fatal(err)
			}
			local := filepath.Join(f.root, ".git", "config")
			text, err := os.ReadFile(local)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(local, append(text, test.local...), 0644); err != nil {
				t.Fatal(err)
			}
			for name, content := range test.home {
				file := filepath.Join(f.home, name)
				if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
					t.Fatal(err)
				}
				content = strings.ReplaceAll(content, "{root}", filepath.ToSlash(f.root))
				if err := os.WriteFile(file, []byte(content), 0644); err != nil {
					t.Fatal(err)
				}
			}
			for name, value := range test.env {
				t.Setenv(name, value)
			}
			f.write(t, "adfile.yaml", "three\n")

			req := adfile.SaveRevisionRequest{
				Message: "saved",
			}
			cerr := f.history.CanSave(t.Context(), req)
			if refused := cerr != nil; refused != test.expRefused {
				t.Errorf("can save: %v; want refused: %t", cerr, test.expRefused)
			}
			rev, err := f.history.Save(t.Context(), req)
			if test.expRefused {
				if err == nil {
					t.Errorf("saved %s; want it refused", rev.ID)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			commit, err := f.repo.CommitObject(plumbing.NewHash(rev.ID))
			if err != nil {
				t.Fatal(err)
			}
			author := person{
				Name:  commit.Author.Name,
				Email: commit.Author.Email,
			}
			if !cmp.Equal(test.expAuthor, author) {
				t.Errorf(
					"author: %s",
					cmp.Diff(test.expAuthor, author),
				)
			}
			committer := person{
				Name:  commit.Committer.Name,
				Email: commit.Committer.Email,
			}
			if !cmp.Equal(test.expCommitter, committer) {
				t.Errorf(
					"committer: %s",
					cmp.Diff(test.expCommitter, committer),
				)
			}
		})
	}
}

// TestIncludeCondition holds which conditions of an includeIf section
// are met, as git-config(1) has them, for a repository in the home
// directory, on a branch, read from a file of the home directory.
func TestIncludeCondition(t *testing.T) {
	for _, test := range []struct {
		name      string
		condition string
		exp       bool
	}{
		{
			name:      "a directory of the home directory and all in it",
			condition: "gitdir:~/src/work/",
			exp:       true,
		},
		{
			name:      "another directory of the home directory",
			condition: "gitdir:~/src/own/",
		},
		{
			name:      "the .git directory itself",
			condition: "gitdir:~/src/work/project/.git",
			exp:       true,
		},
		{
			name:      "a directory with no slash after it is no .git directory",
			condition: "gitdir:~/src/work",
		},
		{
			name:      "a whole path",
			condition: "gitdir:/home/carol/src/work/",
			exp:       true,
		},
		{
			name:      "a path from the file that has the condition",
			condition: "gitdir:./src/",
			exp:       true,
		},
		{
			name:      "a path from anywhere",
			condition: "gitdir:work/project/.git",
			exp:       true,
		},
		{
			name:      "wildcards",
			condition: "gitdir:~/*/w?rk/**/.git",
			exp:       true,
		},
		{
			name:      "a wildcard is of one directory",
			condition: "gitdir:~/*/.git",
		},
		{
			name:      "another case",
			condition: "gitdir:~/SRC/Work/",
		},
		{
			name:      "another case where case is not told",
			condition: "gitdir/i:~/SRC/Work/",
			exp:       true,
		},
		{
			name:      "the branch",
			condition: "onbranch:feature/login",
			exp:       true,
		},
		{
			name:      "the branches under a name",
			condition: "onbranch:feature/",
			exp:       true,
		},
		{
			name:      "another branch",
			condition: "onbranch:main",
		},
		{
			name:      "a condition that is not known",
			condition: "hasconfig:remote.*.url:https://example.com/**",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := &configReader{
				gitDirs: []string{"/home/carol/src/work/project/.git"},
				branch:  "feature/login",
				home:    "/home/carol",
			}
			if act := r.met(test.condition, "/home/carol"); act != test.exp {
				t.Errorf("met: %t; want %t", act, test.exp)
			}
		})
	}
}

// fixture is a repository with a project in it and three commits: the
// first and the third change the project's files, the second a file
// that is none of them.
type fixture struct {
	// dir is the project's directory.
	dir     string
	history *History

	// ids are the commits' hashes, by message.
	ids map[string]string

	// repo is the repository, root its directory and sub the project's
	// directory in it.
	repo *gogit.Repository
	root string
	sub  string

	// home is the home directory of who commits, which is empty.
	home string
}

func newFixture(t *testing.T, sub string) *fixture {
	t.Helper()
	// Who commits is who the test says, whatever the machine the tests
	// run on has in its home directory and its environment.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, name := range []string{
		"XDG_CONFIG_HOME",
		"GIT_AUTHOR_NAME",
		"GIT_AUTHOR_EMAIL",
		"GIT_COMMITTER_NAME",
		"GIT_COMMITTER_EMAIL",
		"EMAIL",
	} {
		t.Setenv(name, "")
	}
	root := t.TempDir()
	repo, err := gogit.PlainInit(root, false)
	if err != nil {
		t.Fatal(err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	// Who commits has a name in the repository.
	cfg, err := repo.Config()
	if err != nil {
		t.Fatal(err)
	}
	cfg.User.Name = "Bob"
	cfg.User.Email = "bob@example.com"
	if err := repo.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	f := &fixture{
		dir:  filepath.Join(root, sub),
		ids:  make(map[string]string),
		repo: repo,
		root: root,
		sub:  sub,
		home: home,
	}
	when := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	commit := func(message string, files map[string]string) {
		for name, content := range files {
			f.write(t, name, content)
			if _, err := wt.Add(filepath.ToSlash(filepath.Join(sub, name))); err != nil {
				t.Fatal(err)
			}
		}
		when = when.Add(time.Hour)
		hash, err := wt.Commit(message, &gogit.CommitOptions{
			Author: &object.Signature{
				Name:  "Ann",
				Email: "ann@example.com",
				When:  when,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		f.ids[message] = hash.String()
	}
	commit("first", map[string]string{
		"adfile.yaml": "one\n",
		"notes.txt":   "notes\n",
	})
	commit("second", map[string]string{
		"notes.txt": "more notes\n",
	})
	commit("third", map[string]string{
		"adfile.yaml":     "two\n",
		"adfile.d/a.yaml": "a\n",
	})
	f.history, err = Open(OpenRequest{
		Dir:   f.dir,
		Match: isFile,
		Files: func() ([]string, error) {
			names := []string{"adfile.yaml"}
			more, err := filepath.Glob(filepath.Join(f.dir, "adfile.d", "*.yaml"))
			for _, file := range more {
				names = append(names, "adfile.d/"+filepath.Base(file))
			}
			return names, err
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) write(t *testing.T, name, content string) {
	t.Helper()
	file := filepath.Join(f.dir, name)
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

// isFile is the project's files as the tests have them.
func isFile(name string) bool {
	return name == "adfile.yaml" ||
		strings.HasPrefix(name, "adfile.d/") && strings.HasSuffix(name, ".yaml")
}
