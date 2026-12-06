package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"

	"adfile.dev/adfile"
	"adfile.dev/adfile/internal/color"
	"adfile.dev/adfile/internal/ui"
	"adfile.dev/adfile/internal/yaml"
	"github.com/gobwas/cli"
)

type fixCommand struct {
	config *config

	yes bool
}

func (c *fixCommand) Summary() string {
	return "Write the configuration in fewer words, saying the same"
}

func (c *fixCommand) Synopsis() string {
	return "[<options>]"
}

func (c *fixCommand) Description() string {
	return description("cmd_fix.txt")
}

func (c *fixCommand) DefineFlags(fs *flag.FlagSet) {
	fs.BoolVar(&c.yes,
		"yes", false,
		"write without asking",
	)
}

func (c *fixCommand) Run(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return cli.Exitf(2, "it takes no arguments")
	}
	cfg := c.config
	_, schemas := cfg.platforms()
	p, err := readProject(c.config.file, schemas)
	if err != nil {
		return err
	}
	f := fixer{
		project: &p,
		files:   make(map[string][]byte),
		config:  p.config,
	}
	for _, file := range p.files {
		if f.files[file], err = os.ReadFile(file); err != nil {
			return err
		}
	}
	if err := f.liftDefaults(); err != nil {
		return err
	}
	// Ads that differ in a parameter their groups share are the same
	// once it is the group's, and a group made of two may share what
	// neither did alone.
	if err := f.liftUTM(); err != nil {
		return err
	}
	if err := f.mergeSame(); err != nil {
		return err
	}
	if err := f.liftUTM(); err != nil {
		return err
	}
	// What is written is read again before it is: it is to say what was
	// meant, to the letter, or nothing is written.
	check := project{
		file:    p.file,
		schemas: schemas,
		origin:  make(map[string]string),
	}
	var changed []string
	for _, file := range p.files {
		read, err := yaml.Decode(bytes.NewReader(f.files[file]), schemas)
		if err == nil {
			err = check.add(read, file)
		}
		if err != nil {
			return fmt.Errorf(
				"%s would not be read after the fix, and is left as it is: %w",
				file, err,
			)
		}
		// A file the defaults are written to need not have been there.
		before, err := os.ReadFile(file)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if !bytes.Equal(before, f.files[file]) {
			changed = append(changed, file)
		}
	}
	slices.Sort(changed)
	if !reflect.DeepEqual(check.config, f.config) {
		return fmt.Errorf(
			"%s would not say the same after the fix, and is left as it is: this is an error of adfile's",
			p.source(),
		)
	}
	if len(changed) == 0 {
		fmt.Fprintf(cfg.stderr,
			"Nothing to fix in %s.\n",
			p.source(),
		)
		return nil
	}
	// The lock knows an object by the names of its path, and an object
	// that is made one with another has that one's name afterwards: the
	// lock is given it, as `ad mv` would, or the next plan has
	// the object as taken out and to create. It is done on a copy
	// first, so that nothing is written where the lock refuses.
	lock := make(adfile.Lock)
	for platform, ids := range p.lock {
		lock[platform] = maps.Clone(ids)
	}
	var renamed int
	for _, same := range f.same {
		kind := strings.TrimSuffix(same.Section, "s")
		n, err := lock.Rename(kind, same.From, same.To)
		if err != nil {
			return fmt.Errorf(
				"%s: %w, so %s %q is not made one with %q: nothing is written",
				lockPath(c.config.file), err, kind, same.From, same.To,
			)
		}
		renamed += n
	}

	fmt.Fprintf(cfg.stdout,
		"\nFix: %s, in %s. Nothing on a platform changes.\n\n",
		count(f.print(cfg), "change"), count(len(changed), "file"),
	)
	if !c.yes {
		if cfg.term == nil {
			return cli.Exitf(2, "nothing is written: pass --yes to write without being asked")
		}
		agreed, err := cfg.ui().Confirm(ctx, ui.ConfirmRequest{
			Question: fmt.Sprintf("Write %s?", count(len(changed), "file")),
		})
		if err != nil {
			return err
		}
		if !agreed {
			fmt.Fprintln(cfg.stderr, "Nothing is written.")
			return nil
		}
	}
	for _, file := range changed {
		if err := writeFile(file, f.files[file]); err != nil {
			return err
		}
		fmt.Fprintf(cfg.stderr, "Wrote %s.\n", file)
	}
	if renamed > 0 {
		p.lock = lock
		if err := p.writeLock(); err != nil {
			return fmt.Errorf(
				"%s: the configuration was fixed, but the lock file was not: %w",
				lockPath(c.config.file), err,
			)
		}
		fmt.Fprintf(cfg.stderr,
			"Wrote %s: renamed %s.\n",
			lockPath(c.config.file), count(renamed, "path"),
		)
	}
	return nil
}

