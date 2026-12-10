package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"maps"
	"slices"
	"strings"

	"adfile.dev/adfile"
	"adfile.dev/adfile/internal/google"
	"adfile.dev/adfile/internal/openai"
	"adfile.dev/adfile/internal/reddit"
	"adfile.dev/adfile/internal/ui"
	"github.com/gobwas/cli"
)

// sharedIDs returns the id of each object campaigns share that a
// platform's part of the lock has, by its section and its name.
func sharedIDs(schema adfile.PlatformSchema, ids map[string]string) map[string]map[string]string {
	shared := make(map[string]map[string]string)
	for section, names := range schema.SharedIDs(ids) {
		shared[section] = make(map[string]string)
		for id, name := range names {
			shared[section][name] = id
		}
	}
	return shared
}

// refusedAbove returns the path of an object above the one at path that is
// not made, or nothing.
func refusedAbove(path string, refused map[string]bool) string {
	for {
		i := strings.LastIndexByte(path, '/')
		if i < 0 {
			return ""
		}
		path = path[:i]
		if refused[path] {
			return path
		}
	}
}

// titles is what a person calls each platform, by its name here.
var titles = map[string]string{
	google.Name: "Google Ads",
	reddit.Name: "Reddit Ads",
	openai.Name: "OpenAI Ads",
}

type applyCommand struct {
	config *config

	yes bool

	// expect is the id of the plan that is to be applied, as `ad plan`
	// said it or an agent was shown it (planID): a plan that is
	// another by now is not applied.
	//
	// Zero means whatever the plan is.
	expect string
}

// planID names a plan by what it prints: two plans that read the same
// have one id. A person or an agent is given it with a plan and gives
// it back to have that plan applied, and no other.
func planID(printed string) string {
	sum := sha256.Sum256([]byte(printed))
	return hex.EncodeToString(sum[:8])
}

// id is the plan's id: that of what it prints.
func (p *plan) id() string {
	var printed bytes.Buffer
	p.print(&printed)
	return planID(printed.String())
}

// errPlanChanged is the error of applying a plan that is not the one
// that was shown.
var errPlanChanged = errors.New(
	"the plan is not the one that id is of: the configuration or the" +
		" accounts changed since. Nothing is applied: see the plan again",
)

func (c *applyCommand) Summary() string {
	return "Make the accounts what the configuration says"
}

func (c *applyCommand) Synopsis() string {
	return "[<options>]"
}

func (c *applyCommand) Description() string {
	return description("cmd_apply.txt")
}

func (c *applyCommand) DefineFlags(fs *flag.FlagSet) {
	fs.BoolVar(&c.yes,
		"yes", false,
		"make the changes without asking",
	)
	fs.StringVar(&c.expect,
		"plan-id", "",
		"apply the plan of this `id`, as 'ad plan' said it, and nothing"+
			" where the plan is another by now",
	)
}

