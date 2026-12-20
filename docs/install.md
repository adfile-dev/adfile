---
title: Install
description: >
  Install ad, the adfile command, on macOS or Linux with one line, on
  Windows from a zip, or with Go.
---

# Install adfile

adfile is one command, `ad`, for macOS, Linux and Windows, on Intel and
ARM. On macOS and Linux:

```sh
curl -fsSL https://adfile.dev/install | sh
```

The script downloads the latest release for your machine, checks it
against the release's checksums and puts `ad` in `~/.local/bin`. It uses
no `sudo` and changes no shell configuration.

If `~/.local/bin` is not on your `PATH`, the script says so and prints
the line that adds it.

## Check it

```sh
ad version
```

It prints the version that was installed.

## Another directory, or another version

`ADFILE_INSTALL_DIR` is where `ad` is put:

```sh
curl -fsSL https://adfile.dev/install | ADFILE_INSTALL_DIR=$HOME/bin sh
```

`ADFILE_VERSION` is the release to install, in place of the latest:

```sh
curl -fsSL https://adfile.dev/install | ADFILE_VERSION=0.1.0 sh
```

## On Windows

The script is for macOS and Linux. On Windows, download the zip for
your machine from
[the latest release](https://github.com/adfile-dev/adfile/releases/latest),
and put the `ad.exe` in it in a directory that is on your `PATH`. Or
install it with Go, as below.

## With Go

On any of the three:

```sh
go install adfile.dev/adfile/cmd/ad@latest
```

## Update

Run the install line again: it replaces the command with the latest
release.
