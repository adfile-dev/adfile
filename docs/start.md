---
title: Start a project
description: >
  Start an adfile project with ad init: the directory your ad campaigns
  live in as YAML files, what the command writes, and how the project
  is named.
---

# Start a project

A project is a directory with an `adfile.yaml` in it, as a repository
is a directory to git. Your campaigns are files in it, and every
command works in the project you are in.

## Make one

```sh
mkdir ads
cd ads
ad init
```

It asks nothing and reaches no ad platform, so you need no account yet.
It says:

```text
✓ Started the project "ads": wrote adfile.yaml.

To read an account into it:

  ad connect
  ad import google

To let an agent work on it:

  ad tunnel serve
```

## The files

```text
adfile.yaml          the project's name, and what the campaigns share
adfile.d/            the campaigns, in as many files as you like
  google.yaml        what `ad import google` wrote
  reddit.yaml
assets/              the images ads are made with
adfile.lock          the ids of what is managed; written by ad, not by hand
.adfile/             what ad keeps of the project on this machine; not committed
```

`ad init` writes `adfile.yaml` and an empty `adfile.d/`; importing an
account adds the rest. In a directory that is a project already, it
writes nothing and says so.

The configuration is `adfile.yaml` and every `*.yaml` in `adfile.d/`,
read together as one. What goes in which file is yours to say. A name
(of an account, a campaign, a group, an ad, an asset) is defined in one
file only, and can be used from any.

## The name

A project is named after its directory, and `adfile.yaml` keeps the
name from then on, whatever the directory is called later:

```yaml
name: acme
```

It is what an agent calls the project where you let it in to several:
letters, digits, dots, dashes and underscores. To give another than the
directory's:

```sh
ad init --name acme
```

## See that it works

```sh
ad plan
```

With nothing in the project yet, there is nothing to change:

```text
No changes: the accounts are as adfile.yaml says.
```

## From another directory

`-C` (`--dir`) before a command names the project to work in, as
`git -C` does. `ad -C ads init` makes the directory where there is
none.

```sh
ad -C ads plan
```

## Keep it in git

A project is made to be committed, `adfile.lock` included: the lock is
the only record of which objects in the accounts are yours to manage,
and the project's history is then the history of your campaigns. It
holds no credentials. Those are saved on your machine, outside the
project, by `ad connect`, which is [the next step](connect.md).
