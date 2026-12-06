# adfile

Marketing as code. Ad campaigns are declared in a YAML file; `ad plan`
shows what differs from the live accounts, and `ad apply` makes the
accounts what the file says.

It manages Google Ads Search campaigns, Reddit Ads campaigns with text
and image ads, and OpenAI Ads campaigns with the cards ChatGPT shows. See [TODO.md](../TODO.md) for what it does not do.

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
          paused: true (created paused; `paused: false` lets it run)
      }

    Plan: 1 to create, 1 to change, 0 to remove.

`plan` changes nothing. When it reads right:

    ad apply

It prints the same plan, asks, has Google check the changes without making
them, and then makes all of them or none. Reddit offers neither: its changes
are made one at a time, and the first that fails stops the rest, with the
ones before it made.

## The configuration

```yaml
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
  replaces the default list; `geo: []` leaves that campaign's countries as
  they are on the platform.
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

## What adfile changes, and what it leaves alone

- **Only what the file says.** A field you did not write is never compared
  and never reset. A campaign, ad group or ad that adfile did not import or
  create is never touched.
- **Objects are found by the lock file, never by name.** Commit
  `adfile.lock` with the configuration. If it is lost, import again.
- **What is created starts paused**, unless the file says `paused: false`.
- **What is taken out of the file is removed for good**, with what is
  under it, and `ad apply` asks you to type the word first. To stop
  something and keep it, leave it in the file with `paused: true`.
- **Renaming** a campaign, group or ad in the file looks like one taken out
  and one created. Rename it in the file, then
  `ad mv group <old-name> <new-name>`, and it is kept.
- **Some fields cannot be changed in place**, such as a campaign's type. The
  plan says so, and apply leaves them.

## Commands

| Command | What it does |
|---|---|
| `ad connect [google\|reddit\|openai]` | Asks for the credentials, signs in, saves them. `--plain` saves them unencrypted. |
| `ad init` | Starts a project: writes an `adfile.yaml` that has the project's name, the directory's or the one `--name` gives, and says nothing else yet, and an empty `adfile.d`, here or in the directory `-C` names. Leaves one that is there as it is. |
| `ad import google` | Writes an account as `adfile.d/google.yaml`, `adfile.lock` and `assets/`. `--customer-id` names the account, `--account` its name in the file, `--into` another file name than `google`, `--assets` the directory for images, `--overwrite` replaces that one file. |
| `ad import reddit` | The same for a Reddit Ads ad account, which `--ad-account-id` names, as `adfile.d/reddit.yaml`. |
| `ad import openai` | The same for the OpenAI Ads ad account the API key is of, as `adfile.d/openai.yaml`. |
| `ad plan` | Shows what differs. `--platform google,reddit` reads those platforms and no other. |
| `ad apply` | Makes the changes. `--yes` does not ask; `--plan-id` applies the plan `ad plan` gave that id for, and nothing if the plan differs by now. |
| `ad mv <kind> <old> <new>` | Tells the lock a campaign, group or ad was renamed. |
| `ad fix` | Rewrites the configuration to say the same in fewer words: countries and languages that every campaign has are written once in `defaults`, a UTM parameter that all the ads of a campaign or a group share is written there once, and ads or groups that are the same become one, with the lock told the new name. It shows what it changes and asks; `--yes` does not ask. No platform is read, and no other line of a file is changed. |
| `ad stats` | Shows impressions, clicks, cost and conversions of every platform, a row for each campaign; `--by group` or `--by ad` for those. The last 30 days, or from `--since` up to `--until`: each a time ago (`2d`, `36h`), a day (`2026-11-01`), a day and a time, or `now`, `today`, `yesterday`, in your time zone unless `--utc`. `--since yesterday --until today` is the day before this one. `--platform reddit` asks that platform and no other. `-o table\|text\|json\|csv`, `--columns`, `--template`. |
| `ad accounts` | Lists the accounts your credentials reach on every platform that has credentials: the id and name of each, and its name in the configuration where it has one. It needs no configuration and changes nothing. `--platform`, `-o table\|text\|json\|csv`, `--columns`, `--template`. |
| `ad mcp` | Serves an agent on this machine over the Model Context Protocol, on standard input and output: tools to read and write the configuration's files, show the plan and show the statistics, and, where the project is kept in git, to list the commits that changed those files and read a file as one had it. One more, `apply`, makes the plan the agent was shown in the accounts, and is refused unless you start the command with `--allow-apply`; it removes what the plan removes, as `ad apply` does, and on request saves what it applied as a commit. Started by an agent it asks nothing, so an encrypted settings file needs `ADFILE_PASSPHRASE`; run by hand at a terminal it asks for the passphrase. With `--listen 127.0.0.1:7777` (`-l`) you start it yourself, type the passphrase once, and agents on this machine connect to `http://127.0.0.1:7777/mcp` with the header it prints, `Authorization: Bearer <token>`; set `ADFILE_MCP_TOKEN` for a token that stays the same between runs. Given directories, `ad mcp --projects clients/acme,clients/zen` or `ad mcp --projects 'clients/*'`, it serves the projects in them at once: the agent names the one it means by its name, which its `adfile.yaml` says, and each is worked on with its own profile. |
| `ad tunnel serve` | Serves the same tools to agents elsewhere, through a relay it dials, until it is stopped, and prints the address to add to an agent as a connector: one address for this machine, whatever the projects and the profiles they are worked on with. The machine's key is made the first time, in `~/.config/adfile/tunnel.key`, a file only you read. Each project is served with its own profile, and the passphrase of each is asked for when the command starts. `ad tunnel url` prints that address with nothing served, so you can add the connector first and then run `ad tunnel serve --pair-code <code>` once. It takes `--projects` as `ad mcp` does. `ad tunnel pair --code <code>`, with the code the relay's page shows, lets an agent in to the project it is run in; `ad tunnel allow <host>` lets an agent that is paired in to another project, with the connector it has; `ad tunnel forget <host>` takes a project back, and with `--all` the pairing. |

Every command works in the project of the current directory, or in the
one `-C <directory>` (`--dir`) names before the command:
`ad -C ~/ads plan`. `ad help <command>` has the rest.

## Development

    make test

[AGENTS.md](../AGENTS.md) has the design and the rules the code follows.
