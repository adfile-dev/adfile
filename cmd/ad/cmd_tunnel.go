package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/gobwas/cli"

	"adfile.dev/adfile/internal/relay"
	"adfile.dev/adfile/internal/tunnel"
)

// defaultRelay is the relay a tunnel dials unless told another.
const defaultRelay = "https://relay.adfile.dev"

// tunnelEndpoint is the name of the one endpoint `ad` serves of a key:
// an agent has one connector for a machine, and the projects are told
// apart behind it, whatever profiles they are worked on with.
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

// machineDir is the directory of what `ad` keeps of this machine and
// of no profile: the profiles' directory is in it.
func machineDir() string {
	return filepath.Dir(profilesDir())
}

// tunnelKeyFile is the file of [machineDir] with the key a relay knows
// this machine by.
const tunnelKeyFile = "tunnel.key"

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

// tunnelKey returns the key a relay knows this machine by, and makes
// and saves one where there is none. The key is the machine's and no
// profile's: one address reaches the projects of every profile. It is
// kept as an SSH key is, in a file that its owner alone reads, and is
// opened with nothing asked.
func (c *config) tunnelKey() (ed25519.PrivateKey, error) {
	path := filepath.Join(machineDir(), tunnelKeyFile)
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		seed, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(string(data)))
		if err != nil || len(seed) != ed25519.SeedSize {
			return nil, fmt.Errorf(
				"%s is not a key",
				path,
			)
		}
		return ed25519.NewKeyFromSeed(seed), nil
	case !errors.Is(err, fs.ErrNotExist):
		return nil, err
	}
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	// The file is made and not written over: another command that made
	// a key in between has its key kept, and read.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, fs.ErrExist) {
		return c.tunnelKey()
	}
	if err != nil {
		return nil, err
	}
	seed := base64.RawURLEncoding.EncodeToString(key.Seed())
	if _, err := f.WriteString(seed + "\n"); err != nil {
		f.Close()
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	fmt.Fprintf(c.stderr,
		"Made this machine's tunnel key and saved it in %s.\n",
		path,
	)
	return key, nil
}
