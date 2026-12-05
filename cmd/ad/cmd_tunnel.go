package main

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net/url"
	"strings"

	"github.com/gobwas/cli"

	"adfile.dev/adfile/internal/relay"
	"adfile.dev/adfile/internal/tunnel"
)

// defaultRelay is the relay a tunnel dials unless told another.
const defaultRelay = "https://relay.adfile.dev"

// tunnelEndpoint is the name of the one endpoint `ad` serves of a key:
// an agent has one connector for a profile, and the projects are told
// apart behind it.
var tunnelEndpoint = []string{"adfile"}

// connectorURL returns the address an agent is given as a connector, to
// reach what a key serves through a relay.
func connectorURL(addr relayAddress, key ed25519.PrivateKey) (string, error) {
	id, err := tunnel.EndpointID(key.Public().(ed25519.PublicKey), tunnelEndpoint)
	if err != nil {
		return "", err
	}
	return addr.url + relay.EndpointPath(id), nil
}

// tunnelCommands are the commands of `ad tunnel`: serve answers the
// agents, url prints where they reach it, pair lets one in, allow lets one that is paired in to
// another project, and forget takes that back.
func tunnelCommands(config *config) cli.Commands {
	return cli.Commands{
		"serve": &tunnelServeCommand{
			config: config,
		},
		"url": &tunnelURLCommand{
			config: config,
		},
		"pair": &tunnelPairCommand{
			config: config,
		},
		"allow": &tunnelAllowCommand{
			config: config,
		},
		"forget": &tunnelForgetCommand{
			config: config,
		},
	}
}

// defineRelayFlag defines the flag that names the relay of a tunnel.
func defineRelayFlag(p *string, fs *flag.FlagSet) {
	fs.StringVar(p,
		"relay", defaultRelay,
		"`URL` of the relay, as https://relay.example; http:// for one"+
			" without TLS, as in a trial on this machine",
	)
}

// tunnelSettings returns the settings a command of `ad tunnel` works
// with, read from the file `ad connect` writes. The person who started
// the command is asked for the passphrase.
func (c *config) tunnelSettings(ctx context.Context) (*config, error) {
	cfg := *c
	exists, err := cfg.load(ctx)
	if err != nil {
		return nil, err
	}
	if exists {
		return &cfg, nil
	}
	// The key is a secret, and there are no settings to keep it in
	// yet: a project no account was connected to is let an agent in
	// to all the same. The file is made as `ad connect` makes one,
	// encrypted to the key file that was named or with a passphrase,
	// and is written when the key is.
	switch {
	case cfg.identity != "":
		err := cfg.loadKey()
		if errors.Is(err, fs.ErrNotExist) {
			return nil, cli.Exitf(2,
				"no key file %s: make one with `age-keygen -o %s`",
				cfg.identityPath(), cfg.identityPath(),
			)
		}
		if err != nil {
			return nil, err
		}
	case cfg.passphrase != "":
	case cfg.term == nil:
		return nil, cli.Exitf(2,
			"there is no %s to keep the tunnel's key in, and nobody to"+
				" ask for a passphrase to encrypt it with: set"+
				" ADFILE_PASSPHRASE, or pass --identity",
			cfg.path,
		)
	default:
		fmt.Fprintf(cfg.stderr,
			"There are no settings yet: %s is made, to keep this"+
				" machine's tunnel key in.\n",
			cfg.path,
		)
		err := cfg.newPassphrase(ctx, newPassphraseRequest{})
		if err != nil {
			return nil, err
		}
	}
	return &cfg, nil
}

// relayAddress is a relay as --relay names it.
type relayAddress struct {
	// url is the relay's address, as https://relay.example, and ws that
	// of its WebSocket.
	url string
	ws  string

	// host is what a tunnel's proof is of.
	host string
}

// relayURL returns the relay a URL names, as --relay has it.
func relayURL(s string) (relayAddress, error) {
	u, err := url.Parse(s)
	if err != nil {
		return relayAddress{}, cli.Exitf(2,
			"--relay: %v",
			err,
		)
	}
	scheme := map[string]string{
		"https": "wss",
		"http":  "ws",
	}[u.Scheme]
	bare := u.User == nil && u.RawQuery == "" && u.Fragment == "" && strings.Trim(u.Path, "/") == ""
	if scheme == "" || u.Host == "" || !bare {
		return relayAddress{}, cli.Exitf(2,
			"--relay: %q is not a relay's URL: write it as https://relay.example",
			s,
		)
	}
	return relayAddress{
		url:  u.Scheme + "://" + u.Host,
		ws:   scheme + "://" + u.Host + relay.TunnelPath,
		host: u.Host,
	}, nil
}

// tunnelKey returns the key a relay knows this machine by, from the
// settings, and makes and saves one where there is none.
func (c *config) tunnelKey() (ed25519.PrivateKey, error) {
	const name = "tunnel.key"
	if s := c.flags.Lookup(name).Value.String(); s != "" {
		seed, err := base64.RawURLEncoding.DecodeString(s)
		if err != nil || len(seed) != ed25519.SeedSize {
			return nil, fmt.Errorf(
				"%s: %s is not a key",
				c.path, name,
			)
		}
		return ed25519.NewKeyFromSeed(seed), nil
	}
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		return nil, err
	}
	seed := base64.RawURLEncoding.EncodeToString(key.Seed())
	if err := c.flags.Set(name, seed); err != nil {
		return nil, err
	}
	if err := c.save(); err != nil {
		return nil, err
	}
	fmt.Fprintf(c.stderr,
		"Made this machine's tunnel key and saved it in %s.\n",
		c.path,
	)
	return key, nil
}
