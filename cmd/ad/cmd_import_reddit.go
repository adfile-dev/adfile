package main

import (
	"context"
	"flag"

	"adfile.dev/adfile"
	"adfile.dev/adfile/internal/reddit"
	"github.com/gobwas/cli"
)

type importRedditCommand struct {
	config *config

	importTarget

	account     string
	adAccountID string
}

func (c *importRedditCommand) Summary() string {
	return "Write a Reddit Ads account's campaigns as configuration"
}

func (c *importRedditCommand) Synopsis() string {
	return "[--ad-account-id <id>] [<options>]"
}

func (c *importRedditCommand) Description() string {
	return description("cmd_import_reddit.txt")
}

func (c *importRedditCommand) DefineFlags(fs *flag.FlagSet) {
	c.defineFlags(fs, reddit.Name)
	fs.StringVar(&c.adAccountID,
		"ad-account-id", "",
		"the ad account's `id`; without it the ad accounts are listed to"+
			" pick from",
	)
	fs.StringVar(&c.account,
		"account", "",
		"`name` to give the account in the configuration; without it the"+
			" account is named after its name in Reddit Ads",
	)
}

func (c *importRedditCommand) Run(ctx context.Context, args []string) error {
	if len(args) > 0 {
		return cli.Exitf(2,
			"unexpected argument: %q",
			args[0],
		)
	}
	c.importTarget.file = c.config.file
	if err := c.check(); err != nil {
		return err
	}
	if err := c.config.ready(ctx, reddit.Name); err != nil {
		return err
	}
	platform := c.config.reddit
	var (
		settings adfile.Block
		// name is what the account is called in the configuration: as
		// asked, or after its name in Reddit Ads, or after the platform.
		name = c.account
	)
	if c.adAccountID == "" {
		account, err := c.config.chooseAccount(ctx, "Reddit Ads accounts", "--ad-account-id", platform)
		if err != nil {
			return err
		}
		settings = account.Settings
		if name == "" && account.Name != "" {
			name = adfile.Slug(account.Name)
		}
	} else {
		settings = adfile.Block{
			"ad_account_id": c.adAccountID,
		}
	}
	if name == "" {
		name = reddit.Name
	}
	_, schemas := c.config.platforms()
	return importAccount(ctx, importRequest{
		stderr:       c.config.stderr,
		importTarget: c.importTarget,
		schemas:      schemas,
		name:         reddit.Name,
		platform:     platform,
		account:      name,
		settings:     settings,
	})
}
