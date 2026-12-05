package main

import (
	"context"
	"flag"
	"fmt"

	"github.com/gobwas/cli"
)

// tunnelURLCommand prints the address an agent is given as a connector.
type tunnelURLCommand struct {
	config *config

	relay string
}

func (c *tunnelURLCommand) Summary() string {
	return "Print the address an agent is given as a connector"
}

func (c *tunnelURLCommand) Synopsis() string {
	return "[<options>]"
}

func (c *tunnelURLCommand) Description() string {
	return description("cmd_tunnel_url.txt")
}

func (c *tunnelURLCommand) DefineFlags(fs *flag.FlagSet) {
	defineRelayFlag(&c.relay, fs)
}

func (c *tunnelURLCommand) Run(ctx context.Context, args []string) error {
	if len(args) > 0 {
		return cli.Exitf(2,
			"unexpected argument: %q",
			args[0],
		)
	}
	addr, err := relayURL(c.relay)
	if err != nil {
		return err
	}
	// The address is of the machine's key, which is made here where
	// there is none yet, as serve would make it. No settings are
	// opened, and nothing is asked.
	cfg := c.config
	key, err := cfg.tunnelKey()
	if err != nil {
		return err
	}
	connector, err := connectorURL(addr, key)
	if err != nil {
		return err
	}
	fmt.Fprintln(cfg.stdout, connector)
	return nil
}
