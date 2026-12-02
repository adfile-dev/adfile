package main

import (
	"context"
	"flag"

	"adfile.dev/adfile"
	"adfile.dev/adfile/internal/openai"
	"github.com/gobwas/cli"
)

type importOpenAICommand struct {
	config *config

	importTarget

	account string
}

func (c *importOpenAICommand) Summary() string {
	return "Write an OpenAI Ads account's campaigns as configuration"
}

func (c *importOpenAICommand) Synopsis() string {
	return "[<options>]"
}

func (c *importOpenAICommand) Description() string {
	return description("cmd_import_openai.txt")
}

func (c *importOpenAICommand) DefineFlags(fs *flag.FlagSet) {
	c.defineFlags(fs, openai.Name)
	fs.StringVar(&c.account,
		"account", "",
		"`name` to give the account in the configuration; without it the"+
			" account is named after its name in OpenAI's Ads Manager",
	)
}

func (c *importOpenAICommand) Run(ctx context.Context, args []string) error {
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
	if err := c.config.ready(ctx, openai.Name); err != nil {
		return err
	}
	platform := c.config.openai
	account, err := c.config.chooseAccount(ctx, "OpenAI Ads accounts", "", platform)
	if err != nil {
		return err
	}
	// name is what the account is called in the configuration: as asked,
	// or after its name in the Ads Manager, or after the platform.
	name := c.account
	if name == "" && account.Name != "" {
		name = adfile.Slug(account.Name)
	}
	if name == "" {
		name = openai.Name
	}
	_, schemas := c.config.platforms()
	return importAccount(ctx, importRequest{
		stderr:       c.config.stderr,
		importTarget: c.importTarget,
		schemas:      schemas,
		name:         openai.Name,
		platform:     platform,
		account:      name,
		settings:     account.Settings,
	})
}
