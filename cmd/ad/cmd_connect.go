package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"

	"adfile.dev/adfile/internal/google"
	"adfile.dev/adfile/internal/meta"
	"adfile.dev/adfile/internal/openai"
	"adfile.dev/adfile/internal/reddit"
	"adfile.dev/adfile/internal/ui"
	"github.com/gobwas/cli"
)

type connectCommand struct {
	config *config

	plain bool
}

func (c *connectCommand) Summary() string {
	return "Set up the credentials and save them in the configuration file"
}

func (c *connectCommand) Synopsis() string {
	return "[<options>] [google|reddit|openai|meta ...]"
}

func (c *connectCommand) Description() string {
	return description("cmd_connect.txt")
}

func (c *connectCommand) DefineFlags(fs *flag.FlagSet) {
	fs.BoolVar(&c.plain,
		"plain", false,
		"write the configuration file unencrypted, readable by anything"+
			" that runs as you",
	)
}

func (c *connectCommand) Run(ctx context.Context, args []string) error {
	cfg := c.config
	type setup struct {
		name string
		// known reports whether the platform has credentials, saved or
		// given, and run sets it up.
		known func() bool
		run   func(context.Context) error
	}
	setups := []setup{
		{
			name: google.Name,
			known: func() bool {
				return cfg.google.ClientID != ""
			},
			run: c.google,
		},
		{
			name: reddit.Name,
			known: func() bool {
				return cfg.reddit.ClientID != ""
			},
			run: c.reddit,
		},
		{
			name: openai.Name,
			known: func() bool {
				return cfg.openai.APIKey != ""
			},
			run: c.openai,
		},
		{
			name: meta.Name,
			known: func() bool {
				return cfg.meta.AccessToken != ""
			},
			run: c.meta,
		},
	}
	for _, arg := range args {
		named := slices.ContainsFunc(setups, func(s setup) bool {
			return s.name == arg
		})
		if !named {
			return cli.Exitf(2,
				"unknown platform: %q",
				arg,
			)
		}
	}
	saved, err := cfg.load(ctx)
	if err != nil {
		return err
	}
	state := "new"
	if saved {
		state = "exists"
	}
	fmt.Fprintf(cfg.stderr, "Config: %s (%s)\n\n", cfg.path, state)

	// The platforms that were named are set up; without a name, each that
	// has credentials, and each that a person says yes to. Without a
	// terminal there is nobody to say it.
	var connected []string
	for _, s := range setups {
		switch {
		case len(args) > 0:
			if !slices.Contains(args, s.name) {
				continue
			}
		case s.known():
		case cfg.term == nil:
			continue
		default:
			agreed, err := cfg.ui().Confirm(ctx, ui.ConfirmRequest{
				Question: "Set up " + titles[s.name] + "?",
				Default:  true,
			})
			if err != nil {
				return err
			}
			if !agreed {
				fmt.Fprintln(cfg.stderr)
				continue
			}
		}
		err := c.setUp(ctx, setUpRequest{
			Title: titles[s.name],
			Run:   s.run,
		})
		if err != nil {
			return err
		}
		connected = append(connected, s.name)
	}
	done := len(connected)
	if done == 0 {
		return cli.Exitf(2,
			"no platform to set up: pass --google.client-id or"+
				" --reddit.client-id, set ADFILE_OPENAI_API_KEY or"+
				" ADFILE_META_ACCESS_TOKEN, or run `ad connect` in a"+
				" terminal",
		)
	}
	how := "encrypted with your passphrase"
	switch {
	case c.plain:
		cfg.passphrase = ""
		cfg.key = nil
		how = "not encrypted"

	// A file is written to a key where one is named, and where it was
	// opened with one.
	case cfg.identity != "" || cfg.key != nil:
		err := cfg.loadKey()
		if errors.Is(err, fs.ErrNotExist) {
			return cli.Exitf(2,
				"no key file %s: make one with `age-keygen -o %s`",
				cfg.identityPath(), cfg.identityPath(),
			)
		}
		if err != nil {
			return err
		}
		how = "encrypted to the key in " + cfg.identityPath()

	default:
		if err := c.passphrase(ctx); err != nil {
			return err
		}
	}
	if err := cfg.save(); err != nil {
		return err
	}
	fmt.Fprintf(cfg.stderr, "Wrote %s, %s.\n", cfg.path, how)
	said := connectSaid{
		Platforms: connected,
		Project:   exists(cfg.file),
	}
	if cfg.file != defaultFile {
		said.Dir = filepath.Dir(cfg.file)
	}
	// A project remembers the profile it was connected in; elsewhere
	// the next command is to name it again.
	if cfg.profileGiven && !said.Project {
		said.Profile = cfg.profile
	}
	err = render(cfg.stderr, renderRequest{
		Name: "cmd_connect_done.txt",
		Data: said,
	})
	if err != nil {
		return err
	}
	return cfg.rememberProfile()
}

