---
title: Pull
description: >
  When a campaign was changed in the ad platform itself, ad pull writes
  the change into your files in place of undoing it: what it writes,
  what it leaves, and how to see it first.
---

# Pull what an account has

Somebody changed a campaign in the platform itself: raised a bid,
paused an ad. The next `ad plan` shows it as a difference, and
`ad apply` would set it back. `ad pull` keeps it: it writes into your
files what the accounts have.

```sh
ad pull
```

It shows what it would write, by file and object, `+` for a field as
the file is to have it and `-` for one taken out, and asks before it
writes. Nothing on a platform changes. The plan after it changes none
of those fields.

## See it first

```sh
ad pull --dry-run
```

It shows the same and writes nothing. `--yes` writes without asking,
and `--platform google` reads that platform and no other.

## What is written

- Only the lines of what changes. Every other line of a file is as it
  was, comments too.
- A campaign's field is written in the campaign.
- A group is shared by the campaigns that link it. What an ad group has
  otherwise is written in its campaign's link, under `with`, and the
  group is left as it is; where the group writes a field the ad group
  has not set, the link has it as `null`.
- A field the account has not set, or has as its default, is taken out
  of the file.

## What is left

- What the plan would make or remove. A campaign that is in the files
  and not in the account is yours to make, and one you took out is not
  written back.
- An ad that several ad groups share, where one of them differs. The
  command says so.

To read in what was made in the account since, as a new campaign,
import it: `ad import google --campaign 'New*'`.

## Pull or apply

Both end with a plan of no changes. `ad apply` makes the accounts what
the files say. `ad pull` makes the files what the accounts have. Read
the plan, and pick by which of the two is right.
