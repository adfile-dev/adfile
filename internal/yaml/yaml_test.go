package yaml

import (
	"bytes"
	"strings"
	"testing"

	"adfile.dev/adfile"
	"adfile.dev/adfile/iso"
	"github.com/google/go-cmp/cmp"
)

func TestDecode(t *testing.T) {
	for _, test := range []struct {
		name string
		yaml string

		exp    adfile.Config
		expErr string

		// unquoted says that the file writes a text as a number, which
		// is read as the text and which the schema of a file, which is
		// stricter in it, wants quoted.
		unquoted bool

		// unset says that the file writes null where it could write
		// nothing, which the schema of a file, which is stricter in it,
		// takes only where an override unsets a field.
		unset bool

		// left says that the file leaves a field to the platform, which
		// the schema of a file has no word for.
		left bool
	}{
		{
			name: "a field left to the platform is written, and has no value",
			left: true,
			yaml: "campaigns:\n" +
				"  launch:\n" +
				"    test:\n" +
				"      budget: !platform\n" +
				"      cpc: !platform\n",
			exp: adfile.Config{
				Campaigns: map[string]adfile.Campaign{
					"launch": {
						Platforms: map[string]adfile.Block{
							"test": {
								"budget": adfile.Unmanaged{},
								"cpc":    adfile.Unmanaged{},
							},
						},
					},
				},
			},
		},
		{
			name: "a field left to the platform with a value after the tag",
			yaml: "campaigns:\n" +
				"  launch:\n" +
				"    test:\n" +
				"      budget: 100/day\n" +
				"      cpc: !platform 2.50\n",
			expErr: "line 5: campaigns.launch.test.cpc: !platform has no value after it",
		},
		{
			name: "nothing in a list is left to the platform",
			yaml: "groups:\n" +
				"  devs:\n" +
				"    test:\n" +
				"      keywords:\n" +
				"      - text: ci cd\n" +
				"        limit: !platform\n",
			expErr: "line 6: groups.devs.test.keywords[0].limit: nothing in a list is left to the platform",
		},
		{
			name:  "a field written null is not set",
			unset: true,
			yaml: "campaigns:\n" +
				"  launch:\n" +
				"    test:\n" +
				"      budget: 100/day\n" +
				"      cpc: null\n" +
				"      paused: ~\n",
			exp: adfile.Config{
				Campaigns: map[string]adfile.Campaign{
					"launch": {
						Platforms: map[string]adfile.Block{
							"test": {
								"budget": "100/day",
							},
						},
					},
				},
			},
		},
		{
			name: "an override keeps a null, which unsets what the group has",
			yaml: "campaigns:\n" +
				"  launch:\n" +
				"    groups:\n" +
				"    - use: devs\n" +
				"      with:\n" +
				"        test:\n" +
				"          bid: null\n" +
				"          keywords: null\n" +
				"groups:\n" +
				"  devs:\n" +
				"    test:\n" +
				"      bid: auto\n",
			exp: adfile.Config{
				Campaigns: map[string]adfile.Campaign{
					"launch": {
						Groups: []adfile.GroupUse{
							{
								Use: "devs",
								With: map[string]adfile.Block{
									"test": {
										"bid":      nil,
										"keywords": nil,
									},
								},
							},
						},
					},
				},
				Groups: map[string]adfile.Group{
					"devs": {
						Platforms: map[string]adfile.Block{
							"test": {
								"bid": "auto",
							},
						},
					},
				},
			},
		},
		{
			name: "a key with nothing after it is no null",
			yaml: "campaigns:\n" +
				"  launch:\n" +
				"    test:\n" +
				"      paused:\n",
			expErr: "line 4: campaigns.launch.test.paused: want true or false",
		},
		{
			name:     "a configuration as a person writes it",
			unquoted: true,
			yaml: `
campaigns:
  launch:
    geo: [US, CA]
    groups:
    - use: devs
      ads: [msg]
    test:
      budget: 100/day
      cpc: 2.50
      paused: true
groups:
  devs:
    test:
      keywords:
      - {text: 2024, limit: 3}
ads:
  msg:
    url: https://example.com
    test: {type: image}
`,
			exp: adfile.Config{
				Campaigns: map[string]adfile.Campaign{
					"launch": {
						Geo: []iso.Country{iso.UnitedStates, iso.Canada},
						Groups: []adfile.GroupUse{
							{
								Use: "devs",
								Ads: []string{"msg"},
							},
						},
						Platforms: map[string]adfile.Block{
							"test": {
								"budget": "100/day",
								"cpc":    "2.50",
								"paused": true,
							},
						},
					},
				},
				Groups: map[string]adfile.Group{
					"devs": {
						Platforms: map[string]adfile.Block{
							"test": {
								"keywords": []any{
									adfile.Block{
										"text":  "2024",
										"limit": int64(3),
									},
								},
							},
						},
					},
				},
				Ads: map[string]adfile.Ad{
					"msg": {
						URL: "https://example.com",
						Platforms: map[string]adfile.Block{
							"test": {
								"type": "image",
							},
						},
					},
				},
			},
		},
		{
			name: "an empty file",
			yaml: "",
		},
		{
			name: "a file of comments",
			yaml: "# nothing yet\n\n",
		},
		{
			// A name that reads as a number is text all the same,
			// and is written so again.
			name:     "the project's name",
			unquoted: true,
			yaml:     "name: 2026\n",
			exp: adfile.Config{
				Name: "2026",
			},
		},
		{
			name:   "a name that is no text",
			yaml:   "name:\n  of: ads\n",
			expErr: "line 2: name: want text",
		},
		{
			name: "what campaigns share, and a campaign that names it",
			yaml: "pools:\n" +
				"  eu:\n" +
				"    test: {account: main, amount: 200/day}\n" +
				"campaigns:\n" +
				"  a:\n" +
				"    test:\n" +
				"      pool: {shared: eu}\n" +
				"  b:\n" +
				"    test:\n" +
				"      pool: 100/day\n" +
				"  c:\n" +
				"    test:\n" +
				"      pool: {amount: 100/day}\n",
			exp: adfile.Config{
				Shared: map[string]map[string]adfile.Shared{
					"pools": {
						"eu": {
							Platforms: map[string]adfile.Block{
								"test": {
									"account": "main",
									"amount":  "200/day",
								},
							},
						},
					},
				},
				Campaigns: map[string]adfile.Campaign{
					"a": {
						Platforms: map[string]adfile.Block{
							"test": {
								"pool": map[string]any{
									"shared": "eu",
								},
							},
						},
					},
					"b": {
						Platforms: map[string]adfile.Block{
							"test": {
								"pool": map[string]any{
									"amount": "100/day",
								},
							},
						},
					},
					"c": {
						Platforms: map[string]adfile.Block{
							"test": {
								"pool": map[string]any{
									"amount": "100/day",
								},
							},
						},
					},
				},
			},
		},
		{
			name: "a pool that is both",
			yaml: "campaigns:\n" +
				"  a:\n" +
				"    test:\n" +
				"      pool: {shared: eu, amount: 100/day}\n",
			expErr: "line 4: campaigns.a.test.pool.amount: unknown field",
		},
		{
			name: "a section of a platform that has none such",
			yaml: "pools:\n" +
				"  eu:\n" +
				"    plain: {}\n",
			expErr: "line 3: pools.eu.plain: the platform has no pools",
		},
		{
			name: "an account's limit",
			yaml: "accounts:\n" +
				"  main:\n" +
				"    max_budget: 300/day\n",
			exp: adfile.Config{
				Accounts: map[string]adfile.Account{
					"main": {
						MaxBudget: []adfile.Budget{
							{
								Micros: 300_000_000,
								Period: "day",
							},
						},
					},
				},
			},
		},
		{
			name: "a limit for each period",
			yaml: "accounts:\n" +
				"  main:\n" +
				"    max_budget: [40.5/day, 5000/lifetime]\n",
			exp: adfile.Config{
				Accounts: map[string]adfile.Account{
					"main": {
						MaxBudget: []adfile.Budget{
							{
								Micros: 40_500_000,
								Period: "day",
							},
							{
								Micros: 5_000_000_000,
								Period: "lifetime",
							},
						},
					},
				},
			},
		},
		{
			name: "a limit that is no budget",
			yaml: "accounts:\n" +
				"  main:\n" +
				"    max_budget: plenty\n",
			expErr: "line 3: accounts.main.max_budget: \"plenty\" is not a" +
				" budget: it is an amount and its period, as 100/day",
		},
		{
			name: "a limit of no amount",
			yaml: "accounts:\n" +
				"  main:\n" +
				"    max_budget: much/day\n",
			expErr: "line 3: accounts.main.max_budget: \"much/day\" is not a" +
				" budget: \"much\" is not an amount",
		},
		{
			name: "no limits in a list of them",
			yaml: "accounts:\n" +
				"  main:\n" +
				"    max_budget: []\n",
			expErr: "line 3: accounts.main.max_budget: want a budget, as 300/day",
		},
		{
			name:   "a name of nothing",
			yaml:   "name: ''\n",
			expErr: "line 1: name: it is empty",
		},
		{
			name:   "an unknown section",
			yaml:   "campaings: {}\n",
			expErr: "line 1: campaings: unknown section",
		},
		{
			name: "an unknown field of a platform",
			yaml: "campaigns:\n" +
				"  launch:\n" +
				"    test:\n" +
				"      budgett: 100/day\n",
			expErr: "line 4: campaigns.launch.test.budgett: unknown field",
		},
		{
			name: "an unknown platform",
			yaml: "groups:\n" +
				"  devs:\n" +
				"    myspace: {}\n",
			expErr: "line 3: groups.devs.myspace: unknown field or platform",
		},
		{
			name: "a value of another type",
			yaml: "campaigns:\n" +
				"  launch:\n" +
				"    test:\n" +
				"      paused: soon\n",
			expErr: "line 4: campaigns.launch.test.paused: want true or false",
		},
		{
			name: "an object has the fields of what its tag says it is, wherever the tag is written",
			yaml: "ads:\n" +
				"  msg:\n" +
				"    test:\n" +
				"      paused: true\n" +
				"      headline: Hello\n" +
				"      type: text\n",
			exp: adfile.Config{
				Ads: map[string]adfile.Ad{
					"msg": {
						Platforms: map[string]adfile.Block{
							"test": {
								"type":     "text",
								"headline": "Hello",
								"paused":   true,
							},
						},
					},
				},
			},
		},
		{
			name: "a field of another thing the object may be",
			yaml: "ads:\n" +
				"  msg:\n" +
				"    test:\n" +
				"      type: image\n" +
				"      headline: Hello\n",
			expErr: "line 5: ads.msg.test.headline: unknown field of a type \"image\"",
		},
		{
			name: "a required field of what the object is",
			yaml: "ads:\n" +
				"  msg:\n" +
				"    test:\n" +
				"      type: text\n",
			expErr: "line 4: ads.msg.test.headline: required",
		},
		{
			name: "a thing the object may not be",
			yaml: "ads:\n" +
				"  msg:\n" +
				"    test:\n" +
				"      type: video\n",
			expErr: "line 4: ads.msg.test.type: \"video\" is not one of text, image",
		},
		{
			name: "a value that is one of several shapes is the one it has the shape of",
			yaml: "groups:\n" +
				"  a:\n" +
				"    test: {bid: auto}\n" +
				"  b:\n" +
				"    test: {bid: 2.50}\n" +
				"  c:\n" +
				"    test: {bid: {max: 3}}\n",
			exp: adfile.Config{
				Groups: map[string]adfile.Group{
					"a": {
						Platforms: map[string]adfile.Block{
							"test": {
								"bid": "auto",
							},
						},
					},
					"b": {
						Platforms: map[string]adfile.Block{
							"test": {
								"bid": "2.50",
							},
						},
					},
					"c": {
						Platforms: map[string]adfile.Block{
							"test": {
								"bid": adfile.Block{
									"max": "3",
								},
							},
						},
					},
				},
			},
		},
		{
			name: "a word that is none of them",
			yaml: "groups:\n" +
				"  a:\n" +
				"    test: {bid: cheap}\n",
			expErr: "line 3: groups.a.test.bid: \"cheap\" is not one of auto, decimal, object",
		},
		{
			name: "a shape that is none of them",
			yaml: "groups:\n" +
				"  a:\n" +
				"    test: {bid: [1, 2]}\n",
			expErr: "line 3: groups.a.test.bid: is not one of auto, decimal, object",
		},
		{
			name: "an object that does not say which it is",
			yaml: "ads:\n" +
				"  msg:\n" +
				"    test:\n" +
				"      headline: Hello\n",
			expErr: "line 4: ads.msg.test.type: required: one of text, image",
		},
		{
			name: "a value that is not one of the few there are",
			yaml: "campaigns:\n" +
				"  launch:\n" +
				"    test:\n" +
				"      strategy: maximize_clicks\n",
			expErr: "line 4: campaigns.launch.test.strategy:" +
				" \"maximize_clicks\" is not one of manual_cpc, target_spend",
		},
		{
			name: "not a number",
			yaml: "campaigns:\n" +
				"  launch:\n" +
				"    test:\n" +
				"      cpc: cheap\n",
			expErr: "line 4: campaigns.launch.test.cpc: want a number, as 2.5",
		},
		{
			name: "a required field of a list's object",
			yaml: "groups:\n" +
				"  devs:\n" +
				"    test:\n" +
				"      keywords:\n" +
				"      - {limit: 3}\n",
			expErr: "line 5: groups.devs.test.keywords[0].text: required",
		},
		{
			name: "a name given twice",
			yaml: "ads:\n" +
				"  msg: {}\n" +
				"  msg: {}\n",
			expErr: "line 3: ads.msg: given twice",
		},
		{
			name: "a link without a group",
			yaml: "campaigns:\n" +
				"  launch:\n" +
				"    groups:\n" +
				"    - ads: [msg]\n",
			expErr: "line 4: campaigns.launch.groups[0].use: required",
		},
		{
			name: "a list where fields go",
			yaml: "campaigns:\n" +
				"  - launch\n",
			expErr: "line 2: campaigns: want fields, as \"name: value\"",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			act, err := Decode(strings.NewReader(test.yaml), testSchemas)
			actErr := ""
			if err != nil {
				actErr = err.Error()
			}
			if actErr != test.expErr {
				t.Fatalf("error: %q; want %q", actErr, test.expErr)
			}
			// The schema of a file takes what is read and no other.
			valid := validates(t, JSONSchema(testSchemas), test.yaml)
			if exp := test.expErr == "" && !test.unquoted && !test.unset && !test.left; valid != exp {
				t.Errorf("the schema takes it: %t; want %t", valid, exp)
			}
			if test.expErr != "" {
				return
			}
			if !cmp.Equal(test.exp, act) {
				t.Errorf(
					"config: %s",
					cmp.Diff(test.exp, act),
				)
			}
			// What was read is written and read again the same.
			var buf bytes.Buffer
			if err := Encode(&buf, act, testSchemas); err != nil {
				t.Fatal(err)
			}
			again, err := Decode(&buf, testSchemas)
			if err != nil {
				t.Fatal(err)
			}
			if !cmp.Equal(act, again) {
				t.Errorf(
					"config read again: %s",
					cmp.Diff(act, again),
				)
			}
		})
	}
}

