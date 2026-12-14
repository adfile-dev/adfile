package yaml

import (
	"encoding/json"
	"testing"

	"adfile.dev/adfile"
	"github.com/google/jsonschema-go/jsonschema"
	"go.yaml.in/yaml/v4"
)

// TestJSONSchema holds what the schema of a file says of what is no
// field's own: a partial group, and the keywords that are adfile's.
// That it takes the files Decode takes is held by TestDecode.
func TestJSONSchema(t *testing.T) {
	for _, test := range []struct {
		name string
		yaml string

		// expValid is whether the schema takes the file.
		expValid bool
	}{
		{
			name:     "a file of nothing",
			yaml:     "{}\n",
			expValid: true,
		},
		{
			name: "a group that is overridden in part",
			yaml: "campaigns:\n" +
				"  launch:\n" +
				"    groups:\n" +
				"    - use: devs\n" +
				"      with:\n" +
				"        test: {bid: {}}\n",
			expValid: true,
		},
		{
			// The same in the group itself lacks what is required.
			name: "a group that lacks a required field",
			yaml: "groups:\n" +
				"  devs:\n" +
				"    test: {bid: {}}\n",
		},
		{
			name: "an override with a field the group has not",
			yaml: "campaigns:\n" +
				"  launch:\n" +
				"    groups:\n" +
				"    - use: devs\n" +
				"      with:\n" +
				"        test: {budget: 100/day}\n",
		},
		{
			name: "an override of a platform there is not",
			yaml: "campaigns:\n" +
				"  launch:\n" +
				"    groups:\n" +
				"    - use: devs\n" +
				"      with:\n" +
				"        other: {}\n",
		},
		{
			name: "an asset without its file",
			yaml: "assets:\n" +
				"  hero: {url: https://example.com/hero.png}\n",
		},
		{
			name: "a UTM parameter there is not",
			yaml: "defaults:\n" +
				"  utm: {sauce: google}\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			act := validates(t, JSONSchema(testSchemas), test.yaml)
			if act != test.expValid {
				t.Errorf("valid: %t; want %t", act, test.expValid)
			}
		})
	}
}

// TestJSONSchemaKeywords holds that a field says what the platform's
// schema says of it in the words JSON Schema has, and in adfile's own
// where it has none.
func TestJSONSchemaKeywords(t *testing.T) {
	schemas := map[string]adfile.PlatformSchema{
		"test": {
			Account: adfile.Schema{
				Type: adfile.TypeObject,
			},
			Campaign: adfile.Schema{
				Type: adfile.TypeObject,
				Fields: []adfile.Field{
					{
						Name:      "account",
						Required:  true,
						Immutable: true,
						Schema: adfile.Schema{
							Type:        adfile.TypeString,
							Description: "The account's name.",
						},
					},
					{
						Name:     "image",
						ReadOnly: true,
						Schema: adfile.Schema{
							Type: adfile.TypeAsset,
						},
					},
					{
						Name:     "place",
						Computed: true,
						Schema: adfile.Schema{
							Type: adfile.TypeString,
						},
					},
				},
			},
			Group: adfile.Schema{
				Type: adfile.TypeObject,
			},
			Ad: adfile.Schema{
				Type: adfile.TypeObject,
			},
		},
	}
	const exp = `{` +
		`"type":"object",` +
		`"properties":{` +
		`"account":{"type":"string","description":"The account's name.","x-immutable":true},` +
		`"image":{"type":"string","readOnly":true,"x-asset":true},` +
		`"place":{"type":"string","readOnly":true,"x-computed":true}` +
		`},` +
		`"required":["account"],` +
		`"additionalProperties":false` +
		`}`
	root := JSONSchema(schemas)
	act, err := json.Marshal(root.Defs["test.campaign"])
	if err != nil {
		t.Fatal(err)
	}
	var actValue, expValue any
	if err := json.Unmarshal(act, &actValue); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(exp), &expValue); err != nil {
		t.Fatal(err)
	}
	if !jsonEqual(expValue, actValue) {
		t.Errorf("schema: %s; want %s", act, exp)
	}
	// A group with nothing required is the same overridden, and has
	// one schema.
	if _, has := root.Defs["test.group.partial"]; has {
		t.Errorf("a partial group that is the group's own schema")
	}
}

