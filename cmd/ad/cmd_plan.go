package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"adfile.dev/adfile"
	"adfile.dev/adfile/internal/color"
	"adfile.dev/adfile/internal/flagvars"
	"adfile.dev/adfile/internal/google"
	"adfile.dev/adfile/internal/human"
	"adfile.dev/adfile/internal/meta"
	"adfile.dev/adfile/internal/openai"
	"adfile.dev/adfile/internal/reddit"
	"github.com/gobwas/cli"
)

type planCommand struct {
	config *config

	platforms []string

	// quiet says not to tell how the plan is applied: a tool sets it,
	// as the command is a person's to run and not an agent's.
	quiet bool
}

// planSaid is what plan tells a person of applying the plan it printed.
type planSaid struct {
	// ID is the plan's id.
	ID string

	// Dir is the project's directory as -C named it.
	//
	// Zero means the current one.
	Dir string
}

func (c *planCommand) Summary() string {
	return "Show what differs between the configuration and the platforms"
}

func (c *planCommand) Synopsis() string {
	return "[<options>]"
}

func (c *planCommand) Description() string {
	return description("cmd_plan.txt")
}

func (c *planCommand) DefineFlags(fs *flag.FlagSet) {
	definePlatformFlag(&c.platforms, fs)
}

// definePlatformFlag defines the flag that names the platforms a command
// reads, where it is not to read every one the configuration has.
func definePlatformFlag(p *[]string, fs *flag.FlagSet) {
	conv := func(s string) (string, error) {
		return s, nil
	}
	fs.Var(flagvars.SliceVar(p, conv),
		"platform",
		"`platforms` to read, and no other: google, reddit, openai or"+
			" meta, with commas between. No other is asked anything, so its"+
			" credentials are not needed. Every platform the"+
			" configuration has, unless given",
	)
}

func (c *planCommand) Run(ctx context.Context, args []string) error {
	if len(args) > 0 {
		return cli.Exitf(2,
			"unexpected argument: %q",
			args[0],
		)
	}
	plan, err := c.config.plan(ctx, planRequest{
		File:      c.config.file,
		Platforms: c.platforms,
	})
	if err != nil {
		return err
	}
	plan.print(c.config.stdout)
	// A plan of some platforms is not what apply makes, and one with
	// no changes has nothing to apply.
	if c.quiet || len(c.platforms) > 0 || len(plan.changes) == 0 {
		return nil
	}
	// Nor has one that is over a limit, which is said in place of the
	// command that applies it.
	if err := plan.overLimit(); err != nil {
		fmt.Fprintln(c.config.stderr, err)
		return nil
	}
	said := planSaid{
		ID: plan.id(),
	}
	if c.config.file != defaultFile {
		said.Dir = filepath.Dir(c.config.file)
	}
	return render(c.config.stderr, renderRequest{
		Name: "cmd_plan_next.txt",
		Data: said,
	})
}

// plan is what differs between a project and the accounts it names.
type plan struct {
	project   project
	platforms map[string]adfile.Platform
	schemas   map[string]adfile.PlatformSchema

	// only is the names of the platforms that were read, where they
	// are not all of them.
	//
	// Zero means every platform was read.
	only []string

	// changes is the differences on each platform, by its name.
	changes map[string][]adfile.Change

	// over says, a line for each, where the budgets the configuration
	// writes are more than an account's max_budget: such a plan is not
	// applied.
	over []string
}

// overLimit is the error of a plan that is not to be applied, as the
// budgets it would leave are over a limit, and nil of any other.
func (p *plan) overLimit() error {
	if len(p.over) == 0 {
		return nil
	}
	return fmt.Errorf(
		"%s\nThis plan is not applied: write lower budgets, or a higher"+
			" max_budget for the account",
		strings.Join(p.over, "\n"),
	)
}

// overBudget says where the budgets the configuration writes for the
// campaigns of an account are over the account's limit. It asks no
// platform: what the campaigns are given once a plan is applied is what
// the files say, on every platform, whichever of them are read.
func (c *config) overBudget(p project) (over []string, err error) {
	platforms, schemas := c.platforms()
	for _, account := range slices.Sorted(maps.Keys(p.config.Accounts)) {
		a := p.config.Accounts[account]
		if len(a.MaxBudget) == 0 {
			continue
		}
		sums := make(map[string]int64)
		for _, name := range slices.Sorted(maps.Keys(a.Platforms)) {
			tree := adfile.Expand(p.config, adfile.ExpandRequest{
				Platform: name,
				Account:  account,
				IDs:      p.lock[name],
				Tag:      platforms[name].Tag,
				Schema:   schemas[name],
				Assets:   p.assetRefs(),
			})
			budgets, err := adfile.Budgets(schemas[name], name, tree)
			if err != nil {
				return nil, err
			}
			for _, b := range budgets {
				sums[b.Period] += b.Micros
			}
		}
		var budgets []adfile.Budget
		for _, period := range slices.Sorted(maps.Keys(sums)) {
			budgets = append(budgets, adfile.Budget{
				Micros: sums[period],
				Period: period,
			})
		}
		for _, line := range a.OverBudget(budgets) {
			over = append(over, fmt.Sprintf(
				"account %q: %s",
				account, line,
			))
		}
	}
	return over, nil
}

