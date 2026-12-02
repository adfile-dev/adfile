package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gobwas/flagutil/parse"
)

// parseCredentials sets flags from systemd credentials: each file in
// $CREDENTIALS_DIRECTORY is named exactly after the flag it fills. With
// no such directory, which is no systemd or no credentials declared,
// nothing is set.
func parseCredentials(_ context.Context, fs parse.FlagSet) error {
	dir := os.Getenv("CREDENTIALS_DIRECTORY")
	if dir == "" {
		return nil
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf(
			"credentials: %w",
			err,
		)
	}
	for _, ent := range ents {
		name := ent.Name()
		// A credential whose name was mistyped is a secret that is not
		// applied, and nobody is told: it is refused.
		if fs.Lookup(name) == nil {
			return fmt.Errorf(
				"credentials: %q is no flag",
				name,
			)
		}
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return fmt.Errorf(
				"credentials: %w",
				err,
			)
		}
		// A newline at the end is of the file, and never of a secret.
		err = fs.Set(name, strings.TrimRight(string(raw), "\n"))
		if err != nil {
			return fmt.Errorf(
				"credentials: set %q: %w",
				name, err,
			)
		}
	}
	return nil
}
