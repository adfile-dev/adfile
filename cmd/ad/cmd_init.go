package main

import (
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/gobwas/cli"
)

// initFile is the configuration file init writes: comments alone, which
// say what a project is and how one is filled.
//
//go:embed cmd_init_adfile.yaml
var initFile string

type initCommand struct {
	config *config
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
}

// initSaid is what init tells a person of the project it started.
type initSaid struct {
	// File is the configuration file that was written.
	File string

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
	// A project that is there is left as it is: nothing a person or an
	// import wrote is written over.
	files, err := configFiles(file)
	if err != nil {
		return err
	}
	if len(files) > 0 {
		fmt.Fprintf(c.config.stderr,
			"There is a project here already, in %s: nothing was written.\n",
			files[0],
		)
		return nil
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
	_, err = f.WriteString(initFile)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf(
			"write %s: %w",
			file, err,
		)
	}
	// Where an import writes, so that it is seen to be a place for files.
	if err := os.Mkdir(dropInDir(file), 0755); err != nil {
		return err
	}
	said := initSaid{
		File: file,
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
