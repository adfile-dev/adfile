package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"adfile.dev/adfile"
	"adfile.dev/adfile/internal/google"
	"adfile.dev/adfile/internal/meta"
	"adfile.dev/adfile/internal/openai"
	"adfile.dev/adfile/internal/reddit"
	"adfile.dev/adfile/internal/yaml"
	"github.com/gobwas/cli"
)

type importGoogleCommand struct {
	config *config

	importTarget

	account         string
	customerID      string
	loginCustomerID string
}

func (c *importGoogleCommand) Summary() string {
	return "Write a Google Ads account's campaigns as configuration"
}

func (c *importGoogleCommand) Synopsis() string {
	return "[--customer-id <id>] [<options>]"
}

func (c *importGoogleCommand) Description() string {
	return description("cmd_import.txt")
}

func (c *importGoogleCommand) DefineFlags(fs *flag.FlagSet) {
	c.defineFlags(fs, google.Name)
	fs.StringVar(&c.customerID,
		"customer-id", "",
		"the account's customer `id`, with or without hyphens; without it"+
			" the accounts are listed to pick from",
	)
	fs.StringVar(&c.loginCustomerID,
		"login-customer-id", "",
		"customer `id` of the manager account to reach the account through",
	)
	fs.StringVar(&c.account,
		"account", "",
		"`name` to give the account in the configuration; without it the"+
			" account is named after its name in Google Ads",
	)
}

func (c *importGoogleCommand) Run(ctx context.Context, args []string) error {
	if len(args) > 0 {
		return cli.Exitf(2,
			"unexpected argument: %q",
			args[0],
		)
	}
	if c.customerID == "" && c.loginCustomerID != "" {
		return cli.Exitf(2, "no account: pass --customer-id with --login-customer-id")
	}
	c.importTarget.file = c.config.file
	if err := c.check(); err != nil {
		return err
	}
	if err := c.config.ready(ctx, google.Name); err != nil {
		return err
	}
	platform := c.config.google
	var (
		settings adfile.Block
		// name is what the account is called in the configuration: as
		// asked, or after its name in Google Ads, or after the platform.
		name = c.account
	)
	if c.customerID == "" {
		account, err := c.config.chooseAccount(ctx, "Google Ads accounts", "--customer-id", platform)
		if err != nil {
			return err
		}
		settings = account.Settings
		if name == "" && account.Name != "" {
			name = adfile.Slug(account.Name)
		}
	} else {
		// The API takes an id without the hyphens the Google Ads UI shows
		// it with.
		settings = adfile.Block{
			"customer_id": strings.ReplaceAll(c.customerID, "-", ""),
		}
		if c.loginCustomerID != "" {
			settings["login_customer_id"] = strings.ReplaceAll(c.loginCustomerID, "-", "")
		}
	}
	if name == "" {
		name = google.Name
	}
	_, schemas := c.config.platforms()
	return importAccount(ctx, importRequest{
		stderr:       c.config.stderr,
		importTarget: c.importTarget,
		schemas:      schemas,
		name:         google.Name,
		platform:     platform,
		account:      name,
		settings:     settings,
	})
}

// ready reads the configuration file and reports whether a platform has
// the credentials a request takes.
func (c *config) ready(ctx context.Context, platform string) error {
	if _, err := c.load(ctx); err != nil {
		return err
	}
	var has bool
	switch platform {
	case google.Name:
		g := c.google
		has = g.ClientID != "" && g.ClientSecret != "" && g.RefreshToken != ""
	case reddit.Name:
		r := c.reddit
		has = r.ClientID != "" && r.ClientSecret != "" && r.RefreshToken != ""
	case openai.Name:
		// A key is all that OpenAI takes.
		if c.openai.APIKey == "" {
			return cli.Exitf(2,
				"no %s credentials: run `ad connect openai`, or set"+
					" ADFILE_OPENAI_API_KEY",
				titles[platform],
			)
		}
		return nil
	case meta.Name:
		// A token is all that Meta takes.
		if c.meta.AccessToken == "" {
			return cli.Exitf(2,
				"no %s credentials: run `ad connect meta`, or set"+
					" ADFILE_META_ACCESS_TOKEN",
				titles[platform],
			)
		}
		return nil
	}
	if !has {
		upper := strings.ToUpper(platform)
		return cli.Exitf(2,
			"no %s credentials: run `ad connect`, or pass"+
				" --%s.client-id and set ADFILE_%s_CLIENT_SECRET"+
				" and ADFILE_%s_REFRESH_TOKEN",
			titles[platform], platform, upper, upper,
		)
	}
	return nil
}

