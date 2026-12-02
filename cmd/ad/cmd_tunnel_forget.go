package main

import (
	"context"
	"flag"
	"fmt"
	"strings"

	"github.com/gobwas/cli"
	"github.com/gobwas/glob"

	"adfile.dev/adfile/internal/tunnel"
)

// tunnelForgetCommand takes back what agents were given at a pairing.
type tunnelForgetCommand struct {
	config *config
}

func (c *tunnelForgetCommand) Summary() string {
	return "Take back what agents were given"
}

func (c *tunnelForgetCommand) Synopsis() string {
	return "<host>..."
}

func (c *tunnelForgetCommand) Description() string {
	return description("cmd_tunnel_forget.txt")
}

func (c *tunnelForgetCommand) DefineFlags(fs *flag.FlagSet) {
}

func (c *tunnelForgetCommand) Run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return cli.Exitf(2, "it takes the hosts of the agents: ad tunnel forget chatgpt.com")
	}
	hosts := make([]*glob.Pattern, len(args))
	for i, arg := range args {
		// A host is in lower case where it is matched.
		p, err := glob.Compile(strings.ToLower(arg))
		if err != nil {
			return cli.Exitf(2,
				"%q is not a host or a glob of hosts: %v",
				arg, err,
			)
		}
		hosts[i] = p
	}
	// The grants are the project's and no secret: no settings are
	// opened, and no passphrase is asked for.
	cfg := c.config
	grants, err := openGrants(cfg.file)
	if err != nil {
		return err
	}
	gone, err := grants.Forget(func(clientID string) bool {
		return tunnel.MatchAgentHost(hosts, tunnel.AgentHost(clientID))
	})
	if err != nil {
		return err
	}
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
