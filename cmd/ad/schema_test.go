package main

import (
	"encoding/json"
	"strings"
	"testing"

	"adfile.dev/adfile"
	"adfile.dev/adfile/internal/google"
	"adfile.dev/adfile/internal/meta"
	"adfile.dev/adfile/internal/openai"
	"adfile.dev/adfile/internal/reddit"
	"github.com/google/go-cmp/cmp"
	"github.com/google/jsonschema-go/jsonschema"
	"go.yaml.in/yaml/v4"
)

// TestSchemaDescriptions holds that every field of every platform's
// blocks says what it is: the schema is what an agent has of a field,
// and a name alone is no description. A list may say it of its
// elements.
func TestSchemaDescriptions(t *testing.T) {
	_, schemas := (&config{
		google: new(google.Platform),
		reddit: new(reddit.Platform),
		openai: new(openai.Platform),
		meta:   new(meta.Platform),
	}).platforms()
	var walk func(path string, s *adfile.Schema)
	walk = func(path string, s *adfile.Schema) {
		switch s.Type {
		case adfile.TypeList:
			walk(path+"[]", s.Elem)
		case adfile.TypeEnum:
			for i := range s.Variants {
				walk(path, &s.Variants[i])
			}
		case adfile.TypeObject:
			for i := range s.Fields {
				f := &s.Fields[i]
				at := path + "." + f.Name
				described := f.Schema.Description != ""
				if f.Schema.Type == adfile.TypeList {
					described = described || f.Schema.Elem.Description != ""
				}
				if !described {
					t.Errorf("%s: no description", at)
				}
				walk(at, &f.Schema)
			}
		}
	}
	for name, s := range schemas {
		walk(name+".account", &s.Account)
		walk(name+".campaign", &s.Campaign)
		walk(name+".group", &s.Group)
		walk(name+".ad", &s.Ad)
	}
}

// TestSchema holds that schema prints a JSON Schema that takes the
// configurations of the platforms it is of, with no project and no
// credentials.
func TestSchema(t *testing.T) {
	configs := map[string]string{
		"google": readGolden(t, "shared", "adfile.yaml"),
		"reddit": readGolden(t, "reddit", "adfile.yaml"),
		"openai": readGolden(t, "openai", "adfile.yaml"),
		"meta":   readGolden(t, "meta", "adfile.yaml"),
	}
	for _, test := range []struct {
		name string
		args []string

		// expValid is the platforms whose configuration the schema
		// takes, and expInvalid those whose it does not.
		expValid   []string
		expInvalid []string

		// expStdout is what is printed, where a test says all of it,
		// and expLines how many lines that is.
		expStdout string
		expLines  int
		expStderr string
		expExit   int
	}{
		{
			name: "the schema of every platform",
			args: []string{
				"schema",
				"--compact",
			},
			expValid: []string{
				"google",
				"reddit",
				"openai",
				"meta",
			},
			expLines: 1,
		},
		{
			// The blocks of another platform are no field then.
			name: "the schema of a platform",
			args: []string{
				"schema",
				"--platform", "google",
				"--compact",
			},
			expValid: []string{
				"google",
			},
			expInvalid: []string{
				"reddit",
				"openai",
			},
			expLines: 1,
		},
		{
			// The match types are those of Google's KeywordMatchType.
			name: "the schema of a value",
			args: []string{
				"schema",
				"-c",
				"--path", "campaigns.launch.google.negative_keywords[0].match",
			},
			expStdout: `{"type":"string",` +
				`"$schema":"https://json-schema.org/draft/2020-12/schema",` +
				`"description":"The match type.",` +
				`"enum":["exact","phrase","broad","unknown","unspecified"]}` + "\n",
			expLines: 1,
		},
		{
			name: "the schema of a value there is not",
			args: []string{
				"schema",
				"--path", "campaigns.launch.google.bidding.nope",
			},
			expStderr: "--path: campaigns.launch.google.bidding.nope: no such field:" +
				" campaigns.launch.google.bidding has max_cpc, strategy, target_cpa, target_roas\n",
			expExit: 2,
		},
		{
			name: "the schema of a platform that is none",
			args: []string{
				"schema",
				"--platform", "bing",
			},
			expStderr: "--platform: \"bing\" is not a platform: there are google, meta, openai, reddit\n",
			expExit:   2,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			act := run(t, scenario{
				args:       test.args,
				noTerminal: true,
			})
			if act.exit != test.expExit {
				t.Errorf("exit: %d; want %d", act.exit, test.expExit)
			}
			if act.stderr != test.expStderr {
				t.Errorf(
					"stderr: %s",
					cmp.Diff(test.expStderr, act.stderr),
				)
			}
			if act, exp := strings.Count(act.stdout, "\n"), test.expLines; act != exp {
				t.Errorf("lines: %d; want %d", act, exp)
			}
			if test.expStdout != "" && act.stdout != test.expStdout {
				t.Errorf(
					"stdout: %s",
					cmp.Diff(test.expStdout, act.stdout),
				)
			}
			if test.expExit != 0 {
				return
			}
			var schema jsonschema.Schema
			if err := json.Unmarshal([]byte(act.stdout), &schema); err != nil {
				t.Fatalf("the schema is no JSON: %v", err)
			}
			resolved, err := schema.Resolve(nil)
			if err != nil {
				t.Fatalf("the schema is not one: %v", err)
			}
			if act, exp := schema.Schema, "https://json-schema.org/draft/2020-12/schema"; act != exp {
				t.Errorf("$schema: %q; want %q", act, exp)
			}
			validate := func(platform string) error {
				var doc any
				if err := yaml.Unmarshal([]byte(configs[platform]), &doc); err != nil {
					t.Fatal(err)
				}
				return resolved.Validate(doc)
			}
			for _, platform := range test.expValid {
				if err := validate(platform); err != nil {
					t.Errorf("the configuration of %s: %v", platform, err)
				}
			}
			for _, platform := range test.expInvalid {
				if err := validate(platform); err == nil {
					t.Errorf("the configuration of %s is taken", platform)
				}
			}
		})
	}
}
