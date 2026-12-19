package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"adfile.dev/adfile"
	"adfile.dev/adfile/internal/age"
	"adfile.dev/adfile/internal/google"
	"adfile.dev/adfile/internal/meta"
	"adfile.dev/adfile/internal/openai"
	"adfile.dev/adfile/internal/reddit"
	"adfile.dev/adfile/internal/yaml"
	filippoage "filippo.io/age"
	"github.com/google/go-cmp/cmp"
	yamlv4 "go.yaml.in/yaml/v4"
)

func TestImportGoogle(t *testing.T) {
	for _, test := range []struct {
		name string
		scenario

		// account is the directory under testdata with the account's rows,
		// one file per resource, and in adfile.yaml the configuration
		// expected on stdout. Empty expects nothing on stdout.
		account string

		expStderr string
		expExit   int
	}{
		{
			name:    "two campaigns sharing an ad group",
			account: "shared",
			scenario: scenario{
				args: []string{
					"--google.client-id", "client",
					"import", "google",
					"--customer-id", "123-456-7890",
					"--login-customer-id", "111-222-3333",
					"--account", "main",
				},
				env: map[string]string{
					"ADFILE_GOOGLE_CLIENT_SECRET": "client-secret",
					"ADFILE_GOOGLE_REFRESH_TOKEN": "refresh-token",
				},
			},
			expStderr: notImported,
		},
		{
			name:    "credentials from the configuration file",
			account: "shared",
			scenario: scenario{
				args: []string{
					"import", "google",
					"--customer-id", "123-456-7890",
					"--login-customer-id", "111-222-3333",
					"--account", "main",
				},
				file: map[string]map[string]string{
					"google": {
						"client-id":     "client",
						"client-secret": "client-secret",
						"refresh-token": "refresh-token",
					},
				},
			},
			expStderr: notImported,
		},
		{
			name: "a secret is not a flag",
			scenario: scenario{
				args: []string{
					"--google.client-id", "client",
					"--google.client-secret", "client-secret",
					"import", "google",
					"--customer-id", "1234567890",
				},
			},
			expStderr: "flagutil: parse error: flag provided but not defined:" +
				" \"google.client-secret\"\n",
			expExit: 2,
		},
		{
			name: "what is not a secret is not read from the environment",
			scenario: scenario{
				args: []string{
					"import", "google",
					"--customer-id", "1234567890",
				},
				env: map[string]string{
					"ADFILE_GOOGLE_CLIENT_ID":     "client",
					"ADFILE_GOOGLE_CLIENT_SECRET": "client-secret",
					"ADFILE_GOOGLE_REFRESH_TOKEN": "refresh-token",
				},
			},
			expStderr: noCredentials,
			expExit:   2,
		},
		{
			name: "no refresh token",
			scenario: scenario{
				args: []string{
					"--google.client-id", "client",
					"import", "google",
					"--customer-id", "1234567890",
				},
				env: map[string]string{
					"ADFILE_GOOGLE_CLIENT_SECRET": "client-secret",
				},
			},
			expStderr: noCredentials,
			expExit:   2,
		},
		{
			name:    "an account picked on the terminal",
			account: "shared",
			scenario: scenario{
				args: []string{
					"--google.client-id", "client",
					"import", "google",
					"--account", "main",
				},
				env: map[string]string{
					"ADFILE_GOOGLE_CLIENT_SECRET": "client-secret",
					"ADFILE_GOOGLE_REFRESH_TOKEN": "refresh-token",
				},
				answers: []string{
					"three",
					"",
				},
			},
			expStderr: "Google Ads accounts\n" +
				"  1) Acme EU (123-456-7890), through Acme MCC (111-222-3333)\n" +
				"  2) Side Project (555-000-1111)\n" +
				"     777-000-2222 cannot be read: The caller does not have permission:" +
				" The account is not enabled.\n" +
				"Account [1]: three\n" +
				"Type a number from 1 to 2.\n" +
				"Account [1]: \n" +
				notImported,
		},
		{
			name: "several accounts and no terminal to pick on",
			scenario: scenario{
				args: []string{
					"--google.client-id", "client",
					"import", "google",
				},
				env: map[string]string{
					"ADFILE_GOOGLE_CLIENT_SECRET": "client-secret",
					"ADFILE_GOOGLE_REFRESH_TOKEN": "refresh-token",
				},
				noTerminal: true,
			},
			expStderr: "Google Ads accounts\n" +
				"  1) Acme EU (123-456-7890), through Acme MCC (111-222-3333)\n" +
				"  2) Side Project (555-000-1111)\n" +
				"     777-000-2222 cannot be read: The caller does not have permission:" +
				" The account is not enabled.\n" +
				"no account: pass --customer-id\n",
			expExit: 2,
		},
		{
			name: "a manager without the account",
			scenario: scenario{
				args: []string{
					"import", "google",
					"--login-customer-id", "1112223333",
				},
			},
			expStderr: "no account: pass --customer-id with --login-customer-id\n",
			expExit:   2,
		},
		{
			name: "stray argument",
			scenario: scenario{
				args: []string{
					"import", "google", "oops",
				},
			},
			expStderr: "unexpected argument: \"oops\"\n",
			expExit:   2,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			if test.account != "" {
				test.scenario.rows = filepath.Join(golden, test.account)
			}
			// An account is read into a project that is there.
			if test.scenario.project == nil {
				test.scenario.project = map[string]string{
					"adfile.yaml": named,
				}
			}
			act := run(t, test.scenario)
			if act.exit != test.expExit {
				t.Errorf("exit: %d; want %d", act.exit, test.expExit)
			}
			if act.stderr != test.expStderr {
				t.Errorf(
					"stderr: %s",
					cmp.Diff(test.expStderr, act.stderr),
				)
			}
			if act.stdout != "" {
				t.Errorf("stdout: %q; want nothing", act.stdout)
			}
			if test.account == "" {
				for _, name := range []string{"adfile.d/google.yaml", "adfile.lock"} {
					if _, has := act.files[name]; has {
						t.Errorf("%s was written; want no file", name)
					}
				}
				return
			}
			// The files written are those kept under testdata, the
			// configuration there as adfile.yaml.
			for name, kept := range map[string]string{
				"adfile.d/google.yaml": "adfile.yaml",
				"adfile.lock":          "adfile.lock",
			} {
				golden := filepath.Join(golden, test.account, kept)
				if *update {
					if err := os.WriteFile(golden, []byte(act.files[name]), 0644); err != nil {
						t.Fatal(err)
					}
				}
				exp, err := os.ReadFile(golden)
				if err != nil {
					t.Fatal(err)
				}
				if act := act.files[name]; act != string(exp) {
					t.Errorf(
						"%s: %s",
						name, cmp.Diff(string(exp), act),
					)
				}
			}
			// The account's images are files, as the account serves them.
			for _, image := range []string{"hero.png", "logo.jpg"} {
				exp := readGolden(t, test.account, "images/"+image)
				if act := act.files["assets/"+image]; act != exp {
					t.Errorf("assets/%s: %q; want %q", image, act, exp)
				}
			}
			// What import writes is read back and written again the same.
			schemas := map[string]adfile.PlatformSchema{
				google.Name: new(google.Platform).Schema(),
			}
			exp := act.files["adfile.d/google.yaml"]
			config, err := yaml.Decode(strings.NewReader(exp), schemas)
			if err != nil {
				t.Fatal(err)
			}
			if err := config.Validate(schemas); err != nil {
				t.Errorf("configuration read back: %v", err)
			}
			var again bytes.Buffer
			if err := yaml.Encode(&again, config, schemas); err != nil {
				t.Fatal(err)
			}
			if act := again.String(); act != exp {
				t.Errorf(
					"configuration written again: %s",
					cmp.Diff(exp, act),
				)
			}
		})
	}
}

// TestImportCampaign holds that --campaign has an import write the
// campaigns it names and nothing of any other: no object, no id and no
// asset.
func TestImportCampaign(t *testing.T) {
	wrote := "Wrote " + filepath.Join("adfile.d", "google.yaml") + " and adfile.lock: "
	for _, test := range []struct {
		name      string
		campaigns []string

		// expPaths is the paths the lock has, with spaces between, ""
		// for a lock that was not written.
		expPaths  string
		expExit   int
		expStderr string
	}{
		{
			name:      "a campaign by its name in the account",
			campaigns: []string{"Manual"},
			expPaths:  "manual manual/exact",
			expStderr: wrote + "1 campaign, 1 group, 0 ads.\n" +
				"Left out 2 campaigns that --campaign does not name.\n",
		},
		{
			name:      "a glob, in which a slash is a character",
			campaigns: []string{"* | Search | US"},
			expPaths: "@asset/hero@ca4f1b69bb06 @asset/logo@9b3c76785e29" +
				" launch-search-us launch-search-us/brand" +
				" launch-search-us/brand/ship-faster launch-search-us/generic" +
				" launch-search-us/generic/ship-faster retarget-search-us" +
				" retarget-search-us/brand retarget-search-us/brand/ship-faster-2",
			expStderr: wrote + "2 campaigns, 2 groups, 2 ads.\n" +
				"Left out 1 campaign that --campaign does not name.\n" +
				"Wrote 2 assets under assets.\n",
		},
		{
			name:      "given twice",
			campaigns: []string{"Manual", "Retarget*"},
			// An ad is named among those that are imported.
			expPaths: "manual manual/exact retarget-search-us" +
				" retarget-search-us/brand retarget-search-us/brand/ship-faster",
			expStderr: wrote + "2 campaigns, 2 groups, 1 ad.\n" +
				"Left out 1 campaign that --campaign does not name.\n",
		},
		{
			name:      "every campaign, and none left out",
			campaigns: []string{"*"},
			expPaths: "@asset/hero@ca4f1b69bb06 @asset/logo@9b3c76785e29" +
				" launch-search-us launch-search-us/brand" +
				" launch-search-us/brand/ship-faster launch-search-us/generic" +
				" launch-search-us/generic/ship-faster manual manual/exact" +
				" retarget-search-us retarget-search-us/brand" +
				" retarget-search-us/brand/ship-faster-2",
			expStderr: wrote + "3 campaigns, 3 groups, 2 ads.\n" +
				"Wrote 2 assets under assets.\n",
		},
		{
			name:      "a name the account has no campaign of",
			campaigns: []string{"Manual", "manual"},
			expExit:   1,
			expStderr: "--campaign: no campaign matches \"manual\": the account has" +
				" \"Launch | Search | US\", \"Manual\", \"Retarget | Search | US\"\n",
		},
		{
			name:      "no glob",
			campaigns: []string{"["},
			expExit:   2,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			args := []string{
				"--google.client-id", "client",
				"import", "google",
				"--customer-id", "123-456-7890",
				"--login-customer-id", "111-222-3333",
				"--account", "main",
			}
			for _, c := range test.campaigns {
				args = append(args, "--campaign", c)
			}
			act := run(t, scenario{
				args: args,
				env: map[string]string{
					"ADFILE_GOOGLE_CLIENT_SECRET": "client-secret",
					"ADFILE_GOOGLE_REFRESH_TOKEN": "refresh-token",
				},
				rows: filepath.Join(golden, "shared"),
				project: map[string]string{
					"adfile.yaml": named,
				},
			})
			if act.exit != test.expExit {
				t.Errorf("exit: %d; want %d", act.exit, test.expExit)
			}
			// What the account has that no import reads is said of the
			// whole account, and what a glob has wrong is the library's
			// to word.
			var said []string
			for line := range strings.Lines(act.stderr) {
				if !strings.HasPrefix(line, "not imported: ") {
					said = append(said, line)
				}
			}
			if act := strings.Join(said, ""); test.expExit != 2 && act != test.expStderr {
				t.Errorf("stderr: %q; want %q", act, test.expStderr)
			}
			var paths []string
			if file, has := act.files["adfile.lock"]; has {
				lock, err := yaml.DecodeLock(strings.NewReader(file))
				if err != nil {
					t.Fatal(err)
				}
				paths = slices.Sorted(maps.Keys(lock[google.Name]))
			}
			if act := strings.Join(paths, " "); act != test.expPaths {
				t.Errorf("paths: %q; want %q", act, test.expPaths)
			}
			// The file has the campaigns the lock has, and is whole
			// without the rest.
			file, has := act.files["adfile.d/google.yaml"]
			if !has {
				if test.expPaths != "" {
					t.Errorf("no file was written")
				}
				return
			}
			schemas := map[string]adfile.PlatformSchema{
				google.Name: new(google.Platform).Schema(),
			}
			config, err := yaml.Decode(strings.NewReader(file), schemas)
			if err != nil {
				t.Fatal(err)
			}
			if err := config.Validate(schemas); err != nil {
				t.Errorf("configuration read back: %v", err)
			}
			for name := range config.Campaigns {
				if !slices.Contains(paths, name) {
					t.Errorf("campaign %q is written; want it left out", name)
				}
			}
		})
	}
}

