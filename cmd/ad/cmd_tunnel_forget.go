package main

import (
	"context"
	"flag"
	"fmt"
	"strings"

	"github.com/gobwas/cli"

	"adfile.dev/adfile/internal/tunnel"
)

// tunnelForgetCommand takes back what agents were given: that they may
// enter a project, or their pairing whole.
type tunnelForgetCommand struct {
	config *config

	// all takes back the pairing with the profile, and so every
	// project of it.
	all bool
}

func (c *tunnelForgetCommand) Summary() string {
	return "Take back what agents were given"
}

func (c *tunnelForgetCommand) Synopsis() string {
	return "[--all] <host>..."
}

func (c *tunnelForgetCommand) Description() string {
	return description("cmd_tunnel_forget.txt")
}

func (c *tunnelForgetCommand) DefineFlags(fs *flag.FlagSet) {
	fs.BoolVar(&c.all,
		"all", false,
		"forget the pairing itself, and not that the agents may enter"+
			" this project alone: they then reach no project of the profile",
	)
}

func (c *tunnelForgetCommand) Run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return cli.Exitf(2, "it takes the hosts of the agents: ad tunnel forget chatgpt.com")
	}
	hosts, err := agentHosts(args)
	if err != nil {
		return err
	}
	match := func(clientID string) bool {
		return tunnel.MatchAgentHost(hosts, tunnel.AgentHost(clientID))
	}
	// The grants are no secret: no settings are opened, and no
	// passphrase is asked for.
	cfg := c.config
	grants, err := openGrants(cfg.file)
	if err != nil {
		return err
	}
	gone, err := grants.Forget(match)
	if err != nil {
		return err
	}
	if !c.all {
		if len(gone) == 0 {
			return fmt.Errorf(
				"no agent that was let in to the project in %s matches %q",
				grants.dir, strings.Join(args, " "),
			)
		}
		for _, g := range gone {
			fmt.Fprintf(cfg.stderr,
				"Forgot %s.\n",
				g.clientID,
			)
		}
		return nil
	}
	// What other projects keep of a pairing that is gone lets nobody
	// in: a grant the profile does not have is refused before any
	// project is asked.
	pairings, err := openPairings(cfg.path)
	if err != nil {
		return err
	}
	unpaired, err := pairings.Forget(match)
	if err != nil {
		return err
	}
	if len(gone) == 0 && len(unpaired) == 0 {
		return fmt.Errorf(
			"no agent that is paired with the profile %q matches %q",
			cfg.profile, strings.Join(args, " "),
		)
	}
	for _, g := range unpaired {
		fmt.Fprintf(cfg.stderr,
			"Forgot %s, which was paired with the profile %q.\n",
			g.clientID, cfg.profile,
		)
	}
	return nil
}
