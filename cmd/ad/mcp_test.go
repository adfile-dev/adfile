package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

// TestMCP holds what the tools give an agent: what a person's commands
// print, and the files of the configuration and no other.
func TestMCP(t *testing.T) {
	var (
		config = named + readGolden(t, "shared", "adfile.yaml")
		lock   = readGolden(t, "shared", "adfile.lock")
	)
	credentials := map[string]string{
		"ADFILE_GOOGLE_CLIENT_SECRET": "client-secret",
		"ADFILE_GOOGLE_REFRESH_TOKEN": "refresh-token",
	}
	// more is a file of the drop-in directory, for the edits.
	const more = "accounts:\n" +
		"  other:\n" +
		"    google:\n" +
		"      customer_id: \"5550001111\"\n" +
		"  third:\n" +
		"    google:\n" +
		"      customer_id: \"5550002222\"\n" +
		"  last:\n" +
		"    google:\n" +
		"      customer_id: \"5550003333\"\n"
	for _, test := range []struct {
		name string

		// project is the files adfile runs among, and env its
		// environment.
		project map[string]string
		env     map[string]string

		// tool is the tool that is called and arguments what with, as
		// JSON.
		tool      string
		arguments string

		// exp is the result's texts, each "golden:<file>" for a file
		// under testdata/shared or "plan-id:<file>" for the line that
		// gives the id of the plan in one, and expError that it is a
		// failure.
		exp      []string
		expError bool

		// expFiles is the files that are there afterwards other than
		// those that were, by name, and expEdited what some of those
		// that were say afterwards.
		expFiles  map[string]string
		expEdited map[string]string
	}{
		{
			name: "list the files",
			project: map[string]string{
				"adfile.yaml":        config,
				"adfile.lock":        lock,
				"adfile.d/more.yaml": "",
				"adfile.d/notes.txt": "",
			},
			tool:      "list_files",
			arguments: `{}`,
			exp: []string{
				"adfile.yaml\nadfile.d/more.yaml\nadfile.lock\n",
			},
		},
		{
			name: "list the files of a project that says nothing yet",
			project: map[string]string{
				"adfile.yaml": named,
			},
			tool:      "list_files",
			arguments: `{}`,
			exp: []string{
				"adfile.yaml\n",
			},
		},
		{
			// Every project of the tests has two files in its assets
			// directory that are images by their names alone.
			name: "list the assets",
			project: map[string]string{
				"adfile.yaml": named +
					"assets:\n" +
					"  card:\n" +
					"    file: assets/card.png\n" +
					"    url: https://example.com/card.png\n",
				"assets/card.png":       pngImage,
				"assets/new/extra.webp": webpAlpha,
				"assets/notes.txt":      "notes",
				"assets/.hidden":        pngImage,
			},
			tool:      "list_assets",
			arguments: `{}`,
			exp: []string{
				`{"file":"assets/card.png","name":"card","url":"https://example.com/card.png","format":"png","width":3,"height":2,"bytes":78}` + "\n" +
					`{"file":"assets/hero.png","bytes":64}` + "\n" +
					`{"file":"assets/logo.jpg","bytes":58}` + "\n" +
					`{"file":"assets/new/extra.webp","format":"webp","width":300,"height":200,"bytes":30}` + "\n" +
					`{"file":"assets/notes.txt","bytes":5}` + "\n",
			},
		},
		{
			name: "list the assets of a project that has none",
			project: map[string]string{
				"adfile.yaml": named,
			},
			tool:      "list_assets",
			arguments: `{}`,
			exp: []string{
				"There are no assets: the configuration names none, and" +
					" no file is in the assets directory.",
			},
		},
		{
			name: "read a file",
			project: map[string]string{
				"adfile.yaml": config,
				"adfile.lock": lock,
			},
			tool:      "read_file",
			arguments: `{"name":"adfile.lock"}`,
			exp: []string{
				lock,
			},
		},
		{
			name: "a file that is not the configuration's is not read",
			project: map[string]string{
				"adfile.yaml": config,
				"secret.txt":  "secret",
			},
			tool:      "read_file",
			arguments: `{"name":"secret.txt"}`,
			exp: []string{
				`"secret.txt" is not a file of the configuration: there are adfile.yaml, adfile.d/<name>.yaml and adfile.lock`,
			},
			expError: true,
		},
		{
			name: "nor one above the directory",
			project: map[string]string{
				"adfile.yaml": config,
			},
			tool:      "read_file",
			arguments: `{"name":"adfile.d/../../adfile.yaml"}`,
			exp: []string{
				`"adfile.d/../../adfile.yaml" is not a file of the configuration: there are adfile.yaml, adfile.d/<name>.yaml and adfile.lock`,
			},
			expError: true,
		},
		{
			name: "an argument the tool has not",
			project: map[string]string{
				"adfile.yaml": config,
			},
			tool:      "read_file",
			arguments: `{"name":"adfile.yaml","lines":3}`,
			exp: []string{
				`validating "arguments": validating root: unexpected additional properties ["lines"]`,
			},
			expError: true,
		},
		{
			name: "write a new file",
			project: map[string]string{
				"adfile.yaml": config,
				"adfile.lock": lock,
			},
			tool:      "write_file",
			arguments: `{"name":"adfile.d/more.yaml","content":"accounts:\n  other:\n    google:\n      customer_id: \"5550001111\"\n"}`,
			exp: []string{
				"Wrote adfile.d/more.yaml. The configuration is valid.",
			},
			expFiles: map[string]string{
				"adfile.d/more.yaml": "accounts:\n  other:\n    google:\n      customer_id: \"5550001111\"\n",
			},
		},
		{
			name: "write a file that does not read",
			project: map[string]string{
				"adfile.yaml": config,
				"adfile.lock": lock,
			},
			tool:      "write_file",
			arguments: `{"name":"adfile.d/more.yaml","content":"campains: {}\n"}`,
			exp: []string{
				"Wrote adfile.d/more.yaml, but the configuration is not valid now:",
				filepath.Join("adfile.d", "more.yaml") + ": line 1: campains: unknown section",
			},
			expError: true,
			expFiles: map[string]string{
				"adfile.d/more.yaml": "campains: {}\n",
			},
		},
		{
			name: "the lock is not written",
			project: map[string]string{
				"adfile.yaml": config,
				"adfile.lock": lock,
			},
			tool:      "write_file",
			arguments: `{"name":"adfile.lock","content":""}`,
			exp: []string{
				"adfile.lock is not written by hand: it has the ids ad keeps",
			},
			expError: true,
		},
		{
			// The lines of each edit are said as they were and as they
			// are, and lines taken out whole leave none.
			name: "edit a file in two places",
			project: map[string]string{
				"adfile.yaml":        config,
				"adfile.lock":        lock,
				"adfile.d/more.yaml": more,
			},
			tool: "edit_file",
			arguments: `{"name":"adfile.d/more.yaml","edits":[` +
				`{"old_text":"5550001111","new_text":"5550009999"},` +
				`{"old_text":"  third:\n    google:\n      customer_id: \"5550002222\"\n","new_text":""}]}`,
			exp: []string{
				"@@ line 4 @@\n" +
					"-      customer_id: \"5550001111\"\n" +
					"+      customer_id: \"5550009999\"\n" +
					"@@ line 5 @@\n" +
					"-  third:\n" +
					"-    google:\n" +
					"-      customer_id: \"5550002222\"\n",
				"Edited adfile.d/more.yaml. The configuration is valid.",
			},
			expEdited: map[string]string{
				"adfile.d/more.yaml": "accounts:\n" +
					"  other:\n" +
					"    google:\n" +
					"      customer_id: \"5550009999\"\n" +
					"  last:\n" +
					"    google:\n" +
					"      customer_id: \"5550003333\"\n",
			},
		},
		{
			name: "an edit that leaves the configuration wrong is made, and said",
			project: map[string]string{
				"adfile.yaml":        config,
				"adfile.lock":        lock,
				"adfile.d/more.yaml": more,
			},
			tool:      "edit_file",
			arguments: `{"name":"adfile.d/more.yaml","edits":[{"old_text":"customer_id: \"5550002222\"","new_text":"customer: \"5550002222\""}]}`,
			exp: []string{
				"@@ line 7 @@\n" +
					"-      customer_id: \"5550002222\"\n" +
					"+      customer: \"5550002222\"\n",
				"Edited adfile.d/more.yaml, but the configuration is not valid now:",
				filepath.Join("adfile.d", "more.yaml") + ": line 7: accounts.third.google.customer: unknown field",
			},
			expError: true,
			expEdited: map[string]string{
				"adfile.d/more.yaml": strings.Replace(more, "customer_id: \"5550002222\"", "customer: \"5550002222\"", 1),
			},
		},
		{
			// The first edit could be made, and is not: none is where
			// one cannot.
			name: "a text that is there several times is not replaced",
			project: map[string]string{
				"adfile.yaml":        config,
				"adfile.lock":        lock,
				"adfile.d/more.yaml": more,
			},
			tool: "edit_file",
			arguments: `{"name":"adfile.d/more.yaml","edits":[` +
				`{"old_text":"5550001111","new_text":"5550009999"},` +
				`{"old_text":"    google:\n","new_text":"    reddit:\n"}]}`,
			exp: []string{
				"edit 2 of 2: old_text occurs 3 times in the file, and must occur once:" +
					" include more of the lines around it. Nothing was changed",
			},
			expError: true,
			expEdited: map[string]string{
				"adfile.d/more.yaml": more,
			},
		},
		{
			name: "a text written with other indentation is not replaced",
			project: map[string]string{
				"adfile.yaml":        config,
				"adfile.lock":        lock,
				"adfile.d/more.yaml": more,
			},
			tool:      "edit_file",
			arguments: `{"name":"adfile.d/more.yaml","edits":[{"old_text":"third:\n  google:\n","new_text":"fourth:\n  google:\n"}]}`,
			exp: []string{
				"edit 1 of 1: old_text is not in the file as it is written. Its first line is like" +
					" line 5, which is \"  third:\": the text must match exactly, with the" +
					" indentation and the lines after. Nothing was changed",
			},
			expError: true,
			expEdited: map[string]string{
				"adfile.d/more.yaml": more,
			},
		},
		{
			name: "a text that is not there is not replaced",
			project: map[string]string{
				"adfile.yaml":        config,
				"adfile.lock":        lock,
				"adfile.d/more.yaml": more,
			},
			tool:      "edit_file",
			arguments: `{"name":"adfile.d/more.yaml","edits":[{"old_text":"budget: 100/day","new_text":"budget: 120/day"}]}`,
			exp: []string{
				"edit 1 of 1: old_text is not in the file. Nothing was changed",
			},
			expError: true,
			expEdited: map[string]string{
				"adfile.d/more.yaml": more,
			},
		},
		{
			name: "a file there is not is not edited",
			project: map[string]string{
				"adfile.yaml": config,
				"adfile.lock": lock,
			},
			tool:      "edit_file",
			arguments: `{"name":"adfile.d/more.yaml","edits":[{"old_text":"a","new_text":"b"}]}`,
			exp: []string{
				"there is no adfile.d/more.yaml to edit: write_file makes a file",
			},
			expError: true,
		},
		{
			name: "the lock is not edited",
			project: map[string]string{
				"adfile.yaml": config,
				"adfile.lock": lock,
			},
			tool:      "edit_file",
			arguments: `{"name":"adfile.lock","edits":[{"old_text":"a","new_text":"b"}]}`,
			exp: []string{
				"adfile.lock is not written by hand: it has the ids ad keeps",
			},
			expError: true,
		},
		{
			// The directory is named and not where it is, and an agent
			// on this machine that nobody allowed may not apply.
			name: "the project",
			project: map[string]string{
				"adfile.yaml":        config,
				"adfile.lock":        lock,
				"adfile.d/more.yaml": more,
			},
			tool:      "list_projects",
			arguments: `{}`,
			exp: []string{
				`{"projects":[{"project":"ads","profile":"default","accounts":[` +
					`{"name":"last","platforms":["google"]},` +
					`{"name":"main","platforms":["google"]},` +
					`{"name":"other","platforms":["google"]},` +
					`{"name":"third","platforms":["google"]}],` +
					`"revisions":false,"apply":false}]}` + "\n",
			},
		},
		{
			// The name is the file's, whatever the directory is called.
			name: "a project that says nothing yet",
			project: map[string]string{
				"adfile.yaml": "name: acme\n",
			},
			tool:      "list_projects",
			arguments: `{}`,
			exp: []string{
				`{"projects":[{"project":"acme","profile":"default","accounts":[],"revisions":false,"apply":false}]}` + "\n",
			},
		},
		{
			// It is still told from the others, by its name.
			name: "a project whose configuration is wrong",
			project: map[string]string{
				"adfile.yaml": named + "campains: {}\n",
			},
			tool:      "list_projects",
			arguments: `{}`,
			exp: []string{
				`{"projects":[{"project":"ads","profile":"default","accounts":[],` +
					`"problem":"adfile.yaml: line 3: campains: unknown section",` +
					`"revisions":false,"apply":false}]}` + "\n",
			},
		},
		{
			name: "the plan of a configuration that was changed",
			project: map[string]string{
				"adfile.yaml": edit(config),
				"adfile.lock": lock,
			},
			env:       credentials,
			tool:      "plan",
			arguments: `{}`,
			exp: []string{
				"golden:plan-edited.txt",
				"plan-id:plan-edited.txt",
			},
		},
		{
			name: "what the account has is written in the file",
			project: map[string]string{
				"adfile.yaml": strings.Replace(config, "budget: 100/day", "budget: 120/day", 1),
				"adfile.lock": lock,
			},
			env:       credentials,
			tool:      "pull",
			arguments: `{}`,
			exp: []string{
				"adfile.yaml\n" +
					"  ~ campaign launch-search-us\n" +
					"      + google.budget: 100/day\n" +
					"\n" +
					"Pull: 1 field to write as the accounts have them, in 1 file." +
					" Nothing on a platform changes.\n\n",
				"Wrote adfile.yaml.\n",
			},
			expEdited: map[string]string{
				"adfile.yaml": config,
			},
		},
		{
			name: "what the account has is shown and not written",
			project: map[string]string{
				"adfile.yaml": strings.Replace(config, "budget: 100/day", "budget: 120/day", 1),
				"adfile.lock": lock,
			},
			env:       credentials,
			tool:      "pull",
			arguments: `{"dry_run":true}`,
			exp: []string{
				"adfile.yaml\n" +
					"  ~ campaign launch-search-us\n" +
					"      + google.budget: 100/day\n" +
					"\n" +
					"Pull: 1 field to write as the accounts have them, in 1 file." +
					" Nothing on a platform changes.\n\n",
				"Nothing is written.\n",
			},
			expEdited: map[string]string{
				"adfile.yaml": strings.Replace(config, "budget: 100/day", "budget: 120/day", 1),
			},
		},
		{
			name: "the plan without credentials",
			project: map[string]string{
				"adfile.yaml": config,
				"adfile.lock": lock,
			},
			tool:      "plan",
			arguments: `{}`,
			exp: []string{
				"no Google Ads credentials: run `ad connect`, or pass --google.client-id and set ADFILE_GOOGLE_CLIENT_SECRET and ADFILE_GOOGLE_REFRESH_TOKEN",
			},
			expError: true,
		},
		{
			name: "the statistics, a document for each campaign",
			project: map[string]string{
				"adfile.yaml": config,
				"adfile.lock": lock,
			},
			env:       credentials,
			tool:      "stats",
			arguments: `{"since":"2026-11-01","until":"2026-12-01","utc":true}`,
			exp: []string{
				`{"platform":"google","account":"main","campaign":"launch-search-us","managed":true,"impressions":12050,"clicks":305,"ctr":2.53,"cost":153.5,"cpc":0.5,"cpm":12.74,"conversions":12.5,"cpa":12.28,"currency":"USD"}` + "\n" +
					`{"platform":"google","account":"main","campaign":"manual","managed":true,"impressions":0,"clicks":0,"cost":0,"conversions":0}` + "\n" +
					`{"platform":"google","account":"main","campaign":"retarget-search-us","managed":true,"impressions":4000,"clicks":0,"cost":0,"conversions":0,"currency":"USD"}` + "\n",
				"Stats of 2026-11-01 00:00 to 2026-12-01 00:00 UTC, by campaign.\n",
			},
		},
		{
			// The account the configuration has is under its name
			// there, and the platforms nobody connected are said to
			// be so, with the others listed all the same.
			name: "the accounts the credentials reach",
			project: map[string]string{
				"adfile.yaml": config,
				"adfile.lock": lock,
			},
			env:       credentials,
			tool:      "list_accounts",
			arguments: `{}`,
			exp: []string{
				`{"platform":"google","id":"123-456-7890","name":"Acme EU","via":"Acme MCC (111-222-3333)","account":"main"}` + "\n" +
					`{"platform":"google","id":"555-000-1111","name":"Side Project"}` + "\n" +
					`{"platform":"google","id":"777-000-2222","problem":"The caller does not have permission: The account is not enabled."}` + "\n",
				"Not connected: no Meta Ads credentials: run `ad connect meta`, or set ADFILE_META_ACCESS_TOKEN\n" +
					"Not connected: no OpenAI Ads credentials: run `ad connect openai`, or set ADFILE_OPENAI_API_KEY\n" +
					"Not connected: no Reddit Ads credentials: run `ad connect`, or pass --reddit.client-id" +
					" and set ADFILE_REDDIT_CLIENT_SECRET and ADFILE_REDDIT_REFRESH_TOKEN\n",
			},
		},
		{
			name: "the accounts of a project that says nothing yet",
			env:  credentials,
			project: map[string]string{
				"adfile.yaml": named,
			},
			tool:      "list_accounts",
			arguments: `{"platforms":["google"]}`,
			exp: []string{
				`{"platform":"google","id":"123-456-7890","name":"Acme EU","via":"Acme MCC (111-222-3333)"}` + "\n" +
					`{"platform":"google","id":"555-000-1111","name":"Side Project"}` + "\n" +
					`{"platform":"google","id":"777-000-2222","problem":"The caller does not have permission: The account is not enabled."}` + "\n",
			},
		},
		{
			name: "statistics of a kind there is not",
			project: map[string]string{
				"adfile.yaml": config,
				"adfile.lock": lock,
			},
			tool:      "stats",
			arguments: `{"by":"keyword"}`,
			exp: []string{
				`--by: "keyword" is not a kind of object: there are campaign, group and ad`,
			},
			expError: true,
		},
		{
			// No credentials are given, and none are needed.
			name: "statistics of one platform, which the configuration has nothing of",
			project: map[string]string{
				"adfile.yaml": config,
				"adfile.lock": lock,
			},
			tool:      "stats",
			arguments: `{"platforms":["reddit"],"since":"2026-11-01","until":"2026-12-01","utc":true}`,
			exp: []string{
				"The configuration has no account of \"reddit\".\n" +
					"Stats of 2026-11-01 00:00 to 2026-12-01 00:00 UTC, by campaign.\n",
			},
		},
		{
			name: "the plan of one platform, which the configuration has nothing of",
			project: map[string]string{
				"adfile.yaml": config,
				"adfile.lock": lock,
			},
			tool:      "plan",
			arguments: `{"platforms":["reddit"]}`,
			exp: []string{
				"No changes: the accounts of reddit are as adfile.yaml says.\n",
				"The configuration has no account of \"reddit\".\n",
			},
		},
		{
			name: "the plan of a platform that is none",
			project: map[string]string{
				"adfile.yaml": config,
				"adfile.lock": lock,
			},
			tool:      "plan",
			arguments: `{"platforms":["bing"]}`,
			exp: []string{
				`--platform: "bing" is not a platform: there are google, meta, openai, reddit`,
			},
			expError: true,
		},
		{
			name: "the fields of a platform that is none",
			project: map[string]string{
				"adfile.yaml": named,
			},
			tool:      "schema",
			arguments: `{"platforms":["bing"]}`,
			exp: []string{
				`--platform: "bing" is not a platform: there are google, meta, openai, reddit`,
			},
			expError: true,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := fmt.Sprintf(
				`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s,"_meta":{`+
					`"io.modelcontextprotocol/protocolVersion":"2026-07-28",`+
					`"io.modelcontextprotocol/clientCapabilities":{}}}}`,
				test.tool, test.arguments,
			)
			agent := newAgent(request + "\n")
			out := run(t, scenario{
				args: []string{
					"--google.client-id", "client",
					"mcp",
				},
				env:        test.env,
				project:    test.project,
				noTerminal: true,
				stdin:      agent,
				stdout:     agent,
			})
			if exp := 0; out.exit != exp {
				t.Fatalf("exit: %d; want %d; stderr: %s", out.exit, exp, out.stderr)
			}
			var res struct {
				Result struct {
					Content []struct {
						Type string `json:"type"`
						Text string `json:"text"`
					} `json:"content"`
					IsError bool `json:"isError"`
				} `json:"result"`
			}
			if err := json.Unmarshal([]byte(out.stdout), &res); err != nil {
				t.Fatalf("stdout: %v: %q", err, out.stdout)
			}
			if n := strings.Count(out.stdout, "\n"); n != 1 {
				t.Errorf("stdout: %d lines; want 1: %q", n, out.stdout)
			}
			var act []string
			for _, c := range res.Result.Content {
				act = append(act, c.Text)
			}
			exp := make([]string, len(test.exp))
			for i, text := range test.exp {
				var got string
				if i < len(act) {
					got = act[i]
				}
				// The id of a plan is said after it, and is of what
				// the plan reads.
				if golden, ok := strings.CutPrefix(text, "plan-id:"); ok {
					exp[i] = planLine + planID(readGolden(t, "shared", golden))
					continue
				}
				exp[i] = expected(t, text, got)
			}
			if !cmp.Equal(exp, act) {
				t.Errorf(
					"texts: %s",
					cmp.Diff(exp, act),
				)
			}
			if act, exp := res.Result.IsError, test.expError; act != exp {
				t.Errorf("isError: %t; want %t", act, exp)
			}
			actFiles := make(map[string]string)
			for name, content := range out.files {
				_, was := test.project[name]
				if !was && !strings.HasPrefix(name, "assets/") {
					actFiles[name] = content
				}
			}
			opts := cmp.Options{
				cmpopts.EquateEmpty(),
			}
			if !cmp.Equal(test.expFiles, actFiles, opts) {
				t.Errorf(
					"files: %s",
					cmp.Diff(test.expFiles, actFiles, opts),
				)
			}
			for name, exp := range test.expEdited {
				if act := out.files[name]; act != exp {
					t.Errorf("%s: %q; want %q", name, act, exp)
				}
			}
		})
	}
}