// connectSaid is what connect tells a person to do with the
// credentials it saved.
type connectSaid struct {
	// Platforms are the platforms that were set up, by name.
	Platforms []string

	// Project says there is a project to import into, where the
	// command ran.
	Project bool

	// Dir is the project's directory as -C named it.
	//
	// Zero means the current one.
	Dir string

	// Profile is the profile to name again, as no project remembers
	// it.
	//
	// Zero means none is to be named.
	Profile string
}

// refusedError is the error of credentials a platform did not take:
// what a person at a terminal may give again.
type refusedError struct {
	err error
}

func (e *refusedError) Error() string {
	return e.err.Error()
}

func (e *refusedError) Unwrap() error {
	return e.err
}

// setUpRequest is the setting up of one platform.
type setUpRequest struct {
	// Title is the platform's name as a person reads it.
	Title string

	// Run asks for the platform's credentials and checks them.
	Run func(context.Context) error
}

// setUp sets a platform up. Credentials the platform refuses are asked
// for again where there is a person to ask, with what was typed kept
// as each question's answer on Enter, so that one wrong value is not
// the end of the command and of what was set up before it.
func (c *connectCommand) setUp(ctx context.Context, req setUpRequest) error {
	cfg := c.config
	for {
		err := req.Run(ctx)
		var refused *refusedError
		if !errors.As(err, &refused) || cfg.term == nil || ctx.Err() != nil {
			return err
		}
		fmt.Fprintf(cfg.stderr, "  %v\n", err)
		again, err := cfg.ui().Confirm(ctx, ui.ConfirmRequest{
			Question: "  Try again?",
			Default:  true,
		})
		if err != nil {
			return err
		}
		if !again {
			return cli.Exitf(1,
				"%s is not set up, and nothing is written",
				req.Title,
			)
		}
		fmt.Fprintln(cfg.stderr)
	}
}

