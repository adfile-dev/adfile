package main

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/gobwas/cli"

	"adfile.dev/adfile"
	"adfile.dev/adfile/internal/yaml"
)

// initFile is the configuration file init writes, after the project's
// name: comments alone, which say what a project is and how one is
// filled.
//
//go:embed cmd_init_adfile.yaml
var initFile string

type initCommand struct {
	config *config

	// name is the project's.
	//
	// Zero means the directory's.
	name string
}

func (c *initCommand) Summary() string {
	return "Start a project in a directory"
}

func (c *initCommand) Synopsis() string {
	return ""
}

func (c *initCommand) Description() string {
	return description("cmd_init.txt")
}

func (c *initCommand) DefineFlags(fs *flag.FlagSet) {
	fs.StringVar(&c.name,
		"name", "",
		"`name` of the project, where it is not the directory's",
	)
}

// initSaid is what init tells a person of the project it started.
type initSaid struct {
	// File is the configuration file that was written, and Name the
	// name it gives the project.
	File string
	Name string

	// Dir is the project's directory as -C named it.
	//
	// Zero means the current one.
	Dir string
}

func (c *initCommand) Run(ctx context.Context, args []string) error {
	if len(args) > 0 {
		return cli.Exitf(2, "it takes no argument: name the directory with -C, before init")
	}
	file := c.config.file
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	// A project that is there is left as it is: nothing a person wrote
	// is written over.
	if exists(file) {
		fmt.Fprintf(c.config.stderr,
			"There is a project here already, in %s: nothing was written.\n",
			file,
		)
		return nil
	}
	// The name is the directory's unless another is given, and from
	// here it is the file's: the directory may be called anything.
	name := c.name
	if name == "" {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return err
		}
		name = filepath.Base(abs)
		if !profileName.MatchString(name) {
			return cli.Exitf(2,
				"the directory's name, %q, is no name of a project: pass"+
					" --name",
				name,
			)
		}
	}
	if !profileName.MatchString(name) {
		return cli.Exitf(2,
			"--name: %q is no name of a project: it is letters, digits,"+
				" dots, dashes and underscores, and starts with a letter or"+
				" a digit",
			name,
		)
	}
	var head bytes.Buffer
	err := yaml.Encode(&head, adfile.Config{
		Name: name,
	}, nil)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf(
			"%s is there and is no file to read",
			file,
		)
	}
	if err != nil {
		return err
	}
	_, err = f.WriteString(head.String() + "\n" + initFile)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf(
			"write %s: %w",
			file, err,
		)
	}
	// Where an import writes, so that it is seen to be a place for
	// files. It may be there, with files that had no project yet.
	if err := os.MkdirAll(dropInDir(file), 0755); err != nil {
		return err
	}
	said := initSaid{
		File: file,
		Name: name,
	}
	if file != defaultFile {
		said.Dir = dir
	}
	err = render(c.config.stderr, renderRequest{
		Name: "cmd_init_done.txt",
		Data: said,
	})
	if err != nil {
		return err
	}
	return c.config.rememberProfile()
}
