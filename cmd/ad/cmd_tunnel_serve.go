package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/gobwas/cli"

	"adfile.dev/adfile/internal/tunnel"
	"adfile.dev/adfile/internal/tunnel/ws"
)

// tunnelServeCommand serves the tools of `ad mcp` to agents elsewhere,
// through a relay it dials.
type tunnelServeCommand struct {
	config *config

	// projects are the directories of the projects that are served,
	// each a path or a pattern of paths.
	//
	// Zero means the project the command works in.
	projects []string

	relay    string
	logLevel slog.Level

	// pairCode is the code of an agent to pair with before serving,
	// empty for none.
	pairCode string
}

// tunnelServeSaid is what serve tells a person once the relay passes
// requests on.
type tunnelServeSaid struct {
	// Address is where an agent reaches what is served.
	Address string

	// Dirs are the directories of the projects that are served, each
	// whole.
	Dirs []string

	// Closed are the directories of those of them that no agent is let
	// in to, as one that was moved since, and Hosts the hosts of the
	// agents that are paired, with spaces between. They are optional.
	//
	// Zero means every project lets an agent in, or none is paired.
	Closed []string
	Hosts  string
}

func (c *tunnelServeCommand) Summary() string {
	return "Serve agents elsewhere through a relay"
}

func (c *tunnelServeCommand) Description() string {
	return description("cmd_tunnel_serve.txt")
}

func (c *tunnelServeCommand) DefineFlags(fs *flag.FlagSet) {
	defineProjectsFlag(&c.projects, fs)
	defineRelayFlag(&c.relay, fs)
	defineLevelFlag(&c.logLevel, fs)
	fs.StringVar(&c.pairCode,
		"pair-code", "",
		"pair first with the agent of the `code` the relay's page shows,"+
			" as 'ad tunnel pair --code' does, and then serve",
	)
}

func (c *tunnelServeCommand) Synopsis() string {
	return "[<options>]"
}

func (c *tunnelServeCommand) Run(ctx context.Context, args []string) error {
	if len(args) > 0 {
		return cli.Exitf(2,
			"unexpected argument %q: pass --projects",
			args[0],
		)
	}
	files, err := c.config.servedFiles(c.projects)
	if err != nil {
		return err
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
	base := *c.config
	cfg := &base
	// The settings of every profile the projects are worked on with
	// are opened first: what is asked is asked before anything else.
	served, err := newServed(ctx, cfg, files, newLogger(cfg, c.logLevel))
	if err != nil {
		return err
	}
	pairings, err := openPairings()
	if err != nil {
		return err
	}
	projects := make([]*grants, len(served.projects))
	for i, t := range served.projects {
		projects[i], err = openGrants(t.file)
		if err != nil {
			return err
		}
	}
	key, err := cfg.tunnelKey()
	if err != nil {
		return err
	}
	connector := connectorURL(addr)
	// The person is asked about the agent before the relay is dialed,
	// and the relay is told their answer once it passes requests here:
	// the agent, which is sent back then, is answered from its first.
	var pending *pairing
	if code != "" {
		pending, err = cfg.pair(ctx, pairRequest{
			Code:     code,
			Relay:    c.relay,
			Addr:     addr,
			Key:      key,
			Pairings: pairings,
			Projects: projects,
			Serving:  true,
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
	// A project's settings were copied before this: each is told too.
	cfg.term = nil
	served.agent = func(ctx context.Context) grant {
		grant, _ := pairings.Get(tunnel.Grant(ctx))
		return grant
	}
	for i, t := range served.projects {
		grants := projects[i]
		t.config.term = nil
		// Which projects an agent enters and what it may do there are
		// its grant's, as each project's file has it at the request.
		t.enters = func(ctx context.Context) bool {
			return grants.Has(tunnel.Grant(ctx))
		}
		t.mayApply = func(ctx context.Context) bool {
			grant, ok := grants.Get(tunnel.Grant(ctx))
			return ok && grant.allows(applyTool)
		}
		t.allows = func(ctx context.Context, tool string) bool {
			grant, ok := grants.Get(tunnel.Grant(ctx))
			return ok && grant.allows(tool)
		}
		t.agent = served.agent
	}
	log := served.log
	dirs, err := served.dirs()
	if err != nil {
		return err
	}
	client := &tunnel.Client{
		Key:  key,
		Host: addr.host,
		Endpoints: []tunnel.Endpoint{
			{
				Name:   tunnelEndpoint,
				Server: served.server(),
				// A grant is the key's, whatever projects it enters:
				// one that enters none is told so by the tools.
				HasGrant: pairings.Has,
				Allows:   served.allows,
			},
		},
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
		// What a person is told the first time is before the log, which
		// goes on below it.
		defer log.LogAttrs(ctx, slog.LevelInfo, "connected",
			slog.String("relay", addr.host),
		)
		if connected {
			return
		}
		connected = true
		// What is to be warned of is under what a person is told too.
		defer served.warnRevisions(ctx)
		if p := pending; p != nil {
			// answer drops the grant itself where the relay did not
			// take it.
			pending = nil
			if pairErr = p.answer(ctx); pairErr != nil {
				stop()
			}
		}
		// Who pairs has the address already: the agent asked at it.
		if pairing {
			return
		}
		said := tunnelServeSaid{
			Address: connector,
			Dirs:    dirs,
		}
		// A project that lets nobody in while agents are paired is one
		// to be allowed: its grants are of where it was and what it
		// was called.
		var hosts []string
		for _, g := range pairings.List() {
			hosts = append(hosts, tunnel.AgentHost(g.clientID))
		}
		slices.Sort(hosts)
		said.Hosts = strings.Join(slices.Compact(hosts), " ")
		for i, grants := range projects {
			if said.Hosts != "" && len(grants.List()) == 0 {
				said.Closed = append(said.Closed, dirs[i])
			}
		}
		err := render(cfg.stderr, renderRequest{
			Name: "cmd_tunnel_serve_serving.txt",
			Data: said,
		})
		if err != nil {
			log.LogAttrs(ctx, slog.LevelError, "serving not said",
				slog.String("error", err.Error()),
			)
		}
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
				"another `ad tunnel serve` of this machine connected to"+
					" %q: one command serves the projects, each named"+
					" in --projects",
				addr.host,
			)
		}
		if errors.As(err, &bye) || !connected {
			return fmt.Errorf(
				"relay %q: %w",
				addr.host, err,
			)
		}
		log.LogAttrs(ctx, slog.LevelWarn, "disconnected",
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
