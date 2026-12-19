package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestProfile holds which settings a command works with: those of the
// profile that was named, or else of the one the project remembers, or
// else of the default one. A plan with no settings says where it looked
// for them, which is how the cases see it.
func TestProfile(t *testing.T) {
	for _, test := range []struct {
		name string
		args []string

		// remembered is what the project's .adfile/profile holds before
		// the run, empty for no such file.
		remembered string

		expExit int

		// expStderr has "<profiles>" for the directory of the profiles.
		expStderr string

		// expRemembered is what the project remembers after the run.
		expRemembered string
	}{
		{
			name: "no profile is the default one",
			args: []string{"connect", "openai"},
			expStderr: "Config: " + filepath.Join("<profiles>", "default", "settings.yaml") + " (new)\n" +
				"\n" +
				"OpenAI Ads\n" +
				"no api key: set ADFILE_OPENAI_API_KEY\n",
			expExit: 2,
		},
		{
			name: "the default one by its name",
			args: []string{"--profile", "default", "connect", "openai"},
			expStderr: "Config: " + filepath.Join("<profiles>", "default", "settings.yaml") + " (new)\n" +
				"\n" +
				"OpenAI Ads\n" +
				"no api key: set ADFILE_OPENAI_API_KEY\n",
			expExit: 2,
		},
		{
			name: "a profile that is named",
			args: []string{"--profile", "client-a", "connect", "openai"},
			expStderr: "Config: " + filepath.Join("<profiles>", "client-a", "settings.yaml") + " (new)\n" +
				"\n" +
				"OpenAI Ads\n" +
				"no api key: set ADFILE_OPENAI_API_KEY\n",
			expExit: 2,
		},
		{
			name:       "the profile the project remembers",
			args:       []string{"connect", "openai"},
			remembered: "client-a\n",
			expStderr: "Profile: client-a (" + filepath.Join(".adfile", "profile") + ")\n" +
				"Config: " + filepath.Join("<profiles>", "client-a", "settings.yaml") + " (new)\n" +
				"\n" +
				"OpenAI Ads\n" +
				"no api key: set ADFILE_OPENAI_API_KEY\n",
			expExit:       2,
			expRemembered: "client-a\n",
		},
		{
			name:       "a named profile over the remembered one, which stays",
			args:       []string{"--profile", "client-b", "connect", "openai"},
			remembered: "client-a\n",
			expStderr: "Config: " + filepath.Join("<profiles>", "client-b", "settings.yaml") + " (new)\n" +
				"\n" +
				"OpenAI Ads\n" +
				"no api key: set ADFILE_OPENAI_API_KEY\n",
			expExit:       2,
			expRemembered: "client-a\n",
		},
		{
			name:    "a name that is a path",
			args:    []string{"--profile", "../elsewhere", "connect", "openai"},
			expExit: 2,
			expStderr: "--profile: \"../elsewhere\" is no name of a profile: it is" +
				" letters, digits, dots, dashes and underscores, and starts" +
				" with a letter or a digit\n",
		},
		{
			name:       "a remembered name that is none",
			args:       []string{"connect", "openai"},
			remembered: "a/b\n",
			expExit:    2,
			expStderr:  filepath.Join(".adfile", "profile") + ": \"a/b\" is no name of a profile\n",

			expRemembered: "a/b\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			project := map[string]string{
				"adfile.yaml": named,
			}
			if test.remembered != "" {
				project[".adfile/profile"] = test.remembered
			}
			act := run(t, scenario{
				args:       test.args,
				project:    project,
				noTerminal: true,
			})
			if act.exit != test.expExit {
				t.Errorf("exit: %d; want %d", act.exit, test.expExit)
			}
			profiles := filepath.Dir(filepath.Dir(act.path))
			stderr := strings.ReplaceAll(act.stderr, "<config>", act.path)
			stderr = strings.ReplaceAll(stderr, profiles, "<profiles>")
			stderr = strings.ReplaceAll(stderr, filepath.Join("<machine>", "profiles"), "<profiles>")
			if stderr != test.expStderr {
				t.Errorf(
					"stderr: %s",
					cmp.Diff(test.expStderr, stderr),
				)
			}
			if act := act.files[".adfile/profile"]; act != test.expRemembered {
				t.Errorf("remembered: %q; want %q", act, test.expRemembered)
			}
		})
	}
}

// TestProfileRemembered holds that a project is told its profile by the
// commands that set it up, and by no other.
func TestProfileRemembered(t *testing.T) {
	for _, test := range []struct {
		name string
		args []string

		// project is the files of the directory before the run.
		project map[string]string

		// expRemembered is what the project remembers after the run, and
		// expSaid whether the command said that it does.
		expRemembered string
		expSaid       bool
	}{
		{
			name:          "init with a profile",
			args:          []string{"--profile", "client-a", "init"},
			expRemembered: "client-a\n",
			expSaid:       true,
		},
		{
			name: "init with none",
			args: []string{"init"},
		},
		{
			name: "connect with a profile, in a project",
			args: []string{"--profile", "client-a", "connect", "--plain", "openai"},
			project: map[string]string{
				"adfile.yaml": named,
			},
			expRemembered: "client-a\n",
			expSaid:       true,
		},
		{
			name: "connect with a profile, in no project",
			args: []string{"--profile", "client-a", "connect", "--plain", "openai"},
		},
		{
			name: "connect with the profile the project has",
			args: []string{"--profile", "client-a", "connect", "--plain", "openai"},
			project: map[string]string{
				"adfile.yaml":     named,
				".adfile/profile": "client-a\n",
			},
			expRemembered: "client-a\n",
		},
		{
			name: "connect with another than the project has",
			args: []string{"--profile", "default", "connect", "--plain", "openai"},
			project: map[string]string{
				"adfile.yaml":     named,
				".adfile/profile": "client-a\n",
			},
			expRemembered: "default\n",
			expSaid:       true,
		},
		{
			name: "a plan with a profile",
			args: []string{"--profile", "client-a", "plan"},
			project: map[string]string{
				"adfile.yaml": named,
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			act := run(t, scenario{
				args: test.args,
				env: map[string]string{
					"ADFILE_OPENAI_API_KEY": "key",
				},
				project:    test.project,
				noTerminal: true,
			})
			if exp := 0; act.exit != exp {
				t.Fatalf("exit: %d; want %d; stderr: %s", act.exit, exp, act.stderr)
			}
			if act := act.files[".adfile/profile"]; act != test.expRemembered {
				t.Errorf("remembered: %q; want %q", act, test.expRemembered)
			}
			said := strings.Contains(act.stderr, "from now")
			if said != test.expSaid {
				t.Errorf("said that it remembers: %t; want %t; stderr: %s", said, test.expSaid, act.stderr)
			}
			// What is kept of a project on this machine is not committed.
			if test.expSaid {
				ignore, err := os.ReadFile(filepath.Join(".adfile", ".gitignore"))
				if err != nil {
					t.Fatal(err)
				}
				if act, exp := string(ignore), "*\n"; act != exp {
					t.Errorf(".adfile/.gitignore: %q; want %q", act, exp)
				}
			}
		})
	}
}
