package adfile

import (
	"maps"
	"slices"
	"strings"

	"adfile.dev/adfile/iso"
)

// Action is what a [Change] does to an object.
type Action uint8

// The actions of a change.
const (
	// ActionCreate makes an object the platform does not have.
	ActionCreate Action = iota + 1

	// ActionUpdate sets fields of an object the platform has.
	ActionUpdate

	// ActionRemove removes an object the configuration no longer has.
	ActionRemove
)

// The kinds of object a change is to.
const (
	KindCampaign = "campaign"
	KindGroup    = "group"
	KindAd       = "ad"
)

// Change is a difference between the configuration and a platform: what it
// takes to make an object there what the configuration says.
type Change struct {
	Action Action

	// Kind is the kind of the object: [KindCampaign], [KindGroup] or
	// [KindAd], or what a platform calls one of the objects campaigns
	// share ([SharedSchema]).
	Kind string

	// Path is the object's [Path] in the configuration, or its
	// [SharedPath].
	Path string

	// ID is the object's id on the platform, empty for one to create.
	ID string

	// Account is an optional name of the account the object is in, for
	// whoever compares account by account to keep. Diff leaves it empty.
	Account string

	// Fields is what an update sets, in the order of the schema.
	Fields []FieldChange

	// CampaignID is the id on the platform of the campaign a group or an
	// ad is in, and ParentID that of what it is directly under: its
	// campaign for a group, its group for an ad. Each is empty where that
	// object is not on the platform and is to create too.
	CampaignID string
	ParentID   string

	// Implied says, of a remove, that the object goes with one above it
	// that is removed: it is in the plan to be seen, and takes no doing of
	// its own.
	Implied bool

	// Block is the object's block on the platform, which Schema describes,
	// URL an ad's landing page, and Geo and Languages a campaign's: in a
	// create the whole of what is to be made, as the configuration has
	// it, and in a remove the whole of what goes, as the platform has it.
	Schema    *Schema
	Block     Block
	URL       string
	Geo       []iso.Country
	Languages []iso.Language
}

// FieldChange is a field the platform has another value of than the
// configuration.
type FieldChange struct {
	// Name is the field's name, with the names of the objects it is in
	// before it: "bidding.target_cpa".
	Name string

	// Schema describes the values.
	Schema *Schema

	// Immutable says that the platform does not change the field of an
	// object it has: the change takes another object.
	Immutable bool

	// ReadOnly says that the platform does not let the field be set: the
	// change is one to see, and not one to make.
	ReadOnly bool

	// From is the platform's value, nil when it has none, and To the
	// configuration's.
	From any
	To   any
}

// Name returns what a plan calls the object, after its kind: its path, or
// of an object campaigns share its name in the configuration.
func (c Change) Name() string {
	if rest, ok := strings.CutPrefix(c.Path, "@"+c.Kind+"/"); ok {
		return rest
	}
	return c.Path
}

// Shared reports whether the object is one campaigns share.
func (c Change) Shared() bool {
	return strings.HasPrefix(c.Path, "@")
}

// Writable returns the change without what is read-only: an update without
// the fields the platform does not let be set, and a create without them in
// the block of what it makes. ok is false for an update that has nothing
// left to set.
//
// It looks at the fields of the object itself, and not at those of the
// objects within it.
func (c Change) Writable() (w Change, ok bool) {
	switch c.Action {
	case ActionCreate:
		// What is left to the platform is not said to it, whatever
		// object of the block it is in.
		if hasUnmanaged(c.Block) {
			c.Block = managed(c.Block)
		}
		for _, f := range c.Schema.readOnly(c.Block) {
			if _, has := c.Block[f]; !has {
				continue
			}
			if w.Block == nil {
				w = c
				w.Block = maps.Clone(c.Block)
			}
			delete(w.Block, f)
		}
		if w.Block == nil {
			return c, true
		}
		return w, true
	case ActionUpdate:
		w = c
		w.Fields = nil
		for _, f := range c.Fields {
			if f.ReadOnly {
				continue
			}
			// An object that is set whole is set without what of it
			// is left to the platform.
			if obj, isObject := f.To.(map[string]any); isObject {
				f.To = managed(obj)
			}
			w.Fields = append(w.Fields, f)
		}
		return w, len(w.Fields) > 0
	}
	return c, true
}

