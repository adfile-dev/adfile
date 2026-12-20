---
title: adfile
description: >
  Marketing as code: ad campaigns declared in YAML, planned and applied
  from the command line or by an AI agent over MCP.
---

# adfile

Marketing as code. Ad campaigns are declared in YAML files; `ad plan`
shows what differs from the live accounts, and `ad apply` makes the
accounts what the files say. You work with it at a terminal, or
[through an agent](agent.md).

It manages Google Ads Search campaigns, Reddit Ads campaigns with text
and image ads, OpenAI Ads campaigns with the cards ChatGPT shows, and
Meta Ads campaigns, on Facebook and Instagram, with link ads of one
image. [TODO.md](../TODO.md) has what it does not do.

## Getting started

1. [Install](install.md): how `ad` gets on a machine.
2. [Start a project](start.md): the directory your campaigns are kept
   in.
3. [Connect](connect.md): the credentials of your ad accounts.
4. [Import](import.md): an account, read into the project's files.
5. [Plan and apply](plan.md): a change, seen before it is made.
6. [Pull](pull.md): what was changed in an account, kept.
7. [With an agent](agent.md): all of it, by saying what you want.

## Reference

- [The configuration](configuration.md): what the files say, and how.
- [Commands](commands.md): every command, with its options.
- [Security](security.md): what is kept where, what an agent and the
  relay can see, and how each is taken back.
- [The tunnel](tunnel.md): how an agent elsewhere reaches your machine,
  and why it is made so.

## Development

```sh
make test
```

[AGENTS.md](../AGENTS.md) has the design and the rules the code follows.
