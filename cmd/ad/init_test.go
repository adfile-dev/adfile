package main

import (
	"maps"
	"os"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestInit(t *testing.T) {
	file := initFile
	for _, test := range []struct {
		name string
		args []string

		// project is the files of the directory before the run.
		project map[string]string

		expExit   int
		expStderr string

		// expFiles is the files of the directory after the run, and
		// expDir the drop-in directory that was made, empty for none.
		expFiles map[string]string
		expDir   string
	}{
		{
			name: "an empty directory",
			args: []string{"init"},
			expStderr: "✓ Started a project: wrote adfile.yaml.\n" +
				"\n" +
				"To read an account into it:\n" +
				"\n" +
				"  ad connect\n" +
				"  ad import google\n" +
				"\n" +
				"To let an agent work on it:\n" +
				"\n" +
				"  ad tunnel serve\n",
			expFiles: map[string]string{
				"adfile.yaml": file,
			},
			expDir: "adfile.d",
		},
		{
			name: "a directory that is not there, named before the command",
			args: []string{"-C", "new/one", "init"},
			expStderr: "✓ Started a project: wrote new/one/adfile.yaml.\n" +
				"\n" +
				"To read an account into it:\n" +
				"\n" +
				"  ad -C new/one connect\n" +
				"  ad -C new/one import google\n" +
				"\n" +
				"To let an agent work on it:\n" +
				"\n" +
				"  ad -C new/one tunnel serve\n",
			expFiles: map[string]string{
				"new/one/adfile.yaml": file,
			},
			expDir: "new/one/adfile.d",
		},
		{
			name: "a directory with other files",
			args: []string{"init"},
			project: map[string]string{
				"README.md": "notes\n",
			},
			expStderr: "✓ Started a project: wrote adfile.yaml.\n" +
				"\n" +
				"To read an account into it:\n" +
				"\n" +
				"  ad connect\n" +
				"  ad import google\n" +
				"\n" +
				"To let an agent work on it:\n" +
				"\n" +
				"  ad tunnel serve\n",
			expFiles: map[string]string{
				"README.md":   "notes\n",
				"adfile.yaml": file,
			},
			expDir: "adfile.d",
		},
		{
			name: "a project that is there",
			args: []string{"init"},
			project: map[string]string{
				"adfile.yaml": "# mine\n",
			},
			expStderr: "There is a project here already, in adfile.yaml: nothing was written.\n",
			expFiles: map[string]string{
				"adfile.yaml": "# mine\n",
			},
		},
		{
			name: "a project that is all in its drop-in directory",
			args: []string{"init"},
			project: map[string]string{
				"adfile.d/google.yaml": "# imported\n",
			},
			expStderr: "There is a project here already, in adfile.d/google.yaml:" +
				" nothing was written.\n",
			expFiles: map[string]string{
				"adfile.d/google.yaml": "# imported\n",
			},
		},
		{
			name:      "an argument",
			args:      []string{"init", "elsewhere"},
			expExit:   2,
			expStderr: "it takes no argument: name the directory with -C, before init\n",
			expFiles:  map[string]string{},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			act := run(t, scenario{
				args:       test.args,
				project:    test.project,
				noTerminal: true,
			})
			if act.exit != test.expExit {
				t.Errorf("exit: %d; want %d", act.exit, test.expExit)
			}
			if act.stdout != "" {
				t.Errorf("stdout: %q; want nothing", act.stdout)
			}
			if act.stderr != test.expStderr {
				t.Errorf(
					"stderr: %s",
					cmp.Diff(test.expStderr, act.stderr),
				)
			}
			// The test is left in the directory adfile ran in.
			for _, dir := range []string{"adfile.d", "new/one/adfile.d"} {
				info, err := os.Stat(dir)
				act := err == nil && info.IsDir()
				_, started := test.project["adfile.d/google.yaml"]
				if exp := dir == test.expDir || (started && dir == "adfile.d"); act != exp {
					t.Errorf("%s is there: %t; want %t", dir, act, exp)
				}
			}
			// The files of assets are the test's own, put beside any
			// configuration file it starts with.
			maps.DeleteFunc(act.files, func(name, _ string) bool {
				return strings.HasPrefix(name, "assets/")
			})
			if !cmp.Equal(test.expFiles, act.files) {
				t.Errorf(
					"files: %s",
					cmp.Diff(test.expFiles, act.files),
				)
			}
		})
	}
}

// TestInitPlan holds that what init writes is a project: the plan of it
// is that nothing differs, with no account asked and no credential had.
func TestInitPlan(t *testing.T) {
	act := run(t, scenario{
		args: []string{"plan"},
		project: map[string]string{
			"adfile.yaml": initFile,
		},
		noTerminal: true,
	})
	if exp := 0; act.exit != exp {
		t.Fatalf("exit: %d; want %d; stderr: %s", act.exit, exp, act.stderr)
	}
	if exp := "No changes"; !strings.HasPrefix(act.stdout, exp) {
		t.Errorf("stdout: %q; want it to start with %q", act.stdout, exp)
	}
}
