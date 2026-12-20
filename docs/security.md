---
title: Security
description: >
  What adfile keeps and where, what an agent and the relay can see, and
  how each thing is taken back.
---

# Security

What adfile keeps, where, who can read it, and how each thing is taken
back. The design of the tunnel, with the reason of each decision, is
[tunnel.md](tunnel.md); this is what follows from it for the person
whose accounts they are.

## In one picture

    your machine                          somebody's cloud
    ┌──────────────────────────────┐
    │ credentials of the platforms │──────────▶ Google, Reddit, OpenAI, Meta
    │ (encrypted)                  │   ad talks to them itself
    │                              │
    │ the project's files          │
    │ adfile.yaml, adfile.lock     │
    │                              │      ┌───────┐      ┌───────┐
    │ ad tunnel serve ─────────────│─────▶│ relay │◀─────│ agent │
    └──────────────────────────────┘      └───────┘      └───────┘
          dials out, nothing                passes         Claude,
          listens here                      messages       ChatGPT

- The credentials never leave the machine. Only `ad` reads them, to
  talk to the platforms itself.
- An agent is given tools: the plan, the statistics, the project's
  files. It is given no credential and no way to ask for one.
- Nothing listens on your machine for the network. The tunnel dials
  out, and stopping it is the off switch.

## What is kept, and where

| What | Where | Encrypted | What it opens |
| ---- | ----- | --------- | ------------- |
| The platforms' credentials | `~/.config/adfile/profiles/<name>/settings.yaml` | Yes, with a passphrase or an age key | Your ad accounts |
| The machine's key | `~/.config/adfile/tunnel.key` | No, a file only you read | Standing in for this machine at a relay |
| The pairings | `~/.config/adfile/tunnel.yaml` | No, they are no secret | Nothing by themselves |
| Who may enter a project | `~/.config/adfile/tunnel.yaml`, by the project's directory | No, they are no secret | Nothing by themselves |
| The relay's signing keys | The relay's environment | Its operator's to keep | Making tokens for that relay |
| An agent's token | The agent's vendor | Theirs to keep | One pairing, for 30 days |

## The credentials