// google asks for the Google Ads credentials, signs in where there is no
// refresh token or a new one is wanted, and checks that Google accepts
// them.
func (c *connectCommand) google(ctx context.Context) (err error) {
	var (
		cfg = c.config
		g   = cfg.google
	)
	fmt.Fprintln(cfg.stderr, "Google Ads")
	if cfg.term != nil {
		if g.ClientID == "" {
			cfg.ui().Hint(
				"It takes an OAuth client ID of a Google Cloud project, not an API key",
				"or a service account:",
				"1. Enable the Google Ads API in the project.",
				"2. While its consent screen is in testing, add your Google account to",
				"   its test users.",
				"3. At https://console.cloud.google.com/apis/credentials choose",
				"   Create credentials > OAuth client ID > Application type: Desktop app.",
				"4. Copy its client ID and client secret here.",
				"To reach accounts other than test ones the project also needs Explorer",
				"access, applied for at",
				"https://console.cloud.google.com/google/ads-apis/overview",
			)
		}
		g.ClientID, err = c.ask(ctx, "Client ID", g.ClientID)
		if err != nil {
			return err
		}
		g.ClientSecret, err = c.askSecret(ctx, "Client secret", g.ClientSecret)
		if err != nil {
			return err
		}
	}
	if g.ClientID == "" {
		return cli.Exitf(2, "no client id: pass --google.client-id")
	}
	if g.ClientSecret == "" {
		return cli.Exitf(2, "no client secret: set ADFILE_GOOGLE_CLIENT_SECRET")
	}
	signIn := g.RefreshToken == ""
	if cfg.term != nil && !signIn {
		signIn, err = cfg.ui().Confirm(ctx, ui.ConfirmRequest{
			Question: "  Sign in to Google again?",
		})
		if err != nil {
			return err
		}
	}
	if signIn && cfg.term == nil {
		return cli.Exitf(2,
			"no refresh token: set ADFILE_GOOGLE_REFRESH_TOKEN, or run"+
				" `ad connect` in a terminal to sign in",
		)
	}
	if signIn {
		err := g.Authorize(ctx, google.AuthorizeRequest{
			Open: func(url string) error {
				fmt.Fprintf(cfg.stderr,
					"  Opening your browser to sign in to Google. If it does not open, follow:\n"+
						"  %s\n",
					url,
				)
				// The URL is on the screen, so a browser that does not
				// start stops nothing.
				_ = cfg.open(url)
				return nil
			},
		})
		if err != nil {
			return &refusedError{
				err: err,
			}
		}
		fmt.Fprintln(cfg.stderr, "  Signed in.")
	}
	fmt.Fprint(cfg.stderr, "  Checking the credentials... ")
	if err := g.Check(ctx); err != nil {
		fmt.Fprintln(cfg.stderr, "failed")
		return &refusedError{
			err: err,
		}
	}
	fmt.Fprintln(cfg.stderr, "ok")

	// The accounts are what `ad import google` then offers. Not
	// being able to list them does not make the credentials wrong.
	accounts, err := g.Accounts(ctx)
	switch {
	case err != nil:
		cfg.ui().Hint("The accounts could not be listed: " + err.Error())
	case len(accounts) == 0:
		cfg.ui().Hint("No Google Ads account is reachable with them yet.")
	default:
		fmt.Fprintln(cfg.stderr, "  Accounts you can reach:")
		printAccounts(cfg.stderr, "    ", false, accounts)
	}
	fmt.Fprintln(cfg.stderr)
	return nil
}

// defaultRedditRedirect is the redirect URL a Reddit developer application
// is asked to be registered with: one on this machine, where the sign-in
// comes back to adfile itself.
const defaultRedditRedirect = "http://localhost:8765/callback"

