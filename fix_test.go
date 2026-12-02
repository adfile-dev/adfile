package adfile

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"adfile.dev/adfile/iso"
	"github.com/google/go-cmp/cmp"
)

// TestLiftUTM holds that parameters are moved to where they are shared,
// and that every ad has the parameters it had.
func TestLiftUTM(t *testing.T) {
	for _, test := range []struct {
		name string

		// defaults, campaigns, groups and ads are the parameters of each
		// object, and links the ads of each group, by "campaign/group".
		defaults  UTM
		campaigns map[string]UTM
		groups    map[string]UTM
		ads       map[string]UTM
		links     map[string][]string

		exp []UTMFix
	}{
		{
			name: "shared by a campaign and by its groups",
			ads: map[string]UTM{
				"a1": {"source": "reddit", "medium": "cpc", "campaign": "builders", "content": "one"},
				"a2": {"source": "reddit", "medium": "cpc", "campaign": "builders", "content": "two"},
				"a3": {"source": "reddit", "medium": "cpc", "campaign": "keywords", "content": "one"},
				"a4": {"source": "reddit", "medium": "cpc", "campaign": "keywords", "content": "two"},
			},
			links: map[string][]string{
				"c/g1": {"a1", "a2"},
				"c/g2": {"a3", "a4"},
			},
			exp: []UTMFix{
				{
					Section: SectionCampaigns,
					Name:    "c",
					To:      UTM{"source": "reddit", "medium": "cpc"},
				},
				{
					Section: SectionGroups,
					Name:    "g1",
					To:      UTM{"campaign": "builders"},
				},
				{
					Section: SectionGroups,
					Name:    "g2",
					To:      UTM{"campaign": "keywords"},
				},
				{
					Section: SectionAds,
					Name:    "a1",
					From:    UTM{"source": "reddit", "medium": "cpc", "campaign": "builders", "content": "one"},
					To:      UTM{"content": "one"},
				},
				{
					Section: SectionAds,
					Name:    "a2",
					From:    UTM{"source": "reddit", "medium": "cpc", "campaign": "builders", "content": "two"},
					To:      UTM{"content": "two"},
				},
				{
					Section: SectionAds,
					Name:    "a3",
					From:    UTM{"source": "reddit", "medium": "cpc", "campaign": "keywords", "content": "one"},
					To:      UTM{"content": "one"},
				},
				{
					Section: SectionAds,
					Name:    "a4",
					From:    UTM{"source": "reddit", "medium": "cpc", "campaign": "keywords", "content": "two"},
					To:      UTM{"content": "two"},
				},
			},
		},
		{
			name: "written where it is shared already",
			campaigns: map[string]UTM{
				"c": {"source": "reddit"},
			},
			groups: map[string]UTM{
				"g1": {"campaign": "builders"},
			},
			ads: map[string]UTM{
				"a1": {"content": "one"},
				"a2": {"content": "two"},
			},
			links: map[string][]string{
				"c/g1": {"a1", "a2"},
			},
		},
		{
			name: "one ad",
			ads: map[string]UTM{
				"a1": {"source": "reddit", "content": "one"},
			},
			links: map[string][]string{
				"c/g1": {"a1"},
			},
		},
		{
			name: "one ad that is in two campaigns",
			ads: map[string]UTM{
				"a1": {"source": "reddit"},
			},
			links: map[string][]string{
				"c1/g1": {"a1"},
				"c2/g1": {"a1"},
			},
		},
		{
			name: "an ad that is in two groups keeps what one of them does not share",
			ads: map[string]UTM{
				"a1": {"campaign": "x"},
				"a2": {"campaign": "x"},
				"a3": {"campaign": "y"},
			},
			links: map[string][]string{
				"c/g1": {"a1", "a2"},
				"c/g2": {"a1", "a3"},
			},
			exp: []UTMFix{
				{
					Section: SectionGroups,
					Name:    "g1",
					To:      UTM{"campaign": "x"},
				},
				{
					Section: SectionAds,
					Name:    "a2",
					From:    UTM{"campaign": "x"},
				},
			},
		},
		{
			name: "an ad that is in two groups, both of which share it",
			ads: map[string]UTM{
				"a1": {"source": "reddit"},
				"a2": {"source": "reddit"},
				"a3": {"source": "reddit"},
			},
			links: map[string][]string{
				"c/g1": {"a1", "a2"},
				"c/g2": {"a1", "a3"},
			},
			exp: []UTMFix{
				{
					Section: SectionCampaigns,
					Name:    "c",
					To:      UTM{"source": "reddit"},
				},
				{
					Section: SectionAds,
					Name:    "a1",
					From:    UTM{"source": "reddit"},
				},
				{
					Section: SectionAds,
					Name:    "a2",
					From:    UTM{"source": "reddit"},
				},
				{
					Section: SectionAds,
					Name:    "a3",
					From:    UTM{"source": "reddit"},
				},
			},
		},
		{
			name: "what the defaults have is not written again",
			defaults: UTM{
				"source": "reddit",
			},
			ads: map[string]UTM{
				"a1": {"source": "reddit", "content": "one"},
				"a2": {"source": "reddit", "content": "two"},
			},
			links: map[string][]string{
				"c/g1": {"a1", "a2"},
			},
			exp: []UTMFix{
				{
					Section: SectionAds,
					Name:    "a1",
					From:    UTM{"source": "reddit", "content": "one"},
					To:      UTM{"content": "one"},
				},
				{
					Section: SectionAds,
					Name:    "a2",
					From:    UTM{"source": "reddit", "content": "two"},
					To:      UTM{"content": "two"},
				},
			},
		},
		{
			name: "a parameter an ad takes out is not shared",
			campaigns: map[string]UTM{
				"c": {"medium": "cpc"},
			},
			ads: map[string]UTM{
				"a1": {"medium": ""},
				"a2": {"medium": ""},
			},
			links: map[string][]string{
				"c/g1": {"a1", "a2"},
			},
		},
		{
			name: "a group in two campaigns shares what its ads have in both",
			campaigns: map[string]UTM{
				"c1": {"source": "one"},
				"c2": {"source": "two"},
			},
			ads: map[string]UTM{
				"a1": {"term": "x"},
				"a2": {"term": "x"},
			},
			links: map[string][]string{
				"c1/g1": {"a1", "a2"},
				"c2/g1": {"a1", "a2"},
			},
			exp: []UTMFix{
				{
					Section: SectionGroups,
					Name:    "g1",
					To:      UTM{"term": "x"},
				},
				{
					Section: SectionAds,
					Name:    "a1",
					From:    UTM{"term": "x"},
				},
				{
					Section: SectionAds,
					Name:    "a2",
					From:    UTM{"term": "x"},
				},
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			config := Config{
				Defaults: Defaults{
					UTM: test.defaults,
				},
				Campaigns: make(map[string]Campaign),
				Groups:    make(map[string]Group),
				Ads:       make(map[string]Ad),
			}
			for _, link := range slices.Sorted(maps.Keys(test.links)) {
				campaign, group, _ := strings.Cut(link, "/")
				c := config.Campaigns[campaign]
				c.UTM = test.campaigns[campaign]
				c.Groups = append(c.Groups, GroupUse{
					Use: group,
					Ads: test.links[link],
				})
				config.Campaigns[campaign] = c
				config.Groups[group] = Group{
					UTM: test.groups[group],
				}
			}
			for name, utm := range test.ads {
				config.Ads[name] = Ad{
					UTM: utm,
				}
			}
			before := testResolved(config)

			fixed, act := LiftUTM(config)
			if diff := cmp.Diff(test.exp, act); diff != "" {
				t.Errorf("unexpected fixes (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(before, testResolved(fixed)); diff != "" {
				t.Errorf("the parameters of an ad changed (-before +after):\n%s", diff)
			}
			if diff := cmp.Diff(before, testResolved(config)); diff != "" {
				t.Errorf("the configuration given was changed (-before +after):\n%s", diff)
			}
			// What is fixed has nothing left to fix.
			if _, again := LiftUTM(fixed); len(again) > 0 {
				t.Errorf("unexpected fixes of what was fixed:\n%s", cmp.Diff([]UTMFix(nil), again))
			}
		})
	}
}

// TestLiftDefaults holds that countries and languages every campaign has
// are the defaults', and that no campaign has others than it had.
func TestLiftDefaults(t *testing.T) {
	for _, test := range []struct {
		name string

		defaults Defaults

		// campaigns is the countries each campaign writes, and languages
		// the languages of those that write any.
		campaigns map[string][]iso.Country
		languages map[string][]iso.Language

		exp []DefaultsFix
	}{
		{
			name: "every campaign has the countries, in whatever order",
			campaigns: map[string][]iso.Country{
				"c1": {iso.Italy, iso.France},
				"c2": {iso.France, iso.Italy},
			},
			languages: map[string][]iso.Language{
				"c1": {iso.Italian},
			},
			exp: []DefaultsFix{
				{
					Field:     FieldGeo,
					Set:       true,
					Values:    []string{"IT", "FR"},
					Campaigns: []string{"c1", "c2"},
				},
			},
		},
		{
			name: "a campaign has others",
			campaigns: map[string][]iso.Country{
				"c1": {iso.Italy},
				"c2": {iso.Italy, iso.France},
			},
		},
		{
			name: "a campaign has none of its own, and is given none",
			campaigns: map[string][]iso.Country{
				"c1": {iso.Italy},
				"c2": {iso.Italy},
				"c3": nil,
			},
		},
		{
			name: "a campaign says that it has none",
			campaigns: map[string][]iso.Country{
				"c1": {iso.Italy},
				"c2": {iso.Italy},
				"c3": {},
			},
		},
		{
			name: "one campaign",
			campaigns: map[string][]iso.Country{
				"c1": {iso.Italy},
			},
		},
		{
			name: "what the defaults have is not written again",
			defaults: Defaults{
				Geo: []iso.Country{iso.Italy, iso.France},
			},
			campaigns: map[string][]iso.Country{
				"c1": {iso.France, iso.Italy},
				"c2": {iso.Germany},
				"c3": nil,
				"c4": {},
			},
			exp: []DefaultsFix{
				{
					Field:     FieldGeo,
					Values:    []string{"IT", "FR"},
					Campaigns: []string{"c1"},
				},
			},
		},
		{
			name: "languages",
			campaigns: map[string][]iso.Country{
				"c1": nil,
				"c2": nil,
			},
			languages: map[string][]iso.Language{
				"c1": {iso.Italian},
				"c2": {iso.Italian},
			},
			exp: []DefaultsFix{
				{
					Field:     FieldLanguages,
					Set:       true,
					Values:    []string{"it"},
					Campaigns: []string{"c1", "c2"},
				},
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			config := Config{
				Defaults:  test.defaults,
				Campaigns: make(map[string]Campaign),
			}
			for name, geo := range test.campaigns {
				config.Campaigns[name] = Campaign{
					Geo:       geo,
					Languages: test.languages[name],
				}
			}
			// has is the countries and languages each campaign has, its
			// own or the defaults', in order.
			has := func(c Config) map[string][2][]string {
				ret := make(map[string][2][]string)
				for name, campaign := range c.Campaigns {
					var lists [2][]string
					for _, country := range orDefault(campaign.Geo, c.Defaults.Geo) {
						lists[0] = append(lists[0], string(country))
					}
					for _, language := range orDefault(campaign.Languages, c.Defaults.Languages) {
						lists[1] = append(lists[1], string(language))
					}
					slices.Sort(lists[0])
					slices.Sort(lists[1])
					ret[name] = lists
				}
				return ret
			}
			before := has(config)

			fixed, act := LiftDefaults(config)
			if diff := cmp.Diff(test.exp, act); diff != "" {
				t.Errorf("unexpected fixes (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(before, has(fixed)); diff != "" {
				t.Errorf("what a campaign has changed (-before +after):\n%s", diff)
			}
			if diff := cmp.Diff(before, has(config)); diff != "" {
				t.Errorf("the configuration given was changed (-before +after):\n%s", diff)
			}
			// What is fixed has nothing left to fix.
			if _, again := LiftDefaults(fixed); len(again) > 0 {
				t.Errorf("unexpected fixes of what was fixed:\n%s", cmp.Diff([]DefaultsFix(nil), again))
			}
		})
	}
}

// TestMergeSame holds that ads and groups that are the same are made one,
// but where they are two in one place.
func TestMergeSame(t *testing.T) {
	var (
		ad = func(headline string, utm UTM) Ad {
			return Ad{
				URL: "https://example.com/",
				UTM: utm,
				Platforms: map[string]Block{
					"reddit": {
						"headline": headline,
					},
				},
			}
		}
		group = func(name string) Group {
			return Group{
				Platforms: map[string]Block{
					"reddit": {
						"name": name,
					},
				},
			}
		}
		link = func(group string, ads ...string) GroupUse {
			return GroupUse{
				Use: group,
				Ads: ads,
			}
		}
	)
	for _, test := range []struct {
		name string

		// campaigns is the links of each campaign.
		campaigns map[string][]GroupUse
		groups    map[string]Group
		ads       map[string]Ad

		exp          []SameFix
		expCampaigns map[string][]GroupUse
	}{
		{
			name: "ads that are the same, in two groups",
			campaigns: map[string][]GroupUse{
				"c": {
					link("g1", "a1", "b"),
					link("g2", "a2", "a3"),
				},
			},
			groups: map[string]Group{
				"g1": group("One"),
				"g2": group("Two"),
			},
			ads: map[string]Ad{
				"a1": ad("A", nil),
				"a2": ad("A", UTM{}),
				"a3": ad("A", nil),
				"b":  ad("B", nil),
			},
			// a3 is in a group with a2, which is a1 by then: they are
			// two ads there.
			exp: []SameFix{
				{
					Section: SectionAds,
					From:    "a2",
					To:      "a1",
				},
			},
			expCampaigns: map[string][]GroupUse{
				"c": {
					link("g1", "a1", "b"),
					link("g2", "a1", "a3"),
				},
			},
		},
		{
			name: "groups that are the same, in two campaigns and in one",
			campaigns: map[string][]GroupUse{
				"c1": {
					link("g1", "a"),
					link("g3", "a"),
				},
				"c2": {
					link("g2", "a"),
				},
			},
			groups: map[string]Group{
				"g1": group("One"),
				"g2": group("One"),
				"g3": group("One"),
			},
			ads: map[string]Ad{
				"a": ad("A", nil),
			},
			exp: []SameFix{
				{
					Section: SectionGroups,
					From:    "g2",
					To:      "g1",
				},
			},
			expCampaigns: map[string][]GroupUse{
				"c1": {
					link("g1", "a"),
					link("g3", "a"),
				},
				"c2": {
					link("g1", "a"),
				},
			},
		},
		{
			name: "ads that differ in a parameter",
			campaigns: map[string][]GroupUse{
				"c": {
					link("g1", "a1"),
					link("g2", "a2"),
				},
			},
			groups: map[string]Group{
				"g1": group("One"),
				"g2": group("Two"),
			},
			ads: map[string]Ad{
				"a1": ad("A", UTM{"content": "one"}),
				"a2": ad("A", UTM{"content": "two"}),
			},
			expCampaigns: map[string][]GroupUse{
				"c": {
					link("g1", "a1"),
					link("g2", "a2"),
				},
			},
		},
		{
			name: "ads whose name is in a parameter",
			campaigns: map[string][]GroupUse{
				"c": {
					link("g1", "a1"),
					link("g2", "a2"),
				},
			},
			groups: map[string]Group{
				"g1": group("One"),
				"g2": group("One"),
			},
			ads: map[string]Ad{
				"a1": ad("A", UTM{"content": "${ad}"}),
				"a2": ad("A", UTM{"content": "${ad}"}),
			},
			expCampaigns: map[string][]GroupUse{
				"c": {
					link("g1", "a1"),
					link("g2", "a2"),
				},
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			config := Config{
				Campaigns: make(map[string]Campaign),
				Groups:    test.groups,
				Ads:       test.ads,
			}
			for name, links := range test.campaigns {
				config.Campaigns[name] = Campaign{
					Groups: links,
				}
			}
			merged, act := MergeSame(config)
			if diff := cmp.Diff(test.exp, act); diff != "" {
				t.Errorf("unexpected fixes (-want +got):\n%s", diff)
			}
			actCampaigns := make(map[string][]GroupUse)
			for name, campaign := range merged.Campaigns {
				actCampaigns[name] = campaign.Groups
			}
			if diff := cmp.Diff(test.expCampaigns, actCampaigns); diff != "" {
				t.Errorf("unexpected links (-want +got):\n%s", diff)
			}
			for _, fix := range act {
				_, isAd := merged.Ads[fix.From]
				_, isGroup := merged.Groups[fix.From]
				if isAd || isGroup {
					t.Errorf("%s %q is still there", fix.Section, fix.From)
				}
			}
			// The configuration given is as it was.
			for name, links := range test.campaigns {
				if diff := cmp.Diff(links, config.Campaigns[name].Groups); diff != "" {
					t.Errorf("the configuration given was changed (-before +after):\n%s", diff)
				}
			}
			// What is merged has nothing left to merge.
			if _, again := MergeSame(merged); len(again) > 0 {
				t.Errorf("unexpected fixes of what was fixed:\n%s", cmp.Diff([]SameFix(nil), again))
			}
		})
	}
}

// testResolved returns the query of each ad's UTM parameters where a
// campaign has it, by "campaign/group/ad".
func testResolved(c Config) map[string]string {
	resolved := make(map[string]string)
	for name, campaign := range c.Campaigns {
		for _, link := range campaign.Groups {
			for _, ad := range link.Ads {
				scope := utmScope{
					platform: "p",
					campaign: name,
					group:    link.Use,
					ad:       ad,
				}
				utm := scope.resolve(c.Defaults.UTM, campaign.UTM, c.Groups[link.Use].UTM, c.Ads[ad].UTM)
				resolved[name+"/"+link.Use+"/"+ad] = utm.Query()
			}
		}
	}
	return resolved
}