// readOnly returns the names of the read-only fields of what a block is.
func (s *Schema) readOnly(b Block) (names []string) {
	if s == nil {
		return nil
	}
	s = s.Of(b)
	if s == nil {
		return nil
	}
	for i := range s.Fields {
		if s.Fields[i].ReadOnly {
			names = append(names, s.Fields[i].Name)
		}
	}
	return names
}

// Diff returns what it takes to make a platform's objects what the
// configuration says: desired is the configuration expanded, live what the
// platform has, and ids the platform's part of the lock.
//
// An object is the one with its id; names are not compared to find it. An
// object the configuration has without an id, or with one the platform no
// longer has, is created. An object the lock has that the configuration no
// longer does is removed, if it is still there. Everything else the platform
// has is left out of it.
//
// Every field of an object the two have is compared. One the configuration
// does not write, or writes null, is its default, and is not set where it
// has none: a value the platform has of it is a difference then, which
// takes it away. A name that is not written is the object's own in the
// configuration. A list is compared whole, in whatever order its elements
// are.
func Diff(s PlatformSchema, platform string, desired, live Tree, ids map[string]string) (changes []Change) {
	var (
		liveCampaigns = make(map[string]TreeCampaign)
		liveGroups    = make(map[string]TreeGroup)
		liveAds       = make(map[string]TreeAd)
	)
	for _, c := range live.Campaigns {
		liveCampaigns[c.ID] = c
		for _, g := range c.Groups {
			liveGroups[g.ID] = g
			for _, a := range g.Ads {
				liveAds[a.ID] = a
			}
		}
	}
	paths := make(map[string]bool)
	// What campaigns share is made before the campaigns that name it,
	// and removed after them.
	changes, sharedRemoved := diffShared(s, desired, live, ids)
	// add adds the change it takes to make an object what the
	// configuration says: c names the object and has what a create makes.
	add := func(c Change, there bool, fields []FieldChange) {
		paths[c.Path] = true
		switch {
		case !there:
			c.Action = ActionCreate
			c.ID = ""
			c.Block = defaulted(c.Schema, c.Block)
			changes = append(changes, c)
		case len(fields) > 0:
			c.Action = ActionUpdate
			c.Fields = fields
			c.Schema, c.Block, c.URL, c.Geo, c.Languages = nil, nil, "", nil, nil
			changes = append(changes, c)
		}
	}
	// id is an object's id if the object is on the platform.
	id := func(id string, there bool) string {
		if !there {
			return ""
		}
		return id
	}
	for _, c := range desired.Campaigns {
		lc, there := liveCampaigns[c.ID]
		there = there && c.ID != ""
		var fields []FieldChange
		if there {
			fields = diffLists(fields, "geo", c.Campaign.Geo, lc.Campaign.Geo)
			fields = diffLists(fields, "languages", c.Campaign.Languages, lc.Campaign.Languages)
			block := named(&s.Campaign, c.Campaign.Platforms[platform], c.Name)
			fields = diffBlocks(fields, "", &s.Campaign, block, lc.Campaign.Platforms[platform])
		}
		add(Change{
			Kind:      KindCampaign,
			Path:      Path(c.Name),
			ID:        c.ID,
			Schema:    &s.Campaign,
			Block:     c.Campaign.Platforms[platform],
			Geo:       c.Campaign.Geo,
			Languages: c.Campaign.Languages,
		}, there, fields)

		for _, g := range c.Groups {
			// What is under an object to create is to create too.
			lg, groupThere := liveGroups[g.ID]
			groupThere = groupThere && there && g.ID != ""
			var fields []FieldChange
			if groupThere {
				block := named(&s.Group, g.Group.Platforms[platform], g.Name)
				fields = diffBlocks(fields, "", &s.Group, block, lg.Group.Platforms[platform])
			}
			add(Change{
				Kind:       KindGroup,
				Path:       Path(c.Name, g.Name),
				ID:         g.ID,
				CampaignID: id(c.ID, there),
				ParentID:   id(c.ID, there),
				Schema:     &s.Group,
				Block:      g.Group.Platforms[platform],
			}, groupThere, fields)

			for _, a := range g.Ads {
				la, adThere := liveAds[a.ID]
				adThere = adThere && groupThere && a.ID != ""
				var fields []FieldChange
				if adThere {
					if a.Ad.URL != "" && a.Ad.URL != la.Ad.URL {
						fields = append(fields, FieldChange{
							Name:   "url",
							Schema: &Schema{Type: TypeString},
							From:   la.Ad.URL,
							To:     a.Ad.URL,
						})
					}
					block := named(&s.Ad, a.Ad.Platforms[platform], a.Name)
					fields = diffBlocks(fields, "", &s.Ad, block, la.Ad.Platforms[platform])
				}
				add(Change{
					Kind:       KindAd,
					Path:       Path(c.Name, g.Name, a.Name),
					ID:         a.ID,
					CampaignID: id(c.ID, there),
					ParentID:   id(g.ID, groupThere),
					Schema:     &s.Ad,
					Block:      a.Ad.Platforms[platform],
					URL:        a.Ad.URL,
				}, adThere, fields)
			}
		}
	}
	// What the lock has and the configuration no longer does is removed.
	// Each change has the object as the platform has it, for whoever is to
	// agree to see what goes. What is under an object that is removed goes
	// with it, and is marked so: nothing is to be done about it on its own.
	//
	// The lock may have an object under more than one path, a name it had
	// once beside the one it has. An object is removed once, under the
	// first of its paths, and not at all where the configuration has it
	// under another: it is the id that says what an object is.
	type object struct {
		depth int
		id    string
	}
	of := func(path string) object {
		return object{
			depth: strings.Count(path, "/"),
			id:    ids[path],
		}
	}
	settled := make(map[object]bool)
	for path := range paths {
		if _, locked := ids[path]; locked {
			settled[of(path)] = true
		}
	}
	for _, path := range slices.Sorted(maps.Keys(ids)) {
		// An asset is not an object of the tree, and is left on a
		// platform when nothing names it; nor is a shared object, which
		// is compared on its own.
		if paths[path] || strings.HasPrefix(path, "@") {
			continue
		}
		if settled[of(path)] {
			continue
		}
		settled[of(path)] = true
		c := Change{
			Action:  ActionRemove,
			Path:    path,
			ID:      ids[path],
			Implied: removedAbove(path, ids, paths),
		}
		var there bool
		switch strings.Count(path, "/") {
		case 0:
			var lc TreeCampaign
			lc, there = liveCampaigns[c.ID]
			c.Kind = KindCampaign
			c.Schema = &s.Campaign
			c.Block = lc.Campaign.Platforms[platform]
			c.Geo, c.Languages = lc.Campaign.Geo, lc.Campaign.Languages
		case 1:
			var lg TreeGroup
			lg, there = liveGroups[c.ID]
			c.Kind = KindGroup
			c.Schema = &s.Group
			c.Block = lg.Group.Platforms[platform]
		default:
			var la TreeAd
			la, there = liveAds[c.ID]
			c.Kind = KindAd
			c.Schema = &s.Ad
			c.Block = la.Ad.Platforms[platform]
			c.URL = la.Ad.URL
		}
		if !there {
			continue
		}
		changes = append(changes, c)
	}
	return append(changes, sharedRemoved...)
}