func (c *applyCommand) Run(ctx context.Context, args []string) error {
	if len(args) > 0 {
		return cli.Exitf(2,
			"unexpected argument: %q",
			args[0],
		)
	}
	cfg := c.config
	plan, err := cfg.plan(ctx, planRequest{
		File: c.config.file,
	})
	if err != nil {
		return err
	}
	if c.expect != "" && plan.id() != c.expect {
		return errPlanChanged
	}
	plan.print(cfg.stdout)
	if len(plan.changes) == 0 {
		return nil
	}
	if err := plan.overLimit(); err != nil {
		return err
	}
	// What each account is to have changed, and what of the plan is left.
	type batch struct {
		platform string
		account  string
		changes  []adfile.Change
	}
	var (
		batches []batch
		left    []string
		total   int
		removed int
	)
	for _, name := range slices.Sorted(maps.Keys(plan.changes)) {
		var (
			byAccount = make(map[string][]adfile.Change)

			// refused is the objects that are not made, by their paths:
			// what is under one is not made either.
			refused = make(map[string]bool)
		)
		for _, change := range plan.changes[name] {
			// What goes with an object above it is counted, as the plan
			// counts it, and takes no request of its own.
			if change.Implied {
				total++
				removed++
				continue
			}
			if above := refusedAbove(change.Path, refused); above != "" {
				refused[change.Path] = true
				left = append(left, fmt.Sprintf(
					"%s %s: it is under %s, which is not created",
					change.Kind, change.Path, above,
				))
				continue
			}
			// What is read-only the plan has said, and no platform is
			// asked for it.
			change, ok := change.Writable()
			if !ok {
				continue
			}
			narrowed, ok, rest := plan.platforms[name].Narrow(change)
			if len(rest) > 0 {
				left = append(left, fmt.Sprintf(
					"%s %s: %s",
					change.Kind, change.Name(), strings.Join(rest, "; "),
				))
			}
			if !ok {
				refused[change.Path] = change.Action == adfile.ActionCreate
				continue
			}
			byAccount[change.Account] = append(byAccount[change.Account], narrowed)
			total++
			if change.Action == adfile.ActionRemove {
				removed++
			}
		}
		for _, account := range slices.Sorted(maps.Keys(byAccount)) {
			batches = append(batches, batch{
				platform: name,
				account:  account,
				changes:  byAccount[account],
			})
		}
	}
	if len(left) > 0 {
		fmt.Fprintln(cfg.stderr, "\nNot applied by this version of adfile:")
		for _, line := range left {
			fmt.Fprintf(cfg.stderr, "  %s\n", line)
		}
	}
	if total == 0 {
		fmt.Fprintln(cfg.stderr, "\nNothing to apply.")
		return nil
	}
	fmt.Fprintln(cfg.stderr)
	// What a removal does is said before it is agreed to.
	them := "them"
	if removed == 1 {
		them = "it"
	}
	if removed > 0 {
		fmt.Fprintf(cfg.stderr,
			"%s taken out of the configuration will be removed for good, with what is under %s. This cannot be undone:"+
				" to stop one and keep it, leave it in the configuration with `paused: true`.\n\n",
			count(removed, "object"), them,
		)
	}
	if !c.yes {
		if cfg.term == nil {
			return cli.Exitf(2, "nothing is applied: pass --yes to apply without being asked")
		}
		// What cannot be undone takes more than a key pressed out of
		// habit: the word for it, typed.
		confirm := ui.ConfirmRequest{
			Question: fmt.Sprintf("Apply %s to the accounts?", count(total, "change")),
		}
		if removed > 0 {
			confirm.Phrase = "delete"
		}
		agreed, err := cfg.ui().Confirm(ctx, confirm)
		if err != nil {
			return err
		}
		if !agreed {
			fmt.Fprintln(cfg.stderr, "Nothing is applied.")
			return nil
		}
	}
	// Every account's changes are checked before any account's are made.
	for _, validate := range []bool{true, false} {
		for _, b := range batches {
			verb := "Applying to"
			if validate {
				verb = "Checking"
			}
			fmt.Fprintf(cfg.stderr, "%s account %q on %s... ", verb, b.account, titles[b.platform])
			res, err := plan.platforms[b.platform].Apply(ctx, adfile.ApplyRequest{
				Account:      b.account,
				Settings:     plan.project.config.Accounts[b.account].Platforms[b.platform],
				Changes:      b.changes,
				Assets:       plan.project.applyAssets(b.platform),
				Shared:       sharedIDs(plan.schemas[b.platform], plan.project.lock[b.platform]),
				ValidateOnly: validate,
			})
			if err != nil {
				fmt.Fprintln(cfg.stderr, "failed")
			} else {
				fmt.Fprintln(cfg.stderr, "ok")
			}
			if validate {
				if err != nil {
					return err
				}
				continue
			}
			// The lock follows what an account has had done at once: the
			// next account may fail, and this one is changed all the same.
			// What was created is kept, also what a platform made before
			// a change of it failed, and what was taken out is forgotten,
			// with what is under it.
			lock := plan.project.lock
			if lock[b.platform] == nil {
				lock[b.platform] = make(map[string]string)
			}
			changed := len(res.IDs) > 0
			maps.Copy(lock[b.platform], res.IDs)
			for _, id := range slices.Sorted(maps.Keys(res.Assets)) {
				if adfile.KeepAsset(lock[b.platform], res.Assets[id], id) {
					changed = true
				}
			}
			for _, change := range b.changes {
				// With an error, what was removed before it is forgotten
				// all the same: the platform no longer has it.
				if change.Action != adfile.ActionRemove || err != nil && !slices.Contains(res.Removed, change.Path) {
					continue
				}
				// The object is forgotten under every path the lock has
				// it by: a name it had once goes with the one it has.
				gone := []string{change.Path}
				for path, id := range lock[b.platform] {
					same := strings.Count(path, "/") == strings.Count(change.Path, "/") &&
						strings.HasPrefix(path, "@") == change.Shared()
					if id == change.ID && same {
						gone = append(gone, path)
					}
				}
				for path := range lock[b.platform] {
					for _, g := range gone {
						if path == g || strings.HasPrefix(path, g+"/") {
							delete(lock[b.platform], path)
							changed = true
						}
					}
				}
			}
			if changed {
				if werr := plan.project.writeLock(); werr != nil {
					return errors.Join(err, fmt.Errorf(
						"%s: the account was changed, but the lock file was not: %w",
						lockPath(c.config.file), werr,
					))
				}
			}
			if err != nil {
				return err
			}
		}
	}
	// What was created without a word about being paused is paused.
	for _, b := range batches {
		for _, change := range b.changes {
			_, written := change.Block["paused"]
			if change.Action != adfile.ActionCreate || written || change.Shared() {
				continue
			}
			fmt.Fprintf(cfg.stderr,
				"Created paused: %s %s. Write `paused: false` on it to let it run.\n",
				change.Kind, change.Path,
			)
		}
	}
	fmt.Fprintf(cfg.stderr,
		"Applied %s. `ad plan` shows what is left.\n",
		count(total, "change"),
	)
	return nil
}