// planRequest is what a plan is made of.
type planRequest struct {
	// File is the project's configuration file.
	File string

	// Platforms are the names of the platforms to read. It is optional.
	//
	// Zero means every platform.
	Platforms []string
}

// plan reads the project of a configuration file and the accounts it names,
// and returns what differs.
func (c *config) plan(ctx context.Context, req planRequest) (*plan, error) {
	_, schemas := c.platforms()
	platforms, err := c.pick(req.Platforms)
	if err != nil {
		return nil, err
	}
	p, err := readProject(req.File, schemas)
	if err != nil {
		return nil, err
	}
	c.noteUnused(p, req.Platforms)
	over, err := c.overBudget(p)
	if err != nil {
		return nil, err
	}
	// read is an account of a platform and what it was read as.
	type read struct {
		platform string
		account  string

		res adfile.ImportResult
		err error
	}
	// The accounts of each platform, whether a campaign names them or no
	// longer does: what is to remove is found there too.
	var accounts []*read
	for _, name := range slices.Sorted(maps.Keys(platforms)) {
		for _, account := range slices.Sorted(maps.Keys(p.config.Accounts)) {
			if _, has := p.config.Accounts[account].Platforms[name]; has {
				accounts = append(accounts, &read{
					platform: name,
					account:  account,
				})
			}
		}
	}
	// What a platform needs is asked for before any is read, one at a
	// time, as a person answers one question at a time.
	for _, a := range accounts {
		if err := c.ready(ctx, a.platform); err != nil {
			return nil, err
		}
	}
	// Every account is read at once: none waits for another.
	var wg sync.WaitGroup
	for _, a := range accounts {
		wg.Go(func() {
			a.res, a.err = platforms[a.platform].Import(ctx, adfile.ImportRequest{
				Account:  a.account,
				Settings: p.config.Accounts[a.account].Platforms[a.platform],
				Assets:   adfile.AssetIDs(p.lock[a.platform]),
			})
		})
	}
	wg.Wait()

	// Each account is compared on its own, so that a change is known to be
	// to it: an object the lock has is found in the account it is in and
	// in no other. They are compared in their order, so that the plan is
	// the same however the answers came.
	changes := make(map[string][]adfile.Change)
	for _, a := range accounts {
		if a.err != nil {
			return nil, a.err
		}
		name := a.platform
		desired := adfile.Expand(p.config, adfile.ExpandRequest{
			Platform: name,
			Account:  a.account,
			IDs:      p.lock[name],
			Tag:      platforms[name].Tag,
			Schema:   schemas[name],
			Assets:   p.assetRefs(),
		})
		// What the account's campaigns share is named there by its id,
		// and here by the name the lock has for the id.
		schema := schemas[name]
		shared := schema.SharedIDs(p.lock[name])
		a.res.Tree.MapRefs(name, schema, func(section, id string) string {
			if name, has := shared[section][id]; has {
				return name
			}
			return id
		})
		diff := adfile.Diff(schemas[name], name, desired, a.res.Tree, p.lock[name])
		for i := range diff {
			diff[i].Account = a.account
		}
		if len(diff) > 0 {
			changes[name] = append(changes[name], diff...)
		}
	}
	return &plan{
		project:   p,
		platforms: platforms,
		schemas:   schemas,
		only:      req.Platforms,
		changes:   changes,
		over:      over,
	}, nil
}

// uploads returns the references of the assets a platform is to be given:
// those that what is created or changed there names, and that the lock does
// not have on it. An asset nothing applied names is not uploaded, and nor
// is one named only by what the platform does not apply.
func (p *plan) uploads(platform string) (refs []string) {
	collect := func(s *adfile.Schema, v any) {
		if s == nil {
			return
		}
		adfile.MapAssets(s, v, func(ref string) string {
			_, has := p.project.lock[platform][adfile.AssetPath(ref)]
			if !has && !slices.Contains(refs, ref) {
				refs = append(refs, ref)
			}
			return ref
		})
	}
	for _, change := range p.changes[platform] {
		change, ok := change.Writable()
		if !ok {
			continue
		}
		change, ok, _ = p.platforms[platform].Narrow(change)
		if !ok {
			continue
		}
		switch change.Action {
		case adfile.ActionCreate:
			collect(change.Schema, change.Block)
		case adfile.ActionUpdate:
			for _, f := range change.Fields {
				collect(f.Schema, f.To)
			}
		}
	}
	slices.Sort(refs)
	return refs
}