// Same reports whether an object the platform has is what the configuration
// says of one: every field the configuration has written, the platform has
// with that value. It is how an object to create is seen to be one to
// remove under another name.
func Same(s *Schema, desired, live Block) bool {
	s = s.Of(desired)
	if s == nil {
		return true
	}
	for i := range s.Fields {
		f := &s.Fields[i]
		d, has := desired[f.Name]
		if !has || f.Computed || isUnmanaged(d) {
			continue
		}
		dObj, _ := d.(map[string]any)
		lObj, _ := live[f.Name].(map[string]any)
		if f.Schema.Type == TypeObject && lObj != nil {
			if !Same(&f.Schema, dObj, lObj) {
				return false
			}
			continue
		}
		if !f.Schema.Equal(d, live[f.Name]) {
			return false
		}
	}
	return true
}

// defaulted is the block an object is made with: what it writes, and of
// what it does not, each default that is a value, so that the platform is
// told it and the plan shows it. A default that is the same as nothing,
// as false or a list of nothing, is not added.
func defaulted(s *Schema, block Block) Block {
	if s = s.Of(block); s == nil {
		return block
	}
	ret := block
	for i := range s.Fields {
		f := &s.Fields[i]
		if block[f.Name] != nil || f.Default == nil || f.Schema.Equal(f.Default, nil) {
			continue
		}
		if len(ret) == len(block) {
			ret = maps.Clone(block)
		}
		if ret == nil {
			ret = Block{}
		}
		ret[f.Name] = f.Default
	}
	return ret
}

