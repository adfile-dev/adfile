// Command adfile manages ad campaigns declared in YAML.
package main

import (
	"context"
	"flag"
	"io"
	"os"
	"syscall"

	"adfile.dev/adfile/internal/google"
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
			},
			"plan": &planCommand{
				config: config,
			},
			"apply": &applyCommand{
				config: config,
			},
			"fix": &fixCommand{
				config: config,
			},
			"stats": newStatsCommand(config),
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
			fs.StringVar(&config.path,
				"config", defaultConfigPath(),
				"`path` of the configuration file, which connect writes",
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
			flagutil.Subset(fs, google.Name, func(fs *flag.FlagSet) {
				google.DefinePlatformFlags(config.google, fs)
			})
			flagutil.Subset(fs, reddit.Name, func(fs *flag.FlagSet) {
				reddit.DefinePlatformFlags(config.reddit, fs)
			})
			flagutil.Subset(fs, openai.Name, func(fs *flag.FlagSet) {
				openai.DefinePlatformFlags(config.openai, fs)
			})
			// What `ad tunnel` keeps is in the file with the platforms'.
			flagutil.Subset(fs, "tunnel", func(fs *flag.FlagSet) {
				fs.StringVar(&config.tunnel.key,
					"key", "",
					"key a relay knows this machine by, which `ad tunnel`"+
						" makes",
				)
			})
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
		"tunnel.key",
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
				// And so has the address that is listened on.
				if name == "listen" {
					return []string{"l", name}
				}
				// And the project's directory, with git's letter.
				if name == "dir" {
					return []string{"C", name}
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
	}
	return opts, p.NonOptionArgs
}
