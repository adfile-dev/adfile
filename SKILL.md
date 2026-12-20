---
name: adfile
description: Set up and work with adfile (adfile.dev/adfile, the command
  `ad`), which keeps ad campaigns of Google Ads, Reddit Ads, OpenAI Ads
  and Meta Ads as YAML files, shows what differs from the live accounts with `ad plan`
  and makes it with `ad apply`. Use when a task mentions adfile, `ad plan`,
  `ad apply`, an `adfile.yaml`, or asks to manage ad campaigns as code.
  Covers installing it, connecting the accounts, importing them into a
  project, and changing campaigns safely. Its "Getting started" section is
  a walk-through to take a person through, one step at a time.
metadata:
  author: adfile-dev
  docs: https://github.com/adfile-dev/adfile
---

# adfile

adfile is one command, `ad`, and a directory of files. Campaigns are
declared in YAML; `ad plan` prints what differs from the live accounts
and changes nothing; `ad apply` makes the accounts what the files say.
The platforms are Google Ads, Reddit Ads, OpenAI Ads and Meta Ads.

Read first, and for anything this file does not state:

- The docs, a page for each step, under
  https://raw.githubusercontent.com/adfile-dev/adfile/main/docs/:
  `index.md` lists them, and of them `connect.md` has the credentials,
  `configuration.md` the configuration, `plan.md` what is changed and
  what is left alone, `agent.md` how an agent is served, and
  `commands.md` every command.
- `ad help` and `ad help <command>`, once it is installed.
- `ad schema --platform google` (or `reddit`, `openai`, `meta`; with no
  platform, all of them): the JSON Schema of the configuration, which
  has every field with its type, the words it is one of and what it
  means. It needs no project and no credentials. For one value,
  `ad schema --path campaigns.x.google.bidding`, with any name in
  place of `x` and `[]` after a list.

Never guess a field of the configuration or a flag: the files are read
strictly, and an unknown field is an error. Before writing a field the
files do not already have, find it in `ad schema`.

## Rules

- **Secrets are the person's.** Never ask for a passphrase, an API key,
  a client secret or a token, and never put one on a command line or in
  a file of the project. `ad connect` asks for them at a terminal: the
  person runs it themselves.
- **Money is the person's.** `ad apply` changes live accounts. Show the
  plan, say what it will do, and apply only when the person says so,
  and only the plan they saw. `--yes` is their yes, never yours.
- **A removal is for good.** What is taken out of the files is removed
  from the account on apply. To stop something and keep it, write
  `paused: true`.
- **The lock is not edited.** `adfile.lock` is written by `ad` alone. A
  rename in the files is followed by `ad mv <kind> <old> <new>`.
- **Git is the person's.** Suggest a commit; make one only when asked.

## Getting started

Take the person through these in order. Run what needs no secret
yourself; ask them to run the rest in their own terminal and tell you
when it is done.

1. **Install.** Check with `ad version`. If it is not there:

       curl -fsSL https://adfile.dev/install | sh

   It puts `ad` in `~/.local/bin`, which may need adding to `PATH`. Or,
   with Go: `go install adfile.dev/adfile/cmd/ad@latest`.

2. **Ask which platforms**: Google Ads, Reddit Ads, OpenAI Ads, Meta Ads.

3. **Connect.** The person runs, in their own terminal:

       ad connect google

   (or `reddit`, `openai`, `meta`; with no name it goes through all of
   them).
   It says, in numbered steps, where the platform's credentials are
   made, signs in, checks them, and saves them on this machine,
   encrypted with a passphrase the person chooses. Do not run it for
   them and do not read what it saved.

   Every command that reaches a platform then asks for that passphrase
   at a terminal, so those commands are the person's to run too. If
   they would rather you ran them, the settings can be encrypted to an
   age key file in place of a passphrase, which asks nothing:
   `docs/connect.md` says how, and that whoever reads the key file reads the
   credentials. That choice is theirs.

4. **Start a project**, in a directory of its own:

       ad init

   It writes `adfile.yaml` with the project's name and an empty
   `adfile.d/`. It asks nothing and reaches no platform.

