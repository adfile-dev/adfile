package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"adfile.dev/adfile"
	"adfile.dev/adfile/internal/reddit"
	"adfile.dev/adfile/internal/yaml"
	"github.com/google/go-cmp/cmp"
)

func TestImportReddit(t *testing.T) {
	credentials := map[string]string{
		"ADFILE_REDDIT_CLIENT_SECRET": "app-secret",
		"ADFILE_REDDIT_REFRESH_TOKEN": "refresh-token",
	}
	// What import says it wrote names the file as the system writes a
	// path.
	var (
		accounts = "Reddit Ads accounts\n" +
			"  Main (a2_main), through Acme\n"
		notImported = "not imported: campaign \"Launch\", ad group \"Devs\": the models of the devices it targets\n" +
			"not imported: campaign \"Launch\", ad group \"Devs\": ad \"Demo video\", whose post is of type video\n"
		wrote = "Wrote " + filepath.Join("adfile.d", "reddit.yaml") + " and adfile.lock: 2 campaigns, 3 groups, 3 ads.\n" +
			"Wrote 1 asset under assets.\n"
	)
	for _, test := range []struct {
		name string
		scenario

		expStderr string
		expExit   int

		// written says that the files kept under testdata/reddit are
		// expected.
		written bool
	}{
		{
			name: "the only ad account is imported",
			scenario: scenario{
				args: []string{
					"--reddit.client-id", "app",
					"import", "reddit",
				},
				env:        credentials,
				noTerminal: true,
			},
			expStderr: accounts + notImported + wrote,
			written:   true,
		},
		{
			name: "an ad account by its id",
			scenario: scenario{
				args: []string{
					"--reddit.client-id", "app",
					"import", "reddit",
					"--ad-account-id", "a2_main",
					"--account", "main",
				},
				env:        credentials,
				noTerminal: true,
			},
			expStderr: notImported + wrote,
			written:   true,
		},
		{
			name: "no credentials",
			scenario: scenario{
				args: []string{
					"import", "reddit",
				},
				noTerminal: true,
			},
			expStderr: "no Reddit Ads credentials: run `ad connect`, or pass" +
				" --reddit.client-id and set ADFILE_REDDIT_CLIENT_SECRET" +
				" and ADFILE_REDDIT_REFRESH_TOKEN\n",
			expExit: 2,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			// An account is read into a project that is there.
			if test.written {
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
			if !test.written {
				if len(act.files) > 0 {
					t.Errorf("files were written: %v; want none", act.files)
				}
				return
			}
			// The configuration is kept under testdata as adfile.yaml.
			for name, kept := range map[string]string{
				"adfile.d/reddit.yaml": "adfile.yaml",
				"adfile.lock":          "adfile.lock",
			} {
				golden := filepath.Join(golden, "reddit", kept)
				if *update {
					if err := os.WriteFile(golden, []byte(act.files[name]), 0644); err != nil {
						t.Fatal(err)
					}
				}
				exp := readGolden(t, "reddit", kept)
				if act := act.files[name]; act != exp {
					t.Errorf(
						"%s: %s",
						name, cmp.Diff(exp, act),
					)
				}
			}
			// The image of a post is a file, as Reddit serves it.
			exp := readGolden(t, "reddit", "media/promo.png")
			if act := act.files["assets/promo.png"]; act != exp {
				t.Errorf("assets/promo.png: %q; want %q", act, exp)
			}
			// What import writes is read back and written again the same.
			schemas := map[string]adfile.PlatformSchema{
				reddit.Name: new(reddit.Platform).Schema(),
			}
			written := act.files["adfile.d/reddit.yaml"]
			config, err := yaml.Decode(strings.NewReader(written), schemas)
			if err != nil {
				t.Fatal(err)
			}
			var again bytes.Buffer
			if err := yaml.Encode(&again, config, schemas); err != nil {
				t.Fatal(err)
			}
			if act := again.String(); act != written {
				t.Errorf(
					"written again: %s",
					cmp.Diff(written, act),
				)
			}
		})
	}
}

