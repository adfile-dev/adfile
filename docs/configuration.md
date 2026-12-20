---
title: The configuration
description: >
  How an adfile project's YAML files read: accounts, campaigns, groups,
  ads and assets, what campaigns share, and the JSON Schema of it all.
---

# The configuration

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

- **Campaigns, groups and ads are separate, linked by name.** A group
  or an ad is a template: every campaign that uses it gets its own ad
  group or ad, and a change to the template is a change to each.
- **Every object has a block per platform.** What is in `google:` is
  Google's; what is beside it (`geo`, `languages`, `url`, `utm`) means
  the same on any platform.
- **`defaults`** holds what every campaign has unless it says
  otherwise: `geo`, `languages` and `utm`. A campaign that writes its
  own `geo` replaces the default list; `geo: []` says that campaign has
  no countries, and those the account has are taken away.
- **`with`** on a link changes a group for one campaign:
  `- use: brand` / `with: { google: { paused: true } }`.
- **`utm`**, under `defaults`, a campaign, a group or an ad, is added
  to each ad's URL parameters. `${platform}`, `${campaign}`, `${group}`
  and `${ad}` are filled in; `{keyword}` and the like are left for
  Google.
- **Assets** are files that a platform's block names, such as the
  `images` of a Google campaign or the `creative` of a Reddit image ad.
  Google lets its images be read and not set: import writes them, and
  the plan marks a change to them as read-only. Reddit takes an image
  only from an address it can fetch, so a new image needs a `url`
  beside its `file`, where the same file is served:
  `hero: { file: assets/hero.png, url: https://example.com/ads/hero.png }`.
  An image Reddit already has needs none.

The files are read strictly: an unknown field, a value of the wrong
kind or a name that is not there is an error, with its line.

## Every field

Every field there is, as `negative_keywords` of a Google campaign, is
in the files' [JSON Schema](https://json-schema.org), which `ad schema`
prints. An editor that reads JSON Schema completes and checks the files
with it; with the YAML language server, which VS Code and others use,
that is a file and a line at the top of each configuration file:

```sh
ad schema > adfile.schema.json
```

```yaml
# yaml-language-server: $schema=adfile.schema.json
```

In a file of `adfile.d` the path is `../adfile.schema.json`. The schema
is of the version of `ad` that printed it, so print it again after an
upgrade.

## What campaigns share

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

What of the files is compared and set, and what is left alone, is in
[Plan and apply](plan.md#what-is-changed-and-what-is-left-alone), with
the limit an account may put on budgets.
