package main

import (
	"context"
	"flag"

	"adfile.dev/adfile"
	"adfile.dev/adfile/internal/meta"
	"github.com/gobwas/cli"
)

type importMetaCommand struct {
	config *config

	importTarget

	adAccountID string
	account     string
}

func (c *importMetaCommand) Summary() string {
	return "Write a Meta Ads account's campaigns as configuration"
}

func (c *importMetaCommand) Synopsis() string {
	return "[<options>]"
}

func (c *importMetaCommand) Description() string {
	return description("cmd_import_meta.txt")
}

func (c *importMetaCommand) DefineFlags(fs *flag.FlagSet) {
	c.defineFlags(fs, meta.Name)
	fs.StringVar(&c.adAccountID,
		"ad-account-id", "",
		"the ad account's `id`, act_ and its number; without it the ad"+
			" accounts are listed to pick from",
	)
	fs.StringVar(&c.account,
		"account", "",
		"`name` to give the account in the configuration; without it the"+
			" account is named after its name in Meta's Ads Manager",
	)
}

func (c *importMetaCommand) Run(ctx context.Context, args []string) error {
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
	if err := c.config.ready(ctx, meta.Name); err != nil {
		return err
	}
	platform := c.config.meta
	var (
		settings adfile.Block
		// name is what the account is called in the configuration: as
		// asked, or after its name in Ads Manager, or after the platform.
		name = c.account
	)
	if c.adAccountID == "" {
		account, err := c.config.chooseAccount(ctx, "Meta Ads accounts", "--ad-account-id", platform)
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
		name = meta.Name
	}
	_, schemas := c.config.platforms()
	return importAccount(ctx, importRequest{
		stderr:       c.config.stderr,
		importTarget: c.importTarget,
		schemas:      schemas,
		name:         meta.Name,
		platform:     platform,
		account:      name,
		settings:     settings,
	})
}
