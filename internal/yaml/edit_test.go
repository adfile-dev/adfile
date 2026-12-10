package yaml

import (
	"strings"
	"testing"

	"adfile.dev/adfile"
	"github.com/google/go-cmp/cmp"
)

// TestSetDefault holds that the defaults are given a list where they have
// their place, and that a file without them is given them first.
func TestSetDefault(t *testing.T) {
	for _, test := range []struct {
		name string

		src    string
		field  string
		values []string

		exp    string
		expErr string
	}{
		{
			name:   "a file that is not there",
			field:  "geo",
			values: []string{"IT", "NO"},
			exp: "" +
				"defaults:\n" +
				"  geo:\n" +
				"  - IT\n" +
				"  - NO\n",
		},
		{
			name: "a file of the project's name and comments",
			src: "" +
				"name: ads\n" +
				"\n" +
				"# What every campaign has goes here.\n",
			field:  "geo",
			values: []string{"IT"},
			exp: "" +
				"name: ads\n" +
				"\n" +
				"# What every campaign has goes here.\n" +
				"\n" +
				"defaults:\n" +
				"  geo:\n" +
				"  - IT\n",
		},
		{
			name: "a file of the project's name and a section",
			src: "" +
				"name: ads\n" +
				"\n" +
				"# The accounts.\n" +
				"accounts:\n" +
				"  main:\n" +
				"    reddit:\n" +
				"      ad_account_id: a2_main\n",
			field:  "geo",
			values: []string{"IT"},
			exp: "" +
				"name: ads\n" +
				"\n" +
				"defaults:\n" +
				"  geo:\n" +
				"  - IT\n" +
				"\n" +
				"# The accounts.\n" +
				"accounts:\n" +
				"  main:\n" +
				"    reddit:\n" +
				"      ad_account_id: a2_main\n",
		},
		{
			name: "a file without defaults",
			src: "" +
				"# The accounts.\n" +
				"accounts:\n" +
				"  main:\n" +
				"    reddit:\n" +
				"      ad_account_id: a2_main\n",
			field:  "geo",
			values: []string{"IT"},
			exp: "" +
				"defaults:\n" +
				"  geo:\n" +
				"  - IT\n" +
				"\n" +
				"# The accounts.\n" +
				"accounts:\n" +
				"  main:\n" +
				"    reddit:\n" +
				"      ad_account_id: a2_main\n",
		},
		{
			name: "defaults that have parameters",
			src: "" +
				"defaults:\n" +
				"    # Where a click is from.\n" +
				"    utm:\n" +
				"        medium: cpc\n" +
				"\n" +
				"accounts: {}\n",
			field:  "geo",
			values: []string{"IT", "FR"},
			exp: "" +
				"defaults:\n" +
				"    geo:\n" +
				"    - IT\n" +
				"    - FR\n" +
				"    # Where a click is from.\n" +
				"    utm:\n" +
				"        medium: cpc\n" +
				"\n" +
				"accounts: {}\n",
		},
		{
			name: "languages after the countries",
			src: "" +
				"defaults:\n" +
				"  geo: [IT, FR]\n" +
				"  utm:\n" +
				"    medium: cpc\n",
			field:  "languages",
			values: []string{"it"},
			exp: "" +
				"defaults:\n" +
				"  geo: [IT, FR]\n" +
				"  languages:\n" +
				"  - it\n" +
				"  utm:\n" +
				"    medium: cpc\n",
		},
		{
			name: "defaults on one line",
			src: "" +
				"defaults: {utm: {medium: cpc}}\n",
			field:  "geo",
			values: []string{"IT"},
			expErr: "line 1: defaults: they are written on one line, which is not changed: write each of their fields on a line of its own",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			act, err := SetDefault([]byte(test.src), test.field, test.values)
			var actErr string
			if err != nil {
				actErr = err.Error()
			}
			if actErr != test.expErr {
				t.Fatalf("error: %q; want %q", actErr, test.expErr)
			}
			if diff := cmp.Diff(test.exp, string(act)); diff != "" {
				t.Errorf("unexpected file (-want +got):\n%s", diff)
			}
		})
	}
}