// importTarget is where an import writes, as its flags say.
type importTarget struct {
	// file is the configuration file, which the import does not write:
	// it writes a file of its own in the drop-in directory, named into,
	// and adds to the lock file. assets is the directory the account's
	// assets are written under as files, relative to the configuration
	// file's, and overwrite says that a file that is there may be
	// replaced.
	file      string
	into      string
	assets    string
	overwrite bool

	// campaigns is the campaigns to import, each by its name in the
	// account or a glob of names. It is optional.
	//
	// Zero means every campaign of the account.
	campaigns patterns
}

// patterns is a flag that may be given several times, each a name or a
// glob of names.
type patterns []string

// String implements [flag.Value].
func (p *patterns) String() string {
	return strings.Join(*p, ", ")
}

// Set implements [flag.Value].
func (p *patterns) Set(s string) error {
	if _, err := matchName(s, ""); err != nil {
		return fmt.Errorf(
			"%q is not a name or a glob of names: %w",
			s, err,
		)
	}
	*p = append(*p, s)
	return nil
}

// matchName reports whether a name is the pattern's, a glob as the
// shell has them, in which a slash is a character as any: a name is no
// path.
func matchName(pattern, name string) (bool, error) {
	plain := strings.NewReplacer("/", "\x00")
	return path.Match(plain.Replace(pattern), plain.Replace(name))
}

// pick leaves in a tree the campaigns the patterns name, and returns how
// many it took out. A pattern that is no campaign's is an error that
// says what the account has.
func (p patterns) pick(tree *adfile.Tree) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	var (
		kept []adfile.TreeCampaign
		used = make([]bool, len(p))
	)
	for _, c := range tree.Campaigns {
		var keep bool
		for i, pattern := range p {
			// A pattern was checked where it was given.
			if ok, _ := matchName(pattern, c.Name); ok {
				keep, used[i] = true, true
			}
		}
		if keep {
			kept = append(kept, c)
		}
	}
	for i, pattern := range p {
		if used[i] {
			continue
		}
		if len(tree.Campaigns) == 0 {
			return 0, cli.Exitf(1,
				"--campaign: no campaign matches %q: the account has none",
				pattern,
			)
		}
		names := make([]string, len(tree.Campaigns))
		for i, c := range tree.Campaigns {
			names[i] = fmt.Sprintf("%q", c.Name)
		}
		slices.Sort(names)
		return 0, cli.Exitf(1,
			"--campaign: no campaign matches %q: the account has %s",
			pattern, strings.Join(names, ", "),
		)
	}
	out := len(tree.Campaigns) - len(kept)
	tree.Campaigns = kept
	return out, nil
}

// defineFlags defines the flags of a platform's import that say where it
// writes.
func (t *importTarget) defineFlags(fs *flag.FlagSet, platform string) {
	fs.StringVar(&t.into,
		"into", platform,
		"`name` of the file to write, in the directory of files that are"+
			" read with the configuration file, without its .yaml",
	)
	fs.BoolVar(&t.overwrite,
		"overwrite", false,
		"replace the file and the files of the assets where they exist,"+
			" and what the lock file has of the file's campaigns",
	)
	fs.StringVar(&t.assets,
		"assets", "assets",
		"`directory` to write the account's images to as files, relative"+
			" to the configuration file's",
	)
	fs.Var(&t.campaigns,
		"campaign",
		"`name` of a campaign to import, as the account has it, or a glob"+
			" of names; may be given several times; every campaign unless given",
	)
}

// path is the file the import writes.
func (t *importTarget) path() string {
	return filepath.Join(dropInDir(t.file), t.into+".yaml")
}

// check reports whether the import has where to write, before anything is
// asked or fetched for a result that has nowhere to go.
func (t *importTarget) check() error {
	if t.into == "" || t.into != filepath.Base(t.into) {
		return cli.Exitf(2,
			"--into is a file's name and no path: %q",
			t.into,
		)
	}
	if !t.overwrite && exists(t.path()) {
		return cli.Exitf(1,
			"%s exists: pass --overwrite to replace it, or --into to"+
				" write another file beside it",
			t.path(),
		)
	}
	return nil
}