func TestPlan(t *testing.T) {
	// The project an import of testdata/shared writes, and what a person
	// then changes in it.
	var (
		config = named + readGolden(t, "shared", "adfile.yaml")
		lock   = readGolden(t, "shared", "adfile.lock")
	)
	edited := edit(config)

	// How a file that is not there is said is the system's.
	_, err := os.Open(filepath.Join(t.TempDir(), "none"))
	var noFile *fs.PathError
	if !errors.As(err, &noFile) {
		t.Fatalf("open a file that is not there: %v", err)
	}

	for _, test := range []struct {
		name string
		scenario

		expStdout string
		expStderr string
		expExit   int

		// expApply is the command the plan says applies it, less the
		// plan's id, which is of what the plan printed.
		//
		// Zero means it says none.
		expApply string
	}{
		{
			name: "what import wrote is what the account has",
			scenario: scenario{
				args: []string{
					"plan",
				},
				project: map[string]string{
					"adfile.yaml": config,
					"adfile.lock": lock,
				},
			},
			expStdout: "No changes: the accounts are as adfile.yaml says.\n",
		},
		{
			// The account has a budget and a tracking template, which
			// the file says nothing of but that they are the platform's.
			name: "what is left to the platform is what the account has",
			scenario: scenario{
				args: []string{
					"plan",
				},
				project: map[string]string{
					"adfile.yaml": strings.NewReplacer(
						"      budget: 100/day\n",
						"      budget: !platform\n",
						"      tracking_template: https://track.example.com/?url={lpurl}\n",
						"      tracking_template: !platform\n",
					).Replace(config),
					"adfile.lock": lock,
				},
			},
			expStdout: "No changes: the accounts are as adfile.yaml says.\n",
		},
		{
			name: "what is paused in the account and written as running",
			scenario: scenario{
				args: []string{
					"plan",
				},
				project: map[string]string{
					"adfile.yaml": strings.NewReplacer(
						"      name: Retarget | Search | US\n      paused: true\n",
						"      name: Retarget | Search | US\n      paused: false\n",
						"      type: responsive_search_ad\n      paused: true\n",
						"      type: responsive_search_ad\n      paused: false\n",
					).Replace(config),
					"adfile.lock": lock,
				},
			},
			expStdout: "google\n" +
				"  ~ campaign retarget-search-us\n" +
				"      ~ paused: true → false\n" +
				"  ~ ad retarget-search-us/brand/ship-faster-2\n" +
				"      ~ paused: true → false\n" +
				"\n" +
				"Plan: 0 to create, 2 to change, 0 to remove.\n",
			expApply: "ad apply",
		},
		{
			name: "fields changed, an ad taken out and a group put in",
			scenario: scenario{
				args: []string{
					"plan",
				},
				project: map[string]string{
					"adfile.yaml": edited,
					"adfile.lock": lock,
				},
			},
			expStdout: "golden:plan-edited.txt",
			expApply:  "ad apply",
		},
		{
			// It is said in place of the command that applies the plan.
			name: "a plan that leaves the budgets over the account's limit",
			scenario: scenario{
				args: []string{
					"plan",
				},
				project: map[string]string{
					"adfile.yaml": strings.Replace(edited, "  main:\n", "  main:\n    max_budget: 150/day\n", 1),
					"adfile.lock": lock,
				},
			},
			expStdout: "golden:plan-edited.txt",
			expStderr: "account \"main\": its campaigns' budgets are 165.5/day," +
				" over its max_budget of 150/day\n" +
				"This plan is not applied: write lower budgets, or a higher" +
				" max_budget for the account\n",
		},
		{
			name: "the plan of some platforms is not one to apply",
			scenario: scenario{
				args: []string{
					"plan", "--platform", "google",
				},
				project: map[string]string{
					"adfile.yaml": edited,
					"adfile.lock": lock,
				},
			},
			expStdout: "golden:plan-edited.txt",
		},
		{
			name: "utm parameters go to each ad's url suffix",
			scenario: scenario{
				args: []string{
					"plan",
				},
				project: map[string]string{
					"adfile.yaml": "" +
						"defaults:\n" +
						"  utm:\n" +
						"    source: ${platform}\n" +
						"    medium: cpc\n" +
						"    campaign: ${campaign}\n" +
						"    content: ${ad}\n" +
						"    term: '{keyword}'\n" +
						strings.Replace(config,
							"  ship-faster-2:\n    url: https://example.com/pricing\n",
							"  ship-faster-2:\n    url: https://example.com/pricing\n    utm: {content: pricing v2, term: ''}\n",
							1,
						),
					"adfile.lock": lock,
				},
			},
			expStdout: "google\n" +
				"  ~ ad launch-search-us/brand/ship-faster\n" +
				"      ~ url_suffix: null → utm_source=google&utm_medium=cpc" +
				"&utm_campaign=launch-search-us&utm_term={keyword}&utm_content=ship-faster\n" +
				"  ~ ad launch-search-us/generic/ship-faster\n" +
				"      ~ url_suffix: null → utm_source=google&utm_medium=cpc" +
				"&utm_campaign=launch-search-us&utm_term={keyword}&utm_content=ship-faster\n" +
				"  ~ ad retarget-search-us/brand/ship-faster-2\n" +
				"      ~ url_suffix: null → utm_source=google&utm_medium=cpc" +
				"&utm_campaign=retarget-search-us&utm_content=pricing+v2\n" +
				"\n" +
				"Plan: 0 to create, 3 to change, 0 to remove.\n",
			expApply: "ad apply",
		},
		{
			name: "a link says what a group has otherwise in a campaign",
			scenario: scenario{
				args: []string{
					"plan",
				},
				project: map[string]string{
					"adfile.yaml": strings.Replace(config,
						"    - use: brand\n      ads:\n      - ship-faster-2\n",
						"    - use: brand\n      with:\n        google:\n          paused: true\n      ads:\n      - ship-faster-2\n",
						1,
					),
					"adfile.lock": lock,
				},
			},
			expStdout: "google\n" +
				"  ~ group retarget-search-us/brand\n" +
				"      ~ paused: false → true\n" +
				"\n" +
				"Plan: 0 to create, 1 to change, 0 to remove.\n",
			expApply: "ad apply",
		},
		{
			name: "a variable there is not",
			scenario: scenario{
				args: []string{
					"plan",
				},
				project: map[string]string{
					"adfile.yaml": "defaults:\n  utm:\n    source: ${site}\n" + config,
					"adfile.lock": lock,
				},
			},
			expStderr: "adfile.yaml: defaults.utm.source: unknown variable ${site};" +
				" there are ${platform}, ${campaign}, ${group}, ${ad}\n",
			expExit: 1,
		},
		{
			name: "a campaign taken out goes with what is under it",
			scenario: scenario{
				args: []string{
					"plan",
				},
				project: map[string]string{
					"adfile.yaml": strings.Replace(config, ""+
						"  manual:\n"+
						"    groups:\n"+
						"    - use: exact\n"+
						"    google:\n"+
						"      account: main\n"+
						"      name: Manual\n"+
						"      type: search\n"+
						"      budget: 5/day\n"+
						"      bidding:\n"+
						"        strategy: manual_cpc\n"+
						"      tracking_template: https://track.example.com/?url={lpurl}\n",
						"", 1,
					),
					"adfile.lock": lock,
				},
			},
			expStdout: "golden:plan-campaign-removed.txt",
			expApply:  "ad apply",
		},
		{
			// The lock has the campaign that is taken out under a name
			// it had once too, and one that is kept likewise: the first
			// is taken out once, and the second not at all.
			name: "an object the lock has under two paths is one object",
			scenario: scenario{
				args: []string{
					"plan",
				},
				project: map[string]string{
					"adfile.yaml": strings.Replace(config, ""+
						"  manual:\n"+
						"    groups:\n"+
						"    - use: exact\n"+
						"    google:\n"+
						"      account: main\n"+
						"      name: Manual\n"+
						"      type: search\n"+
						"      budget: 5/day\n"+
						"      bidding:\n"+
						"        strategy: manual_cpc\n"+
						"      tracking_template: https://track.example.com/?url={lpurl}\n",
						"", 1,
					),
					"adfile.lock": lock +
						"  once: '103'\n" +
						"  once/exact: '204'\n" +
						"  was: '101'\n" +
						"  was/brand: '201'\n",
				},
			},
			expStdout: "golden:plan-campaign-removed.txt",
			expApply:  "ad apply",
		},
		{
			name: "without a lock nothing is known to be there",
			scenario: scenario{
				args: []string{
					"plan",
				},
				project: map[string]string{
					"adfile.yaml": config,
				},
			},
			expStdout: "golden:plan-everything.txt",
			expApply:  "ad apply",
		},
		{
			name: "a field a platform does not change says so",
			scenario: scenario{
				args: []string{
					"plan",
				},
				project: map[string]string{
					"adfile.yaml": strings.Replace(config,
						"      name: Manual\n      type: search\n",
						"      name: Manual\n      type: display\n",
						1,
					),
					"adfile.lock": lock,
				},
			},
			expStdout: "google\n" +
				"  ~ campaign manual\n" +
				"      ~ type: search → display (cannot be changed in place: takes a new campaign)\n" +
				"\n" +
				"Plan: 0 to create, 1 to change, 0 to remove.\n",
			expApply: "ad apply",
		},
		{
			name: "a field that is not the platform's",
			scenario: scenario{
				args: []string{
					"plan",
				},
				project: map[string]string{
					"adfile.yaml": strings.Replace(config, "budget: 100/day", "budgett: 100/day", 1),
					"adfile.lock": lock,
				},
			},
			expStderr: "adfile.yaml: line 33: campaigns.launch-search-us.google.budgett: unknown field\n",
			expExit:   1,
		},
		{
			name: "an asset there is not",
			scenario: scenario{
				args: []string{
					"plan",
				},
				project: map[string]string{
					"adfile.yaml": strings.Replace(config, "      - hero\n\nads:", "      - her0\n\nads:", 1),
					"adfile.lock": lock,
				},
			},
			expStderr: "adfile.yaml: groups.generic.google: no asset \"her0\"\n",
			expExit:   1,
		},
		{
			name: "an asset whose file is not there",
			scenario: scenario{
				args: []string{
					"plan",
				},
				project: map[string]string{
					"adfile.yaml": strings.Replace(config, "assets/logo.jpg", "assets/logo.jpeg", 1),
					"adfile.lock": lock,
				},
			},
			expStderr: "adfile.yaml: assets.logo: open " + filepath.Join("assets", "logo.jpeg") +
				": " + noFile.Err.Error() + "\n",
			expExit: 1,
		},
		{
			name: "no configuration file",
			scenario: scenario{
				args: []string{
					"plan",
				},
			},
			expStderr: "no adfile.yaml here: `ad init` starts a project," +
				" and -C names the directory of one elsewhere\n",
			expExit: 1,
		},
		{
			// A directory is a project by its adfile.yaml, whatever
			// is beside it.
			name: "files of a configuration, and no project",
			scenario: scenario{
				args: []string{
					"plan",
				},
				project: map[string]string{
					"adfile.d/google.yaml": "# imported\n",
				},
			},
			expStderr: "no adfile.yaml here: `ad init` starts a project," +
				" and -C names the directory of one elsewhere\n",
			expExit: 1,
		},
		{
			name: "a project with no name",
			scenario: scenario{
				args: []string{
					"-C", "acme", "plan",
				},
				project: map[string]string{
					"acme/adfile.yaml": "# Nothing yet.\n",
				},
			},
			expStderr: filepath.Join("acme", "adfile.yaml") + ": the project has no name: write one at" +
				" the top of the file, as `name: acme`\n",
			expExit: 1,
		},
		{
			name: "a name that is none",
			scenario: scenario{
				args: []string{
					"plan",
				},
				project: map[string]string{
					"adfile.yaml": "name: our ads\n",
				},
			},
			expStderr: "adfile.yaml: name: \"our ads\" is no name of a project: it" +
				" is letters, digits, dots, dashes and underscores, and" +
				" starts with a letter or a digit\n",
			expExit: 1,
		},
		{
			name: "a name in a file of the drop-in directory",
			scenario: scenario{
				args: []string{
					"plan",
				},
				project: map[string]string{
					"adfile.yaml":         named,
					"adfile.d/notes.yaml": "name: other\n",
				},
			},
			expStderr: filepath.Join("adfile.d", "notes.yaml") + ": name: the project's name is written" +
				" in adfile.yaml, and in no other file\n",
			expExit: 1,
		},
		{
			name: "a project in another directory, named before the command",
			scenario: scenario{
				args: []string{
					"-C", "elsewhere", "plan",
				},
			},
			expStderr: "no " + filepath.Join("elsewhere", "adfile.yaml") + " here: `ad init` starts a" +
				" project, and -C names the directory of one elsewhere\n",
			expExit: 1,
		},
		{
			name: "the same by the flag's long name",
			scenario: scenario{
				args: []string{
					"--dir", "elsewhere", "plan",
				},
			},
			expStderr: "no " + filepath.Join("elsewhere", "adfile.yaml") + " here: `ad init` starts a" +
				" project, and -C names the directory of one elsewhere\n",
			expExit: 1,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.scenario.env = map[string]string{
				"ADFILE_GOOGLE_CLIENT_SECRET": "client-secret",
				"ADFILE_GOOGLE_REFRESH_TOKEN": "refresh-token",
			}
			test.scenario.args = append([]string{"--google.client-id", "client"}, test.scenario.args...)

			act := run(t, test.scenario)
			if act.exit != test.expExit {
				t.Errorf("exit: %d; want %d", act.exit, test.expExit)
			}
			exp := expected(t, test.expStdout, act.stdout)
			if act.stdout != exp {
				t.Errorf(
					"stdout: %s",
					cmp.Diff(exp, act.stdout),
				)
			}
			expStderr := test.expStderr
			if test.expApply != "" {
				expStderr += applies(test.expApply, exp)
			}
			if act.stderr != expStderr {
				t.Errorf(
					"stderr: %s",
					cmp.Diff(expStderr, act.stderr),
				)
			}
		})
	}
}