// reddit asks for the credentials of a Reddit Ads developer application,
// signs in where there is no refresh token or a new one is wanted, and
// checks that Reddit accepts them.
func (c *connectCommand) reddit(ctx context.Context) (err error) {
	var (
		cfg = c.config
		r   = cfg.reddit
	)
	fmt.Fprintln(cfg.stderr, "Reddit Ads")
	if cfg.term != nil {
		if r.ClientID == "" {
			cfg.ui().Hint(
				"It takes a developer application of your Reddit business, which a",
				"business admin creates:",
				"1. In Reddit Ads Manager open",
				"   Business > Developer Portal > Add Apps > Create an app.",
				"2. Set its redirect URL to "+defaultRedditRedirect+" so that the",
				"   sign-in comes back here. If Reddit does not take that URL, set any",
				"   URL of your own and give it below.",
				"3. Copy its client ID and client secret here.",
			)
		}
		r.ClientID, err = c.ask(ctx, "Client ID", r.ClientID)
		if err != nil {
			return err
		}
		r.ClientSecret, err = c.askSecret(ctx, "Client secret", r.ClientSecret)
		if err != nil {
			return err
		}
		if r.RedirectURI == "" {
			r.RedirectURI = defaultRedditRedirect
		}
		r.RedirectURI, err = c.ask(ctx, "Redirect URL", r.RedirectURI)
		if err != nil {
			return err
		}
	}
	if r.ClientID == "" {
		return cli.Exitf(2, "no client id: pass --reddit.client-id")
	}
	if r.ClientSecret == "" {
		return cli.Exitf(2, "no client secret: set ADFILE_REDDIT_CLIENT_SECRET")
	}
	signIn := r.RefreshToken == ""
	if cfg.term != nil && !signIn {
		signIn, err = cfg.ui().Confirm(ctx, ui.ConfirmRequest{
			Question: "  Sign in to Reddit again?",
		})
		if err != nil {
			return err
		}
	}
	if signIn && cfg.term == nil {
		return cli.Exitf(2,
			"no refresh token: set ADFILE_REDDIT_REFRESH_TOKEN, or run"+
				" `ad connect` in a terminal to sign in",
		)
	}
	if signIn {
		err := r.Authorize(ctx, reddit.AuthorizeRequest{
			Open: func(url string) error {
				fmt.Fprintf(cfg.stderr,
					"  Opening your browser to sign in to Reddit. If it does not open, follow:\n"+
						"  %s\n",
					url,
				)
				// The URL is on the screen, so a browser that does not
				// start stops nothing.
				_ = cfg.open(url)
				return nil
			},
			Paste: func(ctx context.Context) (string, error) {
				cfg.ui().Hint(
					"After you allow access, the browser goes to your redirect URL.",
					"Whatever page it shows, copy the address from the address bar here.",
				)
				return cfg.ui().Line(ctx, ui.LineRequest{
					Label: "  Address",
				})
			},
		})
		if err != nil {
			return &refusedError{
				err: err,
			}
		}
		fmt.Fprintln(cfg.stderr, "  Signed in.")
	}
	fmt.Fprint(cfg.stderr, "  Checking the credentials... ")
	if err := r.Check(ctx); err != nil {
		fmt.Fprintln(cfg.stderr, "failed")
		return &refusedError{
			err: err,
		}
	}
	fmt.Fprintln(cfg.stderr, "ok")

	// The accounts are what `ad import reddit` then offers. Not
	// being able to list them does not make the credentials wrong.
	accounts, err := r.Accounts(ctx)
	switch {
	case err != nil:
		cfg.ui().Hint("The ad accounts could not be listed: " + err.Error())
	case len(accounts) == 0:
		cfg.ui().Hint("No Reddit Ads ad account is reachable with them yet.")
	default:
		fmt.Fprintln(cfg.stderr, "  Ad accounts you can reach:")
		printAccounts(cfg.stderr, "    ", false, accounts)
	}
	fmt.Fprintln(cfg.stderr)
	return nil
}

// openai asks for the API key of an OpenAI Ads ad account, and checks that
// OpenAI accepts it by reading the account it is of.
func (c *connectCommand) openai(ctx context.Context) (err error) {
	var (
		cfg = c.config
		o   = cfg.openai
	)
	fmt.Fprintln(cfg.stderr, "OpenAI Ads")
	if cfg.term != nil {
		if o.APIKey == "" {
			cfg.ui().Hint(
				"It takes an Advertiser API key, which you create in OpenAI's Ads",
				"Manager, https://ads.openai.com/settings. A key is of one ad account.",
			)
		}
		o.APIKey, err = c.askSecret(ctx, "API key", o.APIKey)
		if err != nil {
			return err
		}
	}
	if o.APIKey == "" {
		return cli.Exitf(2, "no api key: set ADFILE_OPENAI_API_KEY")
	}
	fmt.Fprint(cfg.stderr, "  Checking the key... ")
	accounts, err := o.Accounts(ctx)
	if err != nil {
		fmt.Fprintln(cfg.stderr, "failed")
		return &refusedError{
			err: err,
		}
	}
	fmt.Fprintln(cfg.stderr, "ok")
	fmt.Fprintln(cfg.stderr, "  The ad account it is of:")
	printAccounts(cfg.stderr, "    ", false, accounts)
	fmt.Fprintln(cfg.stderr)
	return nil
}