// importRequest describes an account to import and where to write it.
type importRequest struct {
	stderr io.Writer

	importTarget

	// schemas is the schema of every platform, by which the other files
	// of the configuration are read.
	schemas map[string]adfile.PlatformSchema

	// name is the platform's.
	name     string
	platform adfile.Platform

	// account is the account's name in the configuration, and settings its
	// block on the platform.
	account  string
	settings adfile.Block
}

// unique returns name where it is free, and else the name with the
// platform's after it, and a number after that where it takes one.
func unique(name, platform string, taken func(name string) bool) string {
	if !taken(name) {
		return name
	}
	base := name + "-" + platform
	name = base
	for n := 2; taken(name); n++ {
		name = fmt.Sprintf("%s-%d", base, n)
	}
	return name
}

// commonName names what has several names, each of words with dashes
// between: by the words they all end with, or else all begin with, or else
// by the first of them. An image that "builders-focus" and "keywords-focus"
// show is "focus".
func commonName(names []string) string {
	words := strings.Split(names[0], "-")
	var (
		head = len(words)
		tail = len(words)
	)
	for _, name := range names[1:] {
		other := strings.Split(name, "-")
		n := 0
		for n < head && n < len(other) && other[n] == words[n] {
			n++
		}
		head = n
		n = 0
		for n < tail && n < len(other) && other[len(other)-1-n] == words[len(words)-1-n] {
			n++
		}
		tail = n
	}
	switch {
	case tail > 0:
		return strings.Join(words[len(words)-tail:], "-")
	case head > 0:
		return strings.Join(words[:head], "-")
	}
	return names[0]
}

