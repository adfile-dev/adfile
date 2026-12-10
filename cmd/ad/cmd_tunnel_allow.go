package main

import (
	"context"
	"flag"
	"fmt"
	"strings"

	"github.com/gobwas/cli"
	"github.com/gobwas/glob"

	"adfile.dev/adfile/internal/tunnel"
	"adfile.dev/adfile/internal/ui"
)

// tunnelAllowText is what cmd_tunnel_allow_ask.txt is filled with: an
// agent that is paired, and the project it is let in to.
type tunnelAllowText struct {
	// Agent is the agent as its grant has it: its name, where it gave
	// one, and its client id.
	Agent string

	// Project is the project's directory.
	Project string

	// In says the agent is let in to the project already, and is asked
	// about only for what it may do there.
	In bool

	// Pairings is how many times the agent was paired with the
	// machine: the answer is of them all.
	Pairings int
}

// tunnelAllowCommand lets agents that are paired in to a project.
type tunnelAllowCommand struct {
	config *config
}

func (c *tunnelAllowCommand) Summary() string {
	return "Let paired agents in to this project"
}

func (c *tunnelAllowCommand) Synopsis() string {
	return "<host>..."
}

func (c *tunnelAllowCommand) Description() string {
	return description("cmd_tunnel_allow.txt")
}

func (c *tunnelAllowCommand) DefineFlags(fs *flag.FlagSet) {
}

func (c *tunnelAllowCommand) Run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return cli.Exitf(2, "it takes the hosts of the agents: ad tunnel allow chatgpt.com")
	}
	hosts, err := agentHosts(args)
	if err != nil {
		return err
	}
	cfg := c.config
	if cfg.term == nil {
		return cli.Exitf(2, "an agent is let in by a person, and there is no terminal to ask on")
	}
	if _, err := projectName(cfg.file); err != nil {
		return err
	}
	// The grants are no secret: no settings are opened, and no
	// passphrase is asked for. No relay is told either: the agent has
	// its token, which is of the grant.
	pairings, err := openPairings()
	if err != nil {
		return err
	}
	grants, err := openGrants(cfg.file)
	if err != nil {
		return err
	}
	var paired []grant
	for _, g := range pairings.List() {
		if tunnel.MatchAgentHost(hosts, tunnel.AgentHost(g.clientID)) {
			paired = append(paired, g)
		}
	}
	if len(paired) == 0 {
		return fmt.Errorf(
			"no agent that is paired with this machine matches %q:"+
				" one is paired with `ad tunnel pair`",
			strings.Join(args, " "),
		)
	}
	// An agent that was paired several times, as one whose connector
	// was added again, is one agent to a person, who is asked of it
	// once: the answer is of every pairing it has.
	var (
		order   []string
		agentOf = make(map[string][]grant)
	)
	for _, g := range paired {
		if _, seen := agentOf[g.clientID]; !seen {
			order = append(order, g.clientID)
		}
		agentOf[g.clientID] = append(agentOf[g.clientID], g)
	}
	for _, clientID := range order {
		pairings := agentOf[clientID]
		// The agent is named as the first of its pairings has it.
		g := pairings[0]
		in, applies := true, true
		for _, p := range pairings {
			old, has := grants.Get(p.id)
			in = in && has
			applies = applies && has && old.allows(applyTool)
		}
		if applies {
			fmt.Fprintf(cfg.stderr,
				"%s is let in to the project in %s already, and may apply the plan.\n",
				g.agent(), grants.dir,
			)
			continue
		}
		said := tunnelAllowText{
			Agent:    g.agent(),
			Project:  grants.dir,
			In:       in,
			Pairings: len(pairings),
		}
		err := render(cfg.stderr, renderRequest{
			Name: "cmd_tunnel_allow_ask.txt",
			Data: said,
		})
		if err != nil {
			return err
		}
		if !in {
			yes, err := cfg.ui().Confirm(ctx, ui.ConfirmRequest{
				Question: "Let it in?",
			})
			if err != nil {
				return err
			}
			if !yes {
				fmt.Fprintln(cfg.stderr, "Not let in.")
				continue
			}
		}
		// As at a pairing: changing the accounts is asked of its own,
		// and takes the phrase.
		err = render(cfg.stderr, renderRequest{
			Name: "cmd_tunnel_pair_apply.txt",
			Data: said,
		})
		if err != nil {
			return err
		}
		apply, err := cfg.ui().Confirm(ctx, ui.ConfirmRequest{
			Question: "Allow the agent to apply plans?",
			Phrase:   applyPhrase,
			To:       "confirm",
		})
		if err != nil {
			return err
		}
		if in && !apply {
			fmt.Fprintln(cfg.stderr, "Nothing is changed: it may not change the accounts.")
			continue
		}
		for _, p := range pairings {
			// A pairing that is in keeps what it may do where the
			// answer adds nothing to it.
			if _, has := grants.Get(p.id); has && !apply {
				continue
			}
			_, err = grants.Add(addRequest{
				ID:       p.id,
				ClientID: p.clientID,
				Name:     p.name,
				Allow:    allowed(apply),
			})
			if err != nil {
				return err
			}
		}
		may := "It may not change the accounts: you run `ad apply`."
		if apply {
			may = "It may apply the plan to the accounts."
		}
		fmt.Fprintf(cfg.stderr,
			"Let %s in to the project in %s. %s\n",
			g.agent(), grants.dir, may,
		)
	}
	return nil
}

// agentHosts returns the hosts of agents that arguments name, each a
// host or a glob of hosts.
func agentHosts(args []string) ([]*glob.Pattern, error) {
	hosts := make([]*glob.Pattern, len(args))
	for i, arg := range args {
		// A host is in lower case where it is matched.
		p, err := glob.Compile(strings.ToLower(arg))
		if err != nil {
			return nil, cli.Exitf(2,
				"%q is not a host or a glob of hosts: %v",
				arg, err,
			)
		}
		hosts[i] = p
	}
	return hosts, nil
}