// TestImportBeside holds what an import does where there is a
// configuration already: it writes a file of its own, takes no name
// another file has, and adds to the lock.
func TestImportBeside(t *testing.T) {
	var (
		config = readGolden(t, "reddit", "adfile.yaml")
		lock   = readGolden(t, "reddit", "adfile.lock")
		image  = readGolden(t, "reddit", "media/promo.png")
	)
	const (
		// other is a file of another platform that has every name the
		// account's objects would take, and otherLock what the lock has
		// of it.
		other = "accounts:\n" +
			"  main:\n" +
			"    google:\n" +
			"      customer_id: '1234567890'\n" +
			"assets:\n" +
			"  promo: {file: assets/other.png}\n" +
			"campaigns:\n" +
			"  launch:\n" +
			"    google:\n" +
			"      account: main\n" +
			"      type: search\n" +
			"      budget: 10/day\n" +
			"      bidding: {strategy: manual_cpc}\n" +
			"groups:\n" +
			"  devs:\n" +
			"    google: {}\n" +
			"ads:\n" +
			"  promo:\n" +
			"    url: https://example.com\n" +
			"    google:\n" +
			"      type: responsive_search_ad\n"
		otherLock = "google:\n" +
			"  launch: '1'\n"
		notImported = "not imported: campaign \"Launch\", ad group \"Devs\": the models of the devices it targets\n" +
			"not imported: campaign \"Launch\", ad group \"Devs\": ad \"Demo video\", whose post is of type video\n"
	)
	lockHeader, lockIDs, _ := strings.Cut(lock, "reddit:\n")
	for _, test := range []struct {
		name string
		scenario

		expStderr string
		expExit   int

		// expFiles is the files of the project that are looked at, by
		// name, as they are after the run.
		expFiles map[string]string
	}{
		{
			name: "names that another file has",
			scenario: scenario{
				args: []string{
					"--reddit.client-id", "app",
					"import", "reddit",
					"--ad-account-id", "a2_main",
					"--account", "main",
				},
				project: map[string]string{
					"adfile.d/google.yaml": other,
					"adfile.lock":          lockHeader + otherLock,
					"assets/other.png":     "other",
				},
			},
			expStderr: notImported +
				"account \"main\" is \"main-reddit\" here: " + filepath.Join("adfile.d", "google.yaml") + " has one of that name\n" +
				"asset \"promo\" is \"promo-reddit\" here: " + filepath.Join("adfile.d", "google.yaml") + " has one of that name\n" +
				"campaign \"launch\" is \"launch-reddit\" here: " + filepath.Join("adfile.d", "google.yaml") + " has one of that name\n" +
				"group \"devs\" is \"devs-reddit\" here: " + filepath.Join("adfile.d", "google.yaml") + " has one of that name\n" +
				"ad \"promo\" is \"promo-reddit\" here: " + filepath.Join("adfile.d", "google.yaml") + " has one of that name\n" +
				"Wrote " + filepath.Join("adfile.d", "reddit.yaml") + " and adfile.lock: 2 campaigns, 3 groups, 3 ads.\n" +
				"Wrote 1 asset under assets.\n",
			expFiles: map[string]string{
				"adfile.d/google.yaml": other,
				"adfile.d/reddit.yaml": strings.NewReplacer(
					"accounts:\n  main:", "accounts:\n  main-reddit:",
					"account: main\n", "account: main-reddit\n",
					"  promo:\n    file: assets/promo.png\n", "  promo-reddit:\n    file: assets/promo-reddit.png\n",
					"  launch:\n", "  launch-reddit:\n",
					"- use: devs\n", "- use: devs-reddit\n",
					"      - promo\n", "      - promo-reddit\n",
					"  devs:\n", "  devs-reddit:\n",
					"\n  promo:\n    url", "\n  promo-reddit:\n    url",
					"creative: promo\n", "creative: promo-reddit\n",
				).Replace(config),
				"adfile.lock": lockHeader + otherLock + "reddit:\n" + strings.NewReplacer(
					"@asset/promo@", "@asset/promo-reddit@",
					"launch", "launch-reddit",
					"/devs", "/devs-reddit",
					"/promo", "/promo-reddit",
				).Replace(lockIDs),
				"assets/other.png":        "other",
				"assets/promo-reddit.png": image,
			},
		},
		{
			name: "a file that is there is not replaced unasked",
			scenario: scenario{
				args: []string{
					"--reddit.client-id", "app",
					"import", "reddit",
					"--ad-account-id", "a2_main",
				},
				project: map[string]string{
					"adfile.d/reddit.yaml": "# Mine.\n",
				},
			},
			expStderr: filepath.Join("adfile.d", "reddit.yaml") + " exists: pass --overwrite to replace it," +
				" or --into to write another file beside it\n",
			expExit: 1,
			expFiles: map[string]string{
				"adfile.d/reddit.yaml": "# Mine.\n",
			},
		},
		{
			name: "a file that is replaced, and what the lock had of it",
			scenario: scenario{
				args: []string{
					"--reddit.client-id", "app",
					"import", "reddit",
					"--ad-account-id", "a2_main",
					"--account", "main",
					"--overwrite",
				},
				project: map[string]string{
					"adfile.yaml":          named + "# Nothing yet.\n",
					"adfile.d/reddit.yaml": strings.Replace(config, "  brand:\n    groups:", "  old:\n    groups:", 1),
					"adfile.lock": lockHeader + otherLock + "reddit:\n" + strings.NewReplacer(
						"  brand: c2\n", "  old: c2\n",
						"  brand/brand: g3\n", "  old/brand: g3\n",
						"e86ab11e4fb6", "000000000000",
					).Replace(lockIDs),
					"assets/promo.png": "old",
				},
			},
			expStderr: notImported +
				"Wrote " + filepath.Join("adfile.d", "reddit.yaml") + " and adfile.lock: 2 campaigns, 3 groups, 3 ads.\n" +
				"Wrote 1 asset under assets.\n",
			expFiles: map[string]string{
				"adfile.yaml":          named + "# Nothing yet.\n",
				"adfile.d/reddit.yaml": config,
				"adfile.lock":          lockHeader + otherLock + "reddit:\n" + lockIDs,
				"assets/promo.png":     image,
			},
		},
		{
			name: "another file by its name",
			scenario: scenario{
				args: []string{
					"--reddit.client-id", "app",
					"import", "reddit",
					"--ad-account-id", "a2_main",
					"--account", "main",
					"--into", "side",
				},
			},
			expStderr: notImported +
				"Wrote " + filepath.Join("adfile.d", "side.yaml") + " and adfile.lock: 2 campaigns, 3 groups, 3 ads.\n" +
				"Wrote 1 asset under assets.\n",
			expFiles: map[string]string{
				"adfile.d/side.yaml": config,
				"adfile.lock":        lock,
			},
		},
		{
			name: "a path where a file's name goes",
			scenario: scenario{
				args: []string{
					"import", "reddit",
					"--into", "../reddit",
				},
			},
			expStderr: "--into is a file's name and no path: \"../reddit\"\n",
			expExit:   2,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.scenario.env = map[string]string{
				"ADFILE_REDDIT_CLIENT_SECRET": "app-secret",
				"ADFILE_REDDIT_REFRESH_TOKEN": "refresh-token",
			}
			test.scenario.noTerminal = true
			// The project is there, whatever else it has.
			project := map[string]string{
				"adfile.yaml": named,
			}
			maps.Copy(project, test.scenario.project)
			test.scenario.project = project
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
			for name, exp := range test.expFiles {
				if act := act.files[name]; act != exp {
					t.Errorf(
						"%s: %s",
						name, cmp.Diff(exp, act),
					)
				}
			}
		})
	}
}