// platforms returns the platforms there are, by name, and their schemas.
func (c *config) platforms() (map[string]adfile.Platform, map[string]adfile.PlatformSchema) {
	platforms := map[string]adfile.Platform{
		google.Name: c.google,
		reddit.Name: c.reddit,
		openai.Name: c.openai,
		meta.Name:   c.meta,
	}
	schemas := make(map[string]adfile.PlatformSchema)
	for name, p := range platforms {
		schemas[name] = p.Schema()
	}
	return platforms, schemas
}

// pick returns the platforms that are named, and every one where none
// is. A name that is no platform's is an error of usage.
func (c *config) pick(names []string) (map[string]adfile.Platform, error) {
	platforms, _ := c.platforms()
	if len(names) == 0 {
		return platforms, nil
	}
	picked := make(map[string]adfile.Platform, len(names))
	for _, name := range names {
		p, has := platforms[name]
		if !has {
			return nil, cli.Exitf(2,
				"--platform: %q is not a platform: there are %s",
				name, strings.Join(slices.Sorted(maps.Keys(platforms)), ", "),
			)
		}
		picked[name] = p
	}
	return picked, nil
}

// noteUnused says of each platform that was named and that the
// configuration has no account of that there is nothing of it to read.
func (c *config) noteUnused(p project, names []string) {
	for _, name := range names {
		used := false
		for _, account := range p.config.Accounts {
			if _, has := account.Platforms[name]; has {
				used = true
			}
		}
		if !used {
			fmt.Fprintf(c.stderr,
				"The configuration has no account of %q.\n",
				name,
			)
		}
	}
}

// renames returns, for the objects of the plan that look renamed, the
// command that keeps each: an object to create that is, in everything the
// configuration says of it, one that was taken out from the same place. It
// is a hint and no more: an object is the same one only when a person says
// so, by running the command.
func (p *plan) renames() (commands []string) {
	for _, name := range slices.Sorted(maps.Keys(p.changes)) {
		changes := p.changes[name]
		for _, removed := range changes {
			// What campaigns share is not moved: ad mv has no word for it.
			if removed.Action != adfile.ActionRemove || removed.Shared() {
				continue
			}
			for _, created := range changes {
				same := created.Action == adfile.ActionCreate &&
					created.Kind == removed.Kind &&
					created.Account == removed.Account &&
					above(created.Path) == above(removed.Path) &&
					created.URL == removed.URL &&
					adfile.Same(created.Schema, created.Block, removed.Block)
				if !same {
					continue
				}
				command := fmt.Sprintf(
					"ad mv %s %s %s",
					removed.Kind, last(removed.Path), last(created.Path),
				)
				if !slices.Contains(commands, command) {
					commands = append(commands, command)
				}
			}
		}
	}
	return commands
}

// above is the path of what an object is under, and last the object's own
// name.
func above(path string) string {
	i := strings.LastIndexByte(path, '/')
	if i < 0 {
		return ""
	}
	return path[:i]
}

func last(path string) string {
	return path[strings.LastIndexByte(path, '/')+1:]
}