`ad connect` saves a profile's credentials in its `settings.yaml`,
encrypted whole with [age](https://age-encryption.org): with a
passphrase you choose, or to an age key file.

- **A passphrase** is asked for by every command that reaches a
  platform, at the terminal, and is kept nowhere.
- **A key file** asks nothing. Whoever reads the key file reads the
  credentials, so it is kept as a private SSH key is.
- **`--plain`** saves them unencrypted, readable by whoever reads the
  file.
- **A secret is never on a command line**, where `ps` and the shell's
  history would show it: only in the environment
  (`ADFILE_GOOGLE_CLIENT_SECRET` and the like) or in the settings. No
  secret is printed or logged.

The project's files hold no secret: an account is an id, and
`adfile.lock` is ids. They are made to be committed.

## An agent on this machine

`ad mcp` serves an agent that runs where the project is.

- On standard input and output it is the agent's own child process,
  and nothing else reaches it.
- With `--listen` it is HTTP on a loopback address only. A request is
  answered when it has the token, names this machine as its host, and
  is not a page of a browser's.
- The token is made for the run and printed, the one secret that is,
  as it is made to be handed to an agent. It is nothing once the
  command stops.

## An agent elsewhere

Three things say who may do what, each kept by another party.

    ┌─────────────────┐   ┌──────────────────┐   ┌──────────────────┐
    │ machine's key   │   │ grant            │   │ token            │
    │                 │   │                  │   │                  │
    │ kept by: you    │   │ kept by: you     │   │ kept by: agent   │
    │ proves: this is │   │ says: this agent │   │ proves: I am the │
    │ the machine     │   │ was let in       │   │ agent of a grant │
    │ made: once      │   │ made: at pairing │   │ made: by relay   │
    └─────────────────┘   └──────────────────┘   └──────────────────┘

**The machine's key** is an Ed25519 key pair, made the first time a
tunnel command runs. Its public half is how the relay knows your
machine: an agent's token names it, and the relay lets a tunnel answer
for it only after it signs a challenge with the private half.

**A grant** is a random id your machine makes when you pair an agent,
kept with the agent's client id, which is the address where the agent
says who it is (`https://claude.ai/oauth/client.json`).

- The machine's list (`~/.config/adfile/tunnel.yaml`) says which
  agents are paired at all.
- The same file says, for each project by its directory and its name,
  which of them may enter that project, and whether each may apply
  there. It is not kept in the project, where whoever works in the
  directory could write it: a project that is moved, renamed or copied
  lets nobody in until you run `ad tunnel allow` there.
- Neither is a secret: a grant lets in only who has the token made for
  it.

**A token** is what the relay gives the agent at the end of a pairing:
the relay's key number, your address, the grant's id and an expiry,
signed by the relay with its own secret. The agent cannot read or
change it. It is good for 30 days, at that relay and that address only.

### Pairing

    agent            relay                browser           your terminal
      │                │                     │                    │
      │ 1. add the     │                     │                    │
      │    connector   │                     │                    │
      ├───────────────▶│ 2. page with a code │                    │
      │                ├────────────────────▶│                    │
      │                │                     │ 3. you read it and │
      │                │                     │    type it here    │
      │                │                     ├ ─ ─ ─ ─ ─ ─ ─ ─ ─ ▶│
      │                │                     │                    │
      │                │ 4. the code, signed by the machine's key │
      │                │◀─────────────────────────────────────────┤
      │                │                     │                    │
      │                │ 5. which agent it is                     │
      │                ├─────────────────────────────────────────▶│
      │                │                     │                    │
      │                │                     6. "Let it in?" yes  │
      │                │                     │                    │
      │                │ 7. the grant's id                        │
      │                │◀─────────────────────────────────────────┤
      │ 8. the token   │                     │                    │
      │◀───────────────┤                     │                    │

- **The code goes from the browser to your terminal**, never the other
  way. A code somebody guessed would pair a stranger's agent with the
  guesser's own accounts, which harms nobody.
- **The terminal names the agent** before you answer, so a code you
  were talked into typing is stopped there.
- **A code is good once, for five minutes**, and is never shown in the
  chat, where the model would read it.
- **Applying is asked separately**, and a yes is not enough: you type
  a phrase that says the agent may spend money.
- **A relay pairs only with the agents it lists**, by the host of
  their client id: `claude.ai` and `chatgpt.com` by default.

### Every request

    agent ──▶ relay ──▶ ad tunnel serve ──▶ the tool
              │          │
              │          ├─ is the grant still in the machine's list?
              │          ├─ may it enter the project the call names?
              │          └─ may it call this tool there?
              │
              ├─ is the token signed by this relay?
              ├─ is it for this address, and not expired?
              └─ is the tunnel connected?

The relay checks the token; your machine decides everything else, on
every request. So what you take back stops at the agent's next call,
with no restart and no waiting for a token to expire.

## What an agent can and cannot do

It can:

- See the plan and the statistics, and list the accounts the
  credentials reach.
- Read, write and edit `adfile.yaml` and the `.yaml` files of
  `adfile.d`, and read `adfile.lock`.
- Read past revisions of those files, where the project is in git.

It cannot:

- Read a credential, the machine's key, or any file outside those
  above. The grants are outside every project, and a project's
  `.adfile/` is not among them.
- Run a command, or reach a project it was not let in to. It is not
  told that such a project exists.
- Change an account, unless you allowed that agent to in that project.

### Changing the accounts

One tool, `apply`, changes an account.

- It is refused by the tunnel itself, before it reaches the tool,
  unless the grant allows it in that project.
- It applies the plan the agent was shown and no other, by the plan's
  id. If the files or the accounts changed since, nothing is applied.
- It does what `ad apply` does: what was taken out of the files is
  removed for good, and what is new runs once it is made unless the
  files say `paused: true`.
- It is not asked about at your terminal again. That was your answer
  at the pairing; the agent asks you in its own interface.
- It is held to an account's `max_budget`, where you wrote one: a plan
  that leaves the campaigns' budgets over it is not applied. The limit
  is a line of the files, which an agent can edit as any other, so it
  guards against a mistake and the files' history shows a change of it.

An agent that may not apply edits the files and shows the plan, and
you run `ad apply` yourself.

## What the relay sees

The relay passes each request and its answer between the agent and
your machine, so it can read them: plans, statistics, the
configuration.

- It sees no credential of a platform, as none is ever in a message.
- It stores nothing on disk and logs no message. In memory it has the
  tunnels connected now and the pairing codes waiting to be typed.
- It keeps no list of pairings: who is paired is your machine's to
  say.

**The relay is trusted to pass on only what an agent sent.** Your
machine cannot tell a request the relay passed on from one the relay
made up, so a relay that is dishonest or broken into could, while your
tunnel runs, ask what a paired agent may ask: read the plan and the
files, write the files, and apply where you allowed that agent to. It
could not read a credential, and could do nothing once you stop the
tunnel.

To have nobody in between, run your own: `adrelay` is in this
repository, and `ad tunnel serve --relay` takes its address.

## Taking it back

| To | Do | It stops |
| -- | -- | -------- |
| Stop everything now | Stop `ad tunnel serve` | At once |
| Take one project back from an agent | `ad tunnel forget <host>` in the project | At its next request |
| Unpair an agent from the machine | `ad tunnel forget --all <host>` | At its next request, in every project |
| Stop an agent from applying | `ad tunnel forget <host>`, then `ad tunnel allow <host>` and answer no to applying | At its next request |
| Change the platforms' credentials | Revoke them at the platform, then `ad connect` | When the platform says |

## What to know

- **The agent's vendor sees what the agent reads.** A plan or a file
  the agent was given is in its conversation, under the vendor's
  terms.
- **Whoever runs as you on the machine has the machine's key**, as
  they have your SSH keys, and may stand in for the machine at the
  relay. They do not have the credentials without the passphrase.
- **A pairing that is not forgotten stays.** Removing a connector in
  the agent tells your machine nothing, and adding it again pairs
  anew. Old pairings are good until their tokens expire or you run
  `ad tunnel forget --all`.
- **Every user of an agent has the same client id.** Your machine
  cannot tell your Claude from a colleague's: it knows a pairing by
  its grant. So a pairing is never replaced by a newer one of the same
  agent, and `ad tunnel allow` asks once for all the pairings an agent
  has.
- **A token lasts 30 days.** There is no refresh: you pair again.
- **An agent that may apply can spend money.** It applies only a plan
  it showed, but it is the agent, in its own interface, that asks you
  before it does.
