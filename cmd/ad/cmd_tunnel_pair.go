package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/gobwas/cli"

	"adfile.dev/adfile/internal/tunnel"
	"adfile.dev/adfile/internal/ui"
)

// applyPhrase is what a person types to let an agent change the
// accounts: what that may come to, in their own words.
const applyPhrase = "it may spend my money"

// tunnelPairText is what the command's templates are filled with:
// cmd_tunnel_pair_ask.txt, of the agent it asks about, and
// cmd_tunnel_pair_done.txt, of what was done once a person said yes.
type tunnelPairText struct {
	// Agent is the agent, as the relay names it, and Host where it says
	// who it is, which `ad tunnel forget` takes.
	Agent *tunnel.Agent
	Host  string

	// Project is the project's directory, and Grants the file the
	// answer is kept in.
	Project string
	Grants  string

	// Dir is the directory -C named, as it was written. It is optional.
	//
	// Zero means the commands shown need no -C: the command was run in
	// the project's directory.
	Dir string

	// Relay is the relay's URL, where it is not the one a command has
	// anyway. It is optional.
	//
	// Zero means the commands shown need no --relay.
	Relay string

	// Apply says the agent may also apply the plan to the accounts, as
	// the person answered.
	Apply bool
}

// tunnelPairCommand lets an agent reach this machine through a relay.
type tunnelPairCommand struct {
	config *config

	relay string
	code  string
}

func (c *tunnelPairCommand) Summary() string {
	return "Let an agent reach this machine through a relay"
}

func (c *tunnelPairCommand) Synopsis() string {
	return "--code <code> [<options>]"
}

func (c *tunnelPairCommand) Description() string {
	return description("cmd_tunnel_pair.txt")
}

func (c *tunnelPairCommand) DefineFlags(fs *flag.FlagSet) {
	fs.StringVar(&c.code,
		"code", "",
		"`code` the relay's page shows, as ABCD-EFGH, in any case and"+
			" with or without the dash",
	)
	defineRelayFlag(&c.relay, fs)
}

func (c *tunnelPairCommand) Run(ctx context.Context, args []string) error {
	if len(args) > 0 {
		return cli.Exitf(2,
			"unexpected argument %q: pass --code",
			args[0],
		)
	}
	// A code is read aloud in halves and typed in any case.
	code := strings.NewReplacer(" ", "", "-", "").Replace(c.code)
	code = strings.ToUpper(code)
	if code == "" {
		return cli.Exitf(2, "no code: pass --code with the one the relay's page shows")
	}
	addr, err := relayURL(c.relay)
	if err != nil {
		return err
	}
	// The answer is a person's, and a code claimed with nobody to ask
	// is a code lost.
	if c.config.term == nil {
		return cli.Exitf(2, "an agent is let in by a person, and there is no terminal to ask on")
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
	pairer := &tunnel.Pairer{
		Key:  key,
		URL:  addr.url,
		Host: addr.host,
	}
	agent, err := pairer.Claim(ctx, tunnel.ClaimRequest{
		Code: code,
	})
	if err != nil {
		return pairError(addr.host, err)
	}
	said := tunnelPairText{
		Agent:   agent,
		Host:    tunnel.AgentHost(agent.ClientID),
		Project: grants.dir,
		Grants:  grants.path,
	}
	if c.relay != defaultRelay {
		said.Relay = c.relay
	}
	if cfg.file != defaultFile {
		said.Dir = filepath.Dir(cfg.file)
	}
	err = render(cfg.stderr, renderRequest{
		Name: "cmd_tunnel_pair_ask.txt",
		Data: said,
	})
	if err != nil {
		return err
	}
	yes, err := cfg.ui().Confirm(ctx, ui.ConfirmRequest{
		Question: "Let it in?",
	})
	if err != nil || !yes {
		// The person at the page is sent back now, and not when the
		// code is too old. The command may be stopped by then.
		tell, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		aerr := pairer.Answer(tell, tunnel.AnswerRequest{
			Code: code,
		})
		if err != nil {
			return err
		}
		fmt.Fprintln(cfg.stderr, "Not paired.")
		if aerr != nil {
			return pairError(addr.host, aerr)
		}
		return nil
	}
	// Changing the accounts is asked of its own, and takes a phrase
	// that says what it may cost, which no key pressed out of habit
	// does: an agent that may not is still let in.
	err = render(cfg.stderr, renderRequest{
		Name: "cmd_tunnel_pair_apply.txt",
		Data: said,
	})
	if err != nil {
		return err
	}
	said.Apply, err = cfg.ui().Confirm(ctx, ui.ConfirmRequest{
		Question: "Allow the agent to apply plans?",
		Phrase:   applyPhrase,
		To:       "confirm",
	})
	if err != nil {
		return err
	}
	// The grant is kept before the relay knows of it: a token is of no
	// grant this machine does not have.
	id, err := grants.Add(addRequest{
		ClientID: agent.ClientID,
		Apply:    said.Apply,
	})
	if err != nil {
		return err
	}
	err = pairer.Answer(ctx, tunnel.AnswerRequest{
		Code:  code,
		Grant: id,
	})
	if err != nil {
		if rerr := grants.Remove(id); rerr != nil {
			return errors.Join(pairError(addr.host, err), rerr)
		}
		return pairError(addr.host, err)
	}
	return render(cfg.stderr, renderRequest{
		Name: "cmd_tunnel_pair_done.txt",
		Data: said,
	})
}

// pairError returns the error of a pairing a relay did not take, as a
// person is told it.
func pairError(host string, err error) error {
	var perr *tunnel.PairError
	if !errors.As(err, &perr) {
		return fmt.Errorf(
			"relay %q: %w",
			host, err,
		)
	}
	switch perr.Reason {
	case tunnel.ReasonCode:
		return fmt.Errorf(
			"relay %q: that code is of no agent that waits: it was"+
				" mistyped, was used, or is too old; start again from the agent",
			host,
		)
	case tunnel.ReasonCodes:
		return fmt.Errorf(
			"relay %q: too many codes from this machine were of no agent:"+
				" try again in a few minutes",
			host,
		)
	}
	return fmt.Errorf(
		"relay %q: %w",
		host, err,
	)
}