// fixer is a configuration while it is fixed: its files as they are to be
// written, and what they say.
type fixer struct {
	project *project

	// files is the content of each file of the configuration, and config
	// what they say together.
	files  map[string][]byte
	config adfile.Config

	// same is the objects that were made one with another.
	same []adfile.SameFix
}

// liftDefaults writes the countries and languages that every campaign has
// in the defaults: in the file that has them, or the configuration file
// itself, which is made where it is not there.
func (f *fixer) liftDefaults() error {
	fixed, fixes := adfile.LiftDefaults(f.config)
	for _, fix := range fixes {
		if fix.Set {
			file, has := f.project.origin["defaults."]
			if !has {
				file = f.project.file
				f.project.origin["defaults."] = file
				if !slices.Contains(f.project.files, file) {
					f.project.files = append([]string{file}, f.project.files...)
				}
			}
			data, err := yaml.SetDefault(f.files[file], fix.Field, fix.Values)
			if err != nil {
				return fmt.Errorf(
					"%s: %w",
					file, err,
				)
			}
			f.files[file] = data
		}
		for _, name := range fix.Campaigns {
			file := f.project.where(adfile.SectionCampaigns, name)
			data, err := yaml.RemoveField(f.files[file], adfile.SectionCampaigns, name, fix.Field)
			if err != nil {
				return fmt.Errorf(
					"%s: %w",
					file, err,
				)
			}
			f.files[file] = data
		}
	}
	f.config = fixed
	return nil
}

// liftUTM writes UTM parameters where they are shared.
func (f *fixer) liftUTM() error {
	fixed, fixes := adfile.LiftUTM(f.config)
	for _, fix := range fixes {
		file := f.project.where(fix.Section, fix.Name)
		data, err := yaml.SetUTM(f.files[file], fix.Section, fix.Name, fix.To)
		if err != nil {
			return fmt.Errorf(
				"%s: %w",
				file, err,
			)
		}
		f.files[file] = data
	}
	f.config = fixed
	return nil
}

// mergeSame makes one of the objects that are the same.
func (f *fixer) mergeSame() error {
	merged, fixes := adfile.MergeSame(f.config)
	for _, fix := range fixes {
		for _, file := range f.project.files {
			data, err := yaml.RenameUses(f.files[file], fix.Section, fix.From, fix.To)
			if err != nil {
				return fmt.Errorf(
					"%s: %w",
					file, err,
				)
			}
			f.files[file] = data
		}
		file := f.project.where(fix.Section, fix.From)
		data, err := yaml.RemoveObject(f.files[file], fix.Section, fix.From)
		if err != nil {
			return fmt.Errorf(
				"%s: %w",
				file, err,
			)
		}
		f.files[file] = data
	}
	f.config = merged
	f.same = append(f.same, fixes...)
	return nil
}

