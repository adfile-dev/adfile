// Package yaml writes a configuration as YAML.
package yaml

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"adfile.dev/adfile"
	"go.yaml.in/yaml/v4"
)

// Encode writes the configuration to w. Objects are in the order of their
// names, and the fields of a platform's block in the order of its schema; a
// block that departs from its schema is an error.
//
// Every element of a list and every field of an object is a line of its
// own, so that a change to one is a change to its line and no other.
func Encode(w io.Writer, c adfile.Config, schemas map[string]adfile.PlatformSchema) error {
	e := encoder{
		schemas: schemas,
	}
	root := mapping()
	if c.Name != "" {
		add(root, "name", stringNode(c.Name))
	}
	defaults := mapping()
	if len(c.Defaults.Geo) > 0 {
		add(defaults, "geo", stringsNode(c.Defaults.Geo))
	}
	if len(c.Defaults.Languages) > 0 {
		add(defaults, "languages", stringsNode(c.Defaults.Languages))
	}
	addUTM(defaults, c.Defaults.UTM)
	accounts := mapping()
	for _, name := range slices.Sorted(maps.Keys(c.Accounts)) {
		n := mapping()
		// One limit is written bare, as it usually is one.
		switch max := c.Accounts[name].MaxBudget; len(max) {
		case 0:
		case 1:
			add(n, "max_budget", stringNode(max[0].String()))
		default:
			list := sequence()
			for _, b := range max {
				list.Content = append(list.Content, stringNode(b.String()))
			}
			add(n, "max_budget", list)
		}
		err := e.blocks(n, c.Accounts[name].Platforms, func(s *adfile.PlatformSchema) *adfile.Schema {
			return &s.Account
		})
		if err != nil {
			return fmt.Errorf(
				"accounts.%s.%w",
				name, err,
			)
		}
		add(accounts, name, n)
	}
	assets := mapping()
	for _, name := range slices.Sorted(maps.Keys(c.Assets)) {
		n := mapping()
		add(n, "file", stringNode(c.Assets[name].File))
		if u := c.Assets[name].URL; u != "" {
			add(n, "url", stringNode(u))
		}
		add(assets, name, n)
	}
	campaigns := mapping()
	for _, name := range slices.Sorted(maps.Keys(c.Campaigns)) {
		campaign := c.Campaigns[name]
		n := mapping()
		// A list written empty says that the campaign has none, the
		// defaults' neither, and is written so again.
		if campaign.Geo != nil {
			add(n, "geo", stringsNode(campaign.Geo))
		}
		if campaign.Languages != nil {
			add(n, "languages", stringsNode(campaign.Languages))
		}
		addUTM(n, campaign.UTM)
		if len(campaign.Groups) > 0 {
			groups := sequence()
			for i, use := range campaign.Groups {
				g := mapping()
				add(g, "use", stringNode(use.Use))
				if len(use.With) > 0 {
					with := mapping()
					err := e.partialBlocks(with, use.With, func(s *adfile.PlatformSchema) *adfile.Schema {
						return &s.Group
					})
					if err != nil {
						return fmt.Errorf(
							"campaigns.%s.groups[%d].with.%w",
							name, i, err,
						)
					}
					add(g, "with", with)
				}
				if len(use.Ads) > 0 {
					add(g, "ads", stringsNode(use.Ads))
				}
				groups.Content = append(groups.Content, g)
			}
			add(n, "groups", groups)
		}
		err := e.blocks(n, campaign.Platforms, func(s *adfile.PlatformSchema) *adfile.Schema {
			return &s.Campaign
		})
		if err != nil {
			return fmt.Errorf(
				"campaigns.%s.%w",
				name, err,
			)
		}
		add(campaigns, name, n)
	}
	groups := mapping()
	for _, name := range slices.Sorted(maps.Keys(c.Groups)) {
		n := mapping()
		addUTM(n, c.Groups[name].UTM)
		err := e.blocks(n, c.Groups[name].Platforms, func(s *adfile.PlatformSchema) *adfile.Schema {
			return &s.Group
		})
		if err != nil {
			return fmt.Errorf(
				"groups.%s.%w",
				name, err,
			)
		}
		add(groups, name, n)
	}
	ads := mapping()
	for _, name := range slices.Sorted(maps.Keys(c.Ads)) {
		ad := c.Ads[name]
		n := mapping()
		if ad.URL != "" {
			add(n, "url", stringNode(ad.URL))
		}
		addUTM(n, ad.UTM)
		err := e.blocks(n, ad.Platforms, func(s *adfile.PlatformSchema) *adfile.Schema {
			return &s.Ad
		})
		if err != nil {
			return fmt.Errorf(
				"ads.%s.%w",
				name, err,
			)
		}
		add(ads, name, n)
	}
	type section struct {
		name string
		node *yaml.Node
	}
	sections := []section{
		{"defaults", defaults},
		{"accounts", accounts},
		{"assets", assets},
	}
	// What campaigns share is written before them, in the order the
	// platforms have their sections.
	for _, name := range sharedSections(e.schemas) {
		shared := mapping()
		for _, object := range slices.Sorted(maps.Keys(c.Shared[name])) {
			n := mapping()
			err := e.blocks(n, c.Shared[name][object].Platforms, func(s *adfile.PlatformSchema) *adfile.Schema {
				if shared := s.SharedOf(name); shared != nil {
					return &shared.Schema
				}
				return nil
			})
			if err != nil {
				return fmt.Errorf(
					"%s.%s.%w",
					name, object, err,
				)
			}
			add(shared, object, n)
		}
		sections = append(sections, section{name, shared})
	}
	sections = append(sections,
		section{"campaigns", campaigns},
		section{"groups", groups},
		section{"ads", ads},
	)
	for _, s := range sections {
		if len(s.node.Content) > 0 {
			add(root, s.name, s.node)
		}
	}
	var dumped bytes.Buffer
	d, err := yaml.NewDumper(&dumped, yaml.WithIndent(2))
	if err != nil {
		return err
	}
	if err := d.Dump(root); err != nil {
		return err
	}
	if err := d.Close(); err != nil {
		return err
	}
	_, err = io.WriteString(w, spaced(dumped.String()))
	return err
}

