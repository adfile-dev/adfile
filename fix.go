package adfile

import (
	"maps"
	"reflect"
	"slices"
	"strings"

	"adfile.dev/adfile/iso"
)

// The sections of a configuration that hold the objects a fix changes, as
// [ConfigError] names them.
const (
	SectionCampaigns = "campaigns"
	SectionGroups    = "groups"
	SectionAds       = "ads"
)

// UTMFix is the UTM parameters of an object that [LiftUTM] changes: those
// it has, and those it is to have.
type UTMFix struct {
	// Section and Name are where the object is: "ads", "launch-msg".
	Section string
	Name    string

	From UTM
	To   UTM
}

// utmUse is an ad where a campaign has it: in a group it links.
type utmUse struct {
	campaign string
	group    string
	ad       string
}

// inCampaign, inGroup and isAd are the names of a use, for what is told a
// use's object by a function.
func (u utmUse) inCampaign() string { return u.campaign }
func (u utmUse) inGroup() string    { return u.group }
func (u utmUse) isAd() string       { return u.ad }

// LiftUTM returns a configuration whose UTM parameters are written where
// they are shared, and the objects it differs in, by section and name. A
// parameter that every ad of a campaign has with one value is the
// campaign's, where it has two groups or more, and one that every ad of a
// group has is the group's, where it has two ads or more: an object with
// one thing under it shares nothing with it, and keeps what is its own. The
// defaults are left as they are, as they are every platform's.
//
// Every ad has the parameters it had: only where they are written
// changes. A parameter that cannot be moved without that is left where it
// is: an ad is a template, and one that is in two groups has its
// parameters in both.
func LiftUTM(c Config) (Config, []UTMFix) {
	l := lifter{
		defaults:  c.Defaults.UTM,
		campaigns: make(map[string]UTM),
		groups:    make(map[string]UTM),
		ads:       make(map[string]UTM),
	}
	for name, campaign := range c.Campaigns {
		l.campaigns[name] = maps.Clone(campaign.UTM)
	}
	for name, group := range c.Groups {
		l.groups[name] = maps.Clone(group.UTM)
	}
	for name, ad := range c.Ads {
		l.ads[name] = maps.Clone(ad.UTM)
	}
	for _, campaign := range slices.Sorted(maps.Keys(c.Campaigns)) {
		for _, link := range c.Campaigns[campaign].Groups {
			if _, has := c.Groups[link.Use]; !has {
				continue
			}
			for _, ad := range link.Ads {
				if _, has := c.Ads[ad]; !has {
					continue
				}
				l.uses = append(l.uses, utmUse{
					campaign: campaign,
					group:    link.Use,
					ad:       ad,
				})
			}
		}
	}
	for _, name := range utmNames {
		l.lift(name)
	}

	var fixes []UTMFix
	fixed := c
	fixed.Campaigns = maps.Clone(c.Campaigns)
	fixed.Groups = maps.Clone(c.Groups)
	fixed.Ads = maps.Clone(c.Ads)
	for _, name := range slices.Sorted(maps.Keys(c.Campaigns)) {
		campaign := c.Campaigns[name]
		if to := l.campaigns[name]; !maps.Equal(campaign.UTM, to) {
			fixes = append(fixes, UTMFix{
				Section: SectionCampaigns,
				Name:    name,
				From:    campaign.UTM,
				To:      to,
			})
			campaign.UTM = to
			fixed.Campaigns[name] = campaign
		}
	}
	for _, name := range slices.Sorted(maps.Keys(c.Groups)) {
		group := c.Groups[name]
		if to := l.groups[name]; !maps.Equal(group.UTM, to) {
			fixes = append(fixes, UTMFix{
				Section: SectionGroups,
				Name:    name,
				From:    group.UTM,
				To:      to,
			})
			group.UTM = to
			fixed.Groups[name] = group
		}
	}
	for _, name := range slices.Sorted(maps.Keys(c.Ads)) {
		ad := c.Ads[name]
		if to := l.ads[name]; !maps.Equal(ad.UTM, to) {
			fixes = append(fixes, UTMFix{
				Section: SectionAds,
				Name:    name,
				From:    ad.UTM,
				To:      to,
			})
			ad.UTM = to
			fixed.Ads[name] = ad
		}
	}
	return fixed, fixes
}

// lifter is the UTM parameters of a configuration while they are lifted:
// those of each object, by its name, and where each ad is used.
type lifter struct {
	defaults  UTM
	campaigns map[string]UTM
	groups    map[string]UTM
	ads       map[string]UTM

	uses []utmUse
}

