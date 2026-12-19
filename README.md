# adfile

> Marketing as code.

An open source command and MCP server for Google Ads, Meta Ads, Reddit
Ads and ChatGPT ads. Your campaigns are YAML files: `ad plan` shows what
differs from the live accounts, and `ad apply` makes the accounts what
the files say. Edit the files yourself, or tell Claude, ChatGPT or
another agent what you want.

It is for when you advertise on several platforms, want every change
reviewed before it is live, or want an agent to do the work.

[Quickstart](https://adfile.dev/docs/install) ·
[Reference](https://adfile.dev/reference) ·
[Agents](https://adfile.dev/agents) ·
[vs Google Ads Editor](https://adfile.dev/google-ads-editor-alternative)

![A terminal session: ad import google, a budget raised in the file, ad plan, ad apply, ad stats](https://adfile.dev/demo.svg)

## Install

```sh
curl -fsSL https://adfile.dev/install | sh
```

It puts the latest release's `ad` in `~/.local/bin`, checked against the
release's checksums: macOS and Linux, amd64 and arm64. On Windows, take
the zip from the [latest release](https://github.com/adfile-dev/adfile/releases/latest).
Or, with Go:

```sh
go install adfile.dev/adfile/cmd/ad@latest
```

## Usage

```sh
ad init            # start a project here: adfile.yaml, with its name
ad connect         # sign in; the credentials are saved encrypted
ad import google   # an account, as adfile.d/google.yaml and adfile.lock
ad plan            # what differs; changes nothing
ad apply           # prints the plan, asks, makes it
ad pull            # writes in the files what was changed in an account
ad stats           # impressions, clicks, cost and conversions
ad schema          # the JSON Schema of the files: every field there is
```

`ad import reddit`, `ad import openai` (ChatGPT ads) and
`ad import meta` (Facebook and Instagram) do the same for those, and
one project may hold them all.

A project is a directory, kept in git: `adfile.yaml` for its name and
what the campaigns share, `adfile.d/*.yaml` for the campaigns, `assets/` for
images, and `adfile.lock` for the ids of what is managed. `ad -C <dir>`
works in another directory than the current one.

The configuration:

```yaml
name: acme

accounts:
  main:
    google: { customer_id: "1234567890" }

campaigns:
  launch:
    geo:
      - US
    groups:
      - use: brand
        ads:
          - ship-faster
    google:
      account: main
      type: search
      budget: 120/day

groups:
  brand:
    google:
      keywords:
        - { text: adfile, match: exact }

ads:
  ship-faster:
    url: https://example.com
    google:
      type: responsive_search_ad
      headlines:
        - Ship Faster
        - Ads as Code
        - Review Every Change
      descriptions:
        - Declare campaigns in YAML.
        - Plan before you apply.
```

The plan:

```text
google
  ~ campaign launch
      ~ budget: 100/day → 120/day

Plan: 0 to create, 1 to change, 0 to remove.
```

After a plan with changes, `ad plan` says the command that applies that
plan and no other: `ad apply --plan-id <id>`.

## With an agent

`ad` is an MCP server. An agent reads your campaigns and their
statistics, edits the files and shows you the plan, so you can say what
you want in plain words. It changes an account only if you allowed it
to, and then makes only the plan it showed. The credentials stay on
your machine.

For Claude, ChatGPT or another agent on the web, add
`https://relay.adfile.dev/mcp` to it as a connector. It shows a code;
run this in the project and leave it running:

```sh
ad tunnel serve --pair-code <code>
```

For an agent on this machine, as Claude Code, give it `ad mcp` as a
local server.

[adfile.dev/agents](https://adfile.dev/agents) has the rest. The relay
keeps nothing, and you may run your own, `adrelay`, which `--relay`
names.

An agent can also set adfile up with you and work with the command
itself: give it [SKILL.md](SKILL.md).

## What it covers

- **Google Ads**: search campaigns with their ad groups, keywords,
  responsive search ads, sitelinks, callouts and snippets. A campaign
  of another type is read with its budget, bidding and targets only.
- **Reddit Ads**: campaigns, ad groups with their targeting, and ads
  that show a text or an image post.
- **OpenAI Ads**, the ads ChatGPT shows: campaigns, ad groups and ads
  of one card: a title, a text, an image and a URL.
- **Meta Ads** (Facebook and Instagram): campaigns, ad sets with their
  targeting, and ads that show a link with one image.

[TODO.md](TODO.md) has what is missing of each, and what has not met a
real account yet.

## What it leaves alone

- An object adfile did not import or create is never touched.
- An object it did import or create is what the file says, whole: a
  field the file does not write is its default (`paused` is false, a
  list is empty) or not set, and what the account has of it shows in
  the plan and is cleared on apply.
- What is created runs unless the file says `paused: true`.
- What is taken out of the file is removed for good, after you type the
  word. To stop it and keep it, write `paused: true`.

## More

- [The guide](docs/guide.md): credentials, the configuration, every command.
- [SKILL.md](SKILL.md): the same for an agent, in the Agent Skills
  format: how to set adfile up with you and change campaigns safely.
- [docs/security.md](docs/security.md): what is kept where, what an
  agent and the relay can see, and how each is taken back.
- [docs/tunnel.md](docs/tunnel.md): how an agent elsewhere reaches your
  machine, and why it is made so.
- [TODO.md](TODO.md): what it does not do yet.
- [AGENTS.md](AGENTS.md): the design, and the rules the code follows.
- [CONTRIBUTING.md](CONTRIBUTING.md): issues are welcome; pull requests
  are not accepted yet.

## License

Copyright (C) 2026 Sergey Kamardin.

[AGPL-3.0](LICENSE).
