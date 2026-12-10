package adfile

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// Tree is campaigns as a platform holds them: every ad group in one
// campaign, every ad in one ad group.
type Tree struct {
	Campaigns []TreeCampaign

	// Shared is the objects of the account that campaigns share, which
	// a campaign's block names: by their names in a tree expanded from
	// the configuration, and by their ids in one a platform read.
	Shared []TreeShared
}

// TreeCampaign is a campaign of a [Tree].
type TreeCampaign struct {
	// ID is the campaign's id on the platform, empty for a campaign that is
	// not there yet.
	ID string

	// Name is the campaign's name: on the platform in a tree read from it,
	// in the configuration in one expanded from that.
	Name string

	// Campaign is the campaign without its links, which are Groups here.
	Campaign Campaign

	Groups []TreeGroup
}

// TreeGroup is an ad group of a [Tree].
type TreeGroup struct {
	// ID is the ad group's id on the platform, empty for one that is not
	// there yet.
	ID string

	// Name is the ad group's name, as a campaign's is.
	Name string

	Group Group
	Ads   []TreeAd
}

// TreeAd is an ad of a [Tree].
type TreeAd struct {
	// ID is the ad's id on the platform, empty for one that is not there
	// yet.
	ID string

	// Name is a few words to name the ad after in a tree read from a
	// platform, as platforms name none, and the ad's name in the
	// configuration in one expanded from that.
	Name string

	Ad Ad
}

// Sparse takes out of the blocks of a tree read from a platform every
// field that has there the default its schema gives it, which a
// configuration does not write.
func (t *Tree) Sparse(platform string, s PlatformSchema) {
	sparse := func(s *Schema, block Block) {
		if s = s.Of(block); s == nil {
			return
		}
		for i := range s.Fields {
			f := &s.Fields[i]
			v, has := block[f.Name]
			if has && f.Default != nil && f.Schema.Equal(v, f.Default) {
				delete(block, f.Name)
			}
		}
	}
	for i := range t.Campaigns {
		c := &t.Campaigns[i]
		sparse(&s.Campaign, c.Campaign.Platforms[platform])
		for j := range c.Groups {
			g := &c.Groups[j]
			sparse(&s.Group, g.Group.Platforms[platform])
			for k := range g.Ads {
				sparse(&s.Ad, g.Ads[k].Ad.Platforms[platform])
			}
		}
	}
	for i := range t.Shared {
		if shared := s.SharedOf(t.Shared[i].Section); shared != nil {
			sparse(&shared.Schema, t.Shared[i].Block)
		}
	}
}

// Fold turns a tree into a configuration: every ad group becomes a group and
// every ad an ad, and those that are the same in every field become one,
// linked from each place it was.
//
// Objects are named after their names in the tree, lowercased and with
// dashes for anything but letters and digits. Two different groups of one
// name get their campaign's name in front; any other clash of names is
// settled by a number at the end.
//
// It also returns the id on the platform of every object that has one, by
// the object's [Path] in the configuration: what a [Lock] keeps.
func Fold(t Tree) (c Config, ids map[string]string) {
	c = Config{
		Campaigns: make(map[string]Campaign),
		Groups:    make(map[string]Group),
		Ads:       make(map[string]Ad),
	}
	ids = make(map[string]string)
	keep := func(id string, names ...string) {
		if id != "" {
			ids[Path(names...)] = id
		}
	}
	// Group names that more than one distinct group carries.
	var (
		seen    = make(map[string]string)
		clashes = make(map[string]bool)
	)
	for _, tc := range t.Campaigns {
		for _, tg := range tc.Groups {
			name, content := Slug(tg.Name), fingerprint(tg.Group)
			if prev, has := seen[name]; has && prev != content {
				clashes[name] = true
			}
			seen[name] = content
		}
	}
	var (
		campaigns = make(names)
		groups    = make(names)
		ads       = make(names)

		// groupNames is the name each distinct group was given, by content.
		groupNames = make(map[string]string)
	)
	for i, tc := range t.Campaigns {
		// A campaign is never merged with another, so its position makes
		// its content distinct.
		campaignName := campaigns.assign(Slug(tc.Name), fmt.Sprint(i))
		campaign := tc.Campaign
		campaign.Groups = nil
		keep(tc.ID, campaignName)
		for _, tg := range tc.Groups {
			content := fingerprint(tg.Group)
			groupName, has := groupNames[content]
			if !has {
				groupName = Slug(tg.Name)
				if clashes[groupName] {
					groupName = campaignName + "-" + groupName
				}
				groupName = groups.assign(groupName, content)
				groupNames[content] = groupName
			}
			c.Groups[groupName] = tg.Group
			keep(tg.ID, campaignName, groupName)

			use := GroupUse{
				Use: groupName,
			}
			for _, ta := range tg.Ads {
				content := fingerprint(ta.Ad)
				adName := ads.assign(Slug(ta.Name), content)
				// The same ad twice in one ad group is two ads there, and
				// so two here.
				for n := 2; slices.Contains(use.Ads, adName); n++ {
					content = fmt.Sprintf("%s#%d", fingerprint(ta.Ad), n)
					adName = ads.assign(Slug(ta.Name), content)
				}
				c.Ads[adName] = ta.Ad
				keep(ta.ID, campaignName, groupName, adName)
				use.Ads = append(use.Ads, adName)
			}
			campaign.Groups = append(campaign.Groups, use)
		}
		c.Campaigns[campaignName] = campaign
	}
	// A shared object is one by its name, which [Tree.NameShared] gave.
	for _, ts := range t.Shared {
		if c.Shared == nil {
			c.Shared = make(map[string]map[string]Shared)
		}
		if c.Shared[ts.Section] == nil {
			c.Shared[ts.Section] = make(map[string]Shared)
		}
		c.Shared[ts.Section][ts.Name] = Shared{
			Platforms: map[string]Block{
				ts.Platform: ts.Block,
			},
		}
		if ts.ID != "" {
			ids[SharedPath(ts.Kind, ts.Name)] = ts.ID
		}
	}
	return c, ids
}

// names maps each name given out to the content it was given for.
type names map[string]string

// assign returns the name for content: base if it is free or already names
// the same content, else base with the first number that is.
func (n names) assign(base, content string) string {
	name := base
	for i := 2; ; i++ {
		prev, has := n[name]
		if !has || prev == content {
			n[name] = content
			return name
		}
		name = fmt.Sprintf("%s-%d", base, i)
	}
}

// fingerprint is a string that two values share only when they are equal in
// every field.
func fingerprint(v any) string {
	p, err := json.Marshal(v)
	if err != nil {
		// Blocks hold only what a Schema describes, all of which encodes.
		panic(err)
	}
	return string(p)
}

// Slug returns s as an object's name: lowercase letters and digits, with one
// dash for each run of anything else, and "unnamed" where nothing is left.
func Slug(s string) string {
	var sb strings.Builder
	dash := false
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			dash = sb.Len() > 0
			continue
		}
		if dash {
			sb.WriteByte('-')
			dash = false
		}
		sb.WriteRune(unicode.ToLower(r))
	}
	if sb.Len() == 0 {
		return "unnamed"
	}
	return sb.String()
}
