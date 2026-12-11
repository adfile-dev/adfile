// Command adrelay is the relay that `ad tunnel` dials: it passes what
// agents ask on to the tunnels connected to it, and knows nothing of what
// is asked. The design is docs/tunnel.md.
package main

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/gobwas/cli"
	"github.com/gobwas/flagutil"
	"github.com/gobwas/flagutil/parse/env"
	"github.com/gobwas/flagutil/parse/pargs"
	"github.com/gobwas/glob"

	"adfile.dev/adfile/internal/flagvars"
	"adfile.dev/adfile/internal/rate"
	"adfile.dev/adfile/internal/relay"
	"adfile.dev/adfile/internal/tunnel"
)

func main() {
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
	r.Main(new(command))
}

// flagParseOptions returns how the flags are read. A secret is read from
// the environment or from a systemd credential and never from the
// command line, which is visible in ps and kept in the shell's history.
// Every other flag is read from the command line alone, but the one of
// [inEnv] that is no secret, which is read from all three.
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
				// The address that is listened on has a letter too.
				if name == "listen" {
					return []string{"l", name}
				}
				return []string{name}
			}),
		),
		flagutil.WithParser(
			&env.Parser{
				Prefix:       "ADRELAY_",
				SetSeparator: "_",
			},
			flagutil.WithNameFunc(func(name string) []string {
				if inEnv(name) {
					return []string{name}
				}
				return nil
			}),
		),
		flagutil.WithParser(flagutil.ParserFunc(parseCredentials)),
		flagutil.WithCustomUsage(),
		flagutil.WithUsageOrder(func(n0, n1 string) int {
			return cmp.Compare(flagRank[n0], flagRank[n1])
		}),
	}
	return opts, p.NonOptionArgs
}

// flagRank is the order of the flags in help, by what they are about and
// not by the alphabet.
var flagRank = map[string]int{
	// Where the relay is.
	"listen":   1,
	"hostname": 2,

	// Whom it pairs with, and whom it limits.
	"agents":          3,
	"limit.tunnel":    4,
	"limit.authorize": 5,
	"limit.pair":      6,
	"limit.token":     7,
	"real-ip-header":  8,

	// What it signs with.
	"token-keys":        10,
	"token-signing-key": 11,

	// What it says of itself.
	"log-level": 20,
}

// isSecret reports whether a flag holds a secret.
func isSecret(name string) bool {
	return name == "token-keys"
}

// inEnv reports whether a flag is read from the environment: a secret,
// which is read nowhere else but a credential, and the number of the key
// that signs, which is no secret, as every token says it, and is read
// there too so that it may be set where the keys are.
func inEnv(name string) bool {
	return isSecret(name) || name == "token-signing-key"
}

// command is the relay.
type command struct {
	listen   string
	hostname string
	agents   []*glob.Pattern
	logLevel slog.Level

	// addrHeader is the header the proxy before the relay writes a
	// client's address in, and limits how much may be asked from one
	// address, by kind.
	addrHeader string
	limits     limits

	// signing is the keys tokens are signed with.
	signing relay.Signing
}

// limits is how much may be asked from one address, of each kind the
// relay has limited.
type limits struct {
	tunnel    rate.Limit
	authorize rate.Limit
	pair      rate.Limit
	token     rate.Limit
}

// defaultLimits are the limits of a relay that is told no others: what
// a person and their machine do in a pairing many times over, and no
// more than a guesser needs slowed to nothing. An agent's exchanges for
// a token have more, as the agents of a vendor come from few addresses.
func defaultLimits() limits {
	perMinute := func(n int) rate.Limit {
		return rate.Limit{
			Burst: n,
			Every: time.Minute / time.Duration(n),
		}
	}
	return limits{
		tunnel:    perMinute(10),
		authorize: perMinute(10),
		pair:      perMinute(10),
		token:     perMinute(60),
	}
}

// of returns the limit of what the relay asks about.
//
// A zero limit means it is not limited.
func (l *limits) of(what relay.Limited) rate.Limit {
	switch what.Kind {
	case relay.LimitTunnel:
		return l.tunnel
	case relay.LimitAuthorize:
		return l.authorize
	case relay.LimitPair:
		return l.pair
	case relay.LimitToken:
		return l.token
	}
	return rate.Limit{}
}

// defineFlags defines a flag for each limit, named after its kind.
func (l *limits) defineFlags(fs *flag.FlagSet) {
	const how = ", from one address: 10/m, 1/s or 30/5m"
	fs.Var(rate.LimitVar(&l.tunnel),
		relay.LimitTunnel,
		"most `count/period` of connections of tunnels"+how,
	)
	fs.Var(rate.LimitVar(&l.authorize),
		relay.LimitAuthorize,
		"most `count/period` of pairings begun at the page"+how,
	)
	fs.Var(rate.LimitVar(&l.pair),
		relay.LimitPair,
		"most `count/period` of pairing codes sent by machines"+how,
	)
	fs.Var(rate.LimitVar(&l.token),
		relay.LimitToken,
		"most `count/period` of exchanges for a token, which the agents"+
			" of a vendor make from few addresses"+how,
	)
}

