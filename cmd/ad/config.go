package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"adfile.dev/adfile/internal/age"
	"adfile.dev/adfile/internal/google"
	"adfile.dev/adfile/internal/meta"
	"adfile.dev/adfile/internal/openai"
	"adfile.dev/adfile/internal/reddit"
	"adfile.dev/adfile/internal/ui"
	"github.com/gobwas/cli"
	"go.yaml.in/yaml/v4"
)

// config is what the root's flags set, before any command's are parsed, and
// what the configuration file adds to them when a command asks.
type config struct {
	google *google.Platform
	reddit *reddit.Platform
	openai *openai.Platform
	meta   *meta.Platform

	// file is the configuration file of the project a command works in,
	// adfile.yaml in the directory -C names or in the current one. The
	// project's other files are found from it.
	file string

	// profile is the name of the settings a command works with: what
	// --profile named, and once the flags are read the one that was
	// settled on (resolveProfile). profileGiven says it was named on the
	// command line, and profileRemembered that the project had it.
	profile           string
	profileGiven      bool
	profileRemembered bool
	profileSaid       bool

	// path is the configuration file, the profile's: the platforms' flags,
	// by platform and name, as plain YAML or encrypted with a passphrase.
	path string

	// passphrase is the configuration file's, when the environment gave it
	// or once it was asked for.
	passphrase string

	// identity is the age key file the configuration file is encrypted
	// to in place of a passphrase, and key its keys, once they were
	// read.
	//
	// Zero means key.txt beside the configuration file.
	identity string
	key      *age.Key

	// flags is the root's flags, which the file is read into and written
	// from.
	flags *flag.FlagSet

	// stdin is what a command is fed, which is an agent's messages and
	// never a person's answers: those are the terminal's. stdout is where
	// a command writes its result, stderr what it has to say about it.
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer

	// term is the terminal a person sits at, nil when there is none.
	term ui.Terminal

	// open shows the user the page at a URL in their browser.
	open func(url string) error

	// now is the clock, and zone the time zone a person writes times in
	// and reads them in; the machine's where they are nil.
	now  func() time.Time
	zone *time.Location
}

// clock returns the time it is.
func (c *config) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

// location returns the time zone of the person.
func (c *config) location() *time.Location {
	if c.zone != nil {
		return c.zone
	}
	return time.Local
}

// ui returns what asks the person at the configuration's terminal.
func (c *config) ui() *ui.UI {
	u := &ui.UI{
		Out: c.stderr,
	}
	// A nil terminal of some type is still no terminal.
	if c.term != nil {
		u.Term = c.term
	}
	return u
}

// forProfile returns settings of another profile, with nothing read
// into them yet: what the command line and the environment set is
// theirs too, and the profile's file fills the rest when they are
// loaded. A command that works on projects of several profiles has
// one for each. It is called before anything was loaded here.
func (c *config) forProfile(name string) (*config, error) {
	n := *c
	n.google = new(google.Platform)
	n.reddit = new(reddit.Platform)
	n.openai = new(openai.Platform)
	n.meta = new(meta.Platform)
	n.flags = flag.NewFlagSet("", flag.ContinueOnError)
	n.definePlatformFlags(n.flags)

	var err error
	n.flags.VisitAll(func(f *flag.Flag) {
		// Settings that were given no flags have none set.
		if c.flags == nil || err != nil {
			return
		}
		given := c.flags.Lookup(f.Name)
		if given == nil || given.Value.String() == "" {
			return
		}
		err = f.Value.Set(given.Value.String())
	})
	if err != nil {
		return nil, err
	}
	n.profile = name
	n.path = settingsPath(name)
	n.key = nil
	n.profileSaid = false
	return &n, nil
}

// passphraseAttempts is how many times a passphrase is asked for.
const passphraseAttempts = 3