// lift moves a parameter to where it is shared.
func (l *lifter) lift(name string) {
	var (
		// before is what each use has of the parameter, and the three
		// that follow what each object has, to go back to.
		before    = l.values(name)
		campaigns = entries(l.campaigns, name)
		groups    = entries(l.groups, name)
		ads       = entries(l.ads, name)

		// The objects that are given the parameter here: one that turns
		// out to share nothing loses it again.
		addedCampaigns = make(map[string]bool)
		addedGroups    = make(map[string]bool)
	)
	// What every ad of a campaign has, the campaign has; and a group
	// likewise, wherever it is linked. Neither changes what an ad has,
	// as each has that value already.
	for campaign, value := range l.shared(name, utmUse.inCampaign, utmUse.inGroup) {
		_, written := l.campaigns[campaign][name]
		if written || l.defaults[name] == value {
			continue
		}
		set(l.campaigns, campaign, name, value)
		addedCampaigns[campaign] = true
	}
	for group, value := range l.shared(name, utmUse.inGroup, utmUse.isAd) {
		if _, written := l.groups[group][name]; written {
			continue
		}
		set(l.groups, group, name, value)
		addedGroups[group] = true
	}
	// A group's that every campaign it is in gives it anyway is not
	// written again, and an ad's that every place it is in gives it.
	redundant := func(of func(utmUse) string, own map[string]UTM, inherited func(utmUse) string) {
		same := make(map[string]bool)
		for _, u := range l.uses {
			key := of(u)
			value, written := own[key][name]
			if !written {
				continue
			}
			if _, seen := same[key]; !seen {
				same[key] = true
			}
			if inherited(u) != value {
				same[key] = false
			}
		}
		for key, is := range same {
			if is {
				unset(own, key, name)
			}
		}
	}
	redundant(utmUse.inGroup, l.groups, func(u utmUse) string {
		return l.campaignValue(u, name)
	})
	redundant(utmUse.isAd, l.ads, func(u utmUse) string {
		return l.groupValue(u, name)
	})
	// What was given the parameter and is read by no ad, as each has its
	// own all the same, is as it was.
	shadowed := func(of func(utmUse) string, added map[string]bool, own map[string]UTM, below func(utmUse) bool) {
		read := make(map[string]bool)
		for _, u := range l.uses {
			if !below(u) {
				read[of(u)] = true
			}
		}
		for key := range added {
			if !read[key] {
				unset(own, key, name)
			}
		}
	}
	adHas := func(u utmUse) bool {
		_, has := l.ads[u.ad][name]
		return has
	}
	shadowed(utmUse.inGroup, addedGroups, l.groups, adHas)
	shadowed(utmUse.inCampaign, addedCampaigns, l.campaigns, func(u utmUse) bool {
		_, has := l.groups[u.group][name]
		return has || adHas(u)
	})
	// Nothing an ad has is to change. Where it would, the parameter is
	// left as it was written.
	if !slices.Equal(before, l.values(name)) {
		restore(l.campaigns, name, campaigns)
		restore(l.groups, name, groups)
		restore(l.ads, name, ads)
	}
}

// shared returns the value of a parameter that the ads under each object
// share, by the object's name as of gives it of a use: one that every ad
// there has, that is not empty, and that at least two of what the object
// has share, which under gives of a use: the groups of a campaign, the ads
// of a group. An object with one thing under it shares nothing with it.
func (l *lifter) shared(name string, of, under func(utmUse) string) map[string]string {
	var (
		values = make(map[string]string)
		differ = make(map[string]bool)

		// has is what is under each object: what is there twice is
		// one, as it is written once.
		has = make(map[string]map[string]bool)
	)
	for _, u := range l.uses {
		key, value := of(u), l.value(u, name)
		if has[key] == nil {
			has[key] = make(map[string]bool)
		} else if values[key] != value {
			differ[key] = true
		}
		values[key] = value
		has[key][under(u)] = true
	}
	for key, value := range values {
		if differ[key] || len(has[key]) < 2 || value == "" {
			delete(values, key)
		}
	}
	return values
}

// values is what each use has of a parameter, in the order of the uses.
func (l *lifter) values(name string) []string {
	values := make([]string, len(l.uses))
	for i, u := range l.uses {
		values[i] = l.value(u, name)
	}
	return values
}

// value is what an ad has of a parameter where it is used: its own, or
// its group's, its campaign's, the defaults'. One that is taken out is
// empty, as one that nothing has.
func (l *lifter) value(u utmUse, name string) string {
	if v, has := l.ads[u.ad][name]; has {
		return v
	}
	return l.groupValue(u, name)
}

// groupValue is what an ad that has no parameter of its own is given.
func (l *lifter) groupValue(u utmUse, name string) string {
	if v, has := l.groups[u.group][name]; has {
		return v
	}
	return l.campaignValue(u, name)
}

