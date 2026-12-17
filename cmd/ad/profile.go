package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/gobwas/cli"
)

// defaultProfile is the profile of a command that names none, in a
// project that remembers none. It is a profile as any other, and may be
// named.
const defaultProfile = "default"

// settingsFile is the file of a profile's directory that holds its
// settings: the platforms' flags. The key file such a file may be
// encrypted to is beside it, so each profile has its own.
const settingsFile = "settings.yaml"

// stateDir is the directory of a project that holds what `ad` keeps of
// it on this machine, beside the configuration file: a setting, as
// which profile it is worked on with, and nothing that says who is
// trusted with the project. Nothing in it is a credential, and nothing
// in it is committed: the directory ignores itself.
const stateDir = ".adfile"

// profileFile is the file of [stateDir] that holds the name of the
// profile a project is worked on with, on this machine.
const profileFile = "profile"

// profileName is what a profile may be called: one name of a
// directory, with nothing in it a shell or a path reads otherwise.
var profileName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// profilesDir is the directory the profiles are in, one directory
// each: under XDG_CONFIG_HOME, or .config in the home directory.
func profilesDir() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "adfile", "profiles")
}

// settingsPath is the settings file of a profile.
func settingsPath(profile string) string {
	return filepath.Join(profilesDir(), profile, settingsFile)
}

// profilePath is the file a project remembers its profile in, found
// from the project's configuration file.
func profilePath(file string) string {
	return filepath.Join(filepath.Dir(file), stateDir, profileFile)
}

// resolveProfile settles which profile a command works with, once the
// root's flags are read: the one --profile names, or else the one the
// project remembers, or else the default. The settings file is the
// profile's from then.
func (c *config) resolveProfile() error {
	if c.path != "" {
		return nil
	}
	name := c.profile
	c.profileGiven = name != ""
	if name == "" {
		remembered, err := rememberedProfile(c.file)
		if err != nil {
			return err
		}
		name = remembered
		c.profileRemembered = name != ""
	}
	if name == "" {
		name = defaultProfile
	}
	if !profileName.MatchString(name) {
		if c.profileRemembered {
			return cli.Exitf(2,
				"%s: %q is no name of a profile",
				profilePath(c.file), name,
			)
		}
		return cli.Exitf(2,
			"--profile: %q is no name of a profile: it is letters, digits,"+
				" dots, dashes and underscores, and starts with a letter or"+
				" a digit",
			name,
		)
	}
	c.profile = name
	c.path = settingsPath(name)
	return nil
}

// rememberProfile has the project remember the profile that --profile
// named, where one was named and the directory is a project, and says
// so where that is news. A command that sets a project up calls it:
// from then the project's commands need no --profile.
func (c *config) rememberProfile() error {
	if !c.profileGiven {
		return nil
	}
	if !exists(c.file) {
		return nil
	}
	path := profilePath(c.file)
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if strings.TrimSpace(string(data)) == c.profile {
		return nil
	}
	if err := makeStateDir(filepath.Dir(path)); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(c.profile+"\n"), 0600); err != nil {
		return err
	}
	fmt.Fprintf(c.stderr,
		"This project is worked on with the profile %q from now: wrote %s.\n",
		c.profile, path,
	)
	return nil
}

// makeStateDir makes a project's [stateDir] where it is not there, with
// the file that has git ignore all of it.
func makeStateDir(dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	ignore := filepath.Join(dir, ".gitignore")
	if _, err := os.Stat(ignore); errors.Is(err, fs.ErrNotExist) {
		if err := os.WriteFile(ignore, []byte("*\n"), 0600); err != nil {
			return err
		}
	}
	return nil
}
