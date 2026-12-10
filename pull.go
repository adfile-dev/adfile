package adfile

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"adfile.dev/adfile/iso"
)

// Pulled is a field of a configuration that [Pull] gave the value a
// platform has of it: where it is written, and what is written there.
type Pulled struct {
	// Section and Name are the object the field is of: a campaign, a
	// group, an ad, or an object campaigns share.
	Section string
	Name    string

	// Path is where the field is in the object: the names of what it is
	// in and then its own, with a number for a link of a campaign's
	// groups, as "groups", 0, "with", "google", "cpc".
	Path []any

	// Schema describes Value, which is the platform's. A Value that is
	// nil is written null: a link has it so, to unset what its group
	// writes.
	Schema *Schema
	Value  any

	// Remove says that the field is not written any longer, and Value
	// is nothing: it is not set on the platform, or is there what it is
	// where it is not written.
	Remove bool
}

// Pull returns a configuration that says of a platform what the platform
// has: every field that the changes of a plan would set is given the
// value it would be set from. The plan of the result has none of those
// changes. It also returns what it wrote, in the order of the changes, and
// says in a few words each what it left as it was.
//
// A campaign's and a shared object's fields are written in them. A group
// is a template, so what an ad group has otherwise is written in the
// link's with, in its campaign alone. An ad has no such place: one that
// is used once is written in, and one used in several is left.
//
// What a plan would create or remove is not a field, and is left: the
// first is the configuration's to make, and the second a person's to
// take out of the platform or to import.
func Pull(c Config, platform string, s PlatformSchema, changes []Change) (pulled Config, edits []Pulled, left []string) {
	p := puller{
		config:   c,
		platform: platform,
	}
	p.config.Campaigns = maps.Clone(c.Campaigns)
	p.config.Ads = maps.Clone(c.Ads)
	p.config.Shared = maps.Clone(c.Shared)
	for _, change := range changes {
		if change.Action != ActionUpdate {
			continue
		}
		names := strings.Split(change.Path, "/")
		switch {
		case change.Shared():
			p.shared(s, change)
		case change.Kind == KindCampaign:
			p.campaign(&s.Campaign, change)
		case change.Kind == KindGroup && len(names) == 2:
			p.group(&s.Group, change, names[0], names[1])
		case change.Kind == KindAd && len(names) == 3:
			p.ad(&s.Ad, change, names[2])
		}
	}
	return p.config, p.edits, p.left
}

// puller is a configuration while it is given what a platform has.
type puller struct {
	config   Config
	platform string
	edits    []Pulled
	left     []string
}

func (p *puller) leave(c Change, f FieldChange, why string) {
	p.left = append(p.left, fmt.Sprintf(
		"%s %s: %s (%s)",
		c.Kind, c.Name(), f.Name, why,
	))
}

// campaign writes a campaign's fields in it.
func (p *puller) campaign(s *Schema, c Change) {
	name := c.Path
	campaign, has := p.config.Campaigns[name]
	if !has {
		return
	}
	var fields []FieldChange
	for _, f := range c.Fields {
		var (
			list, _ = f.From.([]any)
			edit    = Pulled{
				Section: SectionCampaigns,
				Name:    name,
				Path:    []any{f.Name},
				Schema:  f.Schema,
				Value:   f.From,
			}
		)
		switch f.Name {
		case "geo":
			campaign.Geo = codes(list, len(p.config.Defaults.Geo) > 0, func(s string) (iso.Country, error) {
				return iso.ParseCountry(iso.Alpha2, s)
			})
			edit.Remove = campaign.Geo == nil
		case "languages":
			campaign.Languages = codes(list, len(p.config.Defaults.Languages) > 0, func(s string) (iso.Language, error) {
				return iso.ParseLanguage(iso.Alpha2, s)
			})
			edit.Remove = campaign.Languages == nil
		default:
			fields = append(fields, f)
			continue
		}
		if edit.Remove {
			edit.Value = nil
		} else {
			edit.Value = slices.Clone(list)
			if list == nil {
				edit.Value = []any{}
			}
		}
		p.edits = append(p.edits, edit)
	}
	block := p.block(s, c, fields, campaign.Platforms[p.platform], name, Pulled{
		Section: SectionCampaigns,
		Name:    name,
		Path:    []any{p.platform},
	})
	campaign.Platforms = maps.Clone(campaign.Platforms)
	campaign.Platforms[p.platform] = block
	p.config.Campaigns[name] = campaign
}

