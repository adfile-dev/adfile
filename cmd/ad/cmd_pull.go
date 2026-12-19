package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"

	"adfile.dev/adfile"
	"adfile.dev/adfile/internal/ui"
	"adfile.dev/adfile/internal/yaml"
	"github.com/gobwas/cli"
)

// pullCommand writes in the configuration what the accounts have of the
// fields a plan would set, so that the plan sets none.
type pullCommand struct {
	config *config

	yes       bool
	dryRun    bool
	platforms []string

	// wrote is the files a run wrote, for what runs the command to
	// know of.
	wrote []string
}

func (c *pullCommand) Summary() string {
	return "Write in the configuration what the accounts have otherwise"
}

func (c *pullCommand) Synopsis() string {
	return "[<options>]"
}

func (c *pullCommand) Description() string {
	return description("cmd_pull.txt")
}

func (c *pullCommand) DefineFlags(fs *flag.FlagSet) {
	fs.BoolVar(&c.yes,
		"yes", false,
		"write without asking",
	)
	fs.BoolVar(&c.dryRun,
		"dry-run", false,
		"show what would be written, and write nothing",
	)
	definePlatformFlag(&c.platforms, fs)
}

// pulledLine is a field that is written, and the file it is written in.
type pulledLine struct {
	file string
	edit adfile.Pulled
}

// printPulled prints what is written in the files, which is not the plan:
// under each file the objects it has, and under each object the fields it
// is given, as the file is to have them, and those it loses.
func printPulled(w io.Writer, lines []pulledLine) {
	// An object's fields are together, under its file, each where the
	// first of them was.
	order := make(map[[3]string]int)
	for _, l := range lines {
		for _, key := range [][3]string{
			{l.file},
			{l.file, l.edit.Section, l.edit.Name},
		} {
			if _, seen := order[key]; !seen {
				order[key] = len(order)
			}
		}
	}
	lines = slices.Clone(lines)
	slices.SortStableFunc(lines, func(a, b pulledLine) int {
		if a.file != b.file {
			return order[[3]string{a.file}] - order[[3]string{b.file}]
		}
		return order[[3]string{a.file, a.edit.Section, a.edit.Name}] -
			order[[3]string{b.file, b.edit.Section, b.edit.Name}]
	})
	var file, object string
	for _, l := range lines {
		if l.file != file {
			file, object = l.file, ""
			fmt.Fprintln(w, file)
		}
		e := l.edit
		if name := strings.TrimSuffix(e.Section, "s") + " " + e.Name; name != object {
			object = name
			headed(w, changed, "%s\n", object)
		}
		var path strings.Builder
		for i, p := range e.Path {
			switch p := p.(type) {
			case int:
				fmt.Fprintf(&path, "[%d]", p)
			case string:
				if i > 0 {
					path.WriteByte('.')
				}
				path.WriteString(p)
			}
		}
		if e.Remove {
			marked(w, fieldIndent, removed, "%s\n", path.String())
			continue
		}
		marked(w, fieldIndent, added, "%s: %s\n", path.String(), written(e.Schema, e.Value))
	}
}

func (c *pullCommand) Run(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return cli.Exitf(2, "it takes no arguments")
	}
	cfg := c.config
	plan, err := cfg.plan(ctx, planRequest{
		File:      cfg.file,
		Platforms: c.platforms,
	})
	if err != nil {
		return err
	}
	var (
		p      = &plan.project
		files  = make(map[string][]byte)
		pulled = p.config

		// written is how many fields are written, left what is said of
		// those that are not, and made how many objects the plan
		// creates or removes, which are no fields.
		written int
		left    []string
		made    int

		// said is what is written, for a person to see before it is.
		said []pulledLine
	)
	for _, file := range p.files {
		if files[file], err = os.ReadFile(file); err != nil {
			return err
		}
	}
	for _, platform := range slices.Sorted(maps.Keys(plan.changes)) {
		changes := plan.changes[platform]
		for _, change := range changes {
			if change.Action != adfile.ActionUpdate {
				made++
			}
		}
		var (
			edits []adfile.Pulled
			more  []string
		)
		pulled, edits, more = adfile.Pull(pulled, platform, plan.schemas[platform], changes)
		left = append(left, more...)
		for _, edit := range edits {
			file := p.where(edit.Section, edit.Name)
			said = append(said, pulledLine{
				file: file,
				edit: edit,
			})
			data, err := yaml.SetField(files[file], edit)
			if err != nil {
				return fmt.Errorf(
					"%s: %w",
					file, err,
				)
			}
			files[file] = data
		}
		written += len(edits)
	}
	printPulled(cfg.stdout, said)
	for _, line := range left {
		fmt.Fprintf(cfg.stderr, "Not written: %s\n", line)
	}
	if made > 0 {
		fmt.Fprintf(cfg.stderr,
			"Not written: %s that the plan creates or removes. What it"+
				" creates is the configuration's to make, with `ad apply`;"+
				" what it removes is taken out of the lock by hand, or"+
				" kept by writing it again.\n",
			count(made, "object"),
		)
	}
	// What is written is read again before it is: it is to say what was
	// meant, to the letter, or nothing is written.
	check := project{
		file:    p.file,
		schemas: plan.schemas,
		origin:  make(map[string]string),
	}
	var changed []string
	for _, file := range p.files {
		read, err := yaml.Decode(bytes.NewReader(files[file]), plan.schemas)
		if err == nil {
			err = check.add(read, file)
		}
		if err != nil {
			return fmt.Errorf(
				"%s would not be read with what the accounts have, and is left as it is: %w",
				file, err,
			)
		}
		before, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		if !bytes.Equal(before, files[file]) {
			changed = append(changed, file)
		}
	}
	slices.Sort(changed)
	if !reflect.DeepEqual(check.config, pulled) {
		return fmt.Errorf(
			"%s would not say what the accounts have, and is left as it is: this is an error of adfile's",
			p.source(),
		)
	}
	if err := check.config.Validate(plan.schemas); err != nil {
		return fmt.Errorf(
			"%s would not be a configuration with what the accounts have, and is left as it is: %w",
			p.source(), err,
		)
	}
	if len(changed) == 0 {
		fmt.Fprintf(cfg.stderr,
			"Nothing to write in %s.\n",
			p.source(),
		)
		return nil
	}
	fmt.Fprintf(cfg.stdout,
		"\nPull: %s to write as the accounts have them, in %s. Nothing"+
			" on a platform changes.\n\n",
		count(written, "field"), count(len(changed), "file"),
	)
	if c.dryRun {
		fmt.Fprintln(cfg.stderr, "Nothing is written.")
		return nil
	}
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
		if err := writeFile(file, files[file]); err != nil {
			return err
		}
		c.wrote = append(c.wrote, file)
		fmt.Fprintf(cfg.stderr, "Wrote %s.\n", file)
	}
	return nil
}