func TestMv(t *testing.T) {
	// A project in which a group was given another name.
	var (
		config  = named + readGolden(t, "shared", "adfile.yaml")
		lock    = readGolden(t, "shared", "adfile.lock")
		renamed = strings.NewReplacer(
			"    - use: exact\n", "    - use: precise\n",
			"  exact:\n    google:\n      name: Exact\n", "  precise:\n    google:\n      name: Exact\n",
		).Replace(config)
		renamedLock = strings.Replace(lock, "  manual/exact: ", "  manual/precise: ", 1)
	)
	for _, test := range []struct {
		name string
		scenario

		expStdout string
		expStderr string
		expExit   int

		// expLock is the lock file afterwards.
		expLock string
	}{
		{
			name: "a renamed group is planned as one taken out and one to create, with how to keep it",
			scenario: scenario{
				args: []string{
					"plan",
				},
				project: map[string]string{
					"adfile.yaml": renamed,
					"adfile.lock": lock,
				},
			},
			expStdout: "golden:plan-renamed.txt",
			expStderr: applies("ad apply", readGolden(t, "shared", "plan-renamed.txt")),
			expLock:   lock,
		},
		{
			name: "the lock is told the new name",
			scenario: scenario{
				args: []string{
					"mv", "group", "exact", "precise",
				},
				project: map[string]string{
					"adfile.yaml": renamed,
					"adfile.lock": lock,
				},
			},
			expStderr: "group \"exact\" is now \"precise\": renamed 1 path in adfile.lock.\n",
			expLock:   renamedLock,
		},
		{
			name: "after which there is nothing to do",
			scenario: scenario{
				args: []string{
					"plan",
				},
				project: map[string]string{
					"adfile.yaml": renamed,
					"adfile.lock": renamedLock,
				},
			},
			expStdout: "No changes: the accounts are as adfile.yaml says.\n",
			expLock:   renamedLock,
		},
		{
			name: "a campaign's new name goes for what is under it",
			scenario: scenario{
				args: []string{
					"mv", "campaign", "manual", "by-hand",
				},
				project: map[string]string{
					"adfile.yaml": strings.Replace(config, "  manual:\n    groups:\n", "  by-hand:\n    groups:\n", 1),
					"adfile.lock": lock,
				},
			},
			expStderr: "campaign \"manual\" is now \"by-hand\": renamed 2 paths in adfile.lock.\n",
			expLock: strings.NewReplacer(
				"  manual: ", "  by-hand: ",
				"  manual/exact: ", "  by-hand/exact: ",
			).Replace(lock),
		},
		{
			name: "a name that is still in the configuration was not renamed",
			scenario: scenario{
				args: []string{
					"mv", "group", "exact", "precise",
				},
				project: map[string]string{
					"adfile.yaml": config,
					"adfile.lock": lock,
				},
			},
			expStderr: "group \"exact\" is still in adfile.yaml: rename it there first\n",
			expExit:   1,
			expLock:   lock,
		},
		{
			name: "a new name that is not in the configuration",
			scenario: scenario{
				args: []string{
					"mv", "group", "exact", "exactly",
				},
				project: map[string]string{
					"adfile.yaml": renamed,
					"adfile.lock": lock,
				},
			},
			expStderr: "there is no group \"exactly\" in adfile.yaml: rename \"exact\" to it there first\n",
			expExit:   1,
			expLock:   lock,
		},
		{
			name: "a name nothing on a platform has",
			scenario: scenario{
				args: []string{
					"mv", "group", "exactt", "precise",
				},
				project: map[string]string{
					"adfile.yaml": renamed,
					"adfile.lock": lock,
				},
			},
			expStderr: "adfile.lock has nothing under group \"exactt\": nothing of it is on a platform\n",
			expExit:   1,
			expLock:   lock,
		},
		{
			name: "a kind there is not",
			scenario: scenario{
				args: []string{
					"mv", "keyword", "a", "b",
				},
				project: map[string]string{
					"adfile.yaml": renamed,
					"adfile.lock": lock,
				},
			},
			expStderr: "\"keyword\" is not a kind of object: there are campaign, group and ad\n",
			expExit:   2,
			expLock:   lock,
		},
		{
			name: "too few words",
			scenario: scenario{
				args: []string{
					"mv", "group", "exact",
				},
				project: map[string]string{
					"adfile.yaml": renamed,
					"adfile.lock": lock,
				},
			},
			expStderr: "it takes a kind and two names: ad mv group <old-name> <new-name>\n",
			expExit:   2,
			expLock:   lock,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.scenario.env = map[string]string{
				"ADFILE_GOOGLE_CLIENT_SECRET": "client-secret",
				"ADFILE_GOOGLE_REFRESH_TOKEN": "refresh-token",
			}
			test.scenario.args = append([]string{"--google.client-id", "client"}, test.scenario.args...)

			act := run(t, test.scenario)
			if act.exit != test.expExit {
				t.Errorf("exit: %d; want %d", act.exit, test.expExit)
			}
			if exp := expected(t, test.expStdout, act.stdout); act.stdout != exp {
				t.Errorf(
					"stdout: %s",
					cmp.Diff(exp, act.stdout),
				)
			}
			if act.stderr != test.expStderr {
				t.Errorf(
					"stderr: %s",
					cmp.Diff(test.expStderr, act.stderr),
				)
			}
			// The paths are compared, in whatever order the file has them.
			actLock, err := yaml.DecodeLock(strings.NewReader(act.files["adfile.lock"]))
			if err != nil {
				t.Fatal(err)
			}
			expLock, err := yaml.DecodeLock(strings.NewReader(test.expLock))
			if err != nil {
				t.Fatal(err)
			}
			if !cmp.Equal(expLock, actLock) {
				t.Errorf(
					"lock: %s",
					cmp.Diff(expLock, actLock),
				)
			}
		})
	}
}