// TestRemoveField holds that a field is taken out with its lines and its
// comment, and nothing else.
func TestRemoveField(t *testing.T) {
	const src = "" +
		"campaigns:\n" +
		"  launch:\n" +
		"    # Where it runs.\n" +
		"    geo:\n" +
		"    - IT\n" +
		"    - FR\n" +
		"    languages: [it, fr] # and in what\n" +
		"    groups:\n" +
		"    - use: devs\n"
	for _, test := range []struct {
		name string

		field string

		exp    string
		expErr string
	}{
		{
			name:  "a list of several lines",
			field: "geo",
			exp: "" +
				"campaigns:\n" +
				"  launch:\n" +
				"    languages: [it, fr] # and in what\n" +
				"    groups:\n" +
				"    - use: devs\n",
		},
		{
			name:  "a list on one line",
			field: "languages",
			exp: "" +
				"campaigns:\n" +
				"  launch:\n" +
				"    # Where it runs.\n" +
				"    geo:\n" +
				"    - IT\n" +
				"    - FR\n" +
				"    groups:\n" +
				"    - use: devs\n",
		},
		{
			name:   "a field that is not there",
			field:  "utm",
			expErr: "campaigns.launch.utm: there is none",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			act, err := RemoveField([]byte(src), "campaigns", "launch", test.field)
			var actErr string
			if err != nil {
				actErr = err.Error()
			}
			if actErr != test.expErr {
				t.Fatalf("error: %q; want %q", actErr, test.expErr)
			}
			if diff := cmp.Diff(test.exp, string(act)); diff != "" {
				t.Errorf("unexpected file (-want +got):\n%s", diff)
			}
		})
	}
}

// TestSetField holds that a field is written or taken out in its own
// lines where it has them, and in those of the nearest field that has
// lines of its own where it has not.
func TestSetField(t *testing.T) {
	const src = "" +
		"campaigns:\n" +
		"  # The first.\n" +
		"  launch:\n" +
		"    geo: [US] # where\n" +
		"    groups:\n" +
		"    - use: devs\n" +
		"      ads: [one]\n" +
		"    - use: ops\n" +
		"      with:\n" +
		"        test:\n" +
		"          # What it costs here.\n" +
		"          cpc: 2\n" +
		"    test:\n" +
		"      budget: 100/day\n" +
		"      # How it bids.\n" +
		"      bid: {amount: 2, limit: 9}\n" +
		"\n" +
		"  other:\n" +
		"    test: {budget: 5/day}\n"
	var (
		decimal = &adfile.Schema{
			Type: adfile.TypeDecimal,
		}
		text = &adfile.Schema{
			Type: adfile.TypeString,
		}
		list = &adfile.Schema{
			Type: adfile.TypeList,
			Elem: text,
		}
	)
	for _, test := range []struct {
		name string
		edit adfile.Pulled

		// exp is the lines that are others, as pairs of what the file
		// has and what it has in their place.
		exp    []string
		expErr string
	}{
		{
			name: "a value on its line",
			edit: adfile.Pulled{
				Name:   "launch",
				Path:   []any{"test", "budget"},
				Schema: text,
				Value:  "120/day",
			},
			exp: []string{
				"      budget: 100/day\n",
				"      budget: 120/day\n",
			},
		},
		{
			name: "a field that is new goes after the last",
			edit: adfile.Pulled{
				Name:   "launch",
				Path:   []any{"test", "cpc"},
				Schema: decimal,
				Value:  "0.75",
			},
			exp: []string{
				"      bid: {amount: 2, limit: 9}\n",
				"      bid: {amount: 2, limit: 9}\n      cpc: 0.75\n",
			},
		},
		{
			name: "a field taken out goes with its comment",
			edit: adfile.Pulled{
				Name:   "launch",
				Path:   []any{"test", "bid"},
				Remove: true,
			},
			exp: []string{
				"      # How it bids.\n      bid: {amount: 2, limit: 9}\n",
				"",
			},
		},
		{
			name: "a field of what is on one line is that line again",
			edit: adfile.Pulled{
				Name:   "launch",
				Path:   []any{"test", "bid", "limit"},
				Remove: true,
			},
			exp: []string{
				"      bid: {amount: 2, limit: 9}\n",
				"      bid: {amount: 2}\n",
			},
		},
		{
			name: "a list",
			edit: adfile.Pulled{
				Name:   "launch",
				Path:   []any{"geo"},
				Schema: list,
				Value:  []any{"US", "CA"},
			},
			exp: []string{
				"    geo: [US] # where\n",
				"    geo:\n    - US\n    - CA\n",
			},
		},
		{
			name: "a link that says nothing otherwise yet",
			edit: adfile.Pulled{
				Name:   "launch",
				Path:   []any{"groups", 0, "with", "test", "cpc"},
				Schema: decimal,
				Value:  "3",
			},
			exp: []string{
				"      ads: [one]\n",
				"      ads: [one]\n      with:\n        test:\n          cpc: 3\n",
			},
		},
		{
			name: "a link that unsets what its group has",
			edit: adfile.Pulled{
				Name:   "launch",
				Path:   []any{"groups", 1, "with", "test", "cpc"},
				Schema: decimal,
			},
			exp: []string{
				"          cpc: 2\n",
				"          cpc: null\n",
			},
		},
		{
			name: "a link that says nothing otherwise any longer",
			edit: adfile.Pulled{
				Name:   "launch",
				Path:   []any{"groups", 1, "with"},
				Remove: true,
			},
			exp: []string{
				"      with:\n        test:\n          # What it costs here.\n          cpc: 2\n",
				"",
			},
		},
		{
			name: "a field that was not there is not taken out",
			edit: adfile.Pulled{
				Name:   "launch",
				Path:   []any{"test", "cpc"},
				Remove: true,
			},
		},
		{
			name: "an object on one line",
			edit: adfile.Pulled{
				Name:   "other",
				Path:   []any{"test", "budget"},
				Schema: text,
				Value:  "6/day",
			},
			exp: []string{
				"    test: {budget: 5/day}\n",
				"    test: {budget: 6/day}\n",
			},
		},
		{
			name: "an object that is not there",
			edit: adfile.Pulled{
				Name: "none",
				Path: []any{"test", "budget"},
			},
			expErr: "campaigns.none: there is none",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			exp := src
			for i := 0; i+1 < len(test.exp); i += 2 {
				if strings.Count(exp, test.exp[i]) != 1 {
					t.Fatalf("the file has not once: %q", test.exp[i])
				}
				exp = strings.Replace(exp, test.exp[i], test.exp[i+1], 1)
			}
			test.edit.Section = "campaigns"
			act, err := SetField([]byte(src), test.edit)
			var actErr string
			if err != nil {
				actErr = err.Error()
			}
			if actErr != test.expErr {
				t.Fatalf("error: %q; want %q", actErr, test.expErr)
			}
			if err != nil {
				return
			}
			if diff := cmp.Diff(exp, string(act)); diff != "" {
				t.Errorf("unexpected file (-want +got):\n%s", diff)
			}
		})
	}
}

