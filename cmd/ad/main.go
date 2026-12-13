// Command adfile manages ad campaigns declared in YAML.
package main

import (
	"cmp"
	"context"
	"flag"
	"io"
	"os"
	"syscall"

	"adfile.dev/adfile/internal/google"
	"adfile.dev/adfile/internal/meta"
	"adfile.dev/adfile/internal/openai"
	"adfile.dev/adfile/internal/reddit"
	"adfile.dev/adfile/internal/term"
	"github.com/gobwas/cli"
	"github.com/gobwas/flagutil"
	"github.com/gobwas/flagutil/parse/env"
	"github.com/gobwas/flagutil/parse/pargs"
)

func main() {
	config := &config{
		google: new(google.Platform),
		reddit: new(reddit.Platform),
		openai: new(openai.Platform),
		meta:   new(meta.Platform),
		stdin:  os.Stdin,
		stdout: os.Stdout,
		stderr: os.Stderr,
		open:   openBrowser,
	}
	if t, ok := term.Open(); ok {
		config.term = t
	}
	r, cmd := app(config)
	r.Main(cmd)
}

// app builds the command tree over a configuration and its runner. A test
// passes a configuration that points at a fake platform and terminal.
func app(config *config) (*cli.Runner, cli.Command) {
	cmd := cli.Container{
		Command: cli.Commands{
			"connect": &connectCommand{
				config: config,
			},
			"init": &initCommand{
				config: config,
			},
			"import": cli.Commands{
				"google": &importGoogleCommand{
					config: config,
				},
				"reddit": &importRedditCommand{
					config: config,
				},
				"openai": &importOpenAICommand{
					config: config,
				},
				"meta": &importMetaCommand{
					config: config,
				},
			},
			"plan": &planCommand{
				config: config,
			},
			"apply": &applyCommand{
				config: config,
			},
			"pull": &pullCommand{
				config: config,
			},
			"fix": &fixCommand{
				config: config,
			},
			"stats":    newStatsCommand(config),
			"accounts": newAccountsCommand(config),
			"schema": &schemaCommand{
				config: config,
			},
			"mv": &mvCommand{
				config: config,
			},
			"mcp": &mcpCommand{
				config: config,
			},
			"tunnel": tunnelCommands(config),
			"version": &versionCommand{
				config: config,
			},
		},
		DoDefineFlags: func(fs *flag.FlagSet) {
			config.flags = fs
			fs.StringVar(&config.profile,
				"profile", "",
				"`name` of the settings to work with, which connect writes:"+
					" each profile has its own credentials. Without the"+
					" option it is the one the project remembers, which"+
					" connect and init have it do when they are given"+
					" one, or else "+defaultProfile,
			)
			defineProjectFlag(&config.file, fs)
			fs.StringVar(&config.passphrase,
				"passphrase", "",
				"passphrase of the configuration file, for where there is no"+
					" terminal to ask for it on",
			)
			fs.StringVar(&config.identity,
				"identity", "",
				"`path` of an age key file, as age-keygen writes one, that"+
					" the configuration file is encrypted to in place of a"+
					" passphrase: connect writes the file to it, and every"+
					" command opens the file with it. Without the option it"+
					" is key.txt beside the configuration file",
			)
			config.definePlatformFlags(fs)
		},
	}
	r := cli.Runner{
		TermSignals: []os.Signal{
			syscall.SIGINT,
			syscall.SIGTERM,
		},
		DoParseFlags: func(ctx context.Context, fs *flag.FlagSet, args []string) ([]string, error) {
			opts, rest := flagParseOptions(args)
			if err := flagutil.Parse(ctx, fs, opts...); err != nil {
				return nil, err
			}
			// The root's flags are read first, and have the project
			// and the profile.
			if err := config.resolveProfile(); err != nil {
				return nil, err
			}
			return rest(), nil
		},
		DoPrintFlags: func(ctx context.Context, w io.Writer, fs *flag.FlagSet) error {
			orig := fs.Output()
			fs.SetOutput(w)
			defer fs.SetOutput(orig)
			opts, _ := flagParseOptions(nil)
			return flagutil.PrintDefaults(ctx, fs, opts...)
		},
	}
	return &r, &cmd
}