// meta asks for an access token of Meta's, and checks that Meta accepts
// it by listing the ad accounts it reaches.
func (c *connectCommand) meta(ctx context.Context) (err error) {
	var (
		cfg = c.config
		m   = cfg.meta
	)
	fmt.Fprintln(cfg.stderr, "Meta Ads")
	if cfg.term != nil {
		if m.AccessToken == "" {
			cfg.ui().Hint(
				"It takes an access token of a system user, which you make in Meta's",
				"Business settings, https://business.facebook.com/settings/system-users:",
				"  1. Add a system user, and assign it the ad account, with full control.",
				"  2. Generate a token for it, of an app of the business, with the",
				"     permissions ads_management and ads_read.",
			)
		}
		m.AccessToken, err = c.askSecret(ctx, "Access token", m.AccessToken)
		if err != nil {
			return err
		}
	}
	if m.AccessToken == "" {
		return cli.Exitf(2, "no access token: set ADFILE_META_ACCESS_TOKEN")
	}
	fmt.Fprint(cfg.stderr, "  Checking the token... ")
	accounts, err := m.Accounts(ctx)
	if err != nil {
		fmt.Fprintln(cfg.stderr, "failed")
		return &refusedError{
			err: err,
		}
	}
	fmt.Fprintln(cfg.stderr, "ok")
	fmt.Fprintln(cfg.stderr, "  The ad accounts it reaches:")
	printAccounts(cfg.stderr, "    ", false, accounts)
	fmt.Fprintln(cfg.stderr)
	return nil
}

// passphrase settles the passphrase to encrypt the file with: the one that
// opened it or that the environment gave, else a new one, asked for twice.
func (c *connectCommand) passphrase(ctx context.Context) error {
	cfg := c.config
	if cfg.passphrase != "" {
		return nil
	}
	if cfg.term == nil {
		return cli.Exitf(2,
			"no passphrase: set ADFILE_PASSPHRASE, or pass --plain to"+
				" write the file unencrypted",
		)
	}
	return cfg.newPassphrase(ctx, newPassphraseRequest{
		Empty: "--plain writes the file unencrypted",
	})
}

// newPassphraseRequest is what a new passphrase is asked for with.
type newPassphraseRequest struct {
	// Empty is what a person who gave no passphrase is told to do in
	// place of that. It is optional.
	//
	// Zero means nothing is said.
	Empty string
}

// newPassphrase asks a person at the terminal for the passphrase a new
// settings file is encrypted with, twice, and keeps it.
func (c *config) newPassphrase(ctx context.Context, req newPassphraseRequest) error {
	fmt.Fprintln(c.stderr, "The file is encrypted with a passphrase, asked for when a command reads it.")
	for range passphraseAttempts {
		first, err := c.ui().Secret(ctx, ui.SecretRequest{
			Label: "New passphrase",
		})
		if err != nil {
			return err
		}
		if first == "" {
			said := "A passphrase cannot be empty"
			if req.Empty != "" {
				said += "; " + req.Empty
			}
			fmt.Fprintln(c.stderr, said+".")
			continue
		}
		second, err := c.ui().Secret(ctx, ui.SecretRequest{
			Label: "Repeat passphrase",
		})
		if err != nil {
			return err
		}
		if first != second {
			fmt.Fprintln(c.stderr, "The passphrases differ.")
			continue
		}
		c.passphrase = first
		return nil
	}
	return cli.Exitf(1, "no passphrase was set; nothing is written")
}

// ask asks for a value, showing the current one, which an empty answer
// keeps.
func (c *connectCommand) ask(ctx context.Context, label, current string) (string, error) {
	return c.config.ui().Line(ctx, ui.LineRequest{
		Label:   "  " + label,
		Default: current,
	})
}

// askSecret is ask for a secret: the current one is shown masked, and the
// answer not at all.
func (c *connectCommand) askSecret(ctx context.Context, label, current string) (string, error) {
	shown := ""
	if current != "" {
		shown = mask(current)
	}
	answer, err := c.config.ui().Secret(ctx, ui.SecretRequest{
		Label: "  " + label,
		Shown: shown,
	})
	if err != nil {
		return "", err
	}
	if answer == "" {
		return current, nil
	}
	return answer, nil
}

// mask is a secret as it may be shown: its last four characters when it is
// long enough for them to give nothing away.
func mask(secret string) string {
	const dots = "••••"
	if len(secret) < 12 {
		return dots
	}
	return dots + secret[len(secret)-4:]
}

// openBrowser shows the page at a URL in the user's browser.
func openBrowser(url string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", url).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	}
	return exec.Command("xdg-open", url).Start()
}
