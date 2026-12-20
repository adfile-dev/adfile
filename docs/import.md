---
title: Import
description: >
  Read a Google Ads, Meta Ads, Reddit Ads or ChatGPT ads account into
  YAML files with ad import: what it writes, how to pick the account,
  and how to take some campaigns only.
---

# Import an account

`ad import` reads an account and writes its campaigns as files in the
project. From then on the files are what you change. It changes nothing
in the account.

```sh
ad import google
```

It lists the accounts your credentials reach and imports the only one,
or the one you pick. It writes:

```text
adfile.d/google.yaml    the campaigns, as configuration
adfile.lock             which object of the account each object of the file is
assets/                 the images of the account, as files
```

Whatever the account has that the import leaves out is listed, a line
each.

## Each platform

```text
ad import google    adfile.d/google.yaml
ad import reddit    adfile.d/reddit.yaml
ad import openai    adfile.d/openai.yaml
ad import meta      adfile.d/meta.yaml
```

Each writes a file of its own and adds to the same lock. A name another
file already has is not taken again: a Reddit campaign `launch` beside
a Google one is written as `launch-reddit`, and the import says so.

To name the account in place of picking it, pass `--customer-id` for
Google and `--ad-account-id` for Reddit and Meta. An OpenAI key is of
one account.

## Some campaigns only

Where the project is to have some campaigns of an account and not all,
name them, each by its name in the account or a glob of names:

```sh
ad import google --campaign 'Launch*' --campaign Brand
```

The others are not written, and so are never changed or removed, and
`ad stats` does not show them. A name that is no campaign's is an error
that lists those the account has.

## What was written

A campaign, with the ad groups it links and the ads they show. Ad
groups and ads that are the same in every field are written once and
linked from each campaign that has them.
[The configuration](configuration.md) says how the files read.

The plan of what was just imported is no changes, as the files say what
the account has:

```sh
ad plan
```

## Import again

An import writes its own file and never one you wrote, so what you
wrote by hand, comments included, stays as it is. To read the account
anew over what it wrote before:

```sh
ad import google --overwrite
```

## The lock

`adfile.lock` is how an object of the files is found in the account: by
its id, never by its name. Commit it with the files. What it does not
have is never changed or removed, so campaigns you did not import are
left alone. If it is lost, import again.