// TestJSONSchemaAt holds that the schema of a value is found by the
// value's path in a file, and that a path to nothing says what there
// is.
func TestJSONSchemaAt(t *testing.T) {
	for _, test := range []struct {
		name string
		path string

		// exp is the schema, as JSON.
		exp    string
		expErr string
	}{
		{
			name: "a field of a platform's block",
			path: "campaigns.launch.test.cpc",
			exp: `{"$schema":"https://json-schema.org/draft/2020-12/schema",` +
				`"type":"number"}`,
		},
		{
			name: "a field of a list's elements, by an index or by none",
			path: "groups.devs.test.keywords[0].text",
			exp: `{"$schema":"https://json-schema.org/draft/2020-12/schema",` +
				`"type":"string"}`,
		},
		{
			name: "the same with nothing in the brackets",
			path: "groups.devs.test.keywords[].text",
			exp: `{"$schema":"https://json-schema.org/draft/2020-12/schema",` +
				`"type":"string"}`,
		},
		{
			// What it refers to comes with it.
			name: "a thing that has what is written once",
			path: "defaults",
			exp: `{"$schema":"https://json-schema.org/draft/2020-12/schema",` +
				`"type":"object",` +
				`"description":"What every campaign has unless it says otherwise.",` +
				`"properties":{` +
				`"geo":{"$ref":"#/$defs/geo"},` +
				`"languages":{"$ref":"#/$defs/languages"},` +
				`"utm":{"$ref":"#/$defs/utm"}},` +
				`"additionalProperties":false,` +
				`"$defs":{` +
				`"geo":{"type":"array",` +
				`"description":"Countries to target, each by its two letters of ISO 3166-1.` +
				` A campaign's replace the defaults' whole, and an empty list is none: what the account has is taken away.",` +
				`"items":{"type":"string","pattern":"^[A-Za-z]{2}$"}},` +
				`"languages":{"type":"array",` +
				`"description":"Languages to target, each by its two letters of ISO 639-1.` +
				` A campaign's replace the defaults' whole, and an empty list is none: what the account has is taken away.",` +
				`"items":{"type":"string","pattern":"^[A-Za-z]{2}$"}},` +
				`"utm":{"type":"object",` +
				`"description":"UTM parameters added to the URL of each ad, over those of what the object is in:` +
				` the defaults, then the campaign's, the group's and the ad's. An empty value takes a parameter out.` +
				` ${platform}, ${campaign}, ${group} and ${ad} are filled in; other braces, as {keyword}, are left for the platform.",` +
				`"properties":{` +
				`"source":{"type":"string","description":"The value of utm_source."},` +
				`"medium":{"type":"string","description":"The value of utm_medium."},` +
				`"campaign":{"type":"string","description":"The value of utm_campaign."},` +
				`"term":{"type":"string","description":"The value of utm_term."},` +
				`"content":{"type":"string","description":"The value of utm_content."},` +
				`"id":{"type":"string","description":"The value of utm_id."}},` +
				`"additionalProperties":false}}}`,
		},
		{
			// An ad of either type may be paused, the same way.
			name: "a field that each of several things has alike",
			path: "ads.msg.test.paused",
			exp: `{"$schema":"https://json-schema.org/draft/2020-12/schema",` +
				`"type":"boolean"}`,
		},
		{
			name: "a field that one of several things has",
			path: "ads.msg.test.headline",
			exp: `{"$schema":"https://json-schema.org/draft/2020-12/schema",` +
				`"type":"string"}`,
		},
		{
			// An ad's type is one word in a text and another in an
			// image.
			name: "a field that each of several things has its own way",
			path: "ads.msg.test.type",
			exp: `{"$schema":"https://json-schema.org/draft/2020-12/schema",` +
				`"anyOf":[{"const":"text"},{"const":"image"}]}`,
		},
		{
			name:   "a field there is not",
			path:   "campaigns.launch.test.nope",
			expErr: "campaigns.launch.test.nope: no such field: campaigns.launch.test has budget, cpc, paused, pool, strategy",
		},
		{
			name:   "a section there is not",
			path:   "nope",
			expErr: "nope: no such field: the file has accounts, ads, assets, campaigns, defaults, groups, name, pools",
		},
		{
			name:   "a field of what has none",
			path:   "campaigns.launch.test.cpc.amount",
			expErr: "campaigns.launch.test.cpc.amount: campaigns.launch.test.cpc has no fields",
		},
		{
			name:   "a field of a list",
			path:   "groups.devs.test.keywords.text",
			expErr: "groups.devs.test.keywords.text: groups.devs.test.keywords is a list: its elements are groups.devs.test.keywords[]",
		},
		{
			name:   "an element of what is no list",
			path:   "campaigns[0]",
			expErr: "campaigns[]: campaigns is no list",
		},
		{
			name:   "a path with a name missing",
			path:   "campaigns..test",
			expErr: `"campaigns..test" is no path: a name is missing, as in campaigns.launch.google.keywords[0].match`,
		},
		{
			name:   "a bracket that is not closed",
			path:   "groups.devs.test.keywords[0",
			expErr: `"groups.devs.test.keywords[0" is no path: a bracket is not closed`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			s, err := JSONSchemaAt(JSONSchema(testSchemas), test.path)
			actErr := ""
			if err != nil {
				actErr = err.Error()
			}
			if actErr != test.expErr {
				t.Fatalf("error: %q; want %q", actErr, test.expErr)
			}
			if test.expErr != "" {
				return
			}
			if _, err := s.Resolve(nil); err != nil {
				t.Errorf("the schema is not one: %v", err)
			}
			act, err := json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			var actValue, expValue any
			if err := json.Unmarshal(act, &actValue); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(test.exp), &expValue); err != nil {
				t.Fatal(err)
			}
			if !jsonEqual(expValue, actValue) {
				t.Errorf("schema: %s; want %s", act, test.exp)
			}
		})
	}
}

// validates reports whether a schema takes a file, read as YAML reads
// one with nothing of adfile's: what an editor does with the schema. A
// file that is no YAML, as one with a name twice, is not taken.
func validates(t *testing.T, s *jsonschema.Schema, file string) bool {
	t.Helper()
	resolved, err := s.Resolve(nil)
	if err != nil {
		t.Fatalf("the schema is not one: %v", err)
	}
	var doc any
	if err := yaml.Unmarshal([]byte(file), &doc); err != nil {
		return false
	}
	if doc == nil {
		doc = map[string]any{}
	}
	return resolved.Validate(doc) == nil
}

// jsonEqual reports whether two values read from JSON are the same.
func jsonEqual(a, b any) bool {
	x, errA := json.Marshal(a)
	y, errB := json.Marshal(b)
	return errA == nil && errB == nil && string(x) == string(y)
}