// TestPlanReddit holds that what an import of an account writes is, to a
// plan, what the account has, in whichever files it is.
func TestPlanReddit(t *testing.T) {
	var (
		config = readGolden(t, "reddit", "adfile.yaml")
		lock   = readGolden(t, "reddit", "adfile.lock")
		image  = readGolden(t, "reddit", "media/promo.png")
	)
	// groups is where the configuration is cut in two.
	objects, groups, _ := strings.Cut(config, "\ngroups:\n")
	objects += "\n"
	for _, test := range []struct {
		name string

		// files is the files of the configuration, by name.
		files map[string]string

		expStdout string
		expStderr string
		expExit   int
	}{
		{
			name: "one file",
			files: map[string]string{
				"adfile.yaml": config,
			},
			expStdout: "No changes: the accounts are as adfile.yaml says.\n",
		},
		{
			name: "a file of the directory",
			files: map[string]string{
				"adfile.d/reddit.yaml": config,
			},
			expStdout: "No changes: the accounts are as the configuration says.\n",
		},
		{
			name: "a configuration in two files",
			files: map[string]string{
				"adfile.yaml":          objects,
				"adfile.d/groups.yaml": "groups:\n" + groups,
				"adfile.d/notes.txt":   "This is no configuration.\n",
			},
			expStdout: "No changes: the accounts are as the configuration says.\n",
		},
		{
			name: "countries and languages from the defaults",
			files: map[string]string{
				"adfile.yaml": "defaults:\n  geo: [us, CA]\n  languages: [EN]\n",
				"adfile.d/reddit.yaml": strings.NewReplacer(
					"    geo:\n    - CA\n    - US\n    languages:\n    - en\n", "",
					"  brand:\n    groups:\n", "  brand:\n    geo: []\n    languages: []\n    groups:\n",
				).Replace(config),
			},
			expStdout: "No changes: the accounts are as the configuration says.\n",
		},
		{
			name: "a campaign's own countries, or none, over the defaults'",
			files: map[string]string{
				"adfile.yaml": "defaults:\n  geo: [GB]\n",
				"adfile.d/reddit.yaml": strings.Replace(config,
					"  brand:\n    groups:\n", "  brand:\n    geo: []\n    groups:\n", 1,
				),
			},
			expStdout: "No changes: the accounts are as the configuration says.\n",
		},
		{
			name: "a code that is no country's",
			files: map[string]string{
				"adfile.yaml":          "defaults:\n  geo:\n  - US\n  - UK\n",
				"adfile.d/reddit.yaml": config,
			},
			expStderr: "adfile.yaml: line 6: defaults.geo[1]: \"UK\" is not a country" +
				" code of ISO 3166-1: the United Kingdom is GB\n",
			expExit: 1,
		},
		{
			name: "a code that is no language's",
			files: map[string]string{
				"adfile.yaml":          "defaults:\n  languages: [english]\n",
				"adfile.d/reddit.yaml": config,
			},
			expStderr: "adfile.yaml: line 4: defaults.languages[0]: \"english\" is not a" +
				" language's alpha-2 of ISO 639\n",
			expExit: 1,
		},
		{
			name: "defaults in two files",
			files: map[string]string{
				"adfile.yaml":          "defaults:\n  geo: [GB]\n" + config,
				"adfile.d/more.yaml":   "defaults:\n  languages: [en]\n",
				"adfile.d/notes.txt":   "This is no configuration.\n",
				"adfile.d/zz-not.yml":  "This is no configuration either.\n",
				"adfile.d/later.yaml~": "Nor is this.\n",
			},
			expStderr: filepath.Join("adfile.d", "more.yaml") + ": defaults: adfile.yaml has them already\n",
			expExit:   1,
		},
		{
			name: "a name in two files",
			files: map[string]string{
				"adfile.yaml":          config,
				"adfile.d/groups.yaml": "groups:\n" + groups,
			},
			expStderr: filepath.Join("adfile.d", "groups.yaml") +
				": groups.brand: adfile.yaml has one of that name already\n",
			expExit: 1,
		},
		{
			name: "an error is of the file it is in",
			files: map[string]string{
				"adfile.yaml":          objects,
				"adfile.d/groups.yaml": "groups:\n" + strings.Replace(groups, "creative: promo\n", "creative: prom0\n", 1),
			},
			expStderr: filepath.Join("adfile.d", "groups.yaml") + ": ads.brand-promo.reddit: no asset \"prom0\"\n",
			expExit:   1,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			project := map[string]string{
				"adfile.lock":      lock,
				"assets/promo.png": image,
			}
			maps.Copy(project, test.files)
			// The project's file has its name first, whatever else
			// the case writes in it.
			project["adfile.yaml"] = named + project["adfile.yaml"]
			act := run(t, scenario{
				args: []string{
					"--reddit.client-id", "app",
					"plan",
				},
				env: map[string]string{
					"ADFILE_REDDIT_CLIENT_SECRET": "app-secret",
					"ADFILE_REDDIT_REFRESH_TOKEN": "refresh-token",
				},
				project:    project,
				noTerminal: true,
			})
			if act.exit != test.expExit {
				t.Errorf("exit: %d; want %d", act.exit, test.expExit)
			}
			if act.stderr != test.expStderr {
				t.Errorf("stderr: %q; want %q", act.stderr, test.expStderr)
			}
			if act.stdout != test.expStdout {
				t.Errorf("stdout: %q; want %q", act.stdout, test.expStdout)
			}
		})
	}
}

