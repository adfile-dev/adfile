# adfile

Marketing as code. Ad campaigns are declared in a YAML file; `ad plan`
shows what differs from the live accounts, and `ad apply` makes the
accounts what the file says.

It manages Google Ads Search campaigns, Reddit Ads campaigns with text
and image ads, OpenAI Ads campaigns with the cards ChatGPT shows, and
Meta Ads campaigns, on Facebook and Instagram, with link ads of one image.
[TODO.md](../TODO.md) has what it does not do. You work with it at a
terminal, or [through an agent](#with-an-agent).

## Install

    curl -fsSL https://adfile.dev/install | sh

It downloads the latest release archive for the machine, checks it against
the release's `checksums.txt` and puts `ad` in `~/.local/bin`.
`ADFILE_VERSION=0.1.0` picks a release; `ADFILE_INSTALL_DIR` another
directory. Or, with Go:

    go install adfile.dev/adfile/cmd/ad@latest

## Getting started

### 1. Credentials

    ad connect

It asks for a Google OAuth client, signs you in to Google in the browser,
checks that the credentials work, and saves them in
`~/.config/adfile/profiles/default/settings.yaml`, encrypted with a
passphrase you choose.
Every command that talks to Google then asks for the passphrase.

In place of a passphrase the file can be encrypted to an age key file,
which asks nothing:

    mkdir -p ~/.config/adfile/profiles/default
    age-keygen -o ~/.config/adfile/profiles/default/key.txt
    ad --identity ~/.config/adfile/profiles/default/key.txt connect

A file written so is opened with `key.txt` beside it, or with the file
`--identity` (`-i`) names if you keep the key elsewhere. Anything that reads
the key file reads your credentials, so keep it as you would a private
SSH key. `ad connect --identity` on a file that has a passphrase asks
for the passphrase once and writes the file to the key.

Credentials are kept by profile, and `default` is the one a command
works with unless told another. To work on a project with other
credentials, name a profile before the command, in the project's
directory:

    ad --profile client-a connect

That saves them in `~/.config/adfile/profiles/client-a/settings.yaml`,
with a passphrase or a key of their own, and has the project remember
the name, on this machine, so that every command there uses that
profile without the option. `ad --profile client-a init` does the same
for a new project. A command says so when it works with a profile the
project remembered, and `--profile` on a command is for that run
alone.

The OAuth client is one you create in the Google Cloud Console, of the type
"Desktop app". Its project needs the Google Ads API enabled and, to read an
account that is not a test account, Explorer access; `connect` says where to
find each.

For Reddit Ads, `ad connect reddit` asks for a developer application,
which a business admin creates in Reddit Ads Manager under Business >
Developer Portal. Set its redirect URL to `http://localhost:8765/callback`
and the sign-in comes back to adfile by itself; with any other URL,
`connect` asks you to paste the address the browser ended at.
`ad import reddit` then works as the Google one does.

For OpenAI Ads, the ads ChatGPT shows, `ad connect openai` asks for an
Advertiser API key, which you create in the settings of OpenAI's Ads
Manager. A key is of one ad account, which `ad import openai` then
writes as `adfile.d/openai.yaml`.

For Meta Ads, `ad connect meta` asks for an access token. Make it for a
system user, in Meta's Business settings: add the system user, assign it
the ad account with full control, and generate a token for it, of an app
of the business, with the permissions `ads_management` and `ads_read`.
Such a token need not expire, and an app that manages your own ad
account needs no review. `ad import meta` then lists the ad accounts
the token reaches and writes the one you pick as `adfile.d/meta.yaml`;
an ad set is a group there.

Without a terminal nothing is asked: pass `--google.client-id` and set
`ADFILE_GOOGLE_CLIENT_SECRET`, `ADFILE_GOOGLE_REFRESH_TOKEN` and, for an
encrypted file, `ADFILE_PASSPHRASE`. Secrets are never taken on the
command line.

### 2. Import an account

    ad init
    ad import google

`ad init` starts a project in the directory you are in: it writes
`adfile.yaml`, which names the project after the directory, or as
`--name` says. `ad import` then lists the accounts you can reach, lets
you pick one, and writes:

- `adfile.d/google.yaml`, the campaigns as configuration;
- `adfile.lock`, which records which object of the account each object of
  the configuration is;
- `assets/`, the account's images as files.

Whatever the account has that the import leaves out is listed, one line each.

Where a project is to have some campaigns of an account and not all,
name them, each by its name in the account or a glob of names:

    ad import google --campaign 'Launch*' --campaign Brand

The others are not written and so never changed or removed, and
`ad stats` does not show them.

`ad import reddit` then writes `adfile.d/reddit.yaml` beside it and
adds to the same lock. A name the first file has is not taken again: a Reddit
campaign `launch` beside a Google one is written as `launch-reddit`, and the
import says so.

### The files

A project is a directory, as a repository is to git:

```
adfile.yaml          the project's name, and what the campaigns share
adfile.d/            the campaigns, in as many files as you like
  google.yaml        what `ad import google` wrote
  reddit.yaml
assets/              the images ads are made with
adfile.lock          the ids of what is managed; written by ad, not by hand
.adfile/             what ad keeps of the project on this machine; not committed
```

`ad` works in the directory you are in. `ad -C <directory> plan`
(`--dir`) works in another, as `git -C` does; the flag goes before the
command. Keep the directory in git, lock included: the lock is the only
record of which objects in the accounts are yours to manage.

A directory is a project by its `adfile.yaml`, which `ad init` writes
and which starts with the project's name:

    name: acme

The name is what the project is called wherever several are told
apart, as by an agent that works on more than one, whatever the
directory is called: letters, digits, dots, dashes and underscores. It
is required, and is written in `adfile.yaml` only.

The configuration is `adfile.yaml` and every `*.yaml`
in `adfile.d/`, read together as one. What goes in which file is yours
to say, and the layout above is only what import starts you with. Split it as you like: a name
(of an account, a campaign, a group, an ad, an asset) is defined in one file
only, and can be used from any. Import only ever writes its own file, so
what you wrote by hand, comments included, stays as it is.

### 3. Change, plan, apply

Edit the configuration, then:

    ad plan

    google
      ~ campaign launch
          ~ budget: 100/day → 120/day
          ~ negative_keywords:
              - {text: free, match: broad}
              + {text: cheap, match: broad}
      + ad launch/brand/new-ad {
          url: https://example.com
          type: responsive_search_ad
          headlines: [Ship Faster, Ads as Code, Review Every Change]
          paused: false
      }

    Plan: 1 to create, 1 to change, 0 to remove.

`plan` changes nothing. When it reads right:

    ad apply

It prints the same plan, asks, has Google check the changes without making
them, and then makes all of them or none. On Reddit, OpenAI and Meta it
does neither:
their changes are made one at a time, and the first that fails stops the
rest, with the ones before it made. A plan that removes something is
confirmed by typing a word, and not with a key.

After a plan with changes, `ad plan` also says a command that applies
that plan and no other, `ad apply --plan-id <id>`: it makes nothing if
the plan reads otherwise by then.

## The configuration

```yaml
name: acme

accounts:
  main:
    google: { customer_id: "1234567890" }

assets:
  hero: { file: assets/hero.png }

campaigns:
  launch:
    geo: [US]
    languages: [en]
    groups:
      - use: brand
        ads: [ship-faster]
    google:
      account: main
      type: search
      budget: 100/day
      bidding: { strategy: maximize_conversions, target_cpa: 12.5 }
      networks: [google_search]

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
        - { text: Ship Faster, pin: 1 }
        - Ads as Code
        - Review Every Change
      descriptions: [Declare campaigns in YAML., Plan before you apply.]
```

- **Campaigns, groups and ads are separate, linked by name.** A group or an
  ad is a template: every campaign that uses it gets its own ad group or ad,
  and a change to the template is a change to each.
- **Every object has a block per platform.** What is in `google:` is Google's;
  what is beside it (`geo`, `languages`, `url`, `utm`) means the same on any
  platform.
- **`defaults`** holds what every campaign has unless it says otherwise:
  `geo`, `languages` and `utm`. A campaign that writes its own `geo`
  replaces the default list; `geo: []` says that campaign has no countries,
  and those the account has are taken away.
- **`with`** on a link changes a group for one campaign:
  `- use: brand` / `with: { google: { paused: true } }`.
- **`utm`**, under `defaults`, a campaign, a group or an ad, is added to each
  ad's URL parameters. `${platform}`, `${campaign}`, `${group}` and `${ad}`
  are filled in; `{keyword}` and the like are left for Google.
- **Assets** are files that a platform's block names, such as the `images`
  of a Google campaign or the `creative` of a Reddit image ad. Google lets
  its images be read and not set: import writes them, and the plan marks a
  change to them as read-only. Reddit takes an image only from an address
  it can fetch, so a new image needs a `url` beside its `file`, where the
  same file is served: `hero: { file: assets/hero.png, url:
  https://example.com/ads/hero.png }`. An image Reddit already has needs
  none.

The file is read strictly: an unknown field, a value of the wrong kind or a
name that is not there is an error, with its line.

Every field there is, as `negative_keywords` of a Google campaign, is in
the file's [JSON Schema](https://json-schema.org), which `ad schema`
prints. An editor that reads JSON Schema completes and checks the files
with it; with the YAML language server, which VS Code and others use,
that is a file and a line at the top of each configuration file:

    ad schema > adfile.schema.json

    # yaml-language-server: $schema=adfile.schema.json

In a file of `adfile.d` the path is `../adfile.schema.json`. The schema
is of the version of `ad` that printed it, so print it again
after an upgrade.

### What campaigns share

On Google a budget and a list of negative keywords may be of several
campaigns at once. Each is an object of its own, in a section of its
own, and a campaign names it:

```yaml
budgets:
  search-us:
    google: { account: main, name: Search US, amount: 200/day }

negative_keywords:
  competitors:
    google:
      account: main
      name: Competitors
      keywords:
        - { text: acme rival, match: phrase }

campaigns:
  launch:
    google:
      account: main
      budget: { shared: search-us }
      negative_keywords:
        - { text: free, match: broad }
        - { shared: competitors }
```

- A campaign's `budget` is its own, `100/day`, which is short for
  `{ amount: 100/day }`, or a shared one, `{ shared: search-us }`.
- A campaign's `negative_keywords` are its own keywords and the lists
  it shares, in one list.
- `ad import google` writes the account's shared budgets and lists,
  `ad plan` shows where they differ, and `ad apply` makes, changes and
  removes them, and gives a campaign the ones it names.
- One that is taken out of the files is removed, as a campaign is. A
  campaign that leaves a shared budget gets a new budget of its own.

### A limit on budgets

An account may say the most its campaigns in this project are given to
spend:

```yaml
accounts:
  main:
    max_budget: 300/day
    google: { customer_id: "1234567890" }
```

`ad` adds up the budgets the files write for the campaigns of that
account. Where the sum is over the limit, `ad plan` says so and
`ad apply` changes nothing, on any account, until the budgets are
lowered or the limit is raised.

- A limit is of one period. Where campaigns have budgets of several,
  write one for each: `max_budget: [300/day, 5000/lifetime]`. A budget
  of a period that has no limit stops the apply too.
- On Reddit a campaign's budget counts, or the budgets of its ad
  groups where the campaign has none.
- A budget that campaigns share counts once, however many have it.
- It counts what this project writes. Campaigns of the account that
  the project does not have, and a campaign whose budget the files do
  not write, are not counted.
- It is a line of the file as any other: whoever edits the files can
  change it, an agent too, and the change shows in the files' history.

## What adfile changes, and what it leaves alone

- **Only the objects it has.** A campaign, ad group or ad that adfile did
  not import or create is never touched.
- **An object it has is what the file says, whole.** Every field is
  compared. One you did not write is its default where it has one
  (`paused` is false, a list such as `keywords` or `geo` has nothing),
  and is otherwise not set: if the account has a value, the plan shows
  it going away, as `cpc: 0.75 → null`, and `ad apply` clears it. So
  what someone changed in the account shows in the plan, and leaving a
  line out of the file takes the setting out of the account.
- **What an object cannot be without is required**, as a campaign's
  budget: the file is not read without it.
- **`null` is "not set", written out.** It is the same as leaving the
  field out, and is of use in a link's `with`, to drop for one campaign
  what the group sets: `with: { google: { cpc: null } }`.
- **`!platform` leaves one field to the platform.** Written in place of
  a value, as `start_time: !platform`, it says that the field is not
  the file's: adfile neither compares it nor sets it, so the account
  keeps what it has, and a new object gets what the platform gives one
  that was told nothing. It is for a field the platform fills in or
  that you manage in its UI. It is not for anything inside a list.
- **Objects are found by the lock file, never by name.** Commit
  `adfile.lock` with the configuration. If it is lost, import again.
- **What is created runs**, unless the file says `paused: true`. The plan
  says so on each object it is to make.
- **What is taken out of the file is removed for good**, with what is
  under it, and `ad apply` asks you to type the word first. To stop
  something and keep it, leave it in the file with `paused: true`.
- **Renaming** a campaign, group or ad in the file looks like one taken out
  and one created. Rename it in the file, then
  `ad mv group <old-name> <new-name>`, and it is kept.
- **Some fields cannot be changed in place**, such as a campaign's type. The
  plan says so, and apply leaves them.

## With an agent

`ad` serves an agent over the Model Context Protocol. The agent is given
tools to list the projects and the accounts, to get the schema of the
configuration, to read, write and edit the
configuration's files, to show the plan and the statistics and, where
the project is kept in git, to list the commits that changed those files
and read a file as one had it.

One more tool, `apply`, changes an account, and is refused unless you
allowed it. It makes the plan the agent was shown and no other, with
what that plan removes, and on request saves what it applied as a
commit. `pull`, which writes in the files what the accounts have, saves
what it wrote as a commit on request too.

An agent that runs commands itself needs none of this: it can work with
`ad` as you do, and [SKILL.md](../SKILL.md) tells it how.

### An agent on this machine

    ad mcp --listen 127.0.0.1:7777

You start it, type the passphrase once and leave it running. Give the
agent the address `http://127.0.0.1:7777/mcp` and the header the command
prints, `Authorization: Bearer <token>`. The token is a secret and is
new at every run; set `ADFILE_MCP_TOKEN` for one that stays the same.
Only an address of this machine is listened on.

Without `--listen`, `ad mcp` is a server on standard input and output,
which the agent starts itself. It asks nothing there, so that is for
settings encrypted to a key file; with a passphrase it needs
`ADFILE_PASSPHRASE` in the agent's environment.

- `--allow-apply` lets the agent apply.
- `--projects clients/acme,'clients/*'` serves several projects at
  once. The agent names the one it means by the name its `adfile.yaml`
  says, and each is worked on with its own profile.

### An agent elsewhere

A chat on the web reaches only a public address, so `ad` dials out to a
relay and the agent talks to the relay. Your credentials stay on your
machine. The relay passes on what the tools are asked and what they
answer, and nothing reaches the machine while the command does not run.

1. Add the relay's address to the agent as a connector:

       https://relay.adfile.dev/mcp

   It is the same for everyone: which machine the agent reaches is
   the one the next two steps pair it with.

2. The agent sends you to the relay's page, which shows a pairing code.
3. In the project's directory, let the agent in and serve:

       ad tunnel serve --pair-code <code>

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
- `--projects` serves several projects, as with `ad mcp`. The passphrase
  of each profile is asked for when the command starts.
- `--relay https://relay.example` names another relay than
  `relay.adfile.dev`: anyone may run one, with `adrelay`.

The machine is known to a relay by a key, made the first time and kept
in `~/.config/adfile/tunnel.key`, a file only you read.
[security.md](security.md) says what an agent and the relay can see and
how each is taken back; [tunnel.md](tunnel.md) has the design.

## Commands

| Command | What it does |
|---|---|
| `ad connect [google\|reddit\|openai\|meta]` | Asks for the credentials, signs in, saves them. `--plain` saves them unencrypted. |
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

## Development

    make test

[AGENTS.md](../AGENTS.md) has the design and the rules the code follows.