// named is the block of an object with the name it has on the platform
// where it writes none: the one it has in the configuration, which is
// what it is made with.
func named(s *Schema, block Block, name string) Block {
	s = s.Of(block)
	if s == nil || block["name"] != nil {
		return block
	}
	for i := range s.Fields {
		f := &s.Fields[i]
		if f.Name != "name" || f.Schema.Type != TypeString || f.Schema.Value != "" {
			continue
		}
		ret := maps.Clone(block)
		if ret == nil {
			ret = Block{}
		}
		ret["name"] = name
		return ret
	}
	return block
}

// removedAbove reports whether an object above the one at path is in the
// lock and no longer in the configuration, and so removed with it.
func removedAbove(path string, ids map[string]string, paths map[string]bool) bool {
	for {
		i := strings.LastIndexByte(path, '/')
		if i < 0 {
			return false
		}
		path = path[:i]
		if _, locked := ids[path]; locked && !paths[path] {
			return true
		}
	}
}

// diffBlocks appends the fields that desired and live have another value
// of, every field of the schema being compared. A field that is not
// written, or is written null, is the default its schema has for it, and
// is not set where it has none. An object both have is compared field by
// field, by the same rule.
func diffBlocks(fields []FieldChange, prefix string, s *Schema, desired, live Block) []FieldChange {
	// Of the things an object may be, the fields compared are those of
	// what the configuration says it is.
	s = s.Of(desired)
	if s == nil {
		return fields
	}
	for i := range s.Fields {
		f := &s.Fields[i]
		if f.Computed {
			continue
		}
		// What is not written is the field's default, or not set where
		// it has none: nil, which is the same as a value that is zero.
		d, has := desired[f.Name]
		// What is left to the platform is what the platform has.
		if isUnmanaged(d) {
			continue
		}
		if !has || d == nil {
			d, has = f.Default, false
		}
		// What cannot be set is not shown as differing from what nobody
		// wrote.
		if !has && f.ReadOnly {
			continue
		}
		l, there := live[f.Name]
		if !there {
			l = f.Default
		}
		name := prefix + f.Name
		if f.Schema.Type == TypeObject && there && has {
			dObj, _ := d.(map[string]any)
			lObj, _ := l.(map[string]any)
			fields = diffBlocks(fields, name+".", &f.Schema, dObj, lObj)
			continue
		}
		// An object the platform has none of is set whole, less what
		// of it is left to the platform.
		if obj, isObject := d.(map[string]any); isObject {
			d = managed(obj)
		}
		if f.Schema.Equal(d, l) {
			continue
		}
		fields = append(fields, FieldChange{
			Name:      name,
			Schema:    &f.Schema,
			Immutable: f.Immutable,
			ReadOnly:  f.ReadOnly,
			From:      l,
			To:        d,
		})
	}
	return fields
}