// TestMCPTogether holds that tools asked for at once each answer as they
// do alone: those that read run together, and the one that writes among
// them leaves every plan with the files of before it or of after.
func TestMCPTogether(t *testing.T) {
	var (
		config = named + readGolden(t, "shared", "adfile.yaml")
		lock   = readGolden(t, "shared", "adfile.lock")
	)
	calls := []struct {
		tool      string
		arguments string
	}{
		{
			tool:      "plan",
			arguments: `{}`,
		},
		{
			tool:      "stats",
			arguments: `{"since":"2026-11-01","until":"2026-12-01","utc":true}`,
		},
		{
			tool:      "read_file",
			arguments: `{"name":"adfile.lock"}`,
		},
		{
			tool:      "list_files",
			arguments: `{}`,
		},
		{
			// The same content as is there: whenever it is written, the
			// others read what they would have.
			tool:      "write_file",
			arguments: fmt.Sprintf(`{"name":"adfile.yaml","content":%q}`, config),
		},
	}
	// Each alone first, then all of them several times over, at once.
	ask := func(t *testing.T, requests string) map[int]string {
		agent := newAgent(requests)
		out := run(t, scenario{
			args: []string{
				"--google.client-id", "client",
				"mcp",
			},
			env: map[string]string{
				"ADFILE_GOOGLE_CLIENT_SECRET": "client-secret",
				"ADFILE_GOOGLE_REFRESH_TOKEN": "refresh-token",
			},
			project: map[string]string{
				"adfile.yaml": config,
				"adfile.lock": lock,
			},
			noTerminal: true,
			stdin:      agent,
			stdout:     agent,
		})
		if exp := 0; out.exit != exp {
			t.Fatalf("exit: %d; want %d; stderr: %s", out.exit, exp, out.stderr)
		}
		answers := make(map[int]string)
		for line := range strings.Lines(out.stdout) {
			var res struct {
				ID     int             `json:"id"`
				Result json.RawMessage `json:"result"`
			}
			if err := json.Unmarshal([]byte(line), &res); err != nil {
				t.Fatalf("stdout: %v: %q", err, line)
			}
			answers[res.ID] = string(res.Result)
		}
		return answers
	}
	request := func(id, call int) string {
		return fmt.Sprintf(
			`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":%q,"arguments":%s,"_meta":{`+
				`"io.modelcontextprotocol/protocolVersion":"2026-07-28",`+
				`"io.modelcontextprotocol/clientCapabilities":{}}}}`+"\n",
			id, calls[call].tool, calls[call].arguments,
		)
	}
	alone := make([]string, len(calls))
	for i := range calls {
		alone[i] = ask(t, request(1, i))[1]
		if alone[i] == "" {
			t.Fatalf("%s: no answer", calls[i].tool)
		}
	}
	const rounds = 4
	var together strings.Builder
	for id := range rounds * len(calls) {
		together.WriteString(request(id+1, id%len(calls)))
	}
	answers := ask(t, together.String())
	for id := range rounds * len(calls) {
		call := id % len(calls)
		if act, exp := answers[id+1], alone[call]; act != exp {
			t.Errorf("%s among others: %s; want what it answers alone: %s", calls[call].tool, act, exp)
		}
	}
}

