package main

import (
	"context"
	"flag"
	"fmt"
	"maps"
	"slices"
	"sync"

	"adfile.dev/adfile"
	"adfile.dev/adfile/internal/format"
	"github.com/gobwas/cli"
)

type accountsCommand struct {
	config *config

	platforms []string

	output output[accountOutput]
}

// accountOutput is a row of accounts as it is printed: an account that
// the credentials of a platform reach.
type accountOutput struct {
	Platform string `json:"platform"`

	// ID is the account's id as the platform shows it, and Name its
	// name there.
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`

	// Via is the name of the account this one is reached through.
	Via string `json:"via,omitempty"`

	// Account is the account's name in the configuration, where the
	// configuration has it.
	Account string `json:"account,omitempty"`

	// Problem is why the account cannot be read.
	Problem string `json:"problem,omitempty"`
}

// accountColumns is what a table shows of an account.
var accountColumns = must(format.ColumnsFor[accountOutput](
	"platform", "id", "name", "via", "account", "problem",
))

func newAccountsCommand(config *config) *accountsCommand {
	return &accountsCommand{
		config: config,
		output: makeOutput("table", accountColumns),
	}
}

func (c *accountsCommand) Summary() string {
	return "List the accounts the credentials reach"
}

func (c *accountsCommand) Synopsis() string {
	return "[<options>]"
}

func (c *accountsCommand) Description() string {
	return description("cmd_accounts.txt")
}

func (c *accountsCommand) DefineFlags(fs *flag.FlagSet) {
	definePlatformFlag(&c.platforms, fs)
	c.output.defineFlags(fs)
}

func (c *accountsCommand) Run(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return cli.Exitf(2, "it takes no arguments")
	}
	cfg := c.config
	enc, err := c.output.encoderTo(cfg.stdout)
	if err != nil {
		return err
	}
	_, schemas := cfg.platforms()
	platforms, err := cfg.pick(c.platforms)
	if err != nil {
		return err
	}
	// The accounts are the credentials' and not the project's: they are
	// listed where there is no configuration too, and then none has a
	// name in one.
	var named map[string]adfile.Account
	files, err := configFiles(cfg.file)
	if err != nil {
		return err
	}
	if len(files) > 0 {
		p, err := readProject(cfg.file, schemas)
		if err != nil {
			return err
		}
		named = p.config.Accounts
	}
	if _, err := cfg.load(ctx); err != nil {
		return err
	}
	// asked is a platform that has credentials, and what it answered.
	type asked struct {
		platform string

		accounts []adfile.PlatformAccount
		err      error
	}
	var all []*asked
	for _, name := range slices.Sorted(maps.Keys(platforms)) {
		// A platform nobody connected is said to be so, with how it is
		// connected, and is no failure: the others are listed.
		if err := cfg.ready(ctx, name); err != nil {
			fmt.Fprintf(cfg.stderr, "Not connected: %v\n", err)
			continue
		}
		all = append(all, &asked{
			platform: name,
		})
	}
	// Every platform is asked at once: none waits for another.
	var wg sync.WaitGroup
	for _, a := range all {
		wg.Go(func() {
			a.accounts, a.err = platforms[a.platform].Accounts(ctx)
		})
	}
	wg.Wait()

	var failed error
	for _, a := range all {
		if a.err != nil {
			fmt.Fprintf(cfg.stderr,
				"%s: %v\n",
				titles[a.platform], a.err,
			)
			failed = a.err
			continue
		}
		schema := schemas[a.platform].Account
		for _, account := range a.accounts {
			row := accountOutput{
				Platform: a.platform,
				ID:       account.ID,
				Name:     account.Name,
				Via:      account.Via,
				Problem:  account.Problem,
			}
			for _, name := range slices.Sorted(maps.Keys(named)) {
				block, has := named[name].Platforms[a.platform]
				if has && account.Settings != nil && adfile.Same(&schema, block, account.Settings) {
					row.Account = name
					break
				}
			}
			if err := enc.Encode(row); err != nil {
				return err
			}
		}
	}
	if err := enc.Flush(); err != nil {
		return err
	}
	if failed != nil {
		return cli.Exitf(1, "not every platform was read")
	}
	return nil
}
