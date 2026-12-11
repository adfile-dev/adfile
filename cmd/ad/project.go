package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"adfile.dev/adfile"
	"adfile.dev/adfile/internal/yaml"
	"github.com/gobwas/cli"
)

// defaultFile is the configuration file of a project's directory. A
// directory is a project where it has one, and the file says the
// project's name.
const defaultFile = "adfile.yaml"

// projectName returns the name of the project a configuration file is
// of, as the file says it, and reads nothing else of the file: a
// project whose configuration is wrong is still told from the others.
func projectName(file string) (string, error) {
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return "", noProject(file)
	}
	if err != nil {
		return "", err
	}
	name, err := yaml.DecodeName(bytes.NewReader(data))
	if err != nil {
		return "", fmt.Errorf(
			"%s: %w",
			file, err,
		)
	}
	if err := checkProjectName(file, name); err != nil {
		return "", err
	}
	return name, nil
}

// checkProjectName says what is wrong with the name a configuration
// file gives its project. A name is written as a profile's is, as an
// agent writes it to say which project it means.
func checkProjectName(file, name string) error {
	switch {
	case name == "":
		return cli.Exitf(1,
			"%s: the project has no name: write one at the top of the"+
				" file, as `name: %s`",
			file, suggestedName(file),
		)
	case !profileName.MatchString(name):
		return cli.Exitf(1,
			"%s: name: %q is no name of a project: it is letters, digits,"+
				" dots, dashes and underscores, and starts with a letter"+
				" or a digit",
			file, name,
		)
	}
	return nil
}

// suggestedName returns a name for the project a configuration file is
// of, where it has none: the directory's, or "ads" where that is no
// name.
func suggestedName(file string) string {
	dir, err := filepath.Abs(filepath.Dir(file))
	if err == nil && profileName.MatchString(filepath.Base(dir)) {
		return filepath.Base(dir)
	}
	return "ads"
}

// noProject is the error of a directory that is no project, by the
// configuration file it lacks.
func noProject(file string) error {
	return cli.Exitf(1,
		"no %s here: `ad init` starts a project, and -C names the"+
			" directory of one elsewhere",
		file,
	)
}

// defineProjectFlag defines the flag that names the directory every
// command works in, as -C of git does, before the command. p is given
// the path of the configuration file there, which the other files are
// found from.
func defineProjectFlag(p *string, fs *flag.FlagSet) {
	*p = defaultFile
	fs.Var((*projectDir)(p),
		"dir",
		"`directory` of the project to work in, and not the current one:"+
			" where adfile.yaml, adfile.d and adfile.lock are",
	)
}

// projectDir is a project's directory as a flag has it, kept as the path
// of the configuration file in it.
type projectDir string

// Set implements [flag.Value].
func (d *projectDir) Set(dir string) error {
	if dir == "" {
		return errors.New("no directory")
	}
	*d = projectDir(filepath.Join(dir, defaultFile))
	return nil
}

// String implements [flag.Value].
func (d *projectDir) String() string {
	if d == nil || *d == "" {
		return ""
	}
	return filepath.Dir(string(*d))
}

// project is a configuration and its lock: the campaigns a person writes,
// in one file or several, and the ids adfile keeps of them.
type project struct {
	// file is the configuration file the others are found from, and
	// files those the configuration was read from: file, where it is
	// there, and the files of its drop-in directory.
	file  string
	files []string

	// origin is the file each part of the configuration is in, by its
	// section and name: "campaigns.launch".
	origin map[string]string

	config adfile.Config
	lock   adfile.Lock

	schemas map[string]adfile.PlatformSchema

	// assets is the assets of the configuration as their files have them,
	// by name.
	assets map[string]asset
}

// asset is an asset of the configuration as its file has it.
type asset struct {
	// ref is what the asset is named by where the configuration is set
	// against a platform: its name and a digest of data.
	ref  string
	data []byte
}

// assetRefs returns the reference of each asset, by its name.
func (p *project) assetRefs() map[string]string {
	refs := make(map[string]string)
	for name, a := range p.assets {
		refs[name] = a.ref
	}
	return refs
}

// applyAssets returns the assets as an apply to a platform is given them,
// by reference: each with its content, and its id there if the lock has
// one.
func (p *project) applyAssets(platform string) map[string]adfile.ApplyAsset {
	assets := make(map[string]adfile.ApplyAsset)
	for name, a := range p.assets {
		assets[a.ref] = adfile.ApplyAsset{
			ID:   p.lock[platform][adfile.AssetPath(a.ref)],
			Name: name,
			URL:  p.config.Assets[name].URL,
			Data: a.data,
		}
	}
	return assets
}

// lockPath is the lock file of a configuration file: beside it, with .lock
// for the extension.
func lockPath(file string) string {
	return strings.TrimSuffix(file, filepath.Ext(file)) + ".lock"
}

// dropInDir is the directory whose files are read with a configuration
// file: beside it, with .d for the extension.
func dropInDir(file string) string {
	return strings.TrimSuffix(file, filepath.Ext(file)) + ".d"
}

// assetsDir is the directory a project's assets are in unless the
// configuration names a file elsewhere: beside the configuration file.
func assetsDir(file string) string {
	return filepath.Join(filepath.Dir(file), "assets")
}

// configFiles returns the files a configuration is read from: file, where
// it is there, and then the YAML files of its drop-in directory, by name.
func configFiles(file string) (files []string, err error) {
	if exists(file) {
		files = append(files, file)
	}
	dir := dropInDir(file)
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".yaml" {
			files = append(files, filepath.Join(dir, e.Name()))
		}
	}
	return files, nil
}