// TestApplyReddit holds what an apply makes of Reddit Ads: one request for
// each change, in the order of the plan, until one is refused.
func TestApplyReddit(t *testing.T) {
	var (
		config = named + readGolden(t, "reddit", "adfile.yaml")
		lock   = readGolden(t, "reddit", "adfile.lock")
		image  = readGolden(t, "reddit", "media/promo.png")
	)
	edited := strings.NewReplacer(
		"budget: 40/day", "budget: 55/day",
		"    - CA\n    - US\n", "    - CA\n    - GB\n    - US\n",
		"      - message queue\n", "      - message queue\n      - job queue\n",
		"amount: 1.8", "amount: 2.05",
		"      expand_targeting: false\n", "      placements:\n      - feed\n      expand_targeting: false\n",
		"        min_version: '17'\n", "        min_version: '18'\n",
		"url: https://example.com/pricing\n", "url: https://example.com/pricing-2\n",
		"headline: Ship faster with a queue you do not run", "headline: Ship faster",
		"      campaign: launch\n", "      campaign: launch-2\n",
		"      name: Promo\n      paused: true\n", "      name: Promo\n      paused: false\n",
		"    - use: brand\n      ads:\n      - brand-promo\n", "    - use: brand\n      ads:\n      - ship-faster\n",
	).Replace(config)
	if edited == config {
		t.Fatal("the configuration was not edited")
	}
	// The plans are long, and kept under testdata/reddit.
	const (
		plan       = "golden:../reddit/apply.txt"
		notApplied = "\n" +
			"Not applied by this version of adfile:\n" +
			"  ad launch/devs/ship-faster: headline (of the ad's post, which is" +
			" not changed)\n"
		left = "\n" +
			"1 object taken out of the configuration will be removed for good," +
			" with what is under it. This cannot be undone: to stop one and" +
			" keep it, leave it in the configuration with `paused: true`.\n" +
			"\n"
	)
	for _, test := range []struct {
		name string
		scenario

		expStdout string
		expStderr string
		expExit   int

		// config is the configuration, where it is not the edited one.
		config string

		// expRequests is the changes the API was asked for, one a line
		// and in order: what each is of, and what it sets. expLock is
		// the lock afterwards, where it is looked at.
		expRequests string
		expLock     string
	}{
		{
			name: "the changes are made one at a time",
			scenario: scenario{
				args: []string{
					"--reddit.client-id", "app",
					"apply", "--yes",
				},
			},
			expStdout: plan,
			expStderr: notApplied + left +
				"Checking account \"main\" on Reddit Ads... ok\n" +
				"Applying to account \"main\" on Reddit Ads... ok\n" +
				"Applied 5 changes. `ad plan` shows what is left.\n",
			expRequests: "golden:../reddit/apply-requests.txt",
			expLock:     "golden:../reddit/apply.lock",
		},
		{
			name: "a campaign is made, with an ad group and its ads",
			scenario: scenario{
				args: []string{
					"--reddit.client-id", "app",
					"apply", "--yes",
				},
			},
			config: strings.Replace(config, "campaigns:\n", "campaigns:\n"+
				"  aaa-new:\n"+
				"    geo: [US, GB]\n"+
				"    languages: [en]\n"+
				"    groups:\n"+
				"    - use: devs\n"+
				"      ads: [ship-faster, promo]\n"+
				"    - use: ops\n"+
				"    reddit:\n"+
				"      account: main\n"+
				"      name: New\n"+
				"      objective: clicks\n"+
				"      spend_cap: 100\n"+
				"      paused: false\n"+
				"\n", 1),
			expStdout:   "golden:../reddit/apply-create.txt",
			expStderr:   "golden:../reddit/apply-create-stderr.txt",
			expRequests: "golden:../reddit/apply-create-requests.txt",
			expLock:     "golden:../reddit/apply-create.lock",
		},
		{
			name: "a change that is refused stops the rest",
			scenario: scenario{
				args: []string{
					"--reddit.client-id", "app",
					"apply", "--yes",
				},
				refuseMutations: true,
			},
			expStdout: plan,
			expStderr: notApplied + left +
				"Checking account \"main\" on Reddit Ads... ok\n" +
				"Applying to account \"main\" on Reddit Ads... failed\n" +
				"reddit ads: create ad: Invalid request.: click_url: must be a URL;" +
				" its post t3_new1 was made, and is left on Reddit" +
				" (ad brand/brand/ship-faster; 0 of 5 changes were made before it," +
				" and the account keeps them)\n",
			expExit:     1,
			expRequests: "golden:../reddit/apply-refused-requests.txt",
			expLock:     "golden:../reddit/adfile.lock",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.scenario.env = map[string]string{
				"ADFILE_REDDIT_CLIENT_SECRET": "app-secret",
				"ADFILE_REDDIT_REFRESH_TOKEN": "refresh-token",
			}
			test.scenario.noTerminal = true
			test.scenario.project = map[string]string{
				"adfile.yaml":      edited,
				"adfile.lock":      lock,
				"assets/promo.png": image,
			}
			if test.config != "" {
				test.scenario.project["adfile.yaml"] = test.config
			}
			act := run(t, test.scenario)
			if test.expLock != "" {
				act := act.files["adfile.lock"]
				if exp := expected(t, test.expLock, act); act != exp {
					t.Errorf(
						"lock: %s",
						cmp.Diff(exp, act),
					)
				}
			}
			if act.exit != test.expExit {
				t.Errorf("exit: %d; want %d", act.exit, test.expExit)
			}
			if exp := expected(t, test.expStderr, act.stderr); act.stderr != exp {
				t.Errorf(
					"stderr: %s",
					cmp.Diff(exp, act.stderr),
				)
			}
			if exp := expected(t, test.expStdout, act.stdout); act.stdout != exp {
				t.Errorf(
					"stdout: %s",
					cmp.Diff(exp, act.stdout),
				)
			}
			var requests strings.Builder
			for _, m := range act.mutations {
				requests.WriteString(m)
				requests.WriteString("\n")
			}
			if act, exp := requests.String(), expected(t, test.expRequests, requests.String()); act != exp {
				t.Errorf(
					"requests: %s",
					cmp.Diff(exp, act),
				)
			}
		})
	}
}