// spaced returns a dumped configuration with an empty line before every
// section but the first, and between the objects of a section, unless two
// that follow each other are a line each.
//
// A line that is not indented opens a section, and one indented once an
// object of it: whatever is within an object, a text of several lines too,
// is indented further.
func spaced(dumped string) string {
	var (
		sb strings.Builder

		// first says that no object of the section is written yet, and
		// lines how many the object before has.
		first = true
		lines int
	)
	for line := range strings.Lines(dumped) {
		switch {
		case !strings.HasPrefix(line, " "):
			if sb.Len() > 0 {
				sb.WriteByte('\n')
			}
			first = true
		case !strings.HasPrefix(line, "   "):
			// An object that is more than its line ends with a colon.
			one := !strings.HasSuffix(strings.TrimRight(line, "\n"), ":")
			if !first && !(one && lines == 1) {
				sb.WriteByte('\n')
			}
			first, lines = false, 0
		}
		lines++
		sb.WriteString(line)
	}
	return sb.String()
}

type encoder struct {
	schemas map[string]adfile.PlatformSchema
}

// sharedSections returns the names of the sections of shared objects the
// platforms have, each once: in the order of the platforms' names, and
// of a platform as its schema has them.
func sharedSections(schemas map[string]adfile.PlatformSchema) (names []string) {
	for _, platform := range slices.Sorted(maps.Keys(schemas)) {
		for _, shared := range schemas[platform].Shared {
			if !slices.Contains(names, shared.Section) {
				names = append(names, shared.Section)
			}
		}
	}
	return names
}

// blocks adds an object's block on each platform to its node.
func (e *encoder) blocks(
	dst *yaml.Node,
	blocks map[string]adfile.Block,
	kind func(*adfile.PlatformSchema) *adfile.Schema,
) error {
	for _, platform := range slices.Sorted(maps.Keys(blocks)) {
		s, has := e.schemas[platform]
		if !has {
			return fmt.Errorf(
				"%s: unknown platform",
				platform,
			)
		}
		schema := kind(&s)
		if schema == nil {
			return fmt.Errorf(
				"%s: the platform has no such objects",
				platform,
			)
		}
		if err := schema.Validate(blocks[platform]); err != nil {
			return fmt.Errorf(
				"%s.%w",
				platform, err,
			)
		}
		add(dst, platform, value(schema, blocks[platform]))
	}
	return nil
}

