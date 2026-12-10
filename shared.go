package adfile

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Shared is an object of an account that campaigns name and several may
// have at once, as a budget or a list of negative keywords: a block for
// each platform that has such a thing.
type Shared struct {
	// Platforms is the object's block on each platform, by platform name.
	Platforms map[string]Block
}

// SharedSchema describes a kind of shared object a platform has. The
// configuration has a section of each, by name, as it has campaigns.
type SharedSchema struct {
	// Section is the section's name in the configuration, the
	// platform's word for these in the plural: "budgets".
	Section string

	// Kind is what one of them is called in a plan and in the lock:
	// "budget".
	Kind string

	// Schema is the shape of an object's block. Its account field names
	// the account the object is in, as a campaign's does.
	Schema Schema
}

// SharedOf returns the platform's schema of a section of shared objects,
// or nil where it has none.
func (p *PlatformSchema) SharedOf(section string) *SharedSchema {
	for i := range p.Shared {
		if p.Shared[i].Section == section {
			return &p.Shared[i]
		}
	}
	return nil
}

// sharedKind returns the platform's schema of the shared objects of a
// kind, or nil where it has none.
func (p *PlatformSchema) sharedKind(kind string) *SharedSchema {
	for i := range p.Shared {
		if p.Shared[i].Kind == kind {
			return &p.Shared[i]
		}
	}
	return nil
}

// SharedPath is where the lock keeps the id a shared object has on a
// platform, by its kind and its name in the configuration:
// "@budget/search-us".
func SharedPath(kind, name string) string {
	return "@" + kind + "/" + name
}

// sharedOfPath returns the kind and the name of the shared object a path
// of the lock is of. ok is false for the path of anything else.
func (p *PlatformSchema) sharedOfPath(path string) (s *SharedSchema, name string, ok bool) {
	rest, ok := strings.CutPrefix(path, "@")
	if !ok {
		return nil, "", false
	}
	kind, name, ok := strings.Cut(rest, "/")
	if !ok {
		return nil, "", false
	}
	s = p.sharedKind(kind)
	return s, name, s != nil
}

// SharedIDs returns, of a platform's part of the lock, the name the
// configuration has for each shared object of a section, by the object's
// id on the platform.
func (p *PlatformSchema) SharedIDs(ids map[string]string) map[string]map[string]string {
	names := make(map[string]map[string]string)
	for path, id := range ids {
		s, name, ok := p.sharedOfPath(path)
		if !ok {
			continue
		}
		if names[s.Section] == nil {
			names[s.Section] = make(map[string]string)
		}
		names[s.Section][id] = name
	}
	return names
}

// TreeShared is a shared object of a [Tree].
type TreeShared struct {
	// Section is the section the object is of, and Kind what one of it
	// is called ([SharedSchema]). Platform is the platform's name.
	Section  string
	Kind     string
	Platform string

	// ID is the object's id on the platform, empty for one that is not
	// there yet.
	ID string

	// Name is the object's name: on the platform in a tree read from it,
	// in the configuration in one expanded from that.
	Name string

	Block Block
}

// MapRefs returns a value with every shared object it names, as its
// schema says where, named as fn has it, which is given the section the
// object is of. The value itself is left as it is.
func MapRefs(s *Schema, v any, fn func(section, name string) string) any {
	if s = s.Of(v); s == nil {
		return v
	}
	switch s.Type {
	case TypeRef:
		if name, ok := v.(string); ok {
			return fn(s.Ref, name)
		}
	case TypeList:
		list, _ := v.([]any)
		if list == nil {
			return v
		}
		ret := make([]any, len(list))
		for i, e := range list {
			ret[i] = MapRefs(s.Elem, e, fn)
		}
		return ret
	case TypeObject:
		obj, _ := v.(map[string]any)
		if obj == nil {
			return v
		}
		ret := make(map[string]any, len(obj))
		for name, fv := range obj {
			ret[name] = fv
			if f := s.field(name); f != nil {
				ret[name] = MapRefs(&f.Schema, fv, fn)
			}
		}
		return ret
	}
	return v
}

// MapRefs names every shared object the tree's objects name on a platform
// as fn has it: what a platform read by its ids, by the names the
// configuration has given them.
func (t *Tree) MapRefs(platform string, s PlatformSchema, fn func(section, name string) string) {
	block := func(s *Schema, platforms map[string]Block) {
		if b, has := platforms[platform]; has {
			platforms[platform], _ = MapRefs(s, b, fn).(map[string]any)
		}
	}
	for i := range t.Campaigns {
		c := &t.Campaigns[i]
		block(&s.Campaign, c.Campaign.Platforms)
		for j := range c.Groups {
			g := &c.Groups[j]
			block(&s.Group, g.Group.Platforms)
			for k := range g.Ads {
				block(&s.Ad, g.Ads[k].Ad.Platforms)
			}
		}
	}
}

