package main

import (
	"context"
	"flag"
	"fmt"
	"runtime/debug"

	"github.com/gobwas/cli"
)

// version is the release, set by the release build with
// -ldflags "-X main.version=v0.1.0"; empty means a go install or a local
// build, whose version the module info gives.
var version string

type versionCommand struct {
	config *config
}

func (c *versionCommand) Summary() string {
	return "Print the version"
}

func (c *versionCommand) Synopsis() string {
	return ""
}

func (c *versionCommand) Description() string {
	return description("cmd_version.txt")
}

func (c *versionCommand) DefineFlags(fs *flag.FlagSet) {}

func (c *versionCommand) Run(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return cli.Exitf(2, "it takes no arguments")
	}
	_, err := fmt.Fprintln(c.config.stdout, releaseVersion())
	return err
}

// releaseVersion is the release set at build time, else the module version
// a go install recorded, else devel for a build from a checkout.
func releaseVersion() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		if v := info.Main.Version; v != "" && v != "(devel)" {
			return v
		}
	}
	return "devel"
}
