package main

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestServedSettings holds that a command that serves has a profile's
// settings as their file has them at a call, and not as it had them
// when the command started: what `ad connect` writes meanwhile is
// worked with, and a file that does not read leaves what there was.
func TestServedSettings(t *testing.T) {
	for _, test := range []struct {
		name string

		// written is what the settings file is given once the command
		// serves, and nothing where it is left as it was.
		written string

		// exp is the token the project is worked on with afterwards.
		exp string
	}{
		{
			name: "settings nobody wrote since",
			exp:  "old",
		},
		{
			name:    "settings that were written since",
			written: "reddit:\n  refresh-token: new\n",
			exp:     "new",
		},
		{
			name:    "settings that do not read",
			written: "reddit:\n  no-such-setting: new\n",
			exp:     "old",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", home)
			path := settingsPath(defaultProfile)
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			err := os.WriteFile(path, []byte("reddit:\n  refresh-token: old\n"), 0600)
			if err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(t.TempDir(), "adfile.yaml")
			if err := os.WriteFile(file, []byte(named), 0644); err != nil {
				t.Fatal(err)
			}
			served, err := newServed(
				t.Context(),
				&config{},
				[]string{
					file,
				},
				slog.New(slog.NewTextHandler(io.Discard, nil)),
			)
			if err != nil {
				t.Fatal(err)
			}
			project := served.projects[0]
			before := project.config.reddit
			if test.written != "" {
				if err := os.WriteFile(path, []byte(test.written), 0600); err != nil {
					t.Fatal(err)
				}
				// A file that is written within what a clock tells
				// apart is still one that was written.
				later := time.Now().Add(time.Minute)
				if err := os.Chtimes(path, later, later); err != nil {
					t.Fatal(err)
				}
			}
			project.settings.refresh(t.Context())

			if act := project.config.reddit.RefreshToken; act != test.exp {
				t.Errorf("refresh token: %q; want %q", act, test.exp)
			}
			// Settings that are the same keep the platform, and the
			// token it has fetched.
			same := project.config.reddit == before
			if exp := test.exp == "old"; same != exp {
				t.Errorf("the same platform: %t; want %t", same, exp)
			}
		})
	}
}