// TestMCPProjects holds that one server serves the projects of the
// directories it is given, each a path or a pattern of paths, and that
// a tool is called of the project its arguments name.
func TestMCPProjects(t *testing.T) {
	two := map[string]string{
		"one/adfile.yaml":        "name: one\n",
		"two/adfile.yaml":        "name: two\n",
		"two/adfile.d/more.yaml": "# more\n",
		"notes/read.me":          "no project\n",
	}
	for _, test := range []struct {
		name string

		// root is what the command is given before its name. dirs are
		// what --projects names, with commas between, args what the
		// command is given after it, and project the files it runs
		// among.
		root    []string
		dirs    []string
		args    []string
		project map[string]string

		tool      string
		arguments string

		// exp is the texts of the result, and expError that it is one
		// of a tool that failed. expFiles are files the directory has
		// after, by name.
		exp      []string
		expError bool
		expFiles map[string]string

		// expExit is what the command ends with where it serves
		// nothing, and expStderr what it says then, with "<dir>" for
		// the directory it runs in.
		expExit   int
		expStderr string
	}{
		{
			name:      "the projects of two directories",
			dirs:      []string{"two", "one"},
			project:   two,
			tool:      "list_projects",
			arguments: `{}`,
			exp: []string{
				`{"projects":[` +
					`{"project":"one","profile":"default","accounts":[],"revisions":false,"apply":false},` +
					`{"project":"two","profile":"default","accounts":[],"revisions":false,"apply":false}]}` + "\n",
			},
		},
		{
			// What a pattern matches that is no project is left out.
			name:      "the projects a pattern matches",
			dirs:      []string{"*"},
			project:   two,
			tool:      "list_projects",
			arguments: `{}`,
			exp: []string{
				`{"projects":[` +
					`{"project":"one","profile":"default","accounts":[],"revisions":false,"apply":false},` +
					`{"project":"two","profile":"default","accounts":[],"revisions":false,"apply":false}]}` + "\n",
			},
		},
		{
			name:      "a directory named twice is one project",
			dirs:      []string{"one", "o*", "./one"},
			project:   two,
			tool:      "list_files",
			arguments: `{}`,
			exp: []string{
				"adfile.yaml\n",
			},
		},
		{
			name:      "a tool of a project by its name",
			dirs:      []string{"one", "two"},
			project:   two,
			tool:      "list_files",
			arguments: `{"project":"two"}`,
			exp: []string{
				"adfile.yaml\nadfile.d/more.yaml\n",
			},
		},
		{
			name:      "a file is written in the project that is named",
			dirs:      []string{"one", "two"},
			project:   two,
			tool:      "write_file",
			arguments: `{"project":"one","name":"adfile.yaml","content":"name: one\n# written\n"}`,
			exp: []string{
				"Wrote adfile.yaml. The configuration is valid.",
			},
			expFiles: map[string]string{
				"one/adfile.yaml": "name: one\n# written\n",
				"two/adfile.yaml": "name: two\n",
			},
		},
		{
			name:      "a tool of no project, where there are several",
			dirs:      []string{"one", "two"},
			project:   two,
			tool:      "list_files",
			arguments: `{}`,
			exp: []string{
				`project: several projects are served, so the name of one is needed: "one", "two"`,
			},
			expError: true,
		},
		{
			name:      "a tool of a project that is not served",
			dirs:      []string{"one", "two"},
			project:   two,
			tool:      "list_files",
			arguments: `{"project":"three"}`,
			exp: []string{
				`project: there is no project "three" for this agent; there is "one", "two"`,
			},
			expError: true,
		},
		{
			// The name is all an agent has of a project.
			name: "two projects of one name",
			dirs: []string{"a", "b"},
			project: map[string]string{
				"a/adfile.yaml": "name: site\n",
				"b/adfile.yaml": "name: site\n",
			},
			expExit: 2,
			expStderr: "two projects are named \"site\", " + filepath.Join("<dir>", "a") +
				" and " + filepath.Join("<dir>", "b") + ":" +
				" an agent tells projects apart by their names, so change" +
				" the name of one in its adfile.yaml\n",
		},
		{
			// A project is called what its file says, and not what
			// its directory is called.
			name: "two directories of one name, and projects of two",
			dirs: []string{"a/site", "b/site"},
			project: map[string]string{
				"a/site/adfile.yaml": "name: a-site\n",
				"b/site/adfile.yaml": "name: b-site\n",
			},
			tool:      "list_projects",
			arguments: `{}`,
			exp: []string{
				`{"projects":[` +
					`{"project":"a-site","profile":"default","accounts":[],"revisions":false,"apply":false},` +
					`{"project":"b-site","profile":"default","accounts":[],"revisions":false,"apply":false}]}` + "\n",
			},
		},
		{
			name: "a project with no name",
			dirs: []string{"one", "acme"},
			project: map[string]string{
				"one/adfile.yaml":  "name: one\n",
				"acme/adfile.yaml": "# Nothing yet.\n",
			},
			expExit: 1,
			expStderr: filepath.Join("acme", "adfile.yaml") + ": the project has no name: write one at" +
				" the top of the file, as `name: acme`\n",
		},
		{
			name:    "a pattern that matches no project",
			dirs:    []string{"n*"},
			project: two,
			expExit: 2,
			expStderr: "no project matches \"n*\": a project is a directory with" +
				" an adfile.yaml\n",
		},
		{
			name:      "what is no directory",
			dirs:      []string{"three"},
			project:   two,
			expExit:   2,
			expStderr: "three is not a directory: a project is one\n",
		},
		{
			name:      "the option given twice",
			dirs:      []string{"one"},
			args:      []string{"--projects", "two"},
			project:   two,
			tool:      "list_projects",
			arguments: `{}`,
			exp: []string{
				`{"projects":[` +
					`{"project":"one","profile":"default","accounts":[],"revisions":false,"apply":false},` +
					`{"project":"two","profile":"default","accounts":[],"revisions":false,"apply":false}]}` + "\n",
			},
		},
		{
			name:      "a directory that is no option's",
			args:      []string{"one"},
			project:   two,
			expExit:   2,
			expStderr: "unexpected argument \"one\": pass --projects\n",
		},
		{
			// Each is worked on with the profile that is its own.
			name: "projects of two profiles",
			dirs: []string{"one", "two"},
			project: map[string]string{
				"one/adfile.yaml":     "name: one\n",
				"one/.adfile/profile": "agency\n",
				"two/adfile.yaml":     "name: two\n",
			},
			tool:      "list_projects",
			arguments: `{}`,
			exp: []string{
				`{"projects":[` +
					`{"project":"one","profile":"agency","accounts":[],"revisions":false,"apply":false},` +
					`{"project":"two","profile":"default","accounts":[],"revisions":false,"apply":false}]}` + "\n",
			},
		},
		{
			// The profile that is named is every project's.
			name: "projects of two profiles, and a profile that is named",
			root: []string{"--profile", "other"},
			dirs: []string{"one", "two"},
			project: map[string]string{
				"one/adfile.yaml":     "name: one\n",
				"one/.adfile/profile": "agency\n",
				"two/adfile.yaml":     "name: two\n",
			},
			tool:      "list_projects",
			arguments: `{}`,
			exp: []string{
				`{"projects":[` +
					`{"project":"one","profile":"other","accounts":[],"revisions":false,"apply":false},` +
					`{"project":"two","profile":"other","accounts":[],"revisions":false,"apply":false}]}` + "\n",
			},
		},
		{
			name: "projects of one profile, which is theirs",
			dirs: []string{"one", "two"},
			project: map[string]string{
				"one/adfile.yaml":     "name: one\n",
				"one/.adfile/profile": "agency\n",
				"two/adfile.yaml":     "name: two\n",
				"two/.adfile/profile": "agency\n",
			},
			tool:      "list_projects",
			arguments: `{}`,
			exp: []string{
				`{"projects":[` +
					`{"project":"one","profile":"agency","accounts":[],"revisions":false,"apply":false},` +
					`{"project":"two","profile":"agency","accounts":[],"revisions":false,"apply":false}]}` + "\n",
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var requests string
			if test.tool != "" {
				requests = fmt.Sprintf(
					`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s,"_meta":{`+
						`"io.modelcontextprotocol/protocolVersion":"2026-07-28",`+
						`"io.modelcontextprotocol/clientCapabilities":{}}}}`+"\n",
					test.tool, test.arguments,
				)
			}
			var (
				agent = newAgent(requests)
				dir   string
			)
			args := append(slices.Clone(test.root), "mcp", "--log-level", "off")
			if len(test.dirs) > 0 {
				args = append(args, "--projects", strings.Join(test.dirs, ","))
			}
			args = append(args, test.args...)
			out := run(t, scenario{
				args:       args,
				project:    test.project,
				noTerminal: true,
				stdin:      agent,
				stdout:     agent,
				setup: func(cwd string) {
					var err error
					dir, err = projectPath(filepath.Join(cwd, defaultFile))
					if err != nil {
						t.Fatal(err)
					}
				},
			})
			if out.exit != test.expExit {
				t.Fatalf("exit: %d; want %d; stderr: %s", out.exit, test.expExit, out.stderr)
			}
			if test.expExit != 0 {
				if act, exp := strings.ReplaceAll(out.stderr, dir, "<dir>"), test.expStderr; act != exp {
					t.Errorf("stderr: %q; want %q", act, exp)
				}
				return
			}
			var res struct {
				Result struct {
					Content []struct {
						Text string `json:"text"`
					} `json:"content"`
					IsError bool `json:"isError"`
				} `json:"result"`
			}
			if err := json.Unmarshal([]byte(out.stdout), &res); err != nil {
				t.Fatalf("stdout: %v: %q", err, out.stdout)
			}
			var act []string
			for _, c := range res.Result.Content {
				act = append(act, c.Text)
			}
			if !cmp.Equal(test.exp, act) {
				t.Errorf(
					"texts: %s",
					cmp.Diff(test.exp, act),
				)
			}
			if act, exp := res.Result.IsError, test.expError; act != exp {
				t.Errorf("failed: %t; want %t", act, exp)
			}
			for name, exp := range test.expFiles {
				if act := out.files[name]; act != exp {
					t.Errorf("%s: %q; want %q", name, act, exp)
				}
			}
		})
	}
}