// campaignValue is what a group that has no parameter of its own is given.
func (l *lifter) campaignValue(u utmUse, name string) string {
	if v, has := l.campaigns[u.campaign][name]; has {
		return v
	}
	return l.defaults[name]
}

// set gives an object a parameter.
func set(objects map[string]UTM, object, name, value string) {
	if objects[object] == nil {
		objects[object] = make(UTM)
	}
	objects[object][name] = value
}

// unset takes a parameter from an object. One that has none left has no
// parameters, as one that never had any.
func unset(objects map[string]UTM, object, name string) {
	delete(objects[object], name)
	if len(objects[object]) == 0 {
		objects[object] = nil
	}
}

// entries is what each object has of a parameter, of those that have it.
func entries(objects map[string]UTM, name string) map[string]string {
	has := make(map[string]string)
	for object, utm := range objects {
		if v, ok := utm[name]; ok {
			has[object] = v
		}
	}
	return has
}

// restore gives the objects a parameter as entries had it.
func restore(objects map[string]UTM, name string, was map[string]string) {
	for object := range objects {
		if v, has := was[object]; has {
			set(objects, object, name, v)
		} else {
			unset(objects, object, name)
		}
	}
}

// The lists of the defaults that [LiftDefaults] writes, as the
// configuration names them.
const (
	FieldGeo       = "geo"
	FieldLanguages = "languages"
)

// DefaultsFix is a list that [LiftDefaults] has the defaults for: the
// countries or the languages.
type DefaultsFix struct {
	// Field is which: "geo" or "languages".
	Field string

	// Set says that the defaults are given the list, having none; and
	// Values is the list, as the configuration writes it.
	Set    bool
	Values []string

	// Campaigns is the names of the campaigns that no longer write the
	// list, as it is the defaults'.
	Campaigns []string
}

// LiftDefaults returns a configuration whose countries and languages are
// written once where every campaign has the same, and what it differs in.
// Where the defaults have no list and every campaign writes one, the same
// in whatever order, and there are two campaigns or more, the list is the
// defaults'; and a campaign that writes the list the defaults have no
// longer does.
//
// Every campaign has the countries and languages it had. One that writes
// none is not given any: with no list and none in the defaults, a
// campaign's are the platform's to keep, so the defaults are given a list
// only where no campaign is without.
func LiftDefaults(c Config) (Config, []DefaultsFix) {
	var (
		fixes []DefaultsFix
		fixed = c
		names = slices.Sorted(maps.Keys(c.Campaigns))
	)
	fixed.Campaigns = maps.Clone(c.Campaigns)

	geo := liftList(names, c.Defaults.Geo, func(name string) []iso.Country {
		return c.Campaigns[name].Geo
	})
	if geo.Field = FieldGeo; geo.Set || len(geo.Campaigns) > 0 {
		if geo.Set {
			fixed.Defaults.Geo = c.Campaigns[geo.Campaigns[0]].Geo
		}
		for _, name := range geo.Campaigns {
			campaign := fixed.Campaigns[name]
			campaign.Geo = nil
			fixed.Campaigns[name] = campaign
		}
		fixes = append(fixes, geo)
	}
	languages := liftList(names, c.Defaults.Languages, func(name string) []iso.Language {
		return c.Campaigns[name].Languages
	})
	if languages.Field = FieldLanguages; languages.Set || len(languages.Campaigns) > 0 {
		if languages.Set {
			fixed.Defaults.Languages = c.Campaigns[languages.Campaigns[0]].Languages
		}
		for _, name := range languages.Campaigns {
			campaign := fixed.Campaigns[name]
			campaign.Languages = nil
			fixed.Campaigns[name] = campaign
		}
		fixes = append(fixes, languages)
	}
	return fixed, fixes
}

// liftList is the fix of one list of the defaults: def is what the
// defaults have of it, and of what a campaign writes, by its name.
func liftList[T ~string](names []string, def []T, of func(name string) []T) (fix DefaultsFix) {
	alike := func(a, b []T) bool {
		a, b = slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b))
		return slices.Equal(slices.Compact(a), slices.Compact(b))
	}
	if len(def) == 0 && len(names) >= 2 {
		// The list of the first campaign, if every campaign has it.
		def = of(names[0])
		for _, name := range names {
			if own := of(name); len(own) == 0 || !alike(own, def) {
				return fix
			}
		}
		fix.Set = true
	}
	if len(def) == 0 {
		return fix
	}
	for _, v := range def {
		fix.Values = append(fix.Values, string(v))
	}
	for _, name := range names {
		if own := of(name); len(own) > 0 && alike(own, def) {
			fix.Campaigns = append(fix.Campaigns, name)
		}
	}
	return fix
}

// SameFix is an object that [MergeSame] takes out, as another is the same.
type SameFix struct {
	// Section is where the two are: "ads".
	Section string

	// From is the name of the one taken out, and To of the one that is
	// used in its place.
	From string
	To   string
}