// TestRemoveObject holds that an object is taken out with its lines and
// its comment, and nothing else.
func TestRemoveObject(t *testing.T) {
	const src = "" +
		"groups:\n" +
		"  devs:\n" +
		"    reddit:\n" +
		"      name: Devs\n" +
		"\n" +
		"# The ads.\n" +
		"ads:\n" +
		"  one:\n" +
		"    reddit:\n" +
		"      body: |\n" +
		"        Two lines\n" +
		"        of it.\n" +
		"\n" +
		"  # The second.\n" +
		"  two:\n" +
		"    reddit: {type: text}\n" +
		"\n" +
		"  three:\n" +
		"    reddit:\n" +
		"      type: text\n"
	for _, test := range []struct {
		name string

		src     string
		section string
		object  string

		exp    string
		expErr string
	}{
		{
			name:    "the first of a section, with a text of several lines",
			src:     src,
			section: "ads",
			object:  "one",
			exp: "" +
				"groups:\n" +
				"  devs:\n" +
				"    reddit:\n" +
				"      name: Devs\n" +
				"\n" +
				"# The ads.\n" +
				"ads:\n" +
				"  # The second.\n" +
				"  two:\n" +
				"    reddit: {type: text}\n" +
				"\n" +
				"  three:\n" +
				"    reddit:\n" +
				"      type: text\n",
		},
		{
			name:    "one in the middle, with its comment",
			src:     src,
			section: "ads",
			object:  "two",
			exp: "" +
				"groups:\n" +
				"  devs:\n" +
				"    reddit:\n" +
				"      name: Devs\n" +
				"\n" +
				"# The ads.\n" +
				"ads:\n" +
				"  one:\n" +
				"    reddit:\n" +
				"      body: |\n" +
				"        Two lines\n" +
				"        of it.\n" +
				"\n" +
				"  three:\n" +
				"    reddit:\n" +
				"      type: text\n",
		},
		{
			name:    "the last of the file",
			src:     src,
			section: "ads",
			object:  "three",
			exp: "" +
				"groups:\n" +
				"  devs:\n" +
				"    reddit:\n" +
				"      name: Devs\n" +
				"\n" +
				"# The ads.\n" +
				"ads:\n" +
				"  one:\n" +
				"    reddit:\n" +
				"      body: |\n" +
				"        Two lines\n" +
				"        of it.\n" +
				"\n" +
				"  # The second.\n" +
				"  two:\n" +
				"    reddit: {type: text}\n",
		},
		{
			name:    "the only one of a section, which goes with it",
			src:     src,
			section: "groups",
			object:  "devs",
			exp: "" +
				"# The ads.\n" +
				"ads:\n" +
				"  one:\n" +
				"    reddit:\n" +
				"      body: |\n" +
				"        Two lines\n" +
				"        of it.\n" +
				"\n" +
				"  # The second.\n" +
				"  two:\n" +
				"    reddit: {type: text}\n" +
				"\n" +
				"  three:\n" +
				"    reddit:\n" +
				"      type: text\n",
		},
		{
			name:    "one that is not there",
			src:     src,
			section: "ads",
			object:  "four",
			expErr:  "ads.four: there is none",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			act, err := RemoveObject([]byte(test.src), test.section, test.object)
			var actErr string
			if err != nil {
				actErr = err.Error()
			}
			if actErr != test.expErr {
				t.Fatalf("error: %q; want %q", actErr, test.expErr)
			}
			if diff := cmp.Diff(test.exp, string(act)); diff != "" {
				t.Errorf("unexpected file (-want +got):\n%s", diff)
			}
		})
	}
}