// diffLists appends a core list of a campaign that the platform has other
// members of, in whatever order. A list the configuration does not have
// has nothing, as one it writes empty.
func diffLists[T ~string](fields []FieldChange, name string, desired, live []T) []FieldChange {
	d, l := slices.Sorted(slices.Values(desired)), slices.Sorted(slices.Values(live))
	if slices.Equal(d, l) {
		return fields
	}
	s := &Schema{
		Type: TypeList,
		Elem: &Schema{Type: TypeString},
	}
	return append(fields, FieldChange{
		Name:   name,
		Schema: s,
		From:   anys(live),
		To:     anys(desired),
	})
}

// anys is a list of codes as the values of a change, which are those of
// the configuration: each a text.
func anys[T ~string](list []T) []any {
	if list == nil {
		return nil
	}
	ret := make([]any, len(list))
	for i, s := range list {
		ret[i] = string(s)
	}
	return ret
}

// Equal reports whether two values of the schema are the same. A value that
// is absent is the same as the zero one: a false, an empty list. Decimals
// are compared as numbers, and lists in whatever order their elements are.
func (s *Schema) Equal(a, b any) bool {
	// A field left to the platform is the same as another that is, and
	// as no value.
	if isUnmanaged(a) || isUnmanaged(b) {
		return isUnmanaged(a) && isUnmanaged(b)
	}
	switch s.Type {
	case TypeEnum:
		// The same when they are the same one of the things they may be,
		// and equal as that; or when neither is there.
		va, vb := s.Of(a), s.Of(b)
		if a == nil && b == nil {
			return true
		}
		return va != nil && va == vb && va.Equal(a, b)
	case TypeString, TypeAsset, TypeRef:
		x, _ := a.(string)
		y, _ := b.(string)
		return x == y
	case TypeBool:
		x, _ := a.(bool)
		y, _ := b.(bool)
		return x == y
	case TypeInt:
		x, _ := a.(int64)
		y, _ := b.(int64)
		return x == y
	case TypeDecimal:
		x, _ := a.(string)
		y, _ := b.(string)
		return canonical(x) == canonical(y)
	case TypeList:
		// The order of a list says nothing on a platform: keywords,
		// headlines and sitelinks are sets there. So each element is
		// matched with one of the other list, wherever it is.
		x, _ := a.([]any)
		y, _ := b.([]any)
		if len(x) != len(y) {
			return false
		}
		matched := make([]bool, len(y))
		for _, e := range x {
			i := slices.IndexFunc(y, func(o any) bool {
				return s.Elem.Equal(e, o)
			})
			for i >= 0 && matched[i] {
				next := slices.IndexFunc(y[i+1:], func(o any) bool {
					return s.Elem.Equal(e, o)
				})
				if next < 0 {
					i = -1
					break
				}
				i += 1 + next
			}
			if i < 0 {
				return false
			}
			matched[i] = true
		}
		return true
	case TypeObject:
		x, _ := a.(map[string]any)
		y, _ := b.(map[string]any)
		for i := range s.Fields {
			f := &s.Fields[i]
			if f.Computed {
				continue
			}
			if !f.Schema.Equal(x[f.Name], y[f.Name]) {
				return false
			}
		}
		return true
	}
	return false
}

// canonical is a decimal without the zeros that say nothing: 2.50 is 2.5,
// and nothing is 0.
func canonical(d string) string {
	if strings.Contains(d, ".") {
		d = strings.TrimRight(d, "0")
		d = strings.TrimSuffix(d, ".")
	}
	if d == "" || d == "-" {
		return "0"
	}
	return d
}