// TestMCPRevisions holds that a project kept in a git repository has its
// past as a tool: the commits that changed its files are listed, a file
// is read as one had it, and what no commit holds yet is said. A project
// in no repository has no such tool.
func TestMCPRevisions(t *testing.T) {
	// The commits are the same wherever they are made, so their ids are
	// known before adfile runs in a directory of its own.
	ids := commitProject(t, t.TempDir())
	revisions := fmt.Sprintf(
		`{"id":%q,"time":"2026-11-01T14:00:00Z","author":"Ann","message":"raise the budget","files":["adfile.d/more.yaml","adfile.yaml"]}`+"\n"+
			`{"id":%q,"time":"2026-11-01T13:00:00Z","author":"Ann","message":"start","files":["adfile.yaml"]}`+"\n",
		ids[1], ids[0],
	)
	for _, test := range []struct {
		name string

		// plain says that the project is in no repository.
		plain bool

		tool      string
		arguments string

		exp      []string
		expError bool
	}{
		{
			name:      "the revisions, and what none holds",
			tool:      "list_revisions",
			arguments: `{}`,
			exp: []string{
				revisions,
				"These files are not as the latest revision has them, and no revision holds what they say now: adfile.d/new.yaml.",
			},
		},
		{
			name:      "the revisions of a file, no more than asked for",
			tool:      "list_revisions",
			arguments: `{"name":"adfile.yaml","limit":1}`,
			exp: []string{
				fmt.Sprintf(
					`{"id":%q,"time":"2026-11-01T14:00:00Z","author":"Ann","message":"raise the budget","files":["adfile.d/more.yaml","adfile.yaml"]}`+"\n",
					ids[1],
				),
				"These files are not as the latest revision has them, and no revision holds what they say now: adfile.d/new.yaml.",
			},
		},
		{
			name:      "the revisions of what is no file of the configuration",
			tool:      "list_revisions",
			arguments: `{"name":"notes.txt"}`,
			exp: []string{
				`"notes.txt" is not a file of the configuration`,
			},
			expError: true,
		},
		{
			name:      "a file as a revision had it",
			tool:      "read_file",
			arguments: fmt.Sprintf(`{"name":"adfile.yaml","revision":%q}`, ids[0]),
			exp: []string{
				"name: one\n",
			},
		},
		{
			name:      "a file as it is now",
			tool:      "read_file",
			arguments: `{"name":"adfile.yaml"}`,
			exp: []string{
				"name: two\n",
			},
		},
		{
			name:      "a file the revision had not",
			tool:      "read_file",
			arguments: fmt.Sprintf(`{"name":"adfile.d/more.yaml","revision":%q}`, ids[0]),
			exp: []string{
				"the revision has no adfile.d/more.yaml",
			},
			expError: true,
		},
		{
			name:      "a file of the repository that is none of the configuration",
			tool:      "read_file",
			arguments: fmt.Sprintf(`{"name":"notes.txt","revision":%q}`, ids[0]),
			exp: []string{
				`"notes.txt" is not a file of the configuration: there are adfile.yaml, adfile.d/<name>.yaml and adfile.lock`,
			},
			expError: true,
		},
		{
			name:      "what is no revision",
			tool:      "read_file",
			arguments: `{"name":"adfile.yaml","revision":"HEAD~1"}`,
			exp: []string{
				`"HEAD~1" is no revision: list_revisions has their ids`,
			},
			expError: true,
		},
		{
			name:      "a revision where none are kept",
			plain:     true,
			tool:      "read_file",
			arguments: fmt.Sprintf(`{"name":"adfile.yaml","revision":%q}`, ids[0]),
			exp: []string{
				"no revisions of this project are kept",
			},
			expError: true,
		},
		{
			name:      "the tool where none are kept",
			plain:     true,
			tool:      "list_revisions",
			arguments: `{}`,
			exp: []string{
				"No revisions of this project are kept: it is in no git repository.",
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := fmt.Sprintf(
				`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s,"_meta":{`+
					`"io.modelcontextprotocol/protocolVersion":"2026-07-28",`+
					`"io.modelcontextprotocol/clientCapabilities":{}}}}`,
				test.tool, test.arguments,
			)
			agent := newAgent(request + "\n")
			s := scenario{
				args: []string{
					"mcp",
				},
				noTerminal: true,
				stdin:      agent,
				stdout:     agent,
				setup: func(dir string) {
					commitProject(t, dir)
				},
			}
			if test.plain {
				s.setup = nil
				s.project = map[string]string{
					"adfile.yaml": "name: two\n",
				}
			}
			out := run(t, s)
			if exp := 0; out.exit != exp {
				t.Fatalf("exit: %d; want %d; stderr: %s", out.exit, exp, out.stderr)
			}
			var res struct {
				Result struct {
					Content []struct {
						Text string `json:"text"`
					} `json:"content"`
					IsError bool `json:"isError"`
				} `json:"result"`
				Error struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.Unmarshal([]byte(out.stdout), &res); err != nil {
				t.Fatalf("stdout: %v: %q", err, out.stdout)
			}
			var act []string
			for _, c := range res.Result.Content {
				act = append(act, c.Text)
			}
			// A tool there is not is an error of the protocol's.
			isError := res.Result.IsError
			if res.Error.Message != "" {
				act = append(act, res.Error.Message)
				isError = true
			}
			if !cmp.Equal(test.exp, act) {
				t.Errorf(
					"texts: %s",
					cmp.Diff(test.exp, act),
				)
			}
			if isError != test.expError {
				t.Errorf("isError: %t; want %t", isError, test.expError)
			}
		})
	}
}

// TestMCPTools holds what those that list an agent's tools once, for all
// who use it, ask of them: the same tools whether or not the project
// keeps revisions, and of each a title and every hint said.
func TestMCPTools(t *testing.T) {
	type tool struct {
		Name        string `json:"name"`
		Title       string `json:"title"`
		Annotations struct {
			ReadOnlyHint    bool  `json:"readOnlyHint"`
			DestructiveHint *bool `json:"destructiveHint"`
			OpenWorldHint   *bool `json:"openWorldHint"`
		} `json:"annotations"`
	}
	exp := []string{
		"apply",
		"edit_file",
		"list_accounts",
		"list_assets",
		"list_files",
		"list_projects",
		"list_revisions",
		"plan",
		"pull",
		"read_file",
		"schema",
		"stats",
		"write_file",
	}
	for _, test := range []struct {
		name string

		// plain is a project in no git repository.
		plain bool
	}{
		{
			name: "a project that keeps revisions",
		},
		{
			name:  "a project that keeps none",
			plain: true,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			agent := newAgent(
				`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{` +
					`"io.modelcontextprotocol/protocolVersion":"2026-07-28",` +
					`"io.modelcontextprotocol/clientCapabilities":{}}}}` + "\n",
			)
			s := scenario{
				args: []string{
					"mcp",
				},
				noTerminal: true,
				stdin:      agent,
				stdout:     agent,
				setup: func(dir string) {
					commitProject(t, dir)
				},
			}
			if test.plain {
				s.setup = nil
				s.project = map[string]string{
					"adfile.yaml": "name: two\n",
				}
			}
			out := run(t, s)
			if exp := 0; out.exit != exp {
				t.Fatalf("exit: %d; want %d; stderr: %s", out.exit, exp, out.stderr)
			}
			var res struct {
				Result struct {
					Tools []tool `json:"tools"`
				} `json:"result"`
			}
			if err := json.Unmarshal([]byte(out.stdout), &res); err != nil {
				t.Fatalf("stdout: %v: %q", err, out.stdout)
			}
			var act []string
			for _, tool := range res.Result.Tools {
				act = append(act, tool.Name)
				if tool.Title == "" {
					t.Errorf("%s: no title", tool.Name)
				}
				if tool.Annotations.OpenWorldHint == nil {
					t.Errorf("%s: openWorldHint is not said", tool.Name)
				}
				said := tool.Annotations.DestructiveHint != nil
				if !tool.Annotations.ReadOnlyHint && !said {
					t.Errorf("%s: neither read-only nor destructiveHint said", tool.Name)
				}
			}
			slices.Sort(act)
			if !cmp.Equal(exp, act) {
				t.Errorf(
					"tools: %s",
					cmp.Diff(exp, act),
				)
			}
		})
	}
}