func (c *command) Summary() string {
	return "Pass what agents ask on to tunnels"
}

func (c *command) Description() string {
	return "Listens for the tunnels that `ad tunnel serve --relay` dials, each" +
		" known by its key, and for the agents that reach what they" +
		" serve, each endpoint at an address of its own under /mcp," +
		" until it is stopped. An agent has a token the relay signed," +
		" with one of the keys it is started with. It speaks HTTP without" +
		" TLS: what faces the network before it, a proxy or a load" +
		" balancer, has the certificate."
}

func (c *command) DefineFlags(fs *flag.FlagSet) {
	fs.StringVar(&c.listen,
		"listen", "127.0.0.1:8080",
		"`address` to listen on",
	)
	fs.StringVar(&c.hostname,
		"hostname", "",
		"`name` the relay is reached at, as relay.example, or"+
			" relay.example:8443 where the port is not the scheme's own:"+
			" what follows https:// in --relay of `ad tunnel`, which a"+
			" tunnel's proof is of; the address listened on unless given",
	)
	c.agents = []*glob.Pattern{
		glob.MustCompile("claude.ai"),
		glob.MustCompile("chatgpt.com"),
	}
	fs.Var(
		// A host is in lower case where it is matched.
		flagvars.SliceVar(&c.agents, func(s string) (*glob.Pattern, error) {
			return glob.Compile(strings.ToLower(s))
		}),
		"agents",
		"`hosts` of the agents the relay pairs with: where they say who"+
			" they are, as chatgpt.com, or globs of such, as"+
			" *.example.com, with commas between",
	)
	c.limits = defaultLimits()
	flagutil.Subset(fs, "limit", c.limits.defineFlags)
	fs.StringVar(&c.addrHeader,
		"real-ip-header", "",
		"`header` the proxy before the relay writes a client's address"+
			" in, as X-Forwarded-For, of which the last address is taken:"+
			" what is asked too often is limited by that address. Set it"+
			" only where nothing but the proxy reaches the relay; without"+
			" it the address is the one a request came from, which behind"+
			" a proxy is the proxy's for all",
	)
	relay.DefineSigningFlags(&c.signing, fs)
	fs.Var((*levelFlag)(&c.logLevel),
		"log-level",
		"lowest `level` of logs to print on stderr: debug, info, warn or"+
			" error; off prints none",
	)
}

func (c *command) Run(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return cli.Exitf(2, "it takes no arguments")
	}
	if err := c.signing.Validate(); err != nil {
		return cli.Exitf(2,
			"%v: set ADRELAY_TOKEN_KEYS or the systemd credential"+
				" token-keys, and pass --token-signing-key",
			err,
		)
	}
	if len(c.agents) == 0 {
		return cli.Exitf(2,
			"no agent to pair with: pass --agents",
		)
	}
	agents := func(host string) bool {
		return tunnel.MatchAgentHost(c.agents, host)
	}
	ln, err := net.Listen("tcp", c.listen)
	if err != nil {
		return err
	}
	defer ln.Close()

	host := c.hostname
	if host == "" {
		host = ln.Addr().String()
	}
	// The log is a service's, which is collected and not read at a
	// terminal: a JSON object a line.
	log := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{
		Level: c.logLevel,
	}))
	r := &relay.Relay{
		Host:    host,
		Signing: &c.signing,
		Agents:  agents,
		Limiter: &rate.Limiter[relay.Limited]{
			Limit: c.limits.of,
		},
		AddrHeader: c.addrHeader,
	}
	srv := &http.Server{
		Handler: r.Handler(ctx, relay.HandlerRequest{
			Trace: relay.LoggerTrace(log),
		}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.LogAttrs(ctx, slog.LevelInfo, "listening",
		slog.String("version", releaseVersion()),
		slog.String("address", ln.Addr().String()),
		slog.String("hostname", host),
	)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		// The tunnels end with the context, and are not waited for.
		srv.Close()
	}()
	err = srv.Serve(ln)
	if ctx.Err() != nil {
		<-stopped
		return nil
	}
	return err
}

// levelFlag is --log-level: a slog level, or off, above every level.
type levelFlag slog.Level

// levelOff is above every slog level, so nothing is logged.
const levelOff = levelFlag(slog.LevelError + 8)

// String implements [flag.Value].
func (l *levelFlag) String() string {
	if *l >= levelOff {
		return "off"
	}
	return strings.ToLower(slog.Level(*l).String())
}

// Set implements [flag.Value].
func (l *levelFlag) Set(s string) error {
	switch strings.ToLower(s) {
	case "debug":
		*l = levelFlag(slog.LevelDebug)
	case "info":
		*l = levelFlag(slog.LevelInfo)
	case "warn":
		*l = levelFlag(slog.LevelWarn)
	case "error":
		*l = levelFlag(slog.LevelError)
	case "off":
		*l = levelOff
	default:
		return fmt.Errorf(
			"unexpected log level: %q",
			s,
		)
	}
	return nil
}