// NameShared gives every shared object of a tree read from a platform
// the name a configuration is to have for it: its name there, lowercased
// and with dashes for anything but letters and digits, and a number at
// the end where two of a section would have one name. What names an
// object by its id then names it so.
//
// name, which may be nil, is given the section and the name an object
// would have, and returns the one it is to have: another where that one
// is taken elsewhere.
func (t *Tree) NameShared(platform string, s PlatformSchema, name func(section, name string) string) {
	var (
		taken = make(map[string]names)
		named = make(map[string]map[string]string)
	)
	for i := range t.Shared {
		ts := &t.Shared[i]
		if taken[ts.Section] == nil {
			taken[ts.Section] = make(names)
			named[ts.Section] = make(map[string]string)
		}
		base := Slug(ts.Name)
		if name != nil {
			base = name(ts.Section, base)
		}
		// No two are merged, so its position makes its content distinct.
		ts.Name = taken[ts.Section].assign(base, fmt.Sprint(i))
		named[ts.Section][ts.ID] = ts.Name
	}
	t.MapRefs(platform, s, func(section, id string) string {
		if name, has := named[section][id]; has {
			return name
		}
		return id
	})
}

// validateShared checks the shared objects of the configuration: that a
// platform has such a section, and each block against its schema.
func (c *Config) validateShared(schemas map[string]PlatformSchema) error {
	for _, section := range slices.Sorted(maps.Keys(c.Shared)) {
		for _, name := range slices.Sorted(maps.Keys(c.Shared[section])) {
			blocks := c.Shared[section][name].Platforms
			err := c.validateBlocks(schemas, blocks, func(s *PlatformSchema) *Schema {
				if shared := s.SharedOf(section); shared != nil {
					return &shared.Schema
				}
				return nil
			})
			if err != nil {
				return &ConfigError{
					Section: section,
					Name:    name,
					Err: fmt.Errorf(
						"%s.%s.%w",
						section, name, err,
					),
				}
			}
		}
	}
	return nil
}

// validateRefs checks that every shared object a block names is one the
// configuration has, with a block of the platform, in the account the
// block's own object is in.
func (c *Config) validateRefs(platform string, s *PlatformSchema, kind *Schema, block Block) (err error) {
	MapRefs(kind, block, func(section, name string) string {
		if err != nil {
			return name
		}
		what := section
		if shared := s.SharedOf(section); shared != nil {
			what = shared.Kind
		}
		other, has := c.Shared[section][name].Platforms[platform]
		switch {
		case !has:
			err = fmt.Errorf(
				"%s: no %s %q in %s",
				platform, what, name, section,
			)
		case block["account"] != nil && other["account"] != block["account"]:
			err = fmt.Errorf(
				"%s: %s %q is of account %q, and not of %q",
				platform, what, name, other["account"], block["account"],
			)
		}
		return name
	})
	return err
}

// expandShared returns the shared objects of the configuration that an
// account of a platform holds, in the order of the schema's sections and
// then by name.
func expandShared(c Config, req ExpandRequest) (list []TreeShared) {
	for _, s := range req.Schema.Shared {
		for _, name := range slices.Sorted(maps.Keys(c.Shared[s.Section])) {
			block, has := c.Shared[s.Section][name].Platforms[req.Platform]
			if !has || block["account"] != req.Account {
				continue
			}
			list = append(list, TreeShared{
				Section:  s.Section,
				Kind:     s.Kind,
				Platform: req.Platform,
				ID:       req.IDs[SharedPath(s.Kind, name)],
				Name:     name,
				Block:    block,
			})
		}
	}
	return list
}

// diffShared returns what it takes to make a platform's shared objects
// what the configuration says, as [Diff] does of the rest: those to
// create and to change, which come before the campaigns that name them,
// and those to remove, which come after.
func diffShared(s PlatformSchema, desired, live Tree, ids map[string]string) (before, after []Change) {
	type key struct {
		section string
		id      string
	}
	there := make(map[key]TreeShared)
	for _, ts := range live.Shared {
		there[key{ts.Section, ts.ID}] = ts
	}
	paths := make(map[string]bool)
	settled := make(map[key]bool)
	for _, ts := range desired.Shared {
		shared := s.SharedOf(ts.Section)
		if shared == nil {
			continue
		}
		c := Change{
			Kind:   shared.Kind,
			Path:   SharedPath(shared.Kind, ts.Name),
			ID:     ts.ID,
			Schema: &shared.Schema,
			Block:  ts.Block,
		}
		paths[c.Path] = true
		lt, has := there[key{ts.Section, ts.ID}]
		if !has || ts.ID == "" {
			c.Action = ActionCreate
			c.ID = ""
			before = append(before, c)
			continue
		}
		settled[key{ts.Section, ts.ID}] = true
		fields := diffBlocks(nil, "", &shared.Schema, ts.Block, lt.Block)
		if len(fields) == 0 {
			continue
		}
		c.Action = ActionUpdate
		c.Fields = fields
		c.Schema, c.Block = nil, nil
		before = append(before, c)
	}
	// What the lock has and the configuration no longer does is removed,
	// once, and not where the configuration has it under another name.
	for _, path := range slices.Sorted(maps.Keys(ids)) {
		shared, _, ok := s.sharedOfPath(path)
		if !ok || paths[path] {
			continue
		}
		k := key{shared.Section, ids[path]}
		lt, has := there[k]
		if !has || settled[k] {
			continue
		}
		settled[k] = true
		after = append(after, Change{
			Action: ActionRemove,
			Kind:   shared.Kind,
			Path:   path,
			ID:     ids[path],
			Schema: &shared.Schema,
			Block:  lt.Block,
		})
	}
	return before, after
}