// source is what the configuration is called where it is spoken of: its
// file, where it is one.
func (p *project) source() string {
	if len(p.files) == 1 {
		return p.files[0]
	}
	return "the configuration"
}

// where is the file a part of the configuration is in.
func (p *project) where(section, name string) string {
	if file, has := p.origin[section+"."+name]; has {
		return file
	}
	return p.source()
}

// readConfig reads files as one configuration: every section is what the
// files have of it together, and a name is in one file only. It does not
// check the configuration whole.
func (p *project) readConfig(files []string) error {
	p.files = files
	p.origin = make(map[string]string)
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		c, err := yaml.Decode(bytes.NewReader(data), p.schemas)
		if err == nil {
			err = p.add(c, file)
		}
		if err != nil {
			return fmt.Errorf(
				"%s: %w",
				file, err,
			)
		}
	}
	return nil
}

// add adds what a file has to the configuration. What another file has
// already is an error.
func (p *project) add(c adfile.Config, file string) error {
	if c.Name != "" {
		// The name is where a project is looked for: in the one file
		// that makes a directory a project.
		if file != p.file {
			return fmt.Errorf(
				"name: the project's name is written in %s, and in no"+
					" other file",
				p.file,
			)
		}
		p.config.Name = c.Name
	}
	if !c.Defaults.IsZero() {
		if prev, has := p.origin["defaults."]; has {
			return fmt.Errorf(
				"defaults: %s has them already",
				prev,
			)
		}
		p.config.Defaults = c.Defaults
		p.origin["defaults."] = file
	}
	if err := addSection(p, &p.config.Accounts, c.Accounts, "accounts", file); err != nil {
		return err
	}
	if err := addSection(p, &p.config.Assets, c.Assets, "assets", file); err != nil {
		return err
	}
	if err := addSection(p, &p.config.Campaigns, c.Campaigns, "campaigns", file); err != nil {
		return err
	}
	if err := addSection(p, &p.config.Groups, c.Groups, "groups", file); err != nil {
		return err
	}
	for _, section := range slices.Sorted(maps.Keys(c.Shared)) {
		if p.config.Shared == nil {
			p.config.Shared = make(map[string]map[string]adfile.Shared)
		}
		dst := p.config.Shared[section]
		if err := addSection(p, &dst, c.Shared[section], section, file); err != nil {
			return err
		}
		p.config.Shared[section] = dst
	}
	return addSection(p, &p.config.Ads, c.Ads, "ads", file)
}

// addSection adds what a file has of a section to the configuration's. A
// name that another file has is an error: the first, by name.
func addSection[T any](p *project, dst *map[string]T, src map[string]T, section, file string) error {
	for _, name := range slices.Sorted(maps.Keys(src)) {
		key := section + "." + name
		if prev, has := p.origin[key]; has {
			return fmt.Errorf(
				"%s: %s has one of that name already",
				key, prev,
			)
		}
		if *dst == nil {
			*dst = make(map[string]T)
		}
		(*dst)[name] = src[name]
		p.origin[key] = file
	}
	return nil
}

// readProject reads a configuration, from its file and the files of its
// drop-in directory, and its lock, and checks the configuration whole. An
// error names the file and, where it is about a line, the line. A
// configuration without a lock file has an empty lock: nothing of it is on
// a platform yet.
func readProject(file string, schemas map[string]adfile.PlatformSchema) (p project, err error) {
	p = project{
		file:    file,
		schemas: schemas,
	}
	if !exists(file) {
		return p, noProject(file)
	}
	files, err := configFiles(file)
	if err != nil {
		return p, err
	}
	if err := p.readConfig(files); err != nil {
		return p, err
	}
	if err := checkProjectName(file, p.config.Name); err != nil {
		return p, err
	}
	if err := p.config.Validate(schemas); err != nil {
		where := p.source()
		if ce := (*adfile.ConfigError)(nil); errors.As(err, &ce) {
			where = p.where(ce.Section, ce.Name)
		}
		return p, fmt.Errorf(
			"%s: %w",
			where, err,
		)
	}
	// An asset is its file, which is found from where the configuration
	// file is, whichever file names it.
	p.assets = make(map[string]asset)
	for name, a := range p.config.Assets {
		data, err := os.ReadFile(filepath.Join(filepath.Dir(file), filepath.FromSlash(a.File)))
		if err != nil {
			return p, fmt.Errorf(
				"%s: assets.%s: %w",
				p.where("assets", name), name, err,
			)
		}
		p.assets[name] = asset{
			ref:  adfile.AssetRef(name, data),
			data: data,
		}
	}
	p.lock, err = readLock(lockPath(file))
	return p, err
}

// readLock reads a lock file. One that is not there is an empty lock.
func readLock(path string) (adfile.Lock, error) {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	lock, err := yaml.DecodeLock(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf(
			"%s: %w",
			path, err,
		)
	}
	return lock, nil
}

// writeLock writes the lock file, whole or not at all.
func (p *project) writeLock() error {
	var lock bytes.Buffer
	if err := yaml.EncodeLock(&lock, p.lock); err != nil {
		return err
	}
	return writeFile(lockPath(p.file), lock.Bytes())
}

// writeFile replaces a file with data by way of a temporary file beside it,
// so that a failure leaves the file as it was.
func writeFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	// A temporary file is its owner's alone; these are files to share.
	if err := tmp.Chmod(0644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