// definePlatformFlags defines the platforms' flags, each under its
// platform's name: what a profile's settings are read into.
func (c *config) definePlatformFlags(fs *flag.FlagSet) {
	flagutil.Subset(fs, google.Name, func(fs *flag.FlagSet) {
		google.DefinePlatformFlags(c.google, fs)
	})
	flagutil.Subset(fs, reddit.Name, func(fs *flag.FlagSet) {
		reddit.DefinePlatformFlags(c.reddit, fs)
	})
	flagutil.Subset(fs, openai.Name, func(fs *flag.FlagSet) {
		openai.DefinePlatformFlags(c.openai, fs)
	})
	flagutil.Subset(fs, meta.Name, func(fs *flag.FlagSet) {
		meta.DefinePlatformFlags(c.meta, fs)
	})
}

// isSecret reports whether a flag holds a secret. A secret is read from the
// environment or the configuration file and never from the command line,
// which is visible in ps and kept in the shell's history.
func isSecret(name string) bool {
	switch name {
	case
		"google.client-secret",
		"google.refresh-token",
		"reddit.client-secret",
		"reddit.refresh-token",
		"openai.api-key",
		"meta.access-token",
		"mcp-token",
		"passphrase":
		return true
	}
	return false
}

func flagParseOptions(args []string) (
	opts []flagutil.ParseOption,
	rest func() []string,
) {
	p := &pargs.Parser{
		Args: args,
	}
	opts = []flagutil.ParseOption{
		flagutil.WithParser(p,
			flagutil.WithNameFunc(func(name string) []string {
				if isSecret(name) {
					return nil
				}
				// The format of what is printed has a letter too.
				if name == "output" {
					return []string{"o", name}
				}
				// And what prints JSON on one line, with jq's letter.
				if name == "compact" {
					return []string{"c", name}
				}
				// And so has the address that is listened on.
				if name == "listen" {
					return []string{"l", name}
				}
				// And the project's directory, with git's letter.
				if name == "dir" {
					return []string{"C", name}
				}
				// And what shows and does not do, with git's letter.
				if name == "dry-run" {
					return []string{"n", name}
				}
				// And the key file, with age's letter.
				if name == "identity" {
					return []string{"i", name}
				}
				return []string{name}
			}),
		),
		flagutil.WithParser(
			&env.Parser{
				Prefix:       "ADFILE_",
				SetSeparator: "_",
			},
			flagutil.WithNameFunc(func(name string) []string {
				if isSecret(name) {
					return []string{name}
				}
				return nil
			}),
		),
		flagutil.WithCustomUsage(),
		flagutil.WithUsageOrder(func(n0, n1 string) int {
			return cmp.Compare(flagRank[n0], flagRank[n1])
		}),
	}
	return opts, p.NonOptionArgs
}

// flagRank is the order of the root's flags in help, by what they are
// about and not by the alphabet. A command's own flags have no rank, and
// are in the order of the alphabet.
var flagRank = map[string]int{
	// Where the project is, and whose settings it is worked on with.
	"dir":     1,
	"profile": 2,

	// What opens the settings.
	"identity":   3,
	"passphrase": 4,

	// The platforms, in the order they are named everywhere: what a
	// person has of each, and then where it is, which is seldom said.
	"google.client-id":      10,
	"google.client-secret":  11,
	"google.refresh-token":  12,
	"google.endpoint":       13,
	"google.auth-endpoint":  14,
	"google.token-endpoint": 15,

	"reddit.client-id":      20,
	"reddit.client-secret":  21,
	"reddit.refresh-token":  22,
	"reddit.redirect-uri":   23,
	"reddit.endpoint":       24,
	"reddit.auth-endpoint":  25,
	"reddit.token-endpoint": 26,

	"openai.api-key":  30,
	"openai.endpoint": 31,

	"meta.access-token": 40,
	"meta.endpoint":     41,
}
