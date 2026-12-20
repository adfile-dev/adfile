---
title: Connect
description: >
  Give adfile the credentials of your ad accounts with ad connect: a
  Google OAuth client, a Reddit developer application, an OpenAI Ads
  API key or a Meta system user token, saved encrypted on your machine.
---

# Connect your ad accounts

`ad connect` asks for the credentials of a platform, checks that they
work and saves them on your machine, encrypted with a passphrase you
choose. Name the platforms you use:

```sh
ad connect google
```

The platforms are `google`, `reddit`, `openai` and `meta`, and several
can be named at once. Before its first question the command says where
a platform's credentials are made, which is what is below. Credentials
a platform refuses are asked for again, and nothing is saved until
every platform took its own.

## Google Ads

It takes an OAuth client ID of a Google Cloud project. An API key or a
service account does not do.

1. Enable the Google Ads API in the project.
2. While its consent screen is in testing, add your Google account to
   its test users.
3. At <https://console.cloud.google.com/apis/credentials> choose Create
   credentials, then OAuth client ID, with the application type Desktop
   app.
4. Give its client ID and client secret to the command.

The command then opens your browser to sign in to Google, and lists the
accounts you can reach. To reach accounts other than test ones, the
project also needs Explorer access, which is applied for at
<https://console.cloud.google.com/google/ads-apis/overview>.

## Reddit Ads

It takes a developer application of your Reddit business, which a
business admin creates.

1. In Reddit Ads Manager open Business, then Developer Portal, then Add
   Apps, and create an app.
2. Set its redirect URL to `http://localhost:8765/callback`, so that
   the sign-in comes back to the command. If Reddit does not take that
   URL, set one of your own and give it to the command, which then asks
   for the address your browser ended at.
3. Give its client ID and client secret to the command.

## ChatGPT ads

The platform is OpenAI Ads, `openai`. It takes an Advertiser API key,
which you create in the settings of OpenAI's Ads Manager, at
<https://ads.openai.com/settings>. A key is of one ad account.

## Meta Ads

It takes an access token of a system user, which you make in Meta's
Business settings, at
<https://business.facebook.com/settings/system-users>.

1. Add a system user, and assign it the ad account, with full control.
2. Generate a token for it, of an app of the business, with the
   permissions `ads_management` and `ads_read`.

Such a token need not expire, and an app that manages your own ad
account needs no review.

## See what you reach

```sh
ad accounts
```

It lists the accounts your credentials reach on every platform, and
changes nothing.

## Where the credentials are kept

In `~/.config/adfile/profiles/default/settings.yaml`, outside the
project, so they are never committed with it. The file is encrypted,
and every command that reaches a platform asks for the passphrase.

To be asked nothing, encrypt the file to a key file in place of a
passphrase, one that `age-keygen` writes:

```sh
mkdir -p ~/.config/adfile/profiles/default
age-keygen -o ~/.config/adfile/profiles/default/key.txt
ad --identity ~/.config/adfile/profiles/default/key.txt connect
```

A file written so is opened with `key.txt` beside it, or with the file
`--identity` (`-i`) names if you keep the key elsewhere. Whatever reads
the key file reads your credentials, so keep it as you would a private
SSH key. `ad connect --identity` on a file that has a passphrase asks
for the passphrase once and writes the file to the key.

## Other credentials for another project

Credentials are kept by profile, and `default` is the one a command
works with unless told another. To work on a project with others, as
for a client, name a profile before the command, in the project's
directory:

```sh
ad --profile client-a connect
```

That saves them in `~/.config/adfile/profiles/client-a/settings.yaml`,
with a passphrase or a key of their own, and has the project remember
the name, on this machine, so that every command there uses that
profile without the option. `ad --profile client-a init` does the same
for a new project. A command says so when it works with a profile the
project remembered, and `--profile` on a command is for that run alone.

## Without a terminal

Nothing is asked: pass `--google.client-id` and set
`ADFILE_GOOGLE_CLIENT_SECRET`, `ADFILE_GOOGLE_REFRESH_TOKEN` and, for
an encrypted file, `ADFILE_PASSPHRASE`. Secrets are never taken on the
command line. `ad help` lists the options and variables of every
platform.