// TestRenameUses holds that a name is changed where a campaign links it,
// however the link is written, and nowhere else.
func TestRenameUses(t *testing.T) {
	const src = "" +
		"campaigns:\n" +
		"  launch:\n" +
		"    groups:\n" +
		"    - use: devs # the developers\n" +
		"      ads:\n" +
		"      - two\n" +
		"      - 'one'\n" +
		"    - use: ops\n" +
		"      ads: [one, \"two\", two-more, two] # all of them\n" +
		"ads:\n" +
		"  two:\n" +
		"    url: https://example.com/two\n"
	for _, test := range []struct {
		name string

		section string
		from    string
		to      string

		exp string
	}{
		{
			name:    "an ad",
			section: "ads",
			from:    "two",
			to:      "the second",
			exp: "" +
				"campaigns:\n" +
				"  launch:\n" +
				"    groups:\n" +
				"    - use: devs # the developers\n" +
				"      ads:\n" +
				"      - the second\n" +
				"      - 'one'\n" +
				"    - use: ops\n" +
				"      ads: [one, the second, two-more, the second] # all of them\n" +
				"ads:\n" +
				"  two:\n" +
				"    url: https://example.com/two\n",
		},
		{
			name:    "an ad whose name is in quotes",
			section: "ads",
			from:    "one",
			to:      "1",
			exp: "" +
				"campaigns:\n" +
				"  launch:\n" +
				"    groups:\n" +
				"    - use: devs # the developers\n" +
				"      ads:\n" +
				"      - two\n" +
				"      - '1'\n" +
				"    - use: ops\n" +
				"      ads: ['1', \"two\", two-more, two] # all of them\n" +
				"ads:\n" +
				"  two:\n" +
				"    url: https://example.com/two\n",
		},
		{
			name:    "a group",
			section: "groups",
			from:    "devs",
			to:      "builders",
			exp: "" +
				"campaigns:\n" +
				"  launch:\n" +
				"    groups:\n" +
				"    - use: builders # the developers\n" +
				"      ads:\n" +
				"      - two\n" +
				"      - 'one'\n" +
				"    - use: ops\n" +
				"      ads: [one, \"two\", two-more, two] # all of them\n" +
				"ads:\n" +
				"  two:\n" +
				"    url: https://example.com/two\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			act, err := RenameUses([]byte(src), test.section, test.from, test.to)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if diff := cmp.Diff(test.exp, string(act)); diff != "" {
				t.Errorf("unexpected file (-want +got):\n%s", diff)
			}
		})
	}
}

