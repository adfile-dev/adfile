# adfile

> Marketing as code.

Ad campaigns are declared in YAML. `ad plan` shows what differs from the
live accounts, and `ad apply` makes the accounts what the file says.

Google Ads, Reddit Ads and OpenAI Ads.

![A terminal session: ad import google, a budget raised in the file, ad plan, ad apply, ad stats](https://adfile.dev/demo.svg)

## Install

```sh
curl -fsSL https://adfile.dev/install | sh
```

It puts the latest release's `ad` in `~/.local/bin`, checked against the
release's checksums. Or, with Go:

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
```

A project is a directory, kept in git: `adfile.yaml` for its name and
what the campaigns share, `adfile.d/*.yaml` for the campaigns, `assets/` for
images, and `adfile.lock` for the ids of what is managed. `ad -C <dir>`
works in another directory than the current one.

The configuration:

```yaml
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

## What it leaves alone

- A field the file does not write is never compared and never reset.
- An object adfile did not import or create is never touched.
- What is created starts paused.
- What is taken out of the file is removed for good, after you type the
  word. To stop it and keep it, write `paused: true`.

## More

- [The guide](docs/guide.md): credentials, the configuration, every command.
- [SKILL.md](SKILL.md): the same for an agent, in the Agent Skills
  format: how to set adfile up with you and change campaigns safely.
- [TODO.md](TODO.md): what it does not do yet.
- [AGENTS.md](AGENTS.md): the design, and the rules the code follows.
- [CONTRIBUTING.md](CONTRIBUTING.md): issues are welcome; pull requests
  are not accepted yet.

## License

Copyright (C) 2026 Sergey Kamardin.

[AGPL-3.0](LICENSE).