// partialBlocks is blocks for blocks that override others, and so need not
// have every field.
func (e *encoder) partialBlocks(
	dst *yaml.Node,
	blocks map[string]adfile.Block,
	kind func(*adfile.PlatformSchema) *adfile.Schema,
) error {
	for _, platform := range slices.Sorted(maps.Keys(blocks)) {
		s, has := e.schemas[platform]
		if !has {
			return fmt.Errorf(
				"%s: unknown platform",
				platform,
			)
		}
		// What an override is of is checked with what it overrides, by
		// the configuration's Validate; here it is written as it is.
		add(dst, platform, value(kind(&s), blocks[platform]))
	}
	return nil
}

// addUTM adds UTM parameters to an object's node, where it has any.
func addUTM(dst *yaml.Node, utm adfile.UTM) {
	if len(utm) == 0 {
		return
	}
	n := mapping()
	for _, name := range utm.Names() {
		add(n, name, stringNode(utm[name]))
	}
	add(dst, "utm", n)
}

// value is the node of a value its schema has already accepted.
func value(s *adfile.Schema, v any) *yaml.Node {
	// What an override leaves not set.
	if v == nil {
		return plainNode("null")
	}
	// What is left to the platform is the tag, with no value.
	if _, left := v.(adfile.Unmanaged); left {
		return &yaml.Node{
			Kind: yaml.ScalarNode,
			Tag:  adfile.UnmanagedTag,
		}
	}
	// A value of an enum is written as the variant it is; an object that
	// overrides another and does not say which it is, as any of them.
	if s.Type == adfile.TypeEnum {
		variant := s.Of(v)
		if variant == nil {
			variant = s.Union()
		}
		s = variant
	}
	// An object that has its short field alone is written as that field.
	if obj, ok := v.(map[string]any); ok && s.Short != "" && len(obj) == 1 {
		for i := range s.Fields {
			f := &s.Fields[i]
			if fv, has := obj[s.Short]; has && f.Name == s.Short {
				return value(&f.Schema, fv)
			}
		}
	}
	switch s.Type {
	case adfile.TypeString, adfile.TypeAsset, adfile.TypeRef:
		return stringNode(v.(string))
	case adfile.TypeBool:
		return plainNode(strconv.FormatBool(v.(bool)))
	case adfile.TypeInt:
		return plainNode(strconv.FormatInt(v.(int64), 10))
	case adfile.TypeDecimal:
		return plainNode(v.(string))
	case adfile.TypeList:
		n := sequence()
		for _, e := range v.([]any) {
			n.Content = append(n.Content, value(s.Elem, e))
		}
		return n
	case adfile.TypeObject:
		n := mapping()
		obj := v.(map[string]any)
		for _, f := range s.Fields {
			if fv, has := obj[f.Name]; has {
				add(n, f.Name, value(&f.Schema, fv))
			}
		}
		return n
	}
	panic(fmt.Sprintf("yaml: unexpected schema type: %s", s.Type))
}

func mapping() *yaml.Node {
	return &yaml.Node{
		Kind: yaml.MappingNode,
		Tag:  "!!map",
	}
}

func sequence() *yaml.Node {
	return &yaml.Node{
		Kind: yaml.SequenceNode,
		Tag:  "!!seq",
	}
}

// stringNode is a string, quoted by the dumper where it would read as
// anything else.
func stringNode(s string) *yaml.Node {
	return &yaml.Node{
		Kind:  yaml.ScalarNode,
		Tag:   "!!str",
		Value: s,
	}
}

// plainNode is a scalar written as it is: a number or a bool.
func plainNode(s string) *yaml.Node {
	return &yaml.Node{
		Kind:  yaml.ScalarNode,
		Value: s,
	}
}

func stringsNode[T ~string](list []T) *yaml.Node {
	n := sequence()
	for _, s := range list {
		n.Content = append(n.Content, stringNode(string(s)))
	}
	return n
}

func add(dst *yaml.Node, key string, v *yaml.Node) {
	dst.Content = append(dst.Content, stringNode(key), v)
}
