---
title: Commands
description: >
  Every adfile command with its options: connect, init, import, plan,
  apply, pull, fix, stats, accounts, schema, mcp and tunnel.
---

# Commands

| Command | What it does |
|---|---|
| `ad connect <platform>` | Asks for the credentials of `google`, `reddit`, `openai` or `meta`, signs in, saves them. Several may be named, and with none it is those that are set up already and those it is told to. `--plain` saves them unencrypted. |
| `ad init` | Starts a project: writes an `adfile.yaml` that has the project's name, the directory's or the one `--name` gives, and says nothing else yet, and an empty `adfile.d`, here or in the directory `-C` names. Leaves one that is there as it is. |
| `ad import google` | Writes an account as `adfile.d/google.yaml`, `adfile.lock` and `assets/`. `--customer-id` names the account, `--account` its name in the file, `--into` another file name than `google`, `--assets` the directory for images, `--overwrite` replaces that one file. `--campaign 'Launch*'` writes only the campaigns of that name or glob, and may be given several times. |
| `ad import reddit` | The same for a Reddit Ads ad account, which `--ad-account-id` names, as `adfile.d/reddit.yaml`. |
| `ad import openai` | The same for the OpenAI Ads ad account the API key is of, as `adfile.d/openai.yaml`. |
| `ad import meta` | The same for a Meta Ads ad account, which `--ad-account-id` names, as `adfile.d/meta.yaml`. |
| `ad plan` | Shows what differs. `--platform google,reddit` reads those platforms and no other. |
| `ad apply` | Makes the changes. `--yes` does not ask; `--plan-id` applies the plan `ad plan` gave that id for, and nothing if the plan differs by now. |
| `ad mv <kind> <old> <new>` | Tells the lock a campaign, group or ad was renamed. |
| `ad pull` | Writes in the configuration what the accounts have, where `ad plan` shows a field as changed: `ad apply` the other way, for a change made in an account that is to stay. A campaign's field is written in the campaign; what an ad group has otherwise than its group is written in the campaign's link, under `with`. What the plan would create or remove is left. It shows the lines it writes in each file and asks; `--yes` does not ask, and `--dry-run` (`-n`) shows them and writes nothing. Nothing on a platform changes. |
| `ad fix` | Rewrites the configuration to say the same in fewer words: countries and languages that every campaign has are written once in `defaults`, a UTM parameter that all the ads of a campaign or a group share is written there once, and ads or groups that are the same become one, with the lock told the new name. It shows what it changes and asks; `--yes` does not ask. No platform is read, and no other line of a file is changed. |
| `ad stats` | Shows impressions, clicks, cost and conversions of every platform, a row for each campaign of the project; `--by group` or `--by ad` for those. A campaign the project does not have is not shown. The last 30 days, or from `--since` up to `--until`: each a time ago (`2d`, `36h`), a day (`2026-11-01`), a day and a time, or `now`, `today`, `yesterday`, in your time zone unless `--utc`. `--since yesterday --until today` is the day before this one. `--platform reddit` asks that platform and no other. `-o table\|text\|json\|csv`, `--columns`, `--template`. |
| `ad accounts` | Lists the accounts your credentials reach on every platform that has credentials: the id and name of each, and its name in the configuration where it has one. It needs no configuration and changes nothing. `--platform`, `-o table\|text\|json\|csv`, `--columns`, `--template`. |
| `ad schema` | Prints the JSON Schema of a configuration file: every section and field, with its type, the words it is one of, whether it is required and what it means. It needs no project and no credentials. `--platform google` has that platform's blocks and no other; `--path campaigns.x.google.bidding` is the schema of that value alone, whatever name is in place of `x`; `--compact` (`-c`) prints it on one line. |
| `ad mcp` | Serves an agent on this machine, on standard input and output, or over HTTP with `--listen <address>` (`-l`). `--allow-apply` lets it apply, `--projects` serves several projects, `--log-level` says how much it logs. |
| `ad tunnel serve` | Serves the same tools to an agent elsewhere, through a relay, until it is stopped. `--pair-code <code>` lets an agent in first; `--projects` as `ad mcp`; `--relay` names another relay. |
| `ad tunnel pair --code <code>` | Lets the agent the relay's page shows the code for in to the project it is run in. |
| `ad tunnel allow <host>...` | Lets agents that are paired in to another project. |
| `ad tunnel forget <host>...` | Takes a project back from the agents at the hosts, and with `--all` their pairing. |
| `ad version` | Prints the version. |

Every command works in the project of the current directory, or in the
one `-C <directory>` (`--dir`) names before the command:
`ad -C ~/ads plan`. `ad help <command>` has the rest.