// MergeSame returns a configuration in which ads that are the same in all
// they say are one, and groups likewise, and what was taken out, by
// section and name. Of those that are the same, the first by name is
// kept, and is linked wherever another was.
//
// What is on the platforms does not change, but an object's path does,
// which has the name of the one it is made of: the lock is to be told of
// each, [Lock.Rename], or the objects of the one taken out are lost to it.
//
// Two are not made one where that would change what there is: two ads of
// one group, which are two ads on the platform, and two groups of one
// campaign. Ads are left alone where a UTM parameter has the ad's name in
// it, ${ad}, as that would be another under another name, and groups
// where one has ${group}.
func MergeSame(c Config) (Config, []SameFix) {
	var (
		fixes  []SameFix
		merged = c

		// into is the name each object taken out is known by afterwards.
		ads    = make(map[string]string)
		groups = make(map[string]string)
	)
	if !c.usesVariable("${ad}") {
		ads = same(c.Ads, func(a, b string) bool {
			for _, campaign := range c.Campaigns {
				for _, link := range campaign.Groups {
					if slices.Contains(link.Ads, a) && slices.Contains(link.Ads, b) {
						return true
					}
				}
			}
			return false
		})
	}
	if !c.usesVariable("${group}") {
		groups = same(c.Groups, func(a, b string) bool {
			for _, campaign := range c.Campaigns {
				var hasA, hasB bool
				for _, link := range campaign.Groups {
					hasA = hasA || link.Use == a
					hasB = hasB || link.Use == b
				}
				if hasA && hasB {
					return true
				}
			}
			return false
		})
	}
	if len(ads) == 0 && len(groups) == 0 {
		return c, nil
	}
	merged.Groups = maps.Clone(c.Groups)
	for _, from := range slices.Sorted(maps.Keys(groups)) {
		delete(merged.Groups, from)
		fixes = append(fixes, SameFix{
			Section: SectionGroups,
			From:    from,
			To:      groups[from],
		})
	}
	merged.Ads = maps.Clone(c.Ads)
	for _, from := range slices.Sorted(maps.Keys(ads)) {
		delete(merged.Ads, from)
		fixes = append(fixes, SameFix{
			Section: SectionAds,
			From:    from,
			To:      ads[from],
		})
	}
	merged.Campaigns = maps.Clone(c.Campaigns)
	for name, campaign := range merged.Campaigns {
		campaign.Groups = slices.Clone(campaign.Groups)
		for i, link := range campaign.Groups {
			if to, is := groups[link.Use]; is {
				link.Use = to
			}
			link.Ads = slices.Clone(link.Ads)
			for j, ad := range link.Ads {
				if to, is := ads[ad]; is {
					link.Ads[j] = to
				}
			}
			campaign.Groups[i] = link
		}
		merged.Campaigns[name] = campaign
	}
	return merged, fixes
}

// usesVariable reports whether a UTM parameter of the configuration has a
// variable in it.
func (c Config) usesVariable(variable string) bool {
	has := func(utm UTM) bool {
		for _, value := range utm {
			if strings.Contains(value, variable) {
				return true
			}
		}
		return false
	}
	if has(c.Defaults.UTM) {
		return true
	}
	for _, campaign := range c.Campaigns {
		if has(campaign.UTM) {
			return true
		}
	}
	for _, group := range c.Groups {
		if has(group.UTM) {
			return true
		}
	}
	for _, ad := range c.Ads {
		if has(ad.UTM) {
			return true
		}
	}
	return false
}

// same returns the objects that are the same as one before them by name,
// each with the name of that one, unless together says that the two are
// in one place, where they are two.
func same[T any](objects map[string]T, together func(a, b string) bool) map[string]string {
	var (
		into = make(map[string]string)

		// kept is the names that are kept, and with each those that are
		// the same.
		kept []string
		with = make(map[string][]string)
	)
next:
	for _, name := range slices.Sorted(maps.Keys(objects)) {
	candidates:
		for _, to := range kept {
			if !reflect.DeepEqual(normal(objects[name]), normal(objects[to])) {
				continue
			}
			for _, other := range append([]string{to}, with[to]...) {
				if together(name, other) {
					continue candidates
				}
			}
			into[name] = to
			with[to] = append(with[to], name)
			continue next
		}
		kept = append(kept, name)
	}
	return into
}

// normal is an object as it is compared: one with no UTM parameters is
// the same whether it has none or an empty list of them.
func normal(object any) any {
	switch o := object.(type) {
	case Ad:
		if len(o.UTM) == 0 {
			o.UTM = nil
		}
		return o
	case Group:
		if len(o.UTM) == 0 {
			o.UTM = nil
		}
		return o
	}
	return object
}
