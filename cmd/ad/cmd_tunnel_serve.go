package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"time"

	"github.com/gobwas/cli"

	"adfile.dev/adfile/internal/relay"
	"adfile.dev/adfile/internal/tunnel"
	"adfile.dev/adfile/internal/tunnel/ws"
)

// tunnelServeCommand serves the tools of `ad mcp` to agents elsewhere,
// through a relay it dials.
type tunnelServeCommand struct {
	config *config

	relay    string
	logLevel slog.Level
}

func (c *tunnelServeCommand) Summary() string {
	return "Serve agents elsewhere through a relay"
}

func (c *tunnelServeCommand) Description() string {
	return description("cmd_tunnel_serve.txt")
}

func (c *tunnelServeCommand) DefineFlags(fs *flag.FlagSet) {
	defineRelayFlag(&c.relay, fs)
	defineLevelFlag(&c.logLevel, fs)
}

func (c *tunnelServeCommand) Run(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return cli.Exitf(2, "it takes no arguments")
	}
	addr, err := relayURL(c.relay)
	if err != nil {
		return err
	}
	cfg, err := c.config.tunnelSettings(ctx)
	if err != nil {
		return err
	}
	grants, err := openGrants(cfg.file)
	if err != nil {
		return err
	}
	key, err := cfg.tunnelKey()
	if err != nil {
		return err
	}
	// The settings are open, and nobody is asked anything from here.
	cfg.term = nil
	tools := &tools{
		config: cfg,
		file:   cfg.file,
		log:    newLogger(cfg, c.logLevel),
		// What an agent may do is its grant's, as the project's file
		// has it at the request.
		mayApply: func(ctx context.Context) bool {
			grant, ok := grants.Get(tunnel.Grant(ctx))
			return ok && grant.apply
		},
		agent: func(ctx context.Context) string {
			grant, _ := grants.Get(tunnel.Grant(ctx))
			return grant.clientID
		},
	}
	client := &tunnel.Client{
		Key:      key,
		Host:     addr.host,
		Server:   tools.server(),
		HasGrant: grants.Has,
	}

	// The connection is made again when it breaks, after a second at
	// first and no more than half a minute, and the first time it must be
	// made: a relay that is not there is a name written wrong.
	const (
		minDelay = time.Second
		maxDelay = 30 * time.Second
	)
	var (
		delay     = minDelay
		connected bool
	)
	client.Ready = func() {
		delay = minDelay
		tools.log.LogAttrs(ctx, slog.LevelInfo, "connected",
			slog.String("relay", addr.host),
		)
		if connected {
			return
		}
		connected = true
		fmt.Fprintf(cfg.stderr,
			"To pair an agent, add %s as a connector in it, and run"+
				" `ad tunnel pair --code <code>` with the code it shows.\n",
			addr.url+relay.MCPPath,
		)
	}
	for {
		conn, err := ws.Dial(ctx, addr.ws)
		if err == nil {
			err = client.Serve(ctx, conn)
		}
		if ctx.Err() != nil {
			return nil
		}
		var bye *tunnel.ByeError
		if errors.As(err, &bye) && bye.Reason == tunnel.ReasonReplaced {
			return fmt.Errorf(
				"another `ad tunnel serve` with this machine's key connected to %q",
				addr.host,
			)
		}
		if errors.As(err, &bye) || !connected {
			return fmt.Errorf(
				"relay %q: %w",
				addr.host, err,
			)
		}
		tools.log.LogAttrs(ctx, slog.LevelWarn, "disconnected",
			slog.String("relay", addr.host),
			slog.String("error", err.Error()),
			slog.Duration("retry", delay),
		)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(delay):
		}
		delay = min(2*delay, maxDelay)
	}
}
