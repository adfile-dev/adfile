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
		// is read as the text and which the schema of a file, the one
		// thing it is stricter in, wants quoted.
		unquoted bool
	}{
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
			if exp := test.expErr == "" && !test.unquoted; valid != exp {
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