// print prints the plan: the changes on each platform and how many there
// are, or that there are none. What was taken out of the configuration
// is to remove, for good.
func (p *plan) print(w io.Writer) {
	var (
		total    [adfile.ActionRemove + 1]int
		uploaded int
	)
	for _, name := range slices.Sorted(maps.Keys(p.changes)) {
		fmt.Fprintln(w, name)
		// What is uploaded comes first, as it is before what names it.
		for _, ref := range p.uploads(name) {
			assetName, _, _ := strings.Cut(ref, "@")
			headed(w, added, "asset %s", ref)
			color.Fprintf(w, color.Grey, " (uploaded, and kept by the platform for good)")
			fmt.Fprintln(w, " {")
			color.Fprintf(w, color.Grey, "%sfile: %s\n", fieldIndent, p.project.config.Assets[assetName].File)
			if u := p.project.config.Assets[assetName].URL; u != "" {
				color.Fprintf(w, color.Grey, "%surl: %s\n", fieldIndent, u)
			}
			color.Fprintf(w, color.Grey, "%ssize: %s\n", fieldIndent, human.RoundBytes(uint64(len(p.project.assets[assetName].data))))
			fmt.Fprintln(w, "  }")
			uploaded++
		}
		for _, change := range p.changes[name] {
			printChange(w, change)
			// A change that is all read-only is seen and not counted,
			// as nothing is made of it.
			if _, ok := change.Writable(); ok {
				total[change.Action]++
			}
		}
		fmt.Fprintln(w)
	}
	if len(p.changes) == 0 {
		// Nothing is said of the accounts that were not read.
		of := ""
		if len(p.only) > 0 {
			of = " of " + strings.Join(p.only, ", ")
		}
		fmt.Fprintf(w, "No changes: the accounts%s are as %s says.\n", of, p.project.source())
		return
	}
	fmt.Fprintf(w,
		"Plan: %d to create, %d to change, %d to remove",
		total[adfile.ActionCreate], total[adfile.ActionUpdate], total[adfile.ActionRemove],
	)
	if uploaded > 0 {
		fmt.Fprintf(w, ", %d to upload", uploaded)
	}
	fmt.Fprintln(w, ".")
	if commands := p.renames(); len(commands) > 0 {
		fmt.Fprintln(w, "\nSome of this looks like renaming: what is to create is as what was taken out.")
		fmt.Fprintln(w, "If it is the same object under another name, keep it, and nothing is removed or created:")
		for _, command := range commands {
			fmt.Fprintf(w, "  %s\n", command)
		}
	}
}

// printChange prints a change: a line for the object and, under an update,
// a line for each field, with the elements a list gains and loses.
func printChange(w io.Writer, c adfile.Change) {
	switch c.Action {
	case adfile.ActionCreate:
		printObject(w, c, added)
	case adfile.ActionRemove:
		printObject(w, c, removed)
	case adfile.ActionUpdate:
		headed(w, changed, "%s %s\n", c.Kind, c.Name())
	}
	for _, f := range c.Fields {
		if f.Schema.Type != adfile.TypeList {
			from := written(f.Schema, f.From)
			// The value that goes is in grey, as an element a list loses
			// is: it is what will not be there to read. The arrow is of
			// the change, as the sign is, and has its colour.
			marked(w, fieldIndent, changed, "%s: ", f.Name)
			color.Fprintf(w, color.Grey, "%s", from)
			fmt.Fprint(w, " ")
			color.Fprintf(w, changed.color, "→")
			fmt.Fprintf(w, " %s", written(f.Schema, f.To))
			if f.Immutable {
				color.Fprintf(w, color.Grey, " (cannot be changed in place: takes a new %s)", c.Kind)
			}
			if f.ReadOnly {
				color.Fprintf(w, color.Grey, " (%s)", readOnlyNote)
			}
			fmt.Fprintln(w)
			continue
		}
		var (
			from, _ = f.From.([]any)
			to, _   = f.To.([]any)
		)
		marked(w, fieldIndent, changed, "%s:", f.Name)
		if f.ReadOnly {
			color.Fprintf(w, color.Grey, " (%s)", readOnlyNote)
		}
		fmt.Fprintln(w)
		for _, e := range without(f.Schema.Elem, from, to) {
			marked(w, elemIndent, removed, "%s\n", written(f.Schema.Elem, e))
		}
		for _, e := range without(f.Schema.Elem, to, from) {
			marked(w, elemIndent, added, "%s\n", written(f.Schema.Elem, e))
		}
	}
}

// printObject prints an object that is created or removed: a line with the
// mark of what happens to it, and in braces under it, in grey, the whole of
// it, every field it is made with or has on the platform. The line says
// what is done; the braces are what it is done to, set apart so that they
// are not read as the configuration they are written like. Of an object to
// create they say that it runs, where the configuration does not say
// whether it is paused. A note, where there is one, follows the object on its
// line: what the mark alone does not say of what happens to it.
func printObject(w io.Writer, c adfile.Change, m mark) {
	strings := &adfile.Schema{
		Type: adfile.TypeList,
		Elem: &adfile.Schema{Type: adfile.TypeString},
	}
	var lines []string
	if len(c.Geo) > 0 {
		lines = append(lines, "geo: "+written(strings, anys(c.Geo)))
	}
	if len(c.Languages) > 0 {
		lines = append(lines, "languages: "+written(strings, anys(c.Languages)))
	}
	if c.URL != "" {
		lines = append(lines, "url: "+c.URL)
	}
	if c.Schema != nil {
		lines = fieldLines(lines, "", c.Schema, c.Block, c.Action == adfile.ActionCreate)
	}
	// What is not said of a new object's running is said here: it is
	// what starts to spend.
	if _, written := c.Block["paused"]; !written && c.Action == adfile.ActionCreate && !c.Shared() {
		lines = append(lines, "paused: false")
	}
	headed(w, m, "%s %s", c.Kind, c.Name())
	if len(lines) == 0 {
		fmt.Fprintln(w)
		return
	}
	fmt.Fprintln(w, " {")
	for _, line := range lines {
		color.Fprintf(w, color.Grey, "%s%s\n", fieldIndent, line)
	}
	fmt.Fprintln(w, "  }")
}