// TestSetUTM holds that an object's parameters are set by changing their
// lines and no other.
func TestSetUTM(t *testing.T) {
	for _, test := range []struct {
		name string

		src     string
		section string
		object  string
		utm     adfile.UTM

		exp    string
		expErr string
	}{
		{
			name: "an ad that is given parameters after its url",
			src: "" +
				"ads:\n" +
				"  # The first.\n" +
				"  one:\n" +
				"    url: https://example.com/ # where it goes\n" +
				"    reddit:\n" +
				"      type: image\n",
			section: "ads",
			object:  "one",
			utm: adfile.UTM{
				"content": "x y",
				"source":  "reddit",
			},
			exp: "" +
				"ads:\n" +
				"  # The first.\n" +
				"  one:\n" +
				"    url: https://example.com/ # where it goes\n" +
				"    utm:\n" +
				"      source: reddit\n" +
				"      content: x y\n" +
				"    reddit:\n" +
				"      type: image\n",
		},
		{
			name: "a campaign that is given parameters before all it has",
			src: "" +
				"campaigns:\n" +
				"\n" +
				"    launch:\n" +
				"        # Its groups.\n" +
				"        groups:\n" +
				"        - use: devs\n" +
				"\n" +
				"groups:\n" +
				"  devs: {}\n",
			section: "campaigns",
			object:  "launch",
			utm: adfile.UTM{
				"medium": "cpc",
			},
			exp: "" +
				"campaigns:\n" +
				"\n" +
				"    launch:\n" +
				"        utm:\n" +
				"          medium: cpc\n" +
				"        # Its groups.\n" +
				"        groups:\n" +
				"        - use: devs\n" +
				"\n" +
				"groups:\n" +
				"  devs: {}\n",
		},
		{
			name: "parameters taken out, changed and put in their order",
			src: "" +
				"ads:\n" +
				"  one:\n" +
				"    utm:\n" +
				"      source: reddit\n" +
				"      # Paid.\n" +
				"      medium: cpc\n" +
				"      content: one # which picture\n" +
				"      id: '7'\n" +
				"    reddit:\n" +
				"      type: image\n",
			section: "ads",
			object:  "one",
			utm: adfile.UTM{
				"campaign": "launch",
				"content":  "one",
				"id":       "8",
				"term":     "queue",
			},
			exp: "" +
				"ads:\n" +
				"  one:\n" +
				"    utm:\n" +
				"      campaign: launch\n" +
				"      term: queue\n" +
				"      content: one # which picture\n" +
				"      id: '8'\n" +
				"    reddit:\n" +
				"      type: image\n",
		},
		{
			name: "a parameter put after the last, which is taken out",
			src: "" +
				"groups:\n" +
				"  devs:\n" +
				"    utm:\n" +
				"      source: reddit\n" +
				"      medium: cpc",
			section: "groups",
			object:  "devs",
			utm: adfile.UTM{
				"source":  "reddit",
				"content": "one",
			},
			exp: "" +
				"groups:\n" +
				"  devs:\n" +
				"    utm:\n" +
				"      source: reddit\n" +
				"      content: one\n",
		},
		{
			name: "all parameters taken out",
			src: "" +
				"ads:\n" +
				"  one:\n" +
				"    url: https://example.com/\n" +
				"    # Where it is from.\n" +
				"    utm:\n" +
				"      source: reddit\n" +
				"      medium: cpc\n" +
				"\n" +
				"    reddit:\n" +
				"      type: image\n",
			section: "ads",
			object:  "one",
			exp: "" +
				"ads:\n" +
				"  one:\n" +
				"    url: https://example.com/\n" +
				"\n" +
				"    reddit:\n" +
				"      type: image\n",
		},
		{
			name: "parameters on one line",
			src: "" +
				"ads:\n" +
				"  one:\n" +
				"    utm: {source: reddit, medium: cpc}\n" +
				"    reddit:\n" +
				"      type: image\n",
			section: "ads",
			object:  "one",
			utm: adfile.UTM{
				"medium": "cpc",
			},
			exp: "" +
				"ads:\n" +
				"  one:\n" +
				"    utm:\n" +
				"      medium: cpc\n" +
				"    reddit:\n" +
				"      type: image\n",
		},
		{
			name: "an object on one line",
			src: "" +
				"ads:\n" +
				"  one: {url: https://example.com/}\n",
			section: "ads",
			object:  "one",
			utm: adfile.UTM{
				"medium": "cpc",
			},
			expErr: "line 2: ads.one: it is written on one line, which is not changed: write each of its fields on a line of its own",
		},
		{
			name: "an object that is not there",
			src: "" +
				"ads:\n" +
				"  one:\n" +
				"    url: https://example.com/\n",
			section: "ads",
			object:  "two",
			expErr:  "ads.two: there is none",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			act, err := SetUTM([]byte(test.src), test.section, test.object, test.utm)
			var actErr string
			if err != nil {
				actErr = err.Error()
			}
			if actErr != test.expErr {
				t.Fatalf("error: %q; want %q", actErr, test.expErr)
			}
			if diff := cmp.Diff(test.exp, string(act)); diff != "" {
				t.Errorf("unexpected file (-want +got):\n%s", diff)
			}
		})
	}
}