// commitProject makes a git repository of a directory with a project in
// it, in two commits and with a file no commit has, and returns the
// commits' ids in their order.
func commitProject(t *testing.T, dir string) (ids []string) {
	t.Helper()
	repo, err := gogit.PlainInit(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, content string) {
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	when := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	commit := func(message string, files map[string]string) {
		for _, name := range slices.Sorted(maps.Keys(files)) {
			write(name, files[name])
			if _, err := wt.Add(name); err != nil {
				t.Fatal(err)
			}
		}
		when = when.Add(time.Hour)
		hash, err := wt.Commit(message, &gogit.CommitOptions{
			Author: &object.Signature{
				Name:  "Ann",
				Email: "ann@example.com",
				When:  when,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, hash.String())
	}
	commit("start", map[string]string{
		"adfile.yaml": "name: one\n",
		"notes.txt":   "notes\n",
	})
	commit("raise the budget", map[string]string{
		"adfile.yaml":        "name: two\n",
		"adfile.d/more.yaml": "# more\n",
	})
	write("adfile.d/new.yaml", "# new\n")
	return ids
}

// TestMCPSettings holds that the settings are opened before any agent is
// answered, and that nobody is asked for what opens them.
func TestMCPSettings(t *testing.T) {
	out := run(t, scenario{
		args: []string{
			"mcp",
		},
		project: map[string]string{
			"adfile.yaml": named,
		},
		file: map[string]map[string]string{
			"google": {
				"client-id": "client",
			},
		},
		passphrase: "correct horse",
	})
	if exp := 2; out.exit != exp {
		t.Errorf("exit: %d; want %d", out.exit, exp)
	}
	exp := "<config> is encrypted and there is no terminal to ask for its passphrase: set ADFILE_PASSPHRASE\n"
	if out.stderr != exp {
		t.Errorf("stderr: %q; want %q", out.stderr, exp)
	}
	if out.stdout != "" {
		t.Errorf("stdout: %q; want nothing", out.stdout)
	}
}

// TestMCPListen holds that only an address of this machine is listened
// on.
func TestMCPListen(t *testing.T) {
	for _, test := range []struct {
		name      string
		listen    string
		expStderr string
	}{
		{
			name:      "every address",
			listen:    "0.0.0.0:0",
			expStderr: "--listen: \"0.0.0.0\" is not an address of this machine alone: use 127.0.0.1, [::1] or localhost\n",
		},
		{
			name:      "a port alone",
			listen:    ":7777",
			expStderr: "--listen: \"\" is not an address of this machine alone: use 127.0.0.1, [::1] or localhost\n",
		},
		{
			name:      "another machine's name",
			listen:    "example.com:80",
			expStderr: "--listen: \"example.com\" is not an address of this machine alone: use 127.0.0.1, [::1] or localhost\n",
		},
		{
			name:      "no port",
			listen:    "127.0.0.1",
			expStderr: "--listen: address 127.0.0.1: missing port in address\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			out := run(t, scenario{
				args: []string{
					"mcp", "-l", test.listen,
				},
				noTerminal: true,
			})
			if exp := 2; out.exit != exp {
				t.Errorf("exit: %d; want %d", out.exit, exp)
			}
			if act, exp := out.stderr, test.expStderr; act != exp {
				t.Errorf("stderr: %q; want %q", act, exp)
			}
		})
	}
}