// codes is a campaign's list of countries or languages as the platform
// has it: nil, which is not written, for one of nothing where there are
// no defaults to take, and a list otherwise, though it be of nothing.
func codes[T ~string](list []any, defaults bool, parse func(string) (T, error)) []T {
	if len(list) == 0 && !defaults {
		return nil
	}
	ret := []T{}
	for _, v := range list {
		s, _ := v.(string)
		code, err := parse(s)
		if err != nil {
			code = T(s)
		}
		ret = append(ret, code)
	}
	return ret
}

// ad writes an ad's fields in it, where one ad group alone has the ad.
func (p *puller) ad(s *Schema, c Change, name string) {
	ad, has := p.config.Ads[name]
	if !has {
		return
	}
	var uses int
	for _, campaign := range p.config.Campaigns {
		if _, of := campaign.Platforms[p.platform]; !of {
			continue
		}
		for _, use := range campaign.Groups {
			if slices.Contains(use.Ads, name) {
				uses++
			}
		}
	}
	var fields []FieldChange
	for _, f := range c.Fields {
		switch {
		case uses > 1:
			p.leave(c, f, fmt.Sprintf(
				"ad %q is in %d ad groups, and has one value for them all",
				name, uses,
			))
		case f.Name == "url":
			ad.URL, _ = f.From.(string)
			p.edits = append(p.edits, Pulled{
				Section: SectionAds,
				Name:    name,
				Path:    []any{"url"},
				Schema:  f.Schema,
				Value:   f.From,
			})
		default:
			fields = append(fields, f)
		}
	}
	block := p.block(s, c, fields, ad.Platforms[p.platform], name, Pulled{
		Section: SectionAds,
		Name:    name,
		Path:    []any{p.platform},
	})
	ad.Platforms = maps.Clone(ad.Platforms)
	ad.Platforms[p.platform] = block
	p.config.Ads[name] = ad
}

// shared writes the fields of an object campaigns share in it.
func (p *puller) shared(s PlatformSchema, c Change) {
	for i := range s.Shared {
		shared := &s.Shared[i]
		object, has := p.config.Shared[shared.Section][c.Name()]
		if shared.Kind != c.Kind || !has {
			continue
		}
		block := p.block(&shared.Schema, c, c.Fields, object.Platforms[p.platform], "", Pulled{
			Section: shared.Section,
			Name:    c.Name(),
			Path:    []any{p.platform},
		})
		object.Platforms = maps.Clone(object.Platforms)
		object.Platforms[p.platform] = block
		p.config.Shared[shared.Section] = maps.Clone(p.config.Shared[shared.Section])
		p.config.Shared[shared.Section][c.Name()] = object
	}
}

// block returns an object's block with the fields of a change as the
// platform has them, and notes each as written at the place given, under
// which the field's own names go. A field the platform has not set, or
// has as what it is where it is not written, is taken out; key is the
// name an object has where it writes none.
func (p *puller) block(s *Schema, c Change, fields []FieldChange, block Block, key string, at Pulled) Block {
	for _, f := range fields {
		if f.Schema.assets() {
			p.leave(c, f, "an image is not written from an account")
			continue
		}
		var (
			names = strings.Split(f.Name, ".")
			edit  = at
		)
		edit.Path = slices.Clone(at.Path)
		for _, name := range names {
			edit.Path = append(edit.Path, name)
		}
		edit.Schema = f.Schema
		if p.unset(s, block, f, key) {
			if required(s, block, names) {
				p.leave(c, f, "the account has none, and the configuration is to have one")
				continue
			}
			edit.Remove = true
			block = without(block, names)
		} else {
			edit.Value = f.From
			block = with(block, names, f.From)
		}
		p.edits = append(p.edits, edit)
	}
	return block
}

// unset reports whether a field is one the platform has nothing to write
// of: it is not set there, or is the field's default, or the name an
// object has that writes none.
func (p *puller) unset(s *Schema, block Block, f FieldChange, key string) bool {
	if f.From == nil {
		return true
	}
	if name, _ := f.From.(string); f.Name == "name" && key != "" && name == key {
		return true
	}
	field := fieldAt(s, block, strings.Split(f.Name, "."))
	return field != nil && field.Default != nil && f.Schema.Equal(f.From, field.Default)
}

