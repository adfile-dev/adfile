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

	// pairCode is the code of an agent to pair with before serving,
	// empty for none.
	pairCode string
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
	fs.StringVar(&c.pairCode,
		"pair-code", "",
		"pair first with the agent of the `code` the relay's page shows,"+
			" as 'ad tunnel pair --code' does, and then serve",
	)
}

func (c *tunnelServeCommand) Run(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return cli.Exitf(2, "it takes no arguments")
	}
	addr, err := relayURL(c.relay)
	if err != nil {
		return err
	}
	code := typedCode(c.pairCode)
	if c.pairCode != "" && code == "" {
		return cli.Exitf(2, "--pair-code: no code: pass the one the relay's page shows")
	}
	// The answer is a person's, and a code claimed with nobody to ask
	// is a code lost.
	if code != "" && c.config.term == nil {
		return cli.Exitf(2,
			"--pair-code: an agent is let in by a person, and there is no"+
				" terminal to ask on",
		)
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
	// The person is asked about the agent before the relay is dialed,
	// and the relay is told their answer once it passes requests here:
	// the agent, which is sent back then, is answered from its first.
	var pending *pairing
	if code != "" {
		pending, err = cfg.pair(ctx, pairRequest{
			Code:    code,
			Relay:   c.relay,
			Addr:    addr,
			Key:     key,
			Grants:  grants,
			Serving: true,
		})
		if err != nil {
			return err
		}
	}
	// A grant the relay was never told of, as where it could not be
	// dialed, is not kept.
	defer func() {
		if pending != nil {
			pending.drop()
		}
	}()
	// Whether an agent was to be paired, and not whether one was: a
	// person who said no knows how one is.
	pairing := code != ""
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

		// pairErr is why the relay did not take the pairing, which
		// ends the command.
		pairErr error
	)
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	client.Ready = func() {
		delay = minDelay
		tools.log.LogAttrs(ctx, slog.LevelInfo, "connected",
			slog.String("relay", addr.host),
		)
		if connected {
			return
		}
		connected = true
		if p := pending; p != nil {
			// answer drops the grant itself where the relay did not
			// take it.
			pending = nil
			if pairErr = p.answer(ctx); pairErr != nil {
				stop()
			}
		}
		if pairing {
			return
		}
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
			return pairErr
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
