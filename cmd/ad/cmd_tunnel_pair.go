package main

import (
	"context"
	"crypto/ed25519"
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

	// Projects are the directories of the projects the agent is let in
	// to, and Pairings the file the pairing is kept in, the machine's.
	Projects []string
	Pairings string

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

	// Serving says that the command serves the agent itself from here,
	// so that there is no other to run.
	Serving bool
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
	code := typedCode(c.code)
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
	// The key is the machine's and the grants are no secret: no
	// profile's settings are opened, and no passphrase is asked for.
	cfg := c.config
	// An agent is let in to a project, and a directory that is none
	// is known before the code is claimed.
	if _, err := projectName(cfg.file); err != nil {
		return err
	}
	pairings, err := openPairings()
	if err != nil {
		return err
	}
	project, err := openGrants(cfg.file)
	if err != nil {
		return err
	}
	key, err := cfg.tunnelKey()
	if err != nil {
		return err
	}
	p, err := cfg.pair(ctx, pairRequest{
		Code:     code,
		Relay:    c.relay,
		Addr:     addr,
		Key:      key,
		Pairings: pairings,
		Projects: []*grants{
			project,
		},
	})
	if err != nil || p == nil {
		return err
	}
	return p.answer(ctx)
}

// typedCode returns a code as a relay has it, of one as a person
// typed it: it is read aloud in halves and typed in any case.
func typedCode(s string) string {
	s = strings.NewReplacer(" ", "", "-", "").Replace(s)
	return strings.ToUpper(s)
}

// pairRequest is a pairing to make: the code of the agent, and the
// machine's key and grants.
type pairRequest struct {
	Code string

	// Relay is the relay as --relay named it, and Addr what that is.
	Relay string
	Addr  relayAddress

	// Key is the machine's key, and Pairings the grants of it.
	Key      ed25519.PrivateKey
	Pairings *grants

	// Projects are the grants of the projects the agent is let in to,
	// each a project's own.
	Projects []*grants

	// Serving says that the command that pairs then serves the agent
	// itself, so that a person is told of no other to run.
	Serving bool
}

// pairing is an agent a person let in to some projects, with the grant
// kept, that the relay is not told of yet.
type pairing struct {
	config *config
	pairer *tunnel.Pairer

	// pairings are the machine's grants, and projects those of the
	// projects, which all have the grant.
	pairings *grants
	projects []*grants

	// host is the relay's, code the agent's and id the grant's.
	host string
	code string
	id   string

	said tunnelPairText
}

// pair claims the code of an agent, asks the person about the agent
// the relay names and keeps the grant they gave. It returns nil where
// they gave none, with the relay told so.
func (cfg *config) pair(ctx context.Context, req pairRequest) (*pairing, error) {
	var (
		addr = req.Addr
		code = req.Code
	)
	pairer := &tunnel.Pairer{
		Key:      req.Key,
		Endpoint: tunnelEndpoint,
		URL:      addr.url,
		Host:     addr.host,
	}
	agent, err := pairer.Claim(ctx, tunnel.ClaimRequest{
		Code: code,
	})
	if err != nil {
		return nil, pairError(addr.host, err)
	}
	// The name is the agent's own word, of a document of its own: it
	// is shown and kept as a line of what can be printed.
	agent.ClientName = agentName(agent.ClientName)
	said := tunnelPairText{
		Agent:    agent,
		Host:     tunnel.AgentHost(agent.ClientID),
		Pairings: req.Pairings.path,
		Serving:  req.Serving,
	}
	for _, grants := range req.Projects {
		said.Projects = append(said.Projects, grants.dir)
	}
	if req.Relay != defaultRelay {
		said.Relay = req.Relay
	}
	if cfg.file != defaultFile {
		said.Dir = filepath.Dir(cfg.file)
	}
	err = render(cfg.stderr, renderRequest{
		Name: "cmd_tunnel_pair_ask.txt",
		Data: said,
	})
	if err != nil {
		return nil, err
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
			Code:  code,
			Nonce: agent.Nonce,
		})
		if err != nil {
			return nil, err
		}
		fmt.Fprintln(cfg.stderr, "Not paired.")
		if aerr != nil {
			return nil, pairError(addr.host, aerr)
		}
		return nil, nil
	}
	// Changing the accounts is asked of its own, and takes a phrase
	// that says what it may cost, which no key pressed out of habit
	// does: an agent that may not is still let in.
	err = render(cfg.stderr, renderRequest{
		Name: "cmd_tunnel_pair_apply.txt",
		Data: said,
	})
	if err != nil {
		return nil, err
	}
	said.Apply, err = cfg.ui().Confirm(ctx, ui.ConfirmRequest{
		Question: "Allow the agent to apply plans?",
		Phrase:   applyPhrase,
		To:       "confirm",
	})
	if err != nil {
		return nil, err
	}
	// The grant is kept before the relay knows of it: a token is of no
	// grant this machine does not have.
	id, err := req.Pairings.Add(addRequest{
		ClientID: agent.ClientID,
		Name:     agent.ClientName,
	})
	if err != nil {
		return nil, err
	}
	p := &pairing{
		config:   cfg,
		pairer:   pairer,
		pairings: req.Pairings,
		projects: req.Projects,
		host:     addr.host,
		code:     code,
		id:       id,
		said:     said,
	}
	for _, grants := range req.Projects {
		_, err := grants.Add(addRequest{
			ID:       id,
			ClientID: agent.ClientID,
			Name:     agent.ClientName,
			Allow:    allowed(said.Apply),
		})
		if err != nil {
			return nil, errors.Join(err, p.drop())
		}
	}
	return p, nil
}

// answer tells the relay of the grant, which sends the person at its
// page back to the agent, and says what was done. A grant the relay
// did not take is not kept.
func (p *pairing) answer(ctx context.Context) error {
	err := p.pairer.Answer(ctx, tunnel.AnswerRequest{
		Code:  p.code,
		Nonce: p.said.Agent.Nonce,
		Grant: p.id,
	})
	if err != nil {
		if rerr := p.drop(); rerr != nil {
			return errors.Join(pairError(p.host, err), rerr)
		}
		return pairError(p.host, err)
	}
	return render(p.config.stderr, renderRequest{
		Name: "cmd_tunnel_pair_done.txt",
		Data: p.said,
	})
}

// drop takes back the grant of a pairing the relay was not told of,
// from the machine and from the projects.
func (p *pairing) drop() error {
	errs := []error{
		p.pairings.Remove(p.id),
	}
	for _, grants := range p.projects {
		errs = append(errs, grants.Remove(p.id))
	}
	return errors.Join(errs...)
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
	case tunnel.ReasonEndpoint:
		return fmt.Errorf(
			"relay %q: that code is of an agent that was given an"+
				" address of its own, which is not this machine's: add"+
				" the relay's address that ends with /mcp to the agent"+
				" as a connector, or run this on the machine that"+
				" address is of",
			host,
		)
	}
	return fmt.Errorf(
		"relay %q: %w",
		host, err,
	)
}