// group writes what an ad group has otherwise than its group in the link
// the campaign has to the group: null where the group writes a field the
// ad group has not set, and nothing where the two are the same.
func (p *puller) group(s *Schema, c Change, campaignName, groupName string) {
	campaign, has := p.config.Campaigns[campaignName]
	if !has {
		return
	}
	i := slices.IndexFunc(campaign.Groups, func(use GroupUse) bool {
		return use.Use == groupName
	})
	if i < 0 {
		return
	}
	var (
		base = p.config.Groups[groupName].Platforms[p.platform]
		over = campaign.Groups[i].With[p.platform]
		at   = []any{"groups", i, "with", p.platform}
	)
	for _, f := range c.Fields {
		if f.Schema.assets() {
			p.leave(c, f, "an image is not written from an account")
			continue
		}
		var (
			names           = strings.Split(f.Name, ".")
			written, writes = lookup(base, names)
			unset           = p.unset(s, merged(base, over), f, groupName)
			edit            = Pulled{
				Section: SectionCampaigns,
				Name:    campaignName,
				Schema:  f.Schema,
			}
		)
		for _, name := range names {
			at = append(at, name)
		}
		edit.Path = slices.Clone(at)
		at = at[:4]
		switch {
		case unset && writes:
			// The group writes it, and here it is not set.
			over = with(over, names, nil)
		case unset, writes && f.Schema.Equal(written, f.From):
			// As the group has it, or as neither has.
			edit.Remove = true
			over = without(over, names)
			// What is left with nothing in it is not written either.
			for n := len(names) - 1; n > 0; n-- {
				inner, _ := lookup(over, names[:n])
				if obj, _ := inner.(map[string]any); len(obj) > 0 {
					break
				}
				over = without(over, names[:n])
				edit.Path = edit.Path[:len(edit.Path)-1]
			}
		default:
			edit.Value = f.From
			over = with(over, names, f.From)
		}
		p.edits = append(p.edits, edit)
	}
	// A link is the campaign's own, and is written again whole.
	campaign.Groups = slices.Clone(campaign.Groups)
	use := campaign.Groups[i]
	use.With = maps.Clone(use.With)
	switch {
	case len(over) > 0:
		if use.With == nil {
			use.With = make(map[string]Block)
		}
		use.With[p.platform] = over
	case use.With != nil:
		delete(use.With, p.platform)
		// The last edit took out what the platform's part had last,
		// and takes out the part with it, and the with it was all of.
		if n := len(p.edits); n > 0 && p.edits[n-1].Remove {
			p.edits[n-1].Path = []any{"groups", i, "with", p.platform}
			if len(use.With) == 0 {
				p.edits[n-1].Path = []any{"groups", i, "with"}
			}
		}
		if len(use.With) == 0 {
			use.With = nil
		}
	}
	campaign.Groups[i] = use
	p.config.Campaigns[campaignName] = campaign
}

// assets reports whether a value the schema describes is an asset or a
// list of them.
func (s *Schema) assets() bool {
	return s.Type == TypeAsset || s.Type == TypeList && s.Elem.Type == TypeAsset
}

// fieldAt is the field of an object's schema that names lead to, through
// the objects it is in, or nil.
func fieldAt(s *Schema, block Block, names []string) *Field {
	s = s.Of(block)
	for i, name := range names {
		if s == nil {
			return nil
		}
		f := s.field(name)
		if f == nil || i == len(names)-1 {
			return f
		}
		block, _ = block[name].(map[string]any)
		s = f.Schema.Of(block)
	}
	return nil
}

// required reports whether the field names lead to is one its object is
// not read without.
func required(s *Schema, block Block, names []string) bool {
	f := fieldAt(s, block, names)
	return f != nil && f.Required
}

// lookup is the value names lead to in a block, through the objects it
// is in.
func lookup(block Block, names []string) (v any, has bool) {
	for i, name := range names {
		v, has = block[name]
		if !has || i == len(names)-1 {
			return v, has
		}
		block, _ = v.(map[string]any)
	}
	return nil, false
}

// with returns a block with a value where names lead to, and without
// returns one that has nothing there. The block they are given is left as
// it is, and so are the objects in it.
func with(block Block, names []string, v any) Block {
	ret := maps.Clone(block)
	if ret == nil {
		ret = make(Block)
	}
	if len(names) == 1 {
		ret[names[0]] = v
		return ret
	}
	inner, _ := ret[names[0]].(map[string]any)
	ret[names[0]] = map[string]any(with(inner, names[1:], v))
	return ret
}

func without(block Block, names []string) Block {
	if _, has := lookup(block, names); !has {
		return block
	}
	ret := maps.Clone(block)
	if len(names) == 1 {
		delete(ret, names[0])
		return ret
	}
	inner, _ := ret[names[0]].(map[string]any)
	ret[names[0]] = map[string]any(without(inner, names[1:]))
	return ret
}