func TestApply(t *testing.T) {
	var (
		config = named + readGolden(t, "shared", "adfile.yaml")
		lock   = readGolden(t, "shared", "adfile.lock")
	)
	edited := strings.NewReplacer(
		"name: Brand\n", "name: Brand\n      paused: true\n",
		"      - text: adfile\n        match: exact\n", "      - text: adfile\n        match: exact\n      - {text: ad file, match: phrase, paused: true}\n",
		"budget: 5/day", "budget: 7.5/day",
		"      - google_search\n      locations:", "      - google_search\n      - display\n      locations:",
		"geo:\n    - US\n", "geo:\n    - AU\n",
		"languages:\n    - en\n", "languages:\n    - en\n    - de\n",
		"description2: Cancel any time.", "description2: No contract.",
		"        url: https://example.com/docs\n        paused: true\n", "        url: https://example.com/docs\n",
		"      - Open source\n      - No lock-in\n", "      - Open source\n      - Fast\n",
		"      - id: 2124\n        name: Canada\n", "      - id: 2036\n",
		"        url: https://example.com/compare\n", "        url: https://example.com/compare/\n",
	).Replace(edit(config))

	// The plans of the edited configuration and of the new campaign are
	// long, and kept under testdata.
	const (
		editedPlan      = "golden:apply-edited.txt"
		newCampaignPlan = "golden:apply-campaign.txt"
	)

	const editedLeft = "\n" +
		"1 object taken out of the configuration will be removed for good," +
		" with what is under it. This cannot be undone: to stop one and" +
		" keep it, leave it in the configuration with `paused: true`.\n" +
		"\n"

	// A campaign that is not in the account, with a group and an ad the
	// configuration has already.
	const newCampaign = "" +
		"  aaa-new:\n" +
		"    geo: [US]\n" +
		"    languages: [en]\n" +
		"    groups:\n" +
		"    - use: exact\n" +
		"      ads: [ship-faster]\n" +
		"    google:\n" +
		"      account: main\n" +
		"      type: search\n" +
		"      budget: 3/day\n" +
		"      bidding:\n" +
		"        strategy: maximize_conversions\n" +
		"        target_cpa: 4\n" +
		"      networks: [google_search]\n" +
		"      eu_political_ads: false\n" +
		"      negative_keywords:\n" +
		"      - {text: free, match: broad}\n"

	for _, test := range []struct {
		name string
		scenario

		expStdout string
		expStderr string
		expExit   int

		// golden is the file under testdata/shared with the operations
		// that are checked and then made; without it nothing is to be
		// sent.
		golden string

		// expCreated is the objects the lock has afterwards that it did
		// not have, by path, each with what its id starts with: the fake
		// API numbers campaigns from 6000, ad groups from 7000 and ads
		// from 8000. expForgotten is the paths the lock has no longer.
		expCreated   map[string]string
		expForgotten []string
	}{
		{
			name: "the changes are shown, agreed to, checked and made",
			scenario: scenario{
				args: []string{
					"apply",
				},
				project: map[string]string{
					"adfile.yaml": edited,
					"adfile.lock": lock,
				},
				answers: []string{
					"delete",
				},
			},
			expStdout: editedPlan,
			expStderr: editedLeft +
				"Apply 11 changes to the accounts? Type \"delete\" to go on: delete\n" +
				"Checking account \"main\" on Google Ads... ok\n" +
				"Applying to account \"main\" on Google Ads... ok\n" +
				"Applied 11 changes. `ad plan` shows what is left.\n",
			golden: "apply.json",
			expCreated: map[string]string{
				"manual/generic":             "70",
				"manual/generic/ship-faster": "80",
			},
			expForgotten: []string{
				"retarget-search-us/brand/ship-faster-2",
			},
		},
		{
			name: "anything but a yes changes nothing",
			scenario: scenario{
				args: []string{
					"apply",
				},
				project: map[string]string{
					"adfile.yaml": edited,
					"adfile.lock": lock,
				},
				answers: []string{
					"",
				},
			},
			expStdout: editedPlan,
			expStderr: editedLeft +
				"Apply 11 changes to the accounts? Type \"delete\" to go on: \n" +
				"Nothing is applied.\n",
		},
		{
			name: "without a terminal it takes a flag to agree",
			scenario: scenario{
				args: []string{
					"apply",
				},
				project: map[string]string{
					"adfile.yaml": edited,
					"adfile.lock": lock,
				},
				noTerminal: true,
			},
			expStdout: editedPlan,
			expStderr: editedLeft +
				"nothing is applied: pass --yes to apply without being asked\n",
			expExit: 2,
		},
		{
			name: "the flag agrees",
			scenario: scenario{
				args: []string{
					"apply", "--yes",
				},
				project: map[string]string{
					"adfile.yaml": edited,
					"adfile.lock": lock,
				},
				noTerminal: true,
			},
			expStdout: editedPlan,
			expStderr: editedLeft +
				"Checking account \"main\" on Google Ads... ok\n" +
				"Applying to account \"main\" on Google Ads... ok\n" +
				"Applied 11 changes. `ad plan` shows what is left.\n",
			golden: "apply.json",
			expCreated: map[string]string{
				"manual/generic":             "70",
				"manual/generic/ship-faster": "80",
			},
			expForgotten: []string{
				"retarget-search-us/brand/ship-faster-2",
			},
		},
		{
			name: "a plan that is not the one named is not applied",
			scenario: scenario{
				args: []string{
					"apply", "--yes", "--plan-id", "0000000000000000",
				},
				project: map[string]string{
					"adfile.yaml": edited,
					"adfile.lock": lock,
				},
				noTerminal: true,
			},
			expStderr: "the plan is not the one that id is of: the configuration or the" +
				" accounts changed since. Nothing is applied: see the plan again\n",
			expExit: 1,
		},
		{
			// The budgets the file writes are 120, 7.5 and 40.5 a day.
			name: "a plan that leaves the budgets over the account's limit is not applied",
			scenario: scenario{
				args: []string{
					"apply", "--yes",
				},
				project: map[string]string{
					"adfile.yaml": strings.Replace(edited, "  main:\n", "  main:\n    max_budget: 167.99/day\n", 1),
					"adfile.lock": lock,
				},
				noTerminal: true,
			},
			expStdout: editedPlan,
			expStderr: "account \"main\": its campaigns' budgets are 168/day," +
				" over its max_budget of 167.99/day\n" +
				"This plan is not applied: write lower budgets, or a higher" +
				" max_budget for the account\n",
			expExit: 1,
		},
		{
			name: "budgets that are the account's limit are applied",
			scenario: scenario{
				args: []string{
					"apply", "--yes",
				},
				project: map[string]string{
					"adfile.yaml": strings.Replace(edited, "  main:\n", "  main:\n    max_budget: 168/day\n", 1),
					"adfile.lock": lock,
				},
				noTerminal: true,
			},
			expStdout: editedPlan,
			expStderr: editedLeft +
				"Checking account \"main\" on Google Ads... ok\n" +
				"Applying to account \"main\" on Google Ads... ok\n" +
				"Applied 11 changes. `ad plan` shows what is left.\n",
			golden: "apply.json",
			expCreated: map[string]string{
				"manual/generic":             "70",
				"manual/generic/ship-faster": "80",
			},
			expForgotten: []string{
				"retarget-search-us/brand/ship-faster-2",
			},
		},
		{
			name: "a campaign is created with what is under it",
			scenario: scenario{
				args: []string{
					"apply", "--yes",
				},
				project: map[string]string{
					"adfile.yaml": strings.Replace(config, "campaigns:\n", "campaigns:\n"+newCampaign, 1),
					"adfile.lock": lock,
				},
				noTerminal: true,
			},
			expStdout: newCampaignPlan,
			expStderr: "\n" +
				"Checking account \"main\" on Google Ads... ok\n" +
				"Applying to account \"main\" on Google Ads... ok\n" +
				"Applied 3 changes. `ad plan` shows what is left.\n",
			golden: "create.json",
			expCreated: map[string]string{
				"aaa-new":                   "60",
				"aaa-new/exact":             "70",
				"aaa-new/exact/ship-faster": "80",
			},
		},
		{
			name: "a campaign that lacks something is not created, nor what is under it",
			scenario: scenario{
				args: []string{
					"apply", "--yes",
				},
				project: map[string]string{
					"adfile.yaml": strings.Replace(config, "campaigns:\n", "campaigns:\n"+strings.NewReplacer(
						"      networks: [google_search]\n", "",
						"      eu_political_ads: false\n", "",
					).Replace(newCampaign), 1),
					"adfile.lock": lock,
				},
				noTerminal: true,
			},
			expStdout: "golden:apply-campaign-lacking.txt",
			expStderr: "\n" +
				"Not applied by this version of adfile:\n" +
				"  campaign aaa-new: it takes networks to be shown on, as" +
				" [google_search]; it takes eu_political_ads, true or false: Google asks of every new" +
				" campaign whether it has political advertising in the EU\n" +
				"  group aaa-new/exact: it is under aaa-new, which is not created\n" +
				"  ad aaa-new/exact/ship-faster: it is under aaa-new/exact, which is not created\n" +
				"\n" +
				"Nothing to apply.\n",
		},
		{
			name: "what was taken out is removed for good",
			scenario: scenario{
				args: []string{
					"apply", "--yes",
				},
				project: map[string]string{
					"adfile.yaml": strings.Replace(config, "      ads:\n      - ship-faster-2\n", "", 1),
					"adfile.lock": lock,
				},
				noTerminal: true,
			},
			expStdout: "golden:apply-ad-removed.txt",
			expStderr: editedLeft +
				"Checking account \"main\" on Google Ads... ok\n" +
				"Applying to account \"main\" on Google Ads... ok\n" +
				"Applied 1 change. `ad plan` shows what is left.\n",
			golden: "delete.json",
			expForgotten: []string{
				"retarget-search-us/brand/ship-faster-2",
			},
		},
		{
			name: "what the file no longer writes is not set, and is cleared",
			scenario: scenario{
				args: []string{
					"apply", "--yes",
				},
				project: map[string]string{
					"adfile.yaml": strings.NewReplacer(
						"        target_cpa: 12.5\n", "",
						"      cpc: 0.75\n", "      cpc: null\n",
					).Replace(config),
					"adfile.lock": lock,
				},
				noTerminal: true,
			},
			expStdout: "golden:apply-unset.txt",
			expStderr: "\n" +
				"Checking account \"main\" on Google Ads... ok\n" +
				"Applying to account \"main\" on Google Ads... ok\n" +
				"Applied 2 changes. `ad plan` shows what is left.\n",
			golden: "unset.json",
		},
		{
			name: "a read-only field that differs is shown and nothing is made of it",
			scenario: scenario{
				args: []string{
					"apply", "--yes",
				},
				project: map[string]string{
					"adfile.yaml":     config,
					"adfile.lock":     lock,
					"assets/hero.png": "another hero",
				},
				noTerminal: true,
			},
			expStdout: "golden:apply-image.txt",
			expStderr: "\n" +
				"Nothing to apply.\n",
		},
		{
			name: "removing for good takes more than a y",
			scenario: scenario{
				args: []string{
					"apply",
				},
				project: map[string]string{
					"adfile.yaml": strings.Replace(config, "      ads:\n      - ship-faster-2\n", "", 1),
					"adfile.lock": lock,
				},
				answers: []string{
					"y",
				},
			},
			expStdout: "golden:apply-ad-removed.txt",
			expStderr: editedLeft +
				"Apply 1 change to the accounts? Type \"delete\" to go on: y\n" +
				"Nothing is applied.\n",
		},
		{
			name: "removing for good takes the word for it",
			scenario: scenario{
				args: []string{
					"apply",
				},
				project: map[string]string{
					"adfile.yaml": strings.Replace(config, "      ads:\n      - ship-faster-2\n", "", 1),
					"adfile.lock": lock,
				},
				answers: []string{
					"delete",
				},
			},
			expStdout: "golden:apply-ad-removed.txt",
			expStderr: editedLeft +
				"Apply 1 change to the accounts? Type \"delete\" to go on: delete\n" +
				"Checking account \"main\" on Google Ads... ok\n" +
				"Applying to account \"main\" on Google Ads... ok\n" +
				"Applied 1 change. `ad plan` shows what is left.\n",
			golden: "delete.json",
			expForgotten: []string{
				"retarget-search-us/brand/ship-faster-2",
			},
		},
		{
			name: "what the platform refuses when checking is not made",
			scenario: scenario{
				args: []string{
					"apply", "--yes",
				},
				project: map[string]string{
					"adfile.yaml": edited,
					"adfile.lock": lock,
				},
				noTerminal:      true,
				refuseMutations: true,
			},
			expStdout: editedPlan,
			expStderr: editedLeft +
				"Checking account \"main\" on Google Ads... failed\n" +
				"google ads: mutate: The request is not valid.\n",
			expExit: 1,
		},
		{
			name: "nothing to change",
			scenario: scenario{
				args: []string{
					"apply",
				},
				project: map[string]string{
					"adfile.yaml": config,
					"adfile.lock": lock,
				},
			},
			expStdout: "No changes: the accounts are as adfile.yaml says.\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.scenario.env = map[string]string{
				"ADFILE_GOOGLE_CLIENT_SECRET": "client-secret",
				"ADFILE_GOOGLE_REFRESH_TOKEN": "refresh-token",
			}
			test.scenario.args = append([]string{"--google.client-id", "client"}, test.scenario.args...)

			act := run(t, test.scenario)
			if act.exit != test.expExit {
				t.Errorf("exit: %d; want %d", act.exit, test.expExit)
			}
			if exp := expected(t, test.expStdout, act.stdout); act.stdout != exp {
				t.Errorf(
					"stdout: %s",
					cmp.Diff(exp, act.stdout),
				)
			}
			if act.stderr != test.expStderr {
				t.Errorf(
					"stderr: %s",
					cmp.Diff(test.expStderr, act.stderr),
				)
			}
			if test.refuseMutations {
				if act, exp := len(act.mutations), 1; act != exp {
					t.Errorf("requests to change: %d; want %d, the check alone", act, exp)
				}
				return
			}
			if test.golden == "" {
				if len(act.mutations) > 0 {
					t.Errorf("requests to change: %q; want none", act.mutations)
				}
				if act, exp := act.files["adfile.lock"], test.project["adfile.lock"]; act != exp {
					t.Errorf(
						"lock: %s",
						cmp.Diff(exp, act),
					)
				}
				return
			}
			// The lock has what it had, with the ids of what was created
			// and without what was taken out.
			lock, err := yaml.DecodeLock(strings.NewReader(act.files["adfile.lock"]))
			if err != nil {
				t.Fatal(err)
			}
			before, err := yaml.DecodeLock(strings.NewReader(test.project["adfile.lock"]))
			if err != nil {
				t.Fatal(err)
			}
			for path, prefix := range test.expCreated {
				id := lock["google"][path]
				if !strings.HasPrefix(id, prefix) || len(id) != 4 {
					t.Errorf("lock: %s is %q; want the id the API gave, %sNN", path, id, prefix)
				}
				delete(lock["google"], path)
			}
			for _, path := range test.expForgotten {
				delete(before["google"], path)
			}
			if !cmp.Equal(before, lock) {
				t.Errorf(
					"lock but for what was created: %s",
					cmp.Diff(before, lock),
				)
			}
			if act, exp := len(act.mutations), 2; act != exp {
				t.Fatalf("requests to change: %d; want %d", act, exp)
			}
			// The check is the request itself, asked not to be made.
			var check, made struct {
				MutateOperations []any `json:"mutateOperations"`
				ValidateOnly     bool  `json:"validateOnly"`
			}
			if err := json.Unmarshal([]byte(act.mutations[0]), &check); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(act.mutations[1]), &made); err != nil {
				t.Fatal(err)
			}
			if !check.ValidateOnly || made.ValidateOnly {
				t.Errorf(
					"validate only: %t then %t; want true then false",
					check.ValidateOnly, made.ValidateOnly,
				)
			}
			if !cmp.Equal(check.MutateOperations, made.MutateOperations) {
				t.Errorf(
					"operations checked and made: %s",
					cmp.Diff(check.MutateOperations, made.MutateOperations),
				)
			}
			operations, err := json.MarshalIndent(made.MutateOperations, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			operations = append(operations, '\n')
			golden := filepath.Join(golden, "shared", test.golden)
			if *update {
				if err := os.WriteFile(golden, operations, 0644); err != nil {
					t.Fatal(err)
				}
			}
			exp, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			if act := string(operations); act != string(exp) {
				t.Errorf(
					"operations: %s",
					cmp.Diff(string(exp), act),
				)
			}
		})
	}
}