// fieldLines appends the fields of an object as lines, in the order of its
// schema: a value on a line, the elements of a long list a line each under
// it, and the fields of an object within under its name and a dot.
//
// With create the object is one to make, and a field that the platform
// does not let be set is shown and said not to be.
func fieldLines(lines []string, prefix string, s *adfile.Schema, obj map[string]any, create bool) []string {
	s = variantOf(s, obj)
	for i := range s.Fields {
		f := &s.Fields[i]
		v, has := obj[f.Name]
		if !has {
			continue
		}
		var (
			name  = prefix + f.Name
			first = len(lines)
			line  = written(&f.Schema, v)
		)
		_, left := v.(adfile.Unmanaged)
		switch {
		case left:
			lines = append(lines, name+": "+line)
		case f.Schema.Type == adfile.TypeObject:
			inner, _ := v.(map[string]any)
			lines = fieldLines(lines, name+".", &f.Schema, inner, create)
		case f.Schema.Type == adfile.TypeList && len(line) > 60:
			list, _ := v.([]any)
			lines = append(lines, name+":")
			for _, e := range list {
				lines = append(lines, "  "+written(f.Schema.Elem, e))
			}
		default:
			lines = append(lines, name+": "+line)
		}
		if f.ReadOnly && create && first < len(lines) {
			lines[first] += " (" + readOnlyNote + ")"
		}
	}
	return lines
}

// readOnlyNote is what the plan says of a field the platform does not let
// be set.
const readOnlyNote = "read-only, not set: change it on the platform, then import"

// anys is a list of codes as the plan writes them: as the configuration
// does.
func anys[T ~string](list []T) []any {
	ret := make([]any, len(list))
	for i, s := range list {
		ret[i] = string(s)
	}
	return ret
}

// without returns the elements of list that others has no equal of, each
// element of others standing for one of list.
func without(s *adfile.Schema, list, others []any) (ret []any) {
	used := make([]bool, len(others))
next:
	for _, e := range list {
		for i, o := range others {
			if !used[i] && s.Equal(e, o) {
				used[i] = true
				continue next
			}
		}
		ret = append(ret, e)
	}
	return ret
}

// variantOf is the schema a value is printed by: the schema itself, or the
// variant of an enum the value is, or any of them for a value that is none.
func variantOf(s *adfile.Schema, v any) *adfile.Schema {
	if s.Type != adfile.TypeEnum {
		return s
	}
	if variant := s.Of(v); variant != nil {
		return variant
	}
	return s.Union()
}

// written is a value as the configuration writes it on one line.
func written(s *adfile.Schema, v any) string {
	// What is not set is written as the configuration writes it.
	if v == nil {
		return "null"
	}
	// So is what is left to the platform.
	if _, left := v.(adfile.Unmanaged); left {
		return adfile.UnmanagedTag
	}
	s = variantOf(s, v)
	// An object that has its short field alone is written as that field.
	if obj, ok := v.(map[string]any); ok && s.Short != "" && len(obj) == 1 {
		for i := range s.Fields {
			f := &s.Fields[i]
			if fv, has := obj[s.Short]; has && f.Name == s.Short {
				return written(&f.Schema, fv)
			}
		}
	}
	switch s.Type {
	case adfile.TypeString, adfile.TypeDecimal, adfile.TypeAsset, adfile.TypeRef:
		str, _ := v.(string)
		if str == "" {
			return `""`
		}
		return str
	case adfile.TypeBool:
		b, _ := v.(bool)
		return strconv.FormatBool(b)
	case adfile.TypeInt:
		n, _ := v.(int64)
		return strconv.FormatInt(n, 10)
	case adfile.TypeList:
		list, _ := v.([]any)
		parts := make([]string, len(list))
		for i, e := range list {
			parts[i] = written(s.Elem, e)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case adfile.TypeObject:
		obj, _ := v.(map[string]any)
		var parts []string
		for i := range s.Fields {
			f := &s.Fields[i]
			if fv, has := obj[f.Name]; has {
				parts = append(parts, f.Name+": "+written(&f.Schema, fv))
			}
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	return fmt.Sprint(v)
}