// print writes what the fix changes, file by file, in the notation of a
// plan, and returns how many changes it is: a line of an object, and an
// object taken out.
func (f *fixer) print(cfg *config) (changes int) {
	var (
		before = f.project.config
		after  = f.config

		// lines is what is said of each object, by its file and then
		// by its section and name, and gone the objects taken out.
		lines = make(map[string]map[[2]string][]string)
		gone  = make(map[[2]string]string)
	)
	say := func(section, name, format string, args ...any) {
		file := f.project.where(section, name)
		if lines[file] == nil {
			lines[file] = make(map[[2]string][]string)
		}
		key := [2]string{section, name}
		lines[file][key] = append(lines[file][key], fmt.Sprintf(format, args...))
		changes++
	}
	utm := func(section, name string, from, to adfile.UTM) {
		for _, parameter := range from.Names() {
			if _, kept := to[parameter]; !kept {
				say(section, name, "- utm.%s: %s", parameter, from[parameter])
			}
		}
		for _, parameter := range to.Names() {
			if _, was := from[parameter]; !was {
				say(section, name, "+ utm.%s: %s", parameter, to[parameter])
			}
		}
	}
	for _, same := range f.same {
		gone[[2]string{same.Section, same.From}] = same.To
		say(same.Section, same.From, "")
	}
	if from, to := before.Defaults.Geo, after.Defaults.Geo; !slices.Equal(from, to) {
		say(sectionDefaults, "", "+ geo: [%s]", strings.Join(texts(to), ", "))
	}
	if from, to := before.Defaults.Languages, after.Defaults.Languages; !slices.Equal(from, to) {
		say(sectionDefaults, "", "+ languages: [%s]", strings.Join(texts(to), ", "))
	}
	for name, campaign := range after.Campaigns {
		if from := before.Campaigns[name].Geo; len(from) > 0 && campaign.Geo == nil {
			say(adfile.SectionCampaigns, name, "- geo: [%s]", strings.Join(texts(from), ", "))
		}
		if from := before.Campaigns[name].Languages; len(from) > 0 && campaign.Languages == nil {
			say(adfile.SectionCampaigns, name, "- languages: [%s]", strings.Join(texts(from), ", "))
		}
		utm(adfile.SectionCampaigns, name, before.Campaigns[name].UTM, campaign.UTM)
		// What a campaign links by another name, once for each name.
		var said []string
		for i, link := range campaign.Groups {
			was := before.Campaigns[name].Groups[i]
			if line := fmt.Sprintf("~ group %s -> %s", was.Use, link.Use); was.Use != link.Use && !slices.Contains(said, line) {
				said = append(said, line)
			}
			for j, ad := range link.Ads {
				if line := fmt.Sprintf("~ ad %s -> %s", was.Ads[j], ad); was.Ads[j] != ad && !slices.Contains(said, line) {
					said = append(said, line)
				}
			}
		}
		for _, line := range said {
			say(adfile.SectionCampaigns, name, "%s", line)
		}
	}
	for name, group := range after.Groups {
		utm(adfile.SectionGroups, name, before.Groups[name].UTM, group.UTM)
	}
	for name, ad := range after.Ads {
		utm(adfile.SectionAds, name, before.Ads[name].UTM, ad.UTM)
	}
	sections := []string{
		sectionDefaults,
		adfile.SectionCampaigns,
		adfile.SectionGroups,
		adfile.SectionAds,
	}
	for _, file := range slices.Sorted(maps.Keys(lines)) {
		fmt.Fprintln(cfg.stdout, file)
		keys := slices.SortedFunc(maps.Keys(lines[file]), func(a, b [2]string) int {
			if a[0] != b[0] {
				return slices.Index(sections, a[0]) - slices.Index(sections, b[0])
			}
			return strings.Compare(a[1], b[1])
		})
		for _, key := range keys {
			kind := strings.TrimSuffix(key[0], "s")
			if to, is := gone[key]; is {
				headed(cfg.stdout, removed, "%s %s", kind, key[1])
				color.Fprintf(cfg.stdout, color.Grey, ": the same as %s %s, which is linked in its place", kind, to)
				fmt.Fprintln(cfg.stdout)
				continue
			}
			if key[0] == sectionDefaults {
				headed(cfg.stdout, changed, "defaults\n")
			} else {
				headed(cfg.stdout, changed, "%s %s\n", kind, key[1])
			}
			for _, line := range lines[file][key] {
				m := changed
				switch line[0] {
				case '+':
					m = added
				case '-':
					m = removed
				}
				marked(cfg.stdout, fieldIndent, m, "%s\n", line[2:])
			}
		}
	}
	return changes
}

// sectionDefaults is the section of the defaults, as a file is found by
// it.
const sectionDefaults = "defaults"

// texts is a list of countries or languages as their codes.
func texts[T ~string](list []T) []string {
	ret := make([]string, len(list))
	for i, v := range list {
		ret[i] = string(v)
	}
	return ret
}