// edit is a configuration imported from testdata/shared as a person then
// changes it: fields, a keyword, a headline, an ad taken out and a group
// put in, and two changes that are none, an order and a zero.
func edit(config string) string {
	return strings.NewReplacer(
		"budget: 100/day", "budget: 120/day",
		"target_cpa: 12.5", "target_cpa: 15",
		"      - text: free\n", "      - text: cheap\n",
		"      - google_search\n      - search_partners\n", "      - search_partners\n      - google_search\n",
		"cpc: 0.75", "cpc: 0.750",
		"      ads:\n      - ship-faster-2\n", "",
		"    - use: exact\n", "    - use: exact\n    - use: generic\n      ads: [ship-faster]\n",
		"      - Review Every Change\n", "      - Ship Today\n",
	).Replace(config)
}

func TestConnect(t *testing.T) {
	// nextImport is what is said after the file is written, before the
	// commands that import the platforms that were set up.
	const nextImport = "\n" +
		"To read an account into a project, which `ad init` starts, in its\n" +
		"directory:\n" +
		"\n"
	// Key files, as age-keygen writes them, made for the test.
	key, otherKey := newKeyFile(t), newKeyFile(t)
	saved := map[string]map[string]string{
		"google": {
			"client-id":     "client",
			"client-secret": "client-secret",
			"refresh-token": "refresh-token",
		},
	}
	for _, test := range []struct {
		name string
		scenario

		expStderr string
		expExit   int

		// expFile is the configuration file afterwards, nil for none, and
		// expPassphrase the passphrase it is encrypted with, empty for a
		// file that is not.
		expFile       map[string]map[string]string
		expPassphrase string

		// expKey is the key file it is encrypted to, empty for a file
		// that is encrypted to none.
		expKey string
	}{
		{
			name: "a new file in a terminal",
			scenario: scenario{
				args: []string{
					"connect",
				},
				answers: []string{
					"",
					"client",
					"client-secret",
					"n",
					"n",
					"n",
					"",
					"correct horse",
					"correct horse!",
					"correct horse",
					"correct horse",
				},
			},
			expStderr: "Config: <config> (new)\n" +
				"\n" +
				"Set up Google Ads? [Y/n]: \n" +
				"Google Ads\n" +
				"  It takes an OAuth client ID of a Google Cloud project, not an API key\n" +
				"  or a service account:\n" +
				"  1. Enable the Google Ads API in the project.\n" +
				"  2. While its consent screen is in testing, add your Google account to\n" +
				"     its test users.\n" +
				"  3. At https://console.cloud.google.com/apis/credentials choose\n" +
				"     Create credentials > OAuth client ID > Application type: Desktop app.\n" +
				"  4. Copy its client ID and client secret here.\n" +
				"  To reach accounts other than test ones the project also needs Explorer\n" +
				"  access, applied for at\n" +
				"  https://console.cloud.google.com/google/ads-apis/overview\n" +
				"  Client ID: client\n" +
				"  Client secret: \n" +
				"  Opening your browser to sign in to Google. If it does not open, follow:\n" +
				"  <url>\n" +
				"  Signed in.\n" +
				"  Checking the credentials... ok\n" +
				accountsReached +
				"\n" +
				"Set up Reddit Ads? [Y/n]: n\n" +
				"\n" +
				"Set up OpenAI Ads? [Y/n]: n\n" +
				"\n" +
				"Set up Meta Ads? [Y/n]: n\n" +
				"\n" +
				"The file is encrypted with a passphrase, asked for when a command reads it.\n" +
				"New passphrase: \n" +
				"A passphrase cannot be empty; --plain writes the file unencrypted.\n" +
				"New passphrase: \n" +
				"Repeat passphrase: \n" +
				"The passphrases differ.\n" +
				"New passphrase: \n" +
				"Repeat passphrase: \n" +
				"Wrote <config>, encrypted with your passphrase.\n" +
				nextImport + "  ad import google\n",
			expFile: map[string]map[string]string{
				"google": {
					"client-id":     "client",
					"client-secret": "client-secret",
					"refresh-token": "signed-in-refresh-token",
				},
			},
			expPassphrase: "correct horse",
		},
		{
			name: "enter keeps what an encrypted file has",
			scenario: scenario{
				args: []string{
					"connect",
				},
				file:       saved,
				passphrase: "correct horse",
				answers: []string{
					"wrong horse",
					"correct horse",
					"",
					"",
					"",
					"no",
					"no",
					"no",
				},
			},
			expStderr: "Passphrase for <config>: \n" +
				"Incorrect passphrase.\n" +
				"Passphrase for <config>: \n" +
				"Config: <config> (exists)\n" +
				"\n" +
				"Google Ads\n" +
				"  Client ID [client]: \n" +
				"  Client secret [••••cret]: \n" +
				"  Sign in to Google again? [y/N]: \n" +
				"  Checking the credentials... ok\n" +
				accountsReached +
				"\n" +
				"Set up Reddit Ads? [Y/n]: no\n" +
				"\n" +
				"Set up OpenAI Ads? [Y/n]: no\n" +
				"\n" +
				"Set up Meta Ads? [Y/n]: no\n" +
				"\n" +
				"Wrote <config>, encrypted with your passphrase.\n" +
				nextImport + "  ad import google\n",
			expFile:       saved,
			expPassphrase: "correct horse",
		},
		{
			name: "signing in again replaces the refresh token",
			scenario: scenario{
				args: []string{
					"connect", "--plain", "google",
				},
				file: saved,
				answers: []string{
					"",
					"new-client-secret",
					"y",
				},
			},
			expStderr: "Config: <config> (exists)\n" +
				"\n" +
				"Google Ads\n" +
				"  Client ID [client]: \n" +
				"  Client secret [••••cret]: \n" +
				"  Sign in to Google again? [y/N]: y\n" +
				"  Opening your browser to sign in to Google. If it does not open, follow:\n" +
				"  <url>\n" +
				"  Signed in.\n" +
				"  Checking the credentials... ok\n" +
				accountsReached +
				"\n" +
				"Wrote <config>, not encrypted.\n" +
				nextImport + "  ad import google\n",
			expFile: map[string]map[string]string{
				"google": {
					"client-id":     "client",
					"client-secret": "new-client-secret",
					"refresh-token": "signed-in-refresh-token",
				},
			},
		},
		{
			name: "reddit beside what the file has, signed in by the address the browser ends at",
			scenario: scenario{
				args: []string{
					"connect", "--plain", "reddit",
				},
				file: saved,
				answers: []string{
					"app",
					"app-secret",
					"https://example.com/callback",
					"reddit-code",
				},
			},
			expStderr: "Config: <config> (exists)\n" +
				"\n" +
				"Reddit Ads\n" +
				"  It takes a developer application of your Reddit business, which a\n" +
				"  business admin creates:\n" +
				"  1. In Reddit Ads Manager open\n" +
				"     Business > Developer Portal > Add Apps > Create an app.\n" +
				"  2. Set its redirect URL to http://localhost:8765/callback so that the\n" +
				"     sign-in comes back here. If Reddit does not take that URL, set any\n" +
				"     URL of your own and give it below.\n" +
				"  3. Copy its client ID and client secret here.\n" +
				"  Client ID: app\n" +
				"  Client secret: \n" +
				"  Redirect URL [http://localhost:8765/callback]: https://example.com/callback\n" +
				"  Opening your browser to sign in to Reddit. If it does not open, follow:\n" +
				"  <url>\n" +
				"  After you allow access, the browser goes to your redirect URL.\n" +
				"  Whatever page it shows, copy the address from the address bar here.\n" +
				"  Address: reddit-code\n" +
				"  Signed in.\n" +
				"  Checking the credentials... ok\n" +
				"  Ad accounts you can reach:\n" +
				"    Main (a2_main), through Acme\n" +
				"\n" +
				"Wrote <config>, not encrypted.\n" +
				nextImport + "  ad import reddit\n",
			expFile: map[string]map[string]string{
				"google": saved["google"],
				"reddit": {
					"client-id":     "app",
					"client-secret": "app-secret",
					"redirect-uri":  "https://example.com/callback",
					"refresh-token": "signed-in-refresh-token",
				},
			},
		},
		{
			name: "a platform there is not",
			scenario: scenario{
				args: []string{
					"connect", "bing",
				},
				noTerminal: true,
			},
			expStderr: "unknown platform: \"bing\"\n",
			expExit:   2,
		},
		{
			name: "nothing to set up and nobody to ask",
			scenario: scenario{
				args: []string{
					"connect", "--plain",
				},
				noTerminal: true,
			},
			expStderr: "Config: <config> (new)\n" +
				"\n" +
				"no platform to set up: pass --google.client-id or" +
				" --reddit.client-id, set ADFILE_OPENAI_API_KEY or" +
				" ADFILE_META_ACCESS_TOKEN, or run `ad connect` in a" +
				" terminal\n",
			expExit: 2,
		},
		{
			name: "without a terminal the options and the environment are the input",
			scenario: scenario{
				args: []string{
					"--google.client-id", "client",
					"connect", "--plain",
				},
				env: map[string]string{
					"ADFILE_GOOGLE_CLIENT_SECRET": "client-secret",
					"ADFILE_GOOGLE_REFRESH_TOKEN": "refresh-token",
				},
				noTerminal: true,
			},
			expStderr: "Config: <config> (new)\n" +
				"\n" +
				"Google Ads\n" +
				"  Checking the credentials... ok\n" +
				accountsReached +
				"\n" +
				"Wrote <config>, not encrypted.\n" +
				nextImport + "  ad import google\n",
			expFile: map[string]map[string]string{
				"google": {
					"client-id":     "client",
					"client-secret": "client-secret",
					"refresh-token": "refresh-token",
				},
			},
		},
		{
			name: "credentials google refuses are not saved",
			scenario: scenario{
				args: []string{
					"--google.client-id", "client",
					"connect", "--plain",
				},
				env: map[string]string{
					"ADFILE_GOOGLE_CLIENT_SECRET": "client-secret",
					"ADFILE_GOOGLE_REFRESH_TOKEN": "revoked",
				},
				noTerminal: true,
			},
			expStderr: "Config: <config> (new)\n" +
				"\n" +
				"Google Ads\n" +
				"  Checking the credentials... failed\n" +
				"google ads: refresh access token: 400 Bad Request invalid_grant\n",
			expExit: 1,
		},
		{
			name: "credentials google refuses are asked for again in a terminal",
			scenario: scenario{
				args: []string{
					"--google.client-id", "client",
					"connect", "--plain", "google",
				},
				env: map[string]string{
					"ADFILE_GOOGLE_CLIENT_SECRET": "client-secret",
					"ADFILE_GOOGLE_REFRESH_TOKEN": "revoked",
				},
				answers: []string{
					"",
					"",
					"",
					"",
					"",
					"",
					"y",
				},
			},
			expStderr: "Config: <config> (new)\n" +
				"\n" +
				"Google Ads\n" +
				"  Client ID [client]: \n" +
				"  Client secret [••••cret]: \n" +
				"  Sign in to Google again? [y/N]: \n" +
				"  Checking the credentials... failed\n" +
				"  google ads: refresh access token: 400 Bad Request invalid_grant\n" +
				"  Try again? [Y/n]: \n" +
				"\n" +
				"Google Ads\n" +
				"  Client ID [client]: \n" +
				"  Client secret [••••cret]: \n" +
				"  Sign in to Google again? [y/N]: y\n" +
				"  Opening your browser to sign in to Google. If it does not open, follow:\n" +
				"  <url>\n" +
				"  Signed in.\n" +
				"  Checking the credentials... ok\n" +
				accountsReached +
				"\n" +
				"Wrote <config>, not encrypted.\n" +
				nextImport + "  ad import google\n",
			expFile: map[string]map[string]string{
				"google": {
					"client-id":     "client",
					"client-secret": "client-secret",
					"refresh-token": "signed-in-refresh-token",
				},
			},
		},
		{
			name: "credentials google refuses and nobody gives again are not saved",
			scenario: scenario{
				args: []string{
					"--google.client-id", "client",
					"connect", "--plain",
				},
				env: map[string]string{
					"ADFILE_GOOGLE_CLIENT_SECRET": "client-secret",
					"ADFILE_GOOGLE_REFRESH_TOKEN": "revoked",
				},
				answers: []string{
					"",
					"",
					"",
					"n",
				},
			},
			expStderr: "Config: <config> (new)\n" +
				"\n" +
				"Google Ads\n" +
				"  Client ID [client]: \n" +
				"  Client secret [••••cret]: \n" +
				"  Sign in to Google again? [y/N]: \n" +
				"  Checking the credentials... failed\n" +
				"  google ads: refresh access token: 400 Bad Request invalid_grant\n" +
				"  Try again? [Y/n]: n\n" +
				"Google Ads is not set up, and nothing is written\n",
			expExit: 1,
		},
		{
			name: "without a terminal a passphrase comes from the environment",
			scenario: scenario{
				args: []string{
					"--google.client-id", "client",
					"connect",
				},
				env: map[string]string{
					"ADFILE_GOOGLE_CLIENT_SECRET": "client-secret",
					"ADFILE_GOOGLE_REFRESH_TOKEN": "refresh-token",
				},
				noTerminal: true,
			},
			expStderr: "Config: <config> (new)\n" +
				"\n" +
				"Google Ads\n" +
				"  Checking the credentials... ok\n" +
				accountsReached +
				"\n" +
				"no passphrase: set ADFILE_PASSPHRASE, or pass --plain to" +
				" write the file unencrypted\n",
			expExit: 2,
		},
		{
			name: "without a terminal there is no signing in",
			scenario: scenario{
				args: []string{
					"--google.client-id", "client",
					"connect",
				},
				env: map[string]string{
					"ADFILE_GOOGLE_CLIENT_SECRET": "client-secret",
				},
				noTerminal: true,
			},
			expStderr: "Config: <config> (new)\n" +
				"\n" +
				"Google Ads\n" +
				"no refresh token: set ADFILE_GOOGLE_REFRESH_TOKEN, or run" +
				" `ad connect` in a terminal to sign in\n",
			expExit: 2,
		},
		{
			name: "a wrong passphrase in the environment",
			scenario: scenario{
				args: []string{
					"connect",
				},
				env: map[string]string{
					"ADFILE_PASSPHRASE": "wrong horse",
				},
				file:       saved,
				passphrase: "correct horse",
				noTerminal: true,
			},
			expStderr:     "<config>: incorrect passphrase\n",
			expExit:       1,
			expFile:       saved,
			expPassphrase: "correct horse",
		},
		{
			name: "an encrypted file and no way to ask",
			scenario: scenario{
				args: []string{
					"connect",
				},
				file:       saved,
				passphrase: "correct horse",
				noTerminal: true,
			},
			expStderr: "<config> is encrypted and there is no terminal to ask" +
				" for its passphrase: set ADFILE_PASSPHRASE\n",
			expExit:       2,
			expFile:       saved,
			expPassphrase: "correct horse",
		},
		{
			name: "a new file is written to the key that is named",
			scenario: scenario{
				args: []string{
					"--identity", "keys.txt",
					"--google.client-id", "client",
					"connect",
				},
				env: map[string]string{
					"ADFILE_GOOGLE_CLIENT_SECRET": "client-secret",
					"ADFILE_GOOGLE_REFRESH_TOKEN": "refresh-token",
				},
				setup: func(dir string) {
					os.WriteFile(filepath.Join(dir, "keys.txt"), []byte(key), 0600)
				},
				noTerminal: true,
			},
			expStderr: "Config: <config> (new)\n" +
				"\n" +
				"Google Ads\n" +
				"  Checking the credentials... ok\n" +
				accountsReached +
				"\n" +
				"Wrote <config>, encrypted to the key in keys.txt.\n" +
				nextImport + "  ad import google\n",
			expFile: saved,
			expKey:  key,
		},
		{
			name: "a file encrypted to the key beside it is opened with it, asks nothing and stays so",
			scenario: scenario{
				args: []string{
					"connect",
				},
				file:       saved,
				key:        key,
				noTerminal: true,
			},
			expStderr: "Config: <config> (exists)\n" +
				"\n" +
				"Google Ads\n" +
				"  Checking the credentials... ok\n" +
				accountsReached +
				"\n" +
				"Wrote <config>, encrypted to the key in <key>.\n" +
				nextImport + "  ad import google\n",
			expFile: saved,
			expKey:  key,
		},
		{
			name: "a file with a passphrase is written to the key that is named",
			scenario: scenario{
				args: []string{
					"-i", "keys.txt",
					"connect",
				},
				env: map[string]string{
					"ADFILE_PASSPHRASE": "correct horse",
				},
				file:       saved,
				passphrase: "correct horse",
				setup: func(dir string) {
					os.WriteFile(filepath.Join(dir, "keys.txt"), []byte(key), 0600)
				},
				noTerminal: true,
			},
			expStderr: "Config: <config> (exists)\n" +
				"\n" +
				"Google Ads\n" +
				"  Checking the credentials... ok\n" +
				accountsReached +
				"\n" +
				"Wrote <config>, encrypted to the key in keys.txt.\n" +
				nextImport + "  ad import google\n",
			expFile: saved,
			expKey:  key,
		},
		{
			name: "a key file that is not there",
			scenario: scenario{
				args: []string{
					"--identity", "keys.txt",
					"--google.client-id", "client",
					"connect",
				},
				env: map[string]string{
					"ADFILE_GOOGLE_CLIENT_SECRET": "client-secret",
					"ADFILE_GOOGLE_REFRESH_TOKEN": "refresh-token",
				},
				noTerminal: true,
			},
			expStderr: "Config: <config> (new)\n" +
				"\n" +
				"Google Ads\n" +
				"  Checking the credentials... ok\n" +
				accountsReached +
				"\n" +
				"no key file keys.txt: make one with `age-keygen -o keys.txt`\n",
			expExit: 2,
		},
		{
			name: "a file encrypted to a key, and no key file",
			scenario: scenario{
				args: []string{
					"--identity", "keys.txt",
					"connect",
				},
				file:       saved,
				key:        key,
				noTerminal: true,
			},
			expStderr: "<config> is encrypted to a key and there is no key" +
				" file keys.txt: pass --identity\n",
			expExit: 2,
			expFile: saved,
			expKey:  key,
		},
		{
			name: "a file encrypted to another key",
			scenario: scenario{
				args: []string{
					"--identity", "keys.txt",
					"connect",
				},
				file: saved,
				key:  key,
				setup: func(dir string) {
					os.WriteFile(filepath.Join(dir, "keys.txt"), []byte(otherKey), 0600)
				},
				noTerminal: true,
			},
			expStderr: "<config> is not encrypted to the key in keys.txt\n",
			expExit:   1,
			expFile:   saved,
			expKey:    key,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			act := run(t, test.scenario)
			if act.exit != test.expExit {
				t.Errorf("exit: %d; want %d", act.exit, test.expExit)
			}
			if act.stderr != test.expStderr {
				t.Errorf(
					"stderr: %s",
					cmp.Diff(test.expStderr, act.stderr),
				)
			}
			if act.stdout != "" {
				t.Errorf("stdout: %q; want nothing", act.stdout)
			}
			data, err := os.ReadFile(act.path)
			if errors.Is(err, os.ErrNotExist) {
				if test.expFile != nil {
					t.Errorf("no configuration file; want one")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(act.path)
			if err != nil {
				t.Fatal(err)
			}
			// Windows has no such modes: a file there is its owner's by
			// the directory it is in.
			if act, exp := info.Mode().Perm(), os.FileMode(0600); act != exp && runtime.GOOS != "windows" {
				t.Errorf("file mode: %v; want %v", act, exp)
			}
			encrypted := test.expPassphrase != "" || test.expKey != ""
			if act, exp := age.IsEncrypted(data), encrypted; act != exp {
				t.Fatalf("file encrypted: %t; want %t", act, exp)
			}
			if act, exp := age.IsPassphrase(data), test.expPassphrase != ""; act != exp {
				t.Fatalf("file encrypted with a passphrase: %t; want %t", act, exp)
			}
			if test.expPassphrase != "" {
				data, err = age.Decrypt(data, test.expPassphrase)
				if err != nil {
					t.Fatal(err)
				}
			}
			if test.expKey != "" {
				key, err := age.ParseKey([]byte(test.expKey))
				if err != nil {
					t.Fatal(err)
				}
				data, err = key.Decrypt(data)
				if err != nil {
					t.Fatal(err)
				}
			}
			var file map[string]map[string]string
			if err := yamlv4.Load(data, &file); err != nil {
				t.Fatal(err)
			}
			if !cmp.Equal(test.expFile, file) {
				t.Errorf(
					"file: %s",
					cmp.Diff(test.expFile, file),
				)
			}
		})
	}
}

// notImported is what an import of testdata/shared says it left out and
// wrote.
var notImported = "not imported: campaign \"Retarget | Search | US\":" +
	" the settings of its portfolio bidding strategy\n" +
	"not imported: 1 callouts set on the account, not on a campaign or an ad group\n" +
	"not imported: 2 sitelinks set on the account, not on a campaign or an ad group\n" +
	"not imported: the url suffix of the account\n" +
	"not imported: campaign \"Launch | Search | US\"," +
	" ad group \"Brand\": ad 9003 of type expanded_text_ad\n" +
	"Wrote " + filepath.Join("adfile.d", "google.yaml") + " and adfile.lock: 3 campaigns, 3 groups, 2 ads.\n" +
	"Wrote 2 assets under assets.\n"

// accountsReached is how connect lists the accounts of testdata/shared.
const accountsReached = "  Accounts you can reach:\n" +
	"    Acme EU (123-456-7890), through Acme MCC (111-222-3333)\n" +
	"    Side Project (555-000-1111)\n" +
	"    777-000-2222 cannot be read: The caller does not have permission:" +
	" The account is not enabled.\n"

const noCredentials = "no Google Ads credentials: run `ad connect`, or pass" +
	" --google.client-id and set ADFILE_GOOGLE_CLIENT_SECRET" +
	" and ADFILE_GOOGLE_REFRESH_TOKEN\n"

// update rewrites the expected configurations under testdata with what the
// commands print, as the standard library's golden tests do.
var update = flag.Bool("update", false, "rewrite the golden files")

// scenario is a run of adfile: what it is given, and the world it runs
// in.
type scenario struct {
	// args are the command's. The settings are under a directory of
	// the test's, which XDG_CONFIG_HOME names.
	args []string
	env  map[string]string

	// ctx is what the command runs with, for a test to stop one that
	// runs until it is stopped. It is optional.
	//
	// Zero means the test's.
	ctx context.Context

	// file is the configuration file before the run, nil for none, and
	// passphrase what it is encrypted with, empty for a file that is not.
	file       map[string]map[string]string
	passphrase string

	// key is the key file beside the configuration file, empty for
	// none. A file with no passphrase is encrypted to it.
	key string

	// answers are what the person at the terminal types, question by
	// question. With noTerminal there is no terminal to ask on.
	answers    []string
	noTerminal bool

	// stdin is what the command is fed, and stdout is given what it
	// writes as it writes it, beside what the outcome has of it.
	stdin  io.Reader
	stdout io.Writer

	// rows is the directory the fake API reads the accounts and their rows
	// from. Empty means testdata/shared.
	rows string

	// project is the files of the directory adfile runs in, by name:
	// a configuration and its lock.
	project map[string]string

	// refuseMutations has the fake API refuse every request to change
	// something.
	refuseMutations bool

	// profiles are the settings of other profiles before the run, by
	// the profiles' names.
	profiles map[string]profileSettings

	// tunnelKey is the machine's tunnel key before the run, as its
	// file has it, empty for none. pairings is the grants the key has,
	// as writeGrantsFile takes them, empty for none, and grants those
	// of them that may enter a project, by the project's directory,
	// whole or from the one adfile runs in.
	tunnelKey string
	pairings  string
	grants    map[string]string

	// setup is called with the directory adfile runs in, after the
	// project's files are written and before it runs. It is optional.
	setup func(dir string)
}

// profileSettings is the settings file of a profile, and the
// passphrase it is encrypted with, empty for a file that is not.
type profileSettings struct {
	file       map[string]map[string]string
	passphrase string
}

type outcome struct {
	exit   int
	stdout string

	// stderr has "<config>" for the configuration file's path,
	// "<profile>" for the directory it is in, "<machine>" for the
	// directory of what is the machine's and no profile's, and "<url>"
	// for the page to sign in on.
	stderr string

	// path is the configuration file's, and machine the directory of
	// what is the machine's.
	path    string
	machine string

	// files is the files of the directory adfile ran in, by name.
	files map[string]string

	// mutations is the bodies of the requests to change something, in
	// order.
	mutations []string

	// reports is the reports that were asked for, in whatever order.
	reports []string
}

// golden is the directory of the accounts' rows and of the files expected
// of them, wherever a test runs adfile.
var golden = func() string {
	dir, err := filepath.Abs("testdata")
	if err != nil {
		panic(err)
	}
	return dir
}()

// expected is what a test expects: exp itself, or the file under
// testdata/shared it names as "golden:<file>", which -update rewrites with
// act.
func expected(t *testing.T, exp, act string) string {
	name, ok := strings.CutPrefix(exp, "golden:")
	if !ok {
		return exp
	}
	path := filepath.Join(golden, "shared", name)
	if *update {
		if err := os.WriteFile(path, []byte(act), 0644); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// applies is what plan says of applying the plan it printed: the
// command, with the plan's id.
func applies(command, plan string) string {
	return "\n" +
		"To apply this plan and no other:\n" +
		"\n" +
		"  " + command + " --plan-id " + planID(plan) + "\n"
}

// named is what the configuration file of a test's project starts
// with: the project's name, which an import does not write.
const named = "name: ads\n\n"

func readGolden(t *testing.T, account, name string) string {
	data, err := os.ReadFile(filepath.Join(golden, account, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// run runs adfile against a fake Google, with a scripted person at the
// terminal who follows the sign-in link at once.
func run(t *testing.T, s scenario) outcome {
	if s.rows == "" {
		s.rows = filepath.Join(golden, "shared")
	}
	// adfile runs in a directory of its own, as in a project.
	dir := t.TempDir()
	// A project whose configuration names assets has the files that an
	// import of testdata/shared gives it, unless it says what they are.
	project := maps.Clone(s.project)
	if strings.Contains(project["adfile.yaml"], "\nassets:\n") {
		images, err := os.ReadDir(filepath.Join(golden, "shared", "images"))
		if err != nil {
			t.Fatal(err)
		}
		for _, image := range images {
			name := "assets/" + image.Name()
			if _, given := project[name]; !given {
				project[name] = readGolden(t, "shared", "images/"+image.Name())
			}
		}
	}
	for name, content := range project {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if s.setup != nil {
		s.setup(dir)
	}
	t.Chdir(dir)

	fake := &fakeAPI{
		t:      t,
		dir:    s.rows,
		refuse: s.refuseMutations,
	}
	api := httptest.NewServer(fake)
	t.Cleanup(api.Close)

	// The variables a scenario does not set are unset, whatever the
	// environment the tests run in has.
	for _, name := range []string{
		"ADFILE_GOOGLE_CLIENT_ID",
		"ADFILE_GOOGLE_CLIENT_SECRET",
		"ADFILE_GOOGLE_REFRESH_TOKEN",
		"ADFILE_REDDIT_CLIENT_ID",
		"ADFILE_REDDIT_CLIENT_SECRET",
		"ADFILE_REDDIT_REFRESH_TOKEN",
		"ADFILE_OPENAI_API_KEY",
		"ADFILE_META_ACCESS_TOKEN",
		"ADFILE_PASSPHRASE",
	} {
		t.Setenv(name, s.env[name])
		if _, has := s.env[name]; !has {
			os.Unsetenv(name)
		}
	}
	// The settings are the default profile's, under a directory of the
	// test's.
	settings := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", settings)
	path := filepath.Join(settings, "adfile", "profiles", "default", "settings.yaml")
	if s.file != nil {
		data, err := yamlv4.Dump(s.file)
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case s.passphrase != "":
			data, err = age.Encrypt(data, s.passphrase)
		case s.key != "":
			var key *age.Key
			key, err = age.ParseKey([]byte(s.key))
			if err == nil {
				data, err = key.Encrypt(data)
			}
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	machine := filepath.Join(settings, "adfile")
	for name, p := range s.profiles {
		data, err := yamlv4.Dump(p.file)
		if err == nil && p.passphrase != "" {
			data, err = age.Encrypt(data, p.passphrase)
		}
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(machine, "profiles", name)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "settings.yaml"), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if s.tunnelKey != "" {
		if err := os.MkdirAll(machine, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(machine, tunnelKeyFile), []byte(s.tunnelKey+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if s.pairings != "" || len(s.grants) > 0 {
		projects := make(map[string]string, len(s.grants))
		for project, grants := range s.grants {
			if !filepath.IsAbs(project) {
				project = filepath.Join(dir, project)
			}
			projects[project] = grants
		}
		writeGrantsFile(t, filepath.Join(machine, pairingsFile), s.pairings, projects)
	}
	keyPath := filepath.Join(filepath.Dir(path), "key.txt")
	if s.key != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(keyPath, []byte(s.key), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var stdout, stderr bytes.Buffer
	config := &config{
		google: &google.Platform{
			Endpoint:      api.URL,
			TokenEndpoint: api.URL + "/token",
			AuthEndpoint:  api.URL + "/auth",
		},
		reddit: &reddit.Platform{
			Endpoint:      api.URL + "/reddit",
			TokenEndpoint: api.URL + "/reddit/token",
			AuthEndpoint:  api.URL + "/reddit/auth",
		},
		openai: &openai.Platform{
			Endpoint: api.URL + "/openai",
		},
		meta: &meta.Platform{
			Endpoint: api.URL + "/meta",
		},
		stdin:  s.stdin,
		stdout: &stdout,
		stderr: &stderr,
		open: func(page string) error {
			return signIn(t, page)
		},
		// It is twenty past ten of UTC, in the morning, and the person
		// is an hour ahead of it.
		now: func() time.Time {
			return time.Date(2026, time.December, 2, 10, 20, 0, 0, time.UTC)
		},
		zone: time.FixedZone("CET", 3600),
	}
	if s.stdout != nil {
		config.stdout = io.MultiWriter(&stdout, s.stdout)
	}
	if !s.noTerminal {
		config.term = &fakeTerminal{
			t:       t,
			out:     &stderr,
			answers: s.answers,
		}
	}
	r, cmd := app(config)
	r.Stdout = &stdout
	r.Stderr = &stderr

	ctx := s.ctx
	if ctx == nil {
		ctx = t.Context()
	}
	exit := r.Run(ctx, cmd, "ad", s.args)

	if term, ok := config.term.(*fakeTerminal); ok && len(term.answers) > 0 {
		t.Errorf("answers nobody asked for: %q", term.answers)
	}
	transcript := strings.ReplaceAll(stderr.String(), path, "<config>")
	transcript = strings.ReplaceAll(transcript, keyPath, "<key>")
	transcript = strings.ReplaceAll(transcript, filepath.Dir(path), "<profile>")
	transcript = strings.ReplaceAll(transcript, machine, "<machine>")
	transcript = signInURL.ReplaceAllString(transcript, "  <url>")
	files := make(map[string]string)
	err := filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		name, err := filepath.Rel(dir, path)
		files[filepath.ToSlash(name)] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return outcome{
		exit:   exit,
		stdout: stdout.String(),
		stderr: transcript,
		path:   path,
		files:  files,

		machine: machine,

		mutations: fake.mutations,
		reports:   fake.reports,
	}
}

// newKeyFile returns what a new age key file has.
func newKeyFile(t *testing.T) string {
	identity, err := filippoage.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	return "# a key of the test's\n" + identity.String() + "\n"
}

var signInURL = regexp.MustCompile(`(?m)^  http://\S+/auth\?\S+$`)

// signIn is the user granting access on the page: it checks what the page
// was asked for and sends the browser back with a code.
func signIn(t *testing.T, page string) error {
	u, err := url.Parse(page)
	if err != nil {
		return err
	}
	q := u.Query()
	// On Reddit's page the person allows access and is sent to the
	// application's redirect URL, from where they copy the code.
	if u.Path == "/reddit/auth" {
		for name, exp := range map[string]string{
			"client_id":     "app",
			"response_type": "code",
			"scope":         "adsread,adsedit",
			"duration":      "permanent",
			"redirect_uri":  "https://example.com/callback",
		} {
			if act := q.Get(name); act != exp {
				t.Errorf("sign-in parameter %s: %q; want %q", name, act, exp)
			}
		}
		if q.Get("state") == "" {
			t.Errorf("sign-in without a state")
		}
		return nil
	}
	for name, exp := range map[string]string{
		"client_id":             "client",
		"response_type":         "code",
		"scope":                 "https://www.googleapis.com/auth/adwords",
		"code_challenge_method": "S256",
		"access_type":           "offline",
	} {
		if act := q.Get(name); act != exp {
			t.Errorf("sign-in parameter %s: %q; want %q", name, act, exp)
		}
	}
	if q.Get("code_challenge") == "" {
		t.Errorf("sign-in without a code challenge")
	}
	back := q.Get("redirect_uri") + "/?" + url.Values{
		"code":  {"auth-code"},
		"state": {q.Get("state")},
	}.Encode()
	resp, err := http.Get(back)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, err = io.Copy(io.Discard, resp.Body)
	return err
}

// fakeTerminal is a person who types the answers in order. What they type
// is written after the question as a terminal shows it: a line as it is, a
// secret not at all.
type fakeTerminal struct {
	t       *testing.T
	out     io.Writer
	answers []string
}

func (f *fakeTerminal) ReadLine(_ context.Context, prompt string) (string, error) {
	answer, err := f.answer(prompt)
	fmt.Fprintln(f.out, answer)
	return answer, err
}

func (f *fakeTerminal) ReadSecret(_ context.Context, prompt string) (string, error) {
	answer, err := f.answer(prompt)
	fmt.Fprintln(f.out)
	return answer, err
}

func (f *fakeTerminal) answer(prompt string) (string, error) {
	fmt.Fprint(f.out, prompt)
	if len(f.answers) == 0 {
		f.t.Errorf("unexpected question: %q", prompt)
		return "", io.EOF
	}
	answer := f.answers[0]
	f.answers = f.answers[1:]
	return answer, nil
}

// fakeAPI is Google: the token endpoint, the accounts in accessible.json of
// dir, and a search over the rows in dir. The file a query reads is named
// after the resource it selects from and the customer it is run in,
// "customer.1112223333.json", or after the resource alone; one that ends in
// ".error.json" is the refusal the query gets.
//
// It gives every row the resource names the API gives it, made of the ids
// in the row, and keeps the requests to change something, which it accepts
// unless told to refuse them.
type fakeAPI struct {
	t   *testing.T
	dir string

	refuse    bool
	mutations []string

	// made is how many objects the fake Reddit has made.
	made int

	// reports is the reports that were asked for, each as the platform,
	// the account and what was asked. They are asked for at once, so mu
	// guards them.
	mu      sync.Mutex
	reports []string
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/token" {
		f.serveToken(w, r)
		return
	}
	if path, ok := strings.CutPrefix(r.URL.Path, "/reddit/"); ok {
		f.serveReddit(w, r, path)
		return
	}
	if path, ok := strings.CutPrefix(r.URL.Path, "/openai/"); ok {
		f.serveOpenAI(w, r, path)
		return
	}
	if path, ok := strings.CutPrefix(r.URL.Path, "/meta/"); ok {
		f.serveMeta(w, r, path)
		return
	}
	// An image is served to anyone who has its URL, as Google serves it.
	if image, ok := strings.CutPrefix(r.URL.Path, "/images/"); ok {
		data, err := os.ReadFile(filepath.Join(f.dir, "images", image))
		if err != nil {
			f.t.Errorf("unexpected image: %s", image)
			http.NotFound(w, r)
			return
		}
		w.Write(data)
		return
	}
	if act, exp := r.Header.Get("Authorization"), "Bearer access"; act != exp {
		f.t.Errorf("header Authorization: %q; want %q", act, exp)
	}
	if r.URL.Path == "/v26/customers:listAccessibleCustomers" {
		accessible, err := os.ReadFile(f.dir + "/accessible.json")
		if err != nil {
			f.t.Error(err)
		}
		w.Write(accessible)
		return
	}
	customer, ok := strings.CutPrefix(r.URL.Path, "/v26/customers/")
	if customer, mutate := strings.CutSuffix(customer, "/googleAds:mutate"); mutate {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			f.t.Error(err)
		}
		if act, exp := customer, "1234567890"; act != exp {
			f.t.Errorf("customer changed: %q; want %q", act, exp)
		}
		f.mutations = append(f.mutations, string(data))
		if f.refuse {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error": {"message": "The request is not valid."}}`)
			return
		}
		json.NewEncoder(w).Encode(mutated(f.t, customer, data))
		return
	}
	customer, ok2 := strings.CutSuffix(customer, "/googleAds:search")
	if !ok || !ok2 {
		f.t.Errorf("unexpected path: %q", r.URL.Path)
	}
	var body struct {
		Query string `json:"query"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		f.t.Error(err)
	}
	_, from, _ := strings.Cut(body.Query, " FROM ")
	resource, _, _ := strings.Cut(from, " ")
	// A report is a query that asks for numbers: it is kept, from where
	// it says what it is of, and answered from a file of its own.
	if strings.Contains(body.Query, " metrics.") {
		f.mu.Lock()
		f.reports = append(f.reports, "google "+customer+" FROM "+from)
		f.mu.Unlock()
		resource = "stats_" + resource
		// One that asks for a day by its hours has a file of its own,
		// the same for whatever day.
		if strings.Contains(body.Query, " segments.hour ") {
			resource += "_hour"
		}
	}

	// The campaigns are those of one account, reached through its manager.
	if resource == "campaign" {
		if act, exp := customer, "1234567890"; act != exp {
			f.t.Errorf("customer: %q; want %q", act, exp)
		}
		if act, exp := r.Header.Get("login-customer-id"), "1112223333"; act != exp {
			f.t.Errorf("header login-customer-id: %q; want %q", act, exp)
		}
	}
	refusal, err := os.ReadFile(f.dir + "/" + resource + "." + customer + ".error.json")
	if err == nil {
		w.WriteHeader(http.StatusForbidden)
		w.Write(refusal)
		return
	}
	rows, err := os.ReadFile(f.dir + "/" + resource + "." + customer + ".json")
	if err != nil {
		rows, err = os.ReadFile(f.dir + "/" + resource + ".json")
	}
	if err != nil {
		f.t.Errorf("unexpected query of customer %s: %s", customer, body.Query)
		http.Error(w, `{"error": {"message": "no such rows"}}`, http.StatusBadRequest)
		return
	}
	var results []map[string]any
	if err := json.Unmarshal(rows, &results); err != nil {
		f.t.Errorf("%s: %v", resource, err)
	}
	name(customer, "http://"+r.Host, results)
	json.NewEncoder(w).Encode(map[string]any{
		"results": results,
	})
}

// mutated is the API's answer to a request to change something: nothing for
// one that is only checked, and otherwise an entry for each operation, with
// the name of what it created. An ad group gets the id 7000 and the
// operation's number, an ad 8000 and it, a campaign 6000, a budget 9000
// and a shared set 5000.
func mutated(t *testing.T, customer string, body []byte) map[string]any {
	var req struct {
		MutateOperations []map[string]struct {
			Create map[string]any `json:"create"`
		} `json:"mutateOperations"`
		ValidateOnly bool `json:"validateOnly"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		t.Error(err)
	}
	if req.ValidateOnly {
		return map[string]any{}
	}
	var (
		prefix    = "customers/" + customer + "/"
		responses = []any{}

		// groups is the id of each ad group the request creates, by the
		// name it has within the request.
		groups = make(map[string]string)
	)
	for i, op := range req.MutateOperations {
		response := map[string]any{}
		if create := op["campaignOperation"].Create; create != nil {
			response["campaignResult"] = map[string]any{
				"resourceName": fmt.Sprintf("%scampaigns/%d", prefix, 6000+i),
			}
		}
		if create := op["campaignBudgetOperation"].Create; create != nil {
			response["campaignBudgetResult"] = map[string]any{
				"resourceName": fmt.Sprintf("%scampaignBudgets/%d", prefix, 9000+i),
			}
		}
		if create := op["sharedSetOperation"].Create; create != nil {
			response["sharedSetResult"] = map[string]any{
				"resourceName": fmt.Sprintf("%ssharedSets/%d", prefix, 5000+i),
			}
		}
		if create := op["adGroupOperation"].Create; create != nil {
			id := fmt.Sprint(7000 + i)
			groups[fmt.Sprint(create["resourceName"])] = id
			response["adGroupResult"] = map[string]any{
				"resourceName": prefix + "adGroups/" + id,
			}
		}
		if create := op["adGroupAdOperation"].Create; create != nil {
			group := fmt.Sprint(create["adGroup"])
			if id, created := groups[group]; created {
				group = id
			} else {
				group = group[strings.LastIndexByte(group, '/')+1:]
			}
			response["adGroupAdResult"] = map[string]any{
				"resourceName": fmt.Sprintf("%sadGroupAds/%s~%d", prefix, group, 8000+i),
			}
		}
		responses = append(responses, response)
	}
	return map[string]any{
		"mutateOperationResponses": responses,
	}
}

// name gives rows the resource names the API gives them: of a campaign and
// its budget, an ad group, an ad and its place in the ad group, and of a
// criterion, which a row here has no id of and so gets its number among the
// rows.
//
// An image's URL, which a row has as a path, it makes one of the fake's
// own, at base.
func name(customer, base string, rows []map[string]any) {
	prefix := "customers/" + customer + "/"
	for i, row := range rows {
		if a, _ := row["asset"].(map[string]any); a != nil {
			image, _ := a["imageAsset"].(map[string]any)
			size, _ := image["fullSize"].(map[string]any)
			if path, _ := size["url"].(string); strings.HasPrefix(path, "/") {
				size["url"] = base + path
			}
		}
		var (
			campaign, _ = row["campaign"].(map[string]any)
			adGroup, _  = row["adGroup"].(map[string]any)
			campaignID  = fmt.Sprint(campaign["id"])
			adGroupID   = fmt.Sprint(adGroup["id"])
		)
		if campaign != nil {
			campaign["resourceName"] = prefix + "campaigns/" + campaignID
			campaign["campaignBudget"] = prefix + "campaignBudgets/" + campaignID + "00"
		}
		if adGroup != nil {
			adGroup["resourceName"] = prefix + "adGroups/" + adGroupID
		}
		if link, _ := row["adGroupAd"].(map[string]any); link != nil {
			ad, _ := link["ad"].(map[string]any)
			adID := fmt.Sprint(ad["id"])
			link["resourceName"] = prefix + "adGroupAds/" + adGroupID + "~" + adID
			ad["resourceName"] = prefix + "ads/" + adID
		}
		if c, _ := row["adGroupCriterion"].(map[string]any); c != nil {
			c["resourceName"] = fmt.Sprintf("%sadGroupCriteria/%s~%d", prefix, adGroupID, i+1)
		}
		asset, _ := row["asset"].(map[string]any)
		if link, _ := row["campaignAsset"].(map[string]any); link != nil {
			link["resourceName"] = fmt.Sprintf(
				"%scampaignAssets/%s~%v~%v",
				prefix, campaignID, asset["id"], link["fieldType"],
			)
		}
		if link, _ := row["adGroupAsset"].(map[string]any); link != nil {
			link["resourceName"] = fmt.Sprintf(
				"%sadGroupAssets/%s~%v~%v",
				prefix, adGroupID, asset["id"], link["fieldType"],
			)
		}
		if c, _ := row["campaignCriterion"].(map[string]any); c != nil {
			c["resourceName"] = fmt.Sprintf("%scampaignCriteria/%s~%d", prefix, campaignID, i+1)
		}
	}
}

// serveToken exchanges the code signIn hands out for a refresh token, and
// any refresh token but "revoked" for an access token.
func (f *fakeAPI) serveToken(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		f.t.Error(err)
	}
	form := r.PostForm
	if act, exp := form.Get("client_id"), "client"; act != exp {
		f.t.Errorf("token parameter client_id: %q; want %q", act, exp)
	}
	if form.Get("client_secret") == "" {
		f.t.Errorf("token request without a client secret")
	}
	switch grant := form.Get("grant_type"); grant {
	case "authorization_code":
		if act, exp := form.Get("code"), "auth-code"; act != exp {
			f.t.Errorf("token parameter code: %q; want %q", act, exp)
		}
		if form.Get("code_verifier") == "" {
			f.t.Errorf("token request without a code verifier")
		}
		fmt.Fprint(w, `{"access_token": "access", "expires_in": 3600,`+
			` "refresh_token": "signed-in-refresh-token"}`)
	case "refresh_token":
		if form.Get("refresh_token") == "revoked" {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error": "invalid_grant"}`)
			return
		}
		fmt.Fprint(w, `{"access_token": "access", "expires_in": 3600}`)
	default:
		f.t.Errorf("unexpected grant type: %q", grant)
	}
}