// importAccount reads an account's campaigns, folds them into a
// configuration and writes it as a file of its own beside what the
// configuration has in other files, adds its ids to the lock, and says on
// stderr what it wrote and what it left out.
//
// A name that another file has is not taken again: what is imported under
// it has the platform's name after its own.
func importAccount(ctx context.Context, req importRequest) error {
	target := req.path()
	// An account is read into a project, which `ad init` starts.
	if !exists(req.file) {
		return noProject(req.file)
	}
	// What the configuration has in its other files, whose names are
	// taken.
	read, err := configFiles(req.file)
	if err != nil {
		return err
	}
	read = slices.DeleteFunc(read, func(file string) bool {
		return file == target
	})
	others := project{
		file:    req.file,
		schemas: req.schemas,
	}
	if err := others.readConfig(read); err != nil {
		return err
	}
	taken := func(section string) func(name string) bool {
		return func(name string) bool {
			_, has := others.origin[section+"."+name]
			return has
		}
	}
	var renamed []string
	rename := func(kind, section, from, to string) {
		renamed = append(renamed, fmt.Sprintf(
			"%s %q is %q here: %s has one of that name",
			kind, from, to, others.where(section, from),
		))
	}
	if name := unique(req.account, req.name, taken("accounts")); name != req.account {
		rename("account", "accounts", req.account, name)
		req.account = name
	}
	res, err := req.platform.Import(ctx, adfile.ImportRequest{
		Account:  req.account,
		Settings: req.settings,
		Download: true,
	})
	if err != nil {
		return err
	}
	schema := req.platform.Schema()
	// The campaigns that were asked for, and of the assets those that
	// they name.
	leftOut, err := req.campaigns.pick(&res.Tree)
	if err != nil {
		return err
	}
	if leftOut > 0 {
		used := make(map[string]bool)
		res.Tree.MapAssets(req.name, schema, func(id string) string {
			used[id] = true
			return id
		})
		res.Assets = slices.DeleteFunc(res.Assets, func(a adfile.ImportedAsset) bool {
			return !used[a.ID]
		})
		// And of what campaigns share, what these do.
		shared := make(map[[2]string]bool)
		res.Tree.MapRefs(req.name, schema, func(section, id string) string {
			shared[[2]string{section, id}] = true
			return id
		})
		res.Tree.Shared = slices.DeleteFunc(res.Tree.Shared, func(s adfile.TreeShared) bool {
			return !shared[[2]string{s.Section, s.ID}]
		})
	}
	res.Tree.NameShared(req.name, schema, func(section, name string) string {
		to := unique(name, req.name, taken(section))
		if to != name {
			rename(schema.SharedOf(section).Kind, section, name, to)
		}
		return to
	})
	// A file that an asset of another file is, is not one to write over.
	otherFiles := make(map[string]bool)
	for _, a := range others.config.Assets {
		otherFiles[path.Clean(a.File)] = true
	}
	// Every asset of the account becomes a file and an asset of the
	// configuration, named after its name in the account, and the tree
	// names it so from here on. What the account has more than once, the
	// same content under several ids, is one asset, which the lock keeps
	// every id of.
	type copies struct {
		adfile.ImportedAsset
		names []string
		ids   []string
	}
	var (
		assets   = make(map[string]adfile.Asset)
		assetIDs = make(map[string]string)
		named    = make(map[string]string)
		files    = make(map[string][]byte)

		distinct  []*copies
		byContent = make(map[string]*copies)
	)
	for _, a := range res.Assets {
		name := adfile.Slug("image-" + a.ID)
		if a.Name != "" {
			name = adfile.Slug(a.Name)
		}
		// Content that was not read is no other asset's.
		content := a.ID
		if len(a.Data) > 0 {
			content = adfile.AssetRef("", a.Data)
		}
		c, has := byContent[content]
		if !has {
			c = &copies{
				ImportedAsset: a,
			}
			byContent[content] = c
			distinct = append(distinct, c)
		}
		c.names = append(c.names, name)
		c.ids = append(c.ids, a.ID)
	}
	for _, a := range distinct {
		base := commonName(a.names)
		fileOf := func(name string) string {
			return path.Join(filepath.ToSlash(req.assets), name+a.Ext)
		}
		if taken("assets")(base) {
			to := unique(base, req.name, taken("assets"))
			rename("asset", "assets", base, to)
			base = to
		}
		name := base
		for n := 2; ; n++ {
			_, has := assets[name]
			if !has && !taken("assets")(name) && !otherFiles[fileOf(name)] {
				break
			}
			name = fmt.Sprintf("%s-%d", base, n)
		}
		file := fileOf(name)
		assets[name] = adfile.Asset{
			File: file,
		}
		files[file] = a.Data
		ref := adfile.AssetRef(name, a.Data)
		for i, id := range a.ids {
			named[id] = name
			if i == 0 {
				assetIDs[adfile.AssetPath(ref)] = id
				continue
			}
			assetIDs[adfile.AssetCopyPath(ref, i+1)] = id
		}
	}
	res.Tree.MapAssets(req.name, schema, func(id string) string {
		if name, has := named[id]; has {
			return name
		}
		return id
	})
	// An ad's UTM parameters are written as its utm, and not where the
	// platform has them.
	for i := range res.Tree.Campaigns {
		for j := range res.Tree.Campaigns[i].Groups {
			ads := res.Tree.Campaigns[i].Groups[j].Ads
			for k := range ads {
				ads[k].Ad, ads[k].Ad.UTM = req.platform.Untag(ads[k].Ad)
			}
		}
	}
	// What is a field's default is not written.
	res.Tree.Sparse(req.name, schema)
	config, ids := adfile.Fold(res.Tree)
	for _, k := range []struct {
		kind    string
		section string
		names   []string
		has     func(name string) bool
	}{
		{
			kind:    adfile.KindCampaign,
			section: "campaigns",
			names:   slices.Sorted(maps.Keys(config.Campaigns)),
			has: func(name string) bool {
				_, has := config.Campaigns[name]
				return has
			},
		},
		{
			kind:    adfile.KindGroup,
			section: "groups",
			names:   slices.Sorted(maps.Keys(config.Groups)),
			has: func(name string) bool {
				_, has := config.Groups[name]
				return has
			},
		},
		{
			kind:    adfile.KindAd,
			section: "ads",
			names:   slices.Sorted(maps.Keys(config.Ads)),
			has: func(name string) bool {
				_, has := config.Ads[name]
				return has
			},
		},
	} {
		for _, name := range k.names {
			if !taken(k.section)(name) {
				continue
			}
			to := unique(name, req.name, func(name string) bool {
				return taken(k.section)(name) || k.has(name)
			})
			config.Rename(k.kind, name, to)
			// The paths are of this import alone, and none is another's.
			if _, err := (adfile.Lock{req.name: ids}).Rename(k.kind, name, to); err != nil {
				return err
			}
			rename(k.kind, k.section, name, to)
		}
	}
	maps.Copy(ids, assetIDs)
	config.Assets = assets
	config.Accounts = map[string]adfile.Account{
		req.account: {
			Platforms: map[string]adfile.Block{
				req.name: req.settings,
			},
		},
	}
	schemas := map[string]adfile.PlatformSchema{
		req.name: schema,
	}
	if err := config.Validate(schemas); err != nil {
		return fmt.Errorf(
			"imported configuration is not valid: %w",
			err,
		)
	}
	// The lock keeps what it has of the other files, and of this
	// platform forgets what the file that is replaced had: its
	// campaigns, with what is under them, and its assets.
	lock, err := readLock(lockPath(req.file))
	if err != nil {
		return err
	}
	if lock[req.name] == nil {
		lock[req.name] = make(map[string]string)
	}
	// unused is the files of the assets the replaced file had that nothing
	// names any longer. They are left, and said.
	var unused []string
	if data, err := os.ReadFile(target); err == nil {
		old, err := yaml.Decode(bytes.NewReader(data), req.schemas)
		if err != nil {
			return fmt.Errorf(
				"%s: %w",
				target, err,
			)
		}
		for _, name := range slices.Sorted(maps.Keys(old.Assets)) {
			file := path.Clean(old.Assets[name].File)
			if _, written := files[file]; !written && !otherFiles[file] {
				unused = append(unused, file)
			}
		}
		maps.DeleteFunc(lock[req.name], func(p, _ string) bool {
			if ref, ok := strings.CutPrefix(p, adfile.AssetPath("")); ok {
				name, _, _ := strings.Cut(ref, "@")
				_, has := old.Assets[name]
				return has
			}
			if rest, ok := strings.CutPrefix(p, "@"); ok {
				kind, name, _ := strings.Cut(rest, "/")
				for _, s := range schema.Shared {
					if s.Kind == kind {
						_, has := old.Shared[s.Section][name].Platforms[req.name]
						return has
					}
				}
				return false
			}
			name, _, _ := strings.Cut(p, "/")
			_, has := old.Campaigns[name].Platforms[req.name]
			return has
		})
	}
	maps.Copy(lock[req.name], ids)
	var encoded, encodedLock bytes.Buffer
	if err := yaml.Encode(&encoded, config, schemas); err != nil {
		return err
	}
	if err := yaml.EncodeLock(&encodedLock, lock); err != nil {
		return err
	}
	// The files of the assets first: a configuration that names a file
	// that is not there is not one to leave behind.
	dir := filepath.Dir(req.file)
	for _, file := range slices.Sorted(maps.Keys(files)) {
		target := filepath.Join(dir, filepath.FromSlash(file))
		if exists(target) && !req.overwrite {
			return cli.Exitf(1,
				"%s exists: pass --overwrite to replace it",
				target,
			)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		if err := writeFile(target, files[file]); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return err
	}
	if err := writeFile(target, encoded.Bytes()); err != nil {
		return err
	}
	if err := writeFile(lockPath(req.file), encodedLock.Bytes()); err != nil {
		return err
	}
	for _, s := range res.Skipped {
		fmt.Fprintf(req.stderr, "not imported: %s\n", s)
	}
	for _, s := range renamed {
		fmt.Fprintln(req.stderr, s)
	}
	fmt.Fprintf(req.stderr,
		"Wrote %s and %s: %s, %s, %s.\n",
		target, lockPath(req.file),
		count(len(config.Campaigns), "campaign"),
		count(len(config.Groups), "group"),
		count(len(config.Ads), "ad"),
	)
	if leftOut > 0 {
		fmt.Fprintf(req.stderr,
			"Left out %s that --campaign does not name.\n",
			count(leftOut, "campaign"),
		)
	}
	if len(files) > 0 {
		fmt.Fprintf(req.stderr,
			"Wrote %s under %s.\n",
			count(len(files), "asset"), filepath.Join(dir, filepath.FromSlash(req.assets)),
		)
	}
	for _, file := range unused {
		if target := filepath.Join(dir, filepath.FromSlash(file)); exists(target) {
			fmt.Fprintf(req.stderr, "No longer used, and left: %s\n", target)
		}
	}
	return nil
}

// count is a number of things, as it is said: "1 campaign", "3 ads".
func count(n int, thing string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", thing)
	}
	return fmt.Sprintf("%d %ss", n, thing)
}
