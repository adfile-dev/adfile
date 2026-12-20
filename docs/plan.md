---
title: Plan and apply
description: >
  Edit a campaign in its file, see with ad plan what would change in
  the ad accounts, and make the change with ad apply: what is compared,
  what is removed, and what is asked.
---

# Plan and apply

Change a campaign in its file. `ad plan` shows what that would change
in the accounts, and changes nothing. `ad apply` makes the change.

## Plan

```sh
ad plan
```

```text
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
```

`+` is made, `~` is changed and `-` is removed, written as the files
write it. What is made or removed is shown whole.

## Apply

```sh
ad apply
```

It prints the same plan, asks, and makes the changes. On Google the
changes of an account are checked first without being made, and then
made all or none. On Reddit, OpenAI and Meta they are made one at a
time, and the first that fails stops the rest, with the ones before it
made.

After a plan with changes, `ad plan` also says a command that applies
that plan and no other, `ad apply --plan-id <id>`. It makes nothing if
the plan reads otherwise by then.

## What is changed, and what is left alone

- **Only the objects it has.** A campaign, ad group or ad that adfile
  did not import or create is never touched.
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
- **What is created runs**, unless the file says `paused: true`. The
  plan says so on each object it is to make.
- **What is taken out of the file is removed for good**, with what is
  under it, and `ad apply` asks you to type the word first. To stop
  something and keep it, leave it in the file with `paused: true`.
- **Some fields cannot be changed in place**, such as a campaign's
  type. The plan says so, and apply leaves them.

## Rename

A campaign, a group or an ad renamed in the file reads as one removed
and one made. Tell the lock, and it is kept:

```sh
ad mv group old-name new-name
```

## A limit on budgets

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

## How the campaigns did

```sh
ad stats --since 7d
```

Impressions, clicks, cost and conversions, a row for each campaign of
the project. `--by group` and `--by ad` have a row for each of those.