func TestSchemaReddit(t *testing.T) {
	schema := new(reddit.Platform).Schema()
	if err := schema.Check(); err != nil {
		t.Error(err)
	}
}

// serveReddit is the fake Reddit: its token endpoint and its Ads API, which
// answers a request with the file under testdata/reddit named after the
// request's path, with underscores for slashes. A page other than the
// first is the file with the page's token after its name.
func (f *fakeAPI) serveReddit(w http.ResponseWriter, r *http.Request, path string) {
	if act := r.Header.Get("User-Agent"); !strings.Contains(act, "adfile") {
		f.t.Errorf("header User-Agent: %q; want one that names adfile", act)
	}
	dir := filepath.Join(golden, "reddit")
	if file, ok := strings.CutPrefix(path, "media/"); ok {
		data, err := os.ReadFile(filepath.Join(dir, "media", file))
		if err != nil {
			f.t.Errorf("unexpected media: %s", file)
			http.NotFound(w, r)
			return
		}
		w.Write(data)
		return
	}
	if path == "token" {
		f.serveRedditToken(w, r)
		return
	}
	if act, exp := r.Header.Get("Authorization"), "Bearer reddit-access"; act != exp {
		f.t.Errorf("header Authorization: %q; want %q", act, exp)
	}
	resource, ok := strings.CutPrefix(path, "api/v3/")
	if ok && r.Method == http.MethodPatch {
		// A change is kept as what it is of and what it sets. One of an
		// ad is refused where the fake is to refuse: after those of the
		// campaigns and the ad groups, which come before it.
		data, err := io.ReadAll(r.Body)
		if err != nil {
			f.t.Error(err)
		}
		if f.refuse && strings.HasPrefix(resource, "ads/") {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error": {"code": 400, "message": "Invalid request.",`+
				` "fields": [{"field": "click_url", "message": "must be a URL"}]}}`)
			return
		}
		f.mutations = append(f.mutations, resource+" "+string(data))
		fmt.Fprint(w, `{"data": {}}`)
		return
	}
	if ok && r.Method == http.MethodPost {
		// What is made is kept as what it is and what it is made of,
		// and is given an id of its kind and its turn. A post is made
		// by a job, which is done at once here.
		data, err := io.ReadAll(r.Body)
		if err != nil {
			f.t.Error(err)
		}
		// A report is asked for by a request that makes nothing: it is
		// kept, and answered from the file of what its rows are of.
		if resource == "ad_accounts/a2_main/reports" {
			var body struct {
				Data struct {
					Breakdowns []string `json:"breakdowns"`
				} `json:"data"`
			}
			if err := json.Unmarshal(data, &body); err != nil {
				f.t.Error(err)
			}
			f.mu.Lock()
			f.reports = append(f.reports, "reddit a2_main "+string(data))
			f.mu.Unlock()
			of := []string{"campaign", "group", "ad"}[min(len(body.Data.Breakdowns), 3)-1]
			report, err := os.ReadFile(filepath.Join(dir, "reports_"+of+".json"))
			if err != nil {
				f.t.Errorf("unexpected report: %s", data)
				http.NotFound(w, r)
				return
			}
			w.Write(report)
			return
		}
		var kind string
		switch resource {
		case "ad_accounts/a2_main/campaigns":
			kind = "campaign"
		case "ad_accounts/a2_main/ad_groups":
			kind = "group"
		case "ad_accounts/a2_main/ads":
			kind = "ad"
		case "profiles/t2_acme/structured_posts/jobs":
			kind = "post"
		default:
			f.t.Errorf("unexpected request: %s %s", r.Method, r.URL)
			http.NotFound(w, r)
			return
		}
		if f.refuse && kind == "ad" {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error": {"code": 400, "message": "Invalid request.",`+
				` "fields": [{"field": "click_url", "message": "must be a URL"}]}}`)
			return
		}
		// An address of the fake itself is kept as {base}, as the files
		// have it.
		body := strings.ReplaceAll(string(data), "http://"+r.Host+"/reddit", "{base}")
		f.mutations = append(f.mutations, "POST "+resource+" "+body)
		f.made++
		w.WriteHeader(http.StatusCreated)
		if kind == "post" {
			fmt.Fprintf(w, `{"data": {"id": "job%d", "status": "SUCCESS", "post_id": "t3_new%d", "error_message": null}}`, f.made, f.made)
			return
		}
		fmt.Fprintf(w, `{"data": {"id": "new-%s-%d"}}`, kind, f.made)
		return
	}
	if !ok || r.Method != http.MethodGet {
		f.t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		http.NotFound(w, r)
		return
	}
	name := strings.ReplaceAll(resource, "/", "_")
	if token := r.URL.Query().Get("page.token"); token != "" {
		name += "." + token
	}
	data, err := os.ReadFile(filepath.Join(dir, name+".json"))
	if err != nil {
		f.t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"error": {"code": 404, "message": "Not found."}}`)
		return
	}
	// A URL of the fake itself is written in the files as {base}.
	base := "http://" + r.Host + "/reddit"
	w.Write(bytes.ReplaceAll(data, []byte("{base}"), []byte(base)))
}

func (f *fakeAPI) serveRedditToken(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		f.t.Error(err)
	}
	// The application is the user of the request, and its secret the
	// password.
	id, secret, _ := r.BasicAuth()
	if id != "app" || secret == "" {
		f.t.Errorf("token request as %q with secret %q; want the application", id, secret)
	}
	form := r.PostForm
	switch grant := form.Get("grant_type"); grant {
	case "authorization_code":
		if act, exp := form.Get("code"), "reddit-code"; act != exp {
			f.t.Errorf("token parameter code: %q; want %q", act, exp)
		}
		if act, exp := form.Get("redirect_uri"), "https://example.com/callback"; act != exp {
			f.t.Errorf("token parameter redirect_uri: %q; want %q", act, exp)
		}
		fmt.Fprint(w, `{"access_token": "reddit-access", "expires_in": 3600,`+
			` "refresh_token": "signed-in-refresh-token"}`)
	case "refresh_token":
		if form.Get("refresh_token") == "revoked" {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error": "invalid_grant"}`)
			return
		}
		fmt.Fprint(w, `{"access_token": "reddit-access", "expires_in": 3600}`)
	default:
		f.t.Errorf("unexpected grant type: %q", grant)
	}
}
