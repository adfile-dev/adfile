package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"adfile.dev/adfile"
	"adfile.dev/adfile/internal/color"
	"adfile.dev/adfile/internal/ui"
	"github.com/gobwas/cli"
)

// chooseAccount lists the accounts a platform's credentials reach under a
// title and returns the one to work with: the only one that can be read, or
// the one a person picks by its number. flag is the option that names an
// account where there is nobody to pick one.
func (c *config) chooseAccount(ctx context.Context, title, flag string, platform adfile.Platform) (none adfile.PlatformAccount, err error) {
	accounts, err := platform.Accounts(ctx)
	if err != nil {
		return none, err
	}
	var readable []adfile.PlatformAccount
	for _, a := range accounts {
		if a.Problem == "" {
			readable = append(readable, a)
		}
	}
	fmt.Fprintln(c.stderr, title)
	printAccounts(c.stderr, "  ", len(readable) > 1, accounts)

	switch {
	case len(readable) == 0:
		return none, cli.Exitf(1, "no account can be read with these credentials")
	case len(readable) == 1:
		return readable[0], nil
	case c.term == nil:
		return none, cli.Exitf(2, "no account: pass %s", flag)
	}
	n, err := c.ui().Select(ctx, ui.SelectRequest{
		Label: "Account",
		Count: len(readable),
	})
	if errors.Is(err, ui.ErrNoAnswer) {
		return none, cli.Exitf(2, "no account was chosen: pass %s", flag)
	}
	if err != nil {
		return none, err
	}
	return readable[n], nil
}

// printAccounts lists accounts one per line, indented. With numbered, each
// account that can be read has the number to choose it by in front.
func printAccounts(w io.Writer, indent string, numbered bool, accounts []adfile.PlatformAccount) {
	n := 0
	for _, a := range accounts {
		if a.Problem != "" {
			pad := ""
			if numbered {
				pad = "   "
			}
			color.Fprintf(w, color.Grey, "%s%s%s cannot be read: %s\n", indent, pad, a.ID, a.Problem)
			continue
		}
		n++
		line := a.ID
		if a.Name != "" {
			line = fmt.Sprintf("%s (%s)", a.Name, a.ID)
		}
		if a.Via != "" {
			line += ", through " + a.Via
		}
		if numbered {
			line = fmt.Sprintf("%d) %s", n, line)
		}
		fmt.Fprintf(w, "%s%s\n", indent, line)
	}
}