5. **Import** each platform's account:

       ad import google

   It writes `adfile.d/google.yaml`, adds to `adfile.lock`, and puts
   the account's images in `assets/`. It says what of the account it
   left out. `ad accounts` lists the accounts the credentials reach.
   Where the project is to have only some campaigns of the account,
   add `--campaign '<name or glob>'`, as often as needed.

6. **Look.** Read the files with the person, and run `ad plan`: it
   changes nothing. Suggest keeping the directory in git, lock
   included.

## Changing campaigns

1. Edit the YAML in `adfile.yaml` and `adfile.d/`. A file `ad import`
   wrote is rewritten by `ad import --overwrite`, so put what is written
   by hand in files of its own where that matters.
2. `ad plan`, and show the person the plan as it is printed: `+` adds,
   `-` removes, `~` changes.
3. When they agree, they run the line the plan ends with,
   `ad apply --plan-id <id>`, which prints the plan again and asks. It
   applies that plan, and nothing if the plan reads otherwise by then.
   Where they tell you to run it, with no terminal to ask at, it is
   `ad apply --yes --plan-id <id>`.
4. `ad stats` shows what the campaigns did: the last 30 days, or
   `--since` and `--until`.

On Google, what campaigns share is under `budgets` and
`negative_keywords`, and a campaign names one as `{shared: <name>}`.
A change to one is a change for every campaign that names it, so say
which those are before the person agrees to the plan.

An account may have a `max_budget`, as `300/day`: the most the budgets
written for its campaigns may add up to. A plan over it is not applied.
It is the person's decision: say what the sum would be and ask before
you raise it, and do not work around it.

What is created runs unless the file says `paused: true`: say so before
the person agrees to a plan that creates. Every field of an object the
files have is compared: one they do not write is its default where the
schema gives it one (`paused` is false, a list such as `keywords` or
`geo` is empty) and is otherwise not set, so leaving a line out of an
object that is there removes what the account has, shown in the plan as
`→ null`. `null` written out means the same, and in a link's `with` it
drops what the group sets. A field the schema marks required, as a
campaign's budget, must be written. Where the account's value is the one
to keep, `ad pull` writes it in the files in place of the plan setting
it. An
object that was neither imported nor created by `ad` is never touched.

## As tools

`ad` also serves an agent over the Model Context Protocol: tools to
list the projects and the accounts, get the JSON Schema of the
configuration (`schema`), read, write and edit the files,
show the plan and the statistics and, where the project is in git, list
the revisions and read a file as one had it. One tool, `apply`, changes
an account, and is refused unless the person allowed it. Ask the person
which they want; neither is needed to work with the command as above.

**An agent on this machine**, as one that runs in a terminal: `ad mcp`,
with no relay and nothing leaving the machine. Two ways, the person's
to pick:

- The person starts it and leaves it running:

      ad mcp --listen 127.0.0.1:7777

  It asks for the passphrase once and prints a token. The agent is
  given the address `http://127.0.0.1:7777/mcp` and the header
  `Authorization: Bearer <token>`, by the person, in the agent's own
  settings. No passphrase is kept anywhere. The token is a secret and
  is nothing once the command stops; `ADFILE_MCP_TOKEN` in the
  environment gives one that stays the same between runs.

- The agent starts it itself, as a server on standard input and output
  whose command is `ad mcp`, run in the project's directory or with
  `-C <directory>` before `mcp`. It asks nothing there, so this is for
  settings encrypted to an age key file. With a passphrase it needs
  `ADFILE_PASSPHRASE` in the agent's environment, which the person
  sets and you do not ask for: prefer `--listen`.

`--projects clients/acme,'clients/*'` serves several projects at once,
each named by the `name` in its `adfile.yaml`. `--allow-apply` lets the
agent apply the plan it was shown, removals included, with nobody
asked: it is the person's to add, and to be told what it means first.

**An agent elsewhere**, as a chat on the web: `ad tunnel serve`, which
dials a relay and prints the address to add as a connector, the agent
let in by a pairing the person confirms. `ad tunnel help serve` and
`docs/agent.md` have the steps.
