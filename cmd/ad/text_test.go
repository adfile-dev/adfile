package main

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/gobwas/cli"
)

// TestDescriptions holds that every command says something of itself in
// help, from a file that is there, and that every such file is some
// command's.
func TestDescriptions(t *testing.T) {
	_, root := app(&config{})
	used := make(map[string]bool)
	var walk func(path string, cmd cli.Command)
	walk = func(path string, cmd cli.Command) {
		switch c := cmd.(type) {
		case *cli.Container:
			walk(path, c.Command)
			return
		case cli.Commands:
			for name, sub := range c {
				walk(strings.TrimSpace(path+" "+name), sub)
			}
			return
		}
		d, ok := cmd.(cli.DescriptionProvider)
		if !ok {
			t.Errorf("%s: no description", path)
			return
		}
		act := d.Description()
		if act == "" {
			t.Errorf("%s: an empty description", path)
		}
		for name := range descriptionFiles(t) {
			if description(name) == act {
				used[name] = true
			}
		}
	}
	walk("", root)
	for name := range descriptionFiles(t) {
		if !used[name] {
			t.Errorf("%s: the description of no command", name)
		}
	}
}

// TestTextWidth holds that what a command says at length fits a
// terminal of 80 columns, as it is printed as it is written.
func TestTextWidth(t *testing.T) {
	entries, err := fs.ReadDir(commandTexts, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		for i, line := range strings.Split(commandText(e.Name()), "\n") {
			// A template's line is as long as what fills it.
			if strings.Contains(line, "{{") {
				continue
			}
			if act, exp := len(line), 80; act > exp {
				t.Errorf("%s:%d: %d columns; want %d at most", e.Name(), i+1, act, exp)
			}
		}
	}
}

// descriptionFiles returns the files that are descriptions: those of
// the embedded that are no templates.
func descriptionFiles(t *testing.T) map[string]bool {
	t.Helper()
	entries, err := fs.ReadDir(commandTexts, ".")
	if err != nil {
		t.Fatal(err)
	}
	files := make(map[string]bool)
	for _, e := range entries {
		if !strings.Contains(commandText(e.Name()), "{{") {
			files[e.Name()] = true
		}
	}
	return files
}