// load reads the configuration file into the flags that neither the command
// line nor the environment set, and reports whether there is a file. An
// encrypted file is opened with the passphrase from the environment, or one
// asked for on the terminal; one encrypted to a key, with the key file.
//
// A command calls it when it needs the settings, not the root before every
// command, so that help and a command that needs none ask for no passphrase.
func (c *config) load(ctx context.Context) (exists bool, err error) {
	// A profile nobody typed is said, once: the credentials are not
	// the ones a person has by default.
	if c.profileRemembered && !c.profileSaid {
		c.profileSaid = true
		fmt.Fprintf(c.stderr,
			"Profile: %s (%s)\n",
			c.profile, profilePath(c.file),
		)
	}
	data, err := os.ReadFile(c.path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if age.IsEncrypted(data) {
		data, err = c.decrypt(ctx, data)
		if err != nil {
			return true, err
		}
	}
	var file map[string]map[string]string
	if err := yaml.Load(data, &file); err != nil {
		return true, fmt.Errorf(
			"%s: %w",
			c.path, err,
		)
	}
	for _, platform := range slices.Sorted(maps.Keys(file)) {
		for _, name := range slices.Sorted(maps.Keys(file[platform])) {
			f := c.flags.Lookup(platform + "." + name)
			if f == nil {
				return true, fmt.Errorf(
					"%s: unknown setting: %s.%s",
					c.path, platform, name,
				)
			}
			if f.Value.String() != "" {
				continue
			}
			if err := f.Value.Set(file[platform][name]); err != nil {
				return true, fmt.Errorf(
					"%s: %s.%s: %w",
					c.path, platform, name, err,
				)
			}
		}
	}
	return true, nil
}

// identityPath returns the key file: the one --identity names, or
// key.txt beside the configuration file.
func (c *config) identityPath() string {
	if c.identity != "" {
		return c.identity
	}
	return filepath.Join(filepath.Dir(c.path), "key.txt")
}

// loadKey reads the key file, once. The error of a file that is not
// there is [fs.ErrNotExist], for the caller to say what to do about.
func (c *config) loadKey() error {
	if c.key != nil {
		return nil
	}
	path := c.identityPath()
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	key, err := age.ParseKey(data)
	if err != nil {
		return fmt.Errorf(
			"%s: %w",
			path, err,
		)
	}
	c.key = key
	return nil
}

// decryptKey opens a file that is encrypted to a key, with the key
// file, and asks nothing.
func (c *config) decryptKey(data []byte) ([]byte, error) {
	err := c.loadKey()
	if errors.Is(err, fs.ErrNotExist) {
		return nil, cli.Exitf(2,
			"%s is encrypted to a key and there is no key file %s:"+
				" pass --identity",
			c.path, c.identityPath(),
		)
	}
	if err != nil {
		return nil, err
	}
	plain, err := c.key.Decrypt(data)
	if errors.Is(err, age.ErrKey) {
		return nil, fmt.Errorf(
			"%s is not encrypted to the key in %s",
			c.path, c.identityPath(),
		)
	}
	if err != nil {
		return nil, fmt.Errorf(
			"%s: %w",
			c.path, err,
		)
	}
	return plain, nil
}

func (c *config) decrypt(ctx context.Context, data []byte) ([]byte, error) {
	if !age.IsPassphrase(data) {
		return c.decryptKey(data)
	}
	if c.passphrase != "" {
		plain, err := age.Decrypt(data, c.passphrase)
		if err != nil {
			return nil, fmt.Errorf(
				"%s: %w",
				c.path, err,
			)
		}
		return plain, nil
	}
	if c.term == nil {
		return nil, cli.Exitf(2,
			"%s is encrypted and there is no terminal to ask for its"+
				" passphrase: set ADFILE_PASSPHRASE",
			c.path,
		)
	}
	for range passphraseAttempts {
		passphrase, err := c.ui().Secret(ctx, ui.SecretRequest{
			Label: "Passphrase for " + c.path,
		})
		if err != nil {
			return nil, err
		}
		plain, err := age.Decrypt(data, passphrase)
		if errors.Is(err, age.ErrPassphrase) {
			fmt.Fprintln(c.stderr, "Incorrect passphrase.")
			continue
		}
		if err != nil {
			return nil, fmt.Errorf(
				"%s: %w",
				c.path, err,
			)
		}
		c.passphrase = passphrase
		return plain, nil
	}
	return nil, fmt.Errorf(
		"%s: %w",
		c.path, age.ErrPassphrase,
	)
}

// save writes the platforms' flags that were given a value to the
// configuration file, encrypted to the key where there is one, else with
// the passphrase unless it is empty. The file replaces the one before it
// whole, or not at all.
func (c *config) save() error {
	file := make(map[string]map[string]string)
	c.flags.VisitAll(func(f *flag.Flag) {
		platform, name, ok := strings.Cut(f.Name, ".")
		value := f.Value.String()
		// A value that is the flag's default says nothing: an endpoint
		// is the platform's own unless it was set.
		if !ok || value == "" || value == f.DefValue {
			return
		}
		if file[platform] == nil {
			file[platform] = make(map[string]string)
		}
		file[platform][name] = value
	})
	data, err := yaml.Dump(file)
	if err != nil {
		return err
	}
	switch {
	case c.key != nil:
		data, err = c.key.Encrypt(data)
	case c.passphrase != "":
		data, err = age.Encrypt(data, c.passphrase)
	}
	if err != nil {
		return err
	}
	dir := filepath.Dir(c.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	// A temporary file is readable by its owner alone from the start.
	tmp, err := os.CreateTemp(dir, ".config-*")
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
	return os.Rename(tmp.Name(), c.path)
}
