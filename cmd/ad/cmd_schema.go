package main

import (
	"context"
	"encoding/json"
	"flag"

	"adfile.dev/adfile"
	"adfile.dev/adfile/internal/flagvars"
	"adfile.dev/adfile/internal/yaml"
	"github.com/gobwas/cli"
)

type schemaCommand struct {
	config *config

	platforms []string
	path      string
	compact   bool
}

func (c *schemaCommand) Summary() string {
	return "Print the JSON Schema of the configuration"
}

func (c *schemaCommand) Synopsis() string {
	return "[<options>]"
}

func (c *schemaCommand) Description() string {
	return description("cmd_schema.txt")
}

func (c *schemaCommand) DefineFlags(fs *flag.FlagSet) {
	conv := func(s string) (string, error) {
		return s, nil
	}
	fs.Var(flagvars.SliceVar(&c.platforms, conv),
		"platform",
		"`platforms` whose blocks the schema has, and no other: google,"+
			" reddit, openai or meta, with commas between. Every platform,"+
			" unless given",
	)
	fs.StringVar(&c.path,
		"path", "",
		"`path` of a value in a configuration file, whose schema is"+
			" printed and no other: a dot before a field and brackets"+
			" after a list, as an error of the file is written, with"+
			" any name where a campaign's or the like goes:"+
			" campaigns.x.google.keywords[].match. The whole file,"+
			" unless given",
	)
	fs.BoolVar(&c.compact,
		"compact", false,
		"print the schema on one line instead of indented",
	)
}

func (c *schemaCommand) Run(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return cli.Exitf(2, "it takes no arguments")
	}
	cfg := c.config
	platforms, err := cfg.pick(c.platforms)
	if err != nil {
		return err
	}
	schemas := make(map[string]adfile.PlatformSchema, len(platforms))
	for name, p := range platforms {
		schemas[name] = p.Schema()
	}
	schema := yaml.JSONSchema(schemas)
	if c.path != "" {
		schema, err = yaml.JSONSchemaAt(schema, c.path)
		if err != nil {
			return cli.Exitf(2,
				"--path: %v",
				err,
			)
		}
	}
	enc := json.NewEncoder(cfg.stdout)
	enc.SetEscapeHTML(false)
	if !c.compact {
		enc.SetIndent("", "  ")
	}
	return enc.Encode(schema)
}
