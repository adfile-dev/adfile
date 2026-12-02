package main

import (
	"context"
	"flag"
	"fmt"

	"adfile.dev/adfile"
	"github.com/gobwas/cli"
)

type mvCommand struct {
	config *config
}

func (c *mvCommand) Summary() string {
	return "Keep an object that was renamed in the configuration"
}

func (c *mvCommand) Synopsis() string {
	return "[<options>] campaign|group|ad <old-name> <new-name>"
}

func (c *mvCommand) Description() string {
	return description("cmd_mv.txt")
}

func (c *mvCommand) DefineFlags(fs *flag.FlagSet) {
}

func (c *mvCommand) Run(ctx context.Context, args []string) error {
	if len(args) != 3 {
		return cli.Exitf(2, "it takes a kind and two names: ad mv group <old-name> <new-name>")
	}
	kind, from, to := args[0], args[1], args[2]

	_, schemas := c.config.platforms()
	p, err := readProject(c.config.file, schemas)
	if err != nil {
		return err
	}
	// The name is renamed in the configuration already: the new one is
	// there, and the old one is not.
	var inConfig func(name string) bool
	switch kind {
	case adfile.KindCampaign:
		inConfig = func(name string) bool {
			_, has := p.config.Campaigns[name]
			return has
		}
	case adfile.KindGroup:
		inConfig = func(name string) bool {
			_, has := p.config.Groups[name]
			return has
		}
	case adfile.KindAd:
		inConfig = func(name string) bool {
			_, has := p.config.Ads[name]
			return has
		}
	default:
		return cli.Exitf(2,
			"%q is not a kind of object: there are campaign, group and ad",
			kind,
		)
	}
	if inConfig(from) {
		return cli.Exitf(1,
			"%s %q is still in %s: rename it there first",
			kind, from, p.where(kind+"s", from),
		)
	}
	if !inConfig(to) {
		return cli.Exitf(1,
			"there is no %s %q in %s: rename %q to it there first",
			kind, to, p.source(), from,
		)
	}
	n, err := p.lock.Rename(kind, from, to)
	if err != nil {
		return fmt.Errorf(
			"%s: %w",
			lockPath(c.config.file), err,
		)
	}
	if n == 0 {
		return cli.Exitf(1,
			"%s has nothing under %s %q: nothing of it is on a platform",
			lockPath(c.config.file), kind, from,
		)
	}
	if err := p.writeLock(); err != nil {
		return err
	}
	fmt.Fprintf(c.config.stderr,
		"%s %q is now %q: renamed %s in %s.\n",
		kind, from, to, count(n, "path"), lockPath(c.config.file),
	)
	return nil
}
