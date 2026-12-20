---
title: With an agent
description: >
  Let Claude, ChatGPT or another agent work on an adfile project over
  MCP: an agent on your machine with ad mcp, or one elsewhere through a
  relay with ad tunnel serve.
---

# With an agent

Everything in the steps before this one, an AI agent can do for you.
`ad` is an MCP server: it serves an agent over the Model Context
Protocol. Once a project is set up, most of the work is saying what you
want:

- Which ad groups spent the most last week with no conversions?
- Pause them and show me the plan.
- Add these negative keywords to every search campaign.
- Somebody raised the bids in the account. Keep that in the files.

The agent is given tools to list the projects and the accounts, to get
the schema of the configuration, to read, write and edit the
configuration's files, to show the plan and the statistics and, where
the project is kept in git, to list the commits that changed those
files and read a file as one had it.

One more tool, `apply`, changes an account, and is refused unless you
allowed it. It makes the plan the agent was shown and no other, with
what that plan removes, and on request saves what it applied as a
commit. `pull`, which writes in the files what the accounts have, saves
what it wrote as a commit on request too.

Your credentials stay on your machine, and the agent never sees them.

An agent that runs commands itself needs none of this: it can work with
`ad` as you do, and [SKILL.md](../SKILL.md) tells it how.

## An agent elsewhere

A chat on the web, as Claude or ChatGPT, reaches only a public address,
so `ad` dials out to a relay and the agent talks to the relay. The
relay passes on what the tools are asked and what they answer, and
nothing reaches the machine while the command does not run.

1. Add the relay's address to the agent as a connector:

   ```text
   https://relay.adfile.dev/mcp
   ```

   It is the same for everyone: which machine the agent reaches is the
   one the next two steps pair it with.

2. The agent sends you to the relay's page, which shows a pairing code.
3. In the project's directory, let the agent in and serve:

   ```sh
   ad tunnel serve --pair-code <code>
   ```

   It names the agent and asks whether to let it in, and then, of its
   own, whether the agent may apply, which takes a phrase to type.

It serves until it is stopped, and stopping it is the off switch. After
that, `ad tunnel serve` is all there is to run: the pairing is kept.

- `ad tunnel pair --code <code>` pairs an agent from another terminal,
  with a tunnel running or with none.
- `ad tunnel allow <host>` lets an agent that is paired in to another
  project, with the connector it has: `ad tunnel allow claude.ai`, run
  in that project.
- `ad tunnel forget <host>` takes a project back, and with `--all` the
  pairing.
- `--projects clients/acme,'clients/*'` serves several projects at
  once. The agent names the one it means by the name its `adfile.yaml`
  says, and each is worked on with its own profile, whose passphrase is
  asked for when the command starts.
- `--relay https://relay.example` names another relay than
  `relay.adfile.dev`: anyone may run one, with `adrelay`.

The machine is known to a relay by a key, made the first time and kept
in `~/.config/adfile/tunnel.key`, a file only you read.
[Security](security.md) says what an agent and the relay can see and
how each is taken back; [the tunnel](tunnel.md) has the design.

## An agent on this machine

An agent that runs where the project is, as Claude Code, needs no
tunnel and no pairing. Give it this command as a local MCP server:

```sh
ad mcp
```

It is a server on standard input and output, which the agent starts
itself. It asks nothing there, so that is for settings encrypted to a
key file; with a passphrase it needs `ADFILE_PASSPHRASE` in the agent's
environment.

To start it yourself, over HTTP:

```sh
ad mcp --listen 127.0.0.1:7777
```

You type the passphrase once and leave it running. Give the agent the
address `http://127.0.0.1:7777/mcp` and the header the command prints,
`Authorization: Bearer <token>`. The token is a secret and is new at
every run; set `ADFILE_MCP_TOKEN` for one that stays the same. Only an
address of this machine is listened on.

- `--allow-apply` lets the agent apply.
- `--projects` serves several projects, as with the tunnel.