// TestDecodeName holds that the name of a project is read from a file
// that is wrong in what else it says.
func TestDecodeName(t *testing.T) {
	for _, test := range []struct {
		name string
		yaml string

		exp    string
		expErr string
	}{
		{
			name: "a name and a section that is none",
			yaml: "# The project.\nname: ads\n\ncampaings: {}\n",
			exp:  "ads",
		},
		{
			name: "no name",
			yaml: "campaigns: {}\n",
		},
		{
			name: "a file of comments",
			yaml: "# nothing yet\n",
		},
		{
			name: "a file of no fields",
			yaml: "- ads\n",
		},
		{
			name:   "a name that is no text",
			yaml:   "name: [ads]\n",
			expErr: "line 1: name: want text",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			act, err := DecodeName(strings.NewReader(test.yaml))
			actErr := ""
			if err != nil {
				actErr = err.Error()
			}
			if actErr != test.expErr {
				t.Fatalf("error: %q; want %q", actErr, test.expErr)
			}
			if act != test.exp {
				t.Errorf("name: %q; want %q", act, test.exp)
			}
		})
	}
}

var testSchemas = map[string]adfile.PlatformSchema{
	"test": {
		Account: adfile.Schema{
			Type: adfile.TypeObject,
		},
		Campaign: adfile.Schema{
			Type: adfile.TypeObject,
			Fields: []adfile.Field{
				{
					Name: "budget",
					Schema: adfile.Schema{
						Type: adfile.TypeString,
					},
				},
				{
					Name: "cpc",
					Schema: adfile.Schema{
						Type: adfile.TypeDecimal,
					},
				},
				// A pool is the campaign's own, an amount, or one it
				// shares: an enum of objects told apart by their field.
				{
					Name: "pool",
					Schema: adfile.Schema{
						Type: adfile.TypeEnum,
						Variants: []adfile.Schema{
							{
								Type:  adfile.TypeObject,
								Short: "amount",
								Fields: []adfile.Field{
									{
										Name:     "amount",
										Required: true,
										Schema: adfile.Schema{
											Type: adfile.TypeString,
										},
									},
								},
							},
							{
								Type: adfile.TypeObject,
								Fields: []adfile.Field{
									{
										Name:     "shared",
										Required: true,
										Schema: adfile.Schema{
											Type: adfile.TypeRef,
											Ref:  "pools",
										},
									},
								},
							},
						},
					},
				},
				{
					Name: "strategy",
					Schema: adfile.Schema{
						Type: adfile.TypeEnum,
						Variants: []adfile.Schema{
							{
								Type:  adfile.TypeString,
								Value: "manual_cpc",
							},
							{
								Type:  adfile.TypeString,
								Value: "target_spend",
							},
						},
					},
				},
				{
					Name: "paused",
					Schema: adfile.Schema{
						Type: adfile.TypeBool,
					},
				},
			},
		},
		Group: adfile.Schema{
			Type: adfile.TypeObject,
			Fields: []adfile.Field{
				// A bid is a word, an amount, or an amount with a limit: an
				// enum whose variants are told apart by their shape.
				{
					Name: "bid",
					Schema: adfile.Schema{
						Type: adfile.TypeEnum,
						Variants: []adfile.Schema{
							{
								Type:  adfile.TypeString,
								Value: "auto",
							},
							{
								Type: adfile.TypeDecimal,
							},
							{
								Type: adfile.TypeObject,
								Fields: []adfile.Field{
									{
										Name:     "max",
										Required: true,
										Schema: adfile.Schema{
											Type: adfile.TypeDecimal,
										},
									},
								},
							},
						},
					},
				},
				{
					Name: "keywords",
					Schema: adfile.Schema{
						Type: adfile.TypeList,
						Elem: &adfile.Schema{
							Type: adfile.TypeObject,
							Fields: []adfile.Field{
								{
									Name:     "text",
									Required: true,
									Schema: adfile.Schema{
										Type: adfile.TypeString,
									},
								},
								{
									Name: "limit",
									Schema: adfile.Schema{
										Type: adfile.TypeInt,
									},
								},
							},
						},
					},
				},
			},
		},
		// An ad is a text or an image, and has the fields of which it is.
		Ad: adfile.Schema{
			Type: adfile.TypeEnum,
			Tag:  "type",
			Variants: []adfile.Schema{
				{
					Type: adfile.TypeObject,
					Fields: []adfile.Field{
						{
							Name:     "type",
							Required: true,
							Schema: adfile.Schema{
								Type:  adfile.TypeString,
								Value: "text",
							},
						},
						{
							Name:     "headline",
							Required: true,
							Schema: adfile.Schema{
								Type: adfile.TypeString,
							},
						},
						{
							Name: "paused",
							Schema: adfile.Schema{
								Type: adfile.TypeBool,
							},
						},
					},
				},
				{
					Type: adfile.TypeObject,
					Fields: []adfile.Field{
						{
							Name:     "type",
							Required: true,
							Schema: adfile.Schema{
								Type:  adfile.TypeString,
								Value: "image",
							},
						},
						{
							Name: "file",
							Schema: adfile.Schema{
								Type: adfile.TypeString,
							},
						},
						{
							Name: "paused",
							Schema: adfile.Schema{
								Type: adfile.TypeBool,
							},
						},
					},
				},
			},
		},
		// A pool is what campaigns share, which a campaign's pool names.
		Shared: []adfile.SharedSchema{
			{
				Section: "pools",
				Kind:    "pool",
				Schema: adfile.Schema{
					Type: adfile.TypeObject,
					Fields: []adfile.Field{
						{
							Name:     "account",
							Required: true,
							Schema: adfile.Schema{
								Type: adfile.TypeString,
							},
						},
						{
							Name: "amount",
							Schema: adfile.Schema{
								Type: adfile.TypeString,
							},
						},
					},
				},
			},
		},
	},
	// A platform that has nothing campaigns share.
	"plain": {
		Account: adfile.Schema{
			Type: adfile.TypeObject,
		},
		Campaign: adfile.Schema{
			Type: adfile.TypeObject,
		},
		Group: adfile.Schema{
			Type: adfile.TypeObject,
		},
		Ad: adfile.Schema{
			Type: adfile.TypeObject,
		},
	},
}