// TestMCPHandler holds who is answered over HTTP: an agent that has the
// token and asks this machine by its name, and no page of a browser.
func TestMCPHandler(t *testing.T) {
	const body = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_files","arguments":{},"_meta":{` +
		`"io.modelcontextprotocol/protocolVersion":"2026-07-28",` +
		`"io.modelcontextprotocol/clientCapabilities":{}}}}`

	for _, test := range []struct {
		name string

		// path is where the request goes, host the Host it has where
		// that is not the server's own, and header what it has beside
		// the protocol's.
		path   string
		host   string
		header map[string]string

		expStatus int
	}{
		{
			name: "an agent with the token",
			path: "/mcp",
			header: map[string]string{
				"Authorization": "Bearer secret",
			},
			expStatus: http.StatusOK,
		},
		{
			name:      "no token",
			path:      "/mcp",
			expStatus: http.StatusUnauthorized,
		},
		{
			name: "another token",
			path: "/mcp",
			header: map[string]string{
				"Authorization": "Bearer guess",
			},
			expStatus: http.StatusUnauthorized,
		},
		{
			name: "a page of a browser",
			path: "/mcp",
			header: map[string]string{
				"Authorization": "Bearer secret",
				"Origin":        "https://example.com",
			},
			expStatus: http.StatusForbidden,
		},
		{
			name: "a name that was made to resolve here",
			path: "/mcp",
			host: "example.com",
			header: map[string]string{
				"Authorization": "Bearer secret",
			},
			expStatus: http.StatusForbidden,
		},
		{
			name: "another path",
			path: "/",
			header: map[string]string{
				"Authorization": "Bearer secret",
			},
			expStatus: http.StatusNotFound,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			// The settings are of a machine nobody set up, and not of
			// the one the test runs on.
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			file := filepath.Join(t.TempDir(), "adfile.yaml")
			if err := os.WriteFile(file, []byte(named), 0644); err != nil {
				t.Fatal(err)
			}
			var log bytes.Buffer
			served, err := newServed(
				t.Context(),
				&config{},
				[]string{
					file,
				},
				slog.New(slog.NewTextHandler(&log, nil)),
			)
			if err != nil {
				t.Fatal(err)
			}
			srv := httptest.NewServer(served.handler("secret"))
			defer srv.Close()

			req, err := http.NewRequestWithContext(t.Context(), "POST", srv.URL+test.path, strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			req.Header.Set("MCP-Protocol-Version", "2026-07-28")
			req.Header.Set("Mcp-Method", "tools/call")
			req.Header.Set("Mcp-Name", "list_files")
			for name, value := range test.header {
				req.Header.Set(name, value)
			}
			if test.host != "" {
				req.Host = test.host
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()

			if act, exp := res.StatusCode, test.expStatus; act != exp {
				t.Fatalf("status: %d; want %d", act, exp)
			}
			// Whatever is logged of a request, its token is not.
			srv.Close()
			if act := log.String(); strings.Contains(act, "secret") || strings.Contains(act, "guess") {
				t.Errorf("log has a token: %q", act)
			}
			if res.StatusCode != http.StatusOK {
				return
			}
			data, err := io.ReadAll(res.Body)
			if err != nil {
				t.Fatal(err)
			}
			exp := `"text":"adfile.yaml\n"`
			if act := string(data); !strings.Contains(act, exp) {
				t.Errorf("body: %s; want it to have %q", act, exp)
			}
		})
	}
}

// agent is an agent at the other end of the streams: it sends its
// requests, and closes its end once each is answered with a line. A server
// drops what it was asked when the stream ends, as an agent that goes
// waits for no answer.
type agent struct {
	requests io.Reader

	// waiting is how many answers are not written yet, and answered is
	// closed when none is.
	waiting  int
	answered chan struct{}
}

func newAgent(requests string) *agent {
	return &agent{
		requests: strings.NewReader(requests),
		waiting:  strings.Count(requests, "\n"),
		answered: make(chan struct{}),
	}
}

// Read implements [io.Reader] for the server's input.
func (a *agent) Read(p []byte) (int, error) {
	n, err := a.requests.Read(p)
	if err == io.EOF {
		<-a.answered
	}
	return n, err
}

// Write implements [io.Writer] for the server's output.
func (a *agent) Write(p []byte) (int, error) {
	for range bytes.Count(p, []byte("\n")) {
		a.waiting--
		if a.waiting == 0 {
			close(a.answered)
		}
	}
	return len(p), nil
}