func TestSchemaCheck(t *testing.T) {
	word := func(value string) adfile.Schema {
		return adfile.Schema{
			Type:  adfile.TypeString,
			Value: value,
		}
	}
	for _, test := range []struct {
		name   string
		schema adfile.Schema
		expErr string
	}{
		{
			name: "a few words, text and an object are told apart",
			schema: adfile.Schema{
				Type: adfile.TypeEnum,
				Variants: []adfile.Schema{
					word("auto"),
					word("off"),
					{Type: adfile.TypeDecimal},
					{Type: adfile.TypeObject},
				},
			},
		},
		{
			name: "the same word twice",
			schema: adfile.Schema{
				Type: adfile.TypeEnum,
				Variants: []adfile.Schema{
					word("auto"),
					word("auto"),
				},
			},
			expErr: "ad: two variants are auto, and cannot be told apart",
		},
		{
			name: "two of one shape",
			schema: adfile.Schema{
				Type: adfile.TypeEnum,
				Variants: []adfile.Schema{
					{Type: adfile.TypeString},
					{Type: adfile.TypeDecimal},
				},
			},
			expErr: "ad: two variants are string, and cannot be told apart",
		},
		{
			name: "an object without the tag",
			schema: adfile.Schema{
				Type: adfile.TypeEnum,
				Tag:  "type",
				Variants: []adfile.Schema{
					{Type: adfile.TypeObject},
				},
			},
			expErr: "ad: variant 0 is not an object with the constant type",
		},
		{
			name: "no variants",
			schema: adfile.Schema{
				Type: adfile.TypeEnum,
			},
			expErr: "ad: an enum without variants",
		},
		{
			name:   "the schemas of these tests",
			schema: testSchemas["test"].Ad,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := adfile.PlatformSchema{
				Account:  adfile.Schema{Type: adfile.TypeObject},
				Campaign: adfile.Schema{Type: adfile.TypeObject},
				Group:    adfile.Schema{Type: adfile.TypeObject},
				Ad:       test.schema,
			}
			act := ""
			if err := p.Check(); err != nil {
				act = err.Error()
			}
			if act != test.expErr {
				t.Errorf("error: %q; want %q", act, test.expErr)
			}
		})
	}
}
