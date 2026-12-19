package main

import (
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestOpenAI holds that an OpenAI Ads account is imported as configuration
// that a plan then finds nothing to change of, that a change of it is
// applied, and that its stats are shown under the names it was given.
func TestOpenAI(t *testing.T) {
	env := map[string]string{
		"ADFILE_OPENAI_API_KEY": "key",
	}
	imported := run(t, scenario{
		args: []string{
			"import", "openai",
			"--account", "main",
		},
		env: env,
		project: map[string]string{
			"adfile.yaml": named,
		},
		noTerminal: true,
	})
	if imported.exit != 0 {
		t.Fatalf("import: exit %d: %s", imported.exit, imported.stderr)
	}
	expStderr := "" +
		"OpenAI Ads accounts\n" +
		"  Acme Ads (adacct_1)\n" +
		"not imported: campaign \"Catalog\", which is of the mode product_feed\n" +
		"Wrote " + filepath.Join("adfile.d", "openai.yaml") + " and adfile.lock: 1 campaign, 1 group, 2 ads.\n" +
		"Wrote 1 asset under assets.\n"
	if act := imported.stderr; act != expStderr {
		t.Errorf(
			"import: stderr: %s",
			cmp.Diff(expStderr, act),
		)
	}
	for name, golden := range map[string]string{
		"adfile.d/openai.yaml": "golden:../openai/adfile.yaml",
		"adfile.lock":          "golden:../openai/adfile.lock",
	} {
		act := imported.files[name]
		if exp := expected(t, golden, act); act != exp {
			t.Errorf(
				"import: %s: %s",
				name, cmp.Diff(exp, act),
			)
		}
	}
	if act, exp := imported.files["assets/focus.png"], readGolden(t, "openai", "media/file_1.png"); act != exp {
		t.Errorf("import: assets/focus.png: %q; want %q", act, exp)
	}

	t.Run("a plan after an import", func(t *testing.T) {
		act := run(t, scenario{
			args: []string{
				"plan",
			},
			env:        env,
			noTerminal: true,
			project:    imported.files,
		})
		if exp := "No changes: the accounts are as the configuration says.\n"; act.stdout != exp {
			t.Errorf(
				"stdout: %s%s",
				cmp.Diff(exp, act.stdout), act.stderr,
			)
		}
	})
	t.Run("a change applied", func(t *testing.T) {
		project := maps.Clone(imported.files)
		project["adfile.d/openai.yaml"] = strings.NewReplacer(
			"budget: 50/day", "budget: 75/day",
			"amount: '2.5'", "amount: '3'",
			"title: Stay focused", "title: Keep your focus",
		).Replace(project["adfile.d/openai.yaml"])

		act := run(t, scenario{
			args: []string{
				"apply", "--yes",
			},
			env:        env,
			noTerminal: true,
			project:    project,
		})
		if act.exit != 0 {
			t.Errorf("exit %d: %s", act.exit, act.stderr)
		}
		expStdout := "" +
			"openai\n" +
			"  ~ campaign launch\n" +
			"      ~ budget: 50/day → 75/day\n" +
			"  ~ group launch/builders\n" +
			"      ~ bid.amount: 2.5 → 3\n" +
			"  ~ ad launch/builders/focus\n" +
			"      ~ title: Stay focused → Keep your focus\n" +
			"\n" +
			"Plan: 0 to create, 3 to change, 0 to remove.\n"
		if act.stdout != expStdout {
			t.Errorf(
				"stdout: %s",
				cmp.Diff(expStdout, act.stdout),
			)
		}
		exp := []string{
			`campaigns/cmpn_1 {"budget":{"daily_spend_limit_micros":75000000}}`,
			`ad_groups/adgrp_1 {"bidding_config":{"billing_event_type":"click","max_bid_micros":3000000}}`,
			`ads/ad_1 {"creative":{"body":"A simple message queue.","file_id":"file_1","target_url":"https://example.com/?utm_source=chatgpt` + "\\u0026" + `utm_medium=cpc` + "\\u0026" + `utm_content=focus","title":"Keep your focus","type":"chat_card"}}`,
		}
		if diff := cmp.Diff(exp, act.mutations); diff != "" {
			t.Errorf("requests (-want +got):\n%s", diff)
		}
	})
	t.Run("stats", func(t *testing.T) {
		act := run(t, scenario{
			args: []string{
				"stats", "--by", "ad", "--since", "2026-11-01", "--until", "2026-12-01", "--utc",
				"-o", "csv", "--columns", "platform,campaign,group,ad,managed,impressions,clicks,cost,conversions,currency",
			},
			env:        env,
			noTerminal: true,
			project:    imported.files,
		})
		expStdout := "" +
			"platform,campaign,group,ad,managed,impressions,clicks,cost,conversions,currency\n" +
			"openai,launch,builders,Made by hand,false,0,0,0.00,0.00,USD\n" +
			"openai,launch,builders,api-key,true,0,0,0.00,0.00,\n" +
			"openai,launch,builders,focus,true,1200,30,12.50,2.00,USD\n"
		if act.stdout != expStdout {
			t.Errorf(
				"stdout: %s",
				cmp.Diff(expStdout, act.stdout),
			)
		}
		expStderr := "" +
			"Stats of 2026-11-01 00:00 to 2026-12-01 00:00 UTC, by ad.\n" +
			"Account \"main\" has these by the day alone: its rows are of 2026-10-31 00:00 to 2026-12-01 00:00 EST.\n"
		if act.stderr != expStderr {
			t.Errorf(
				"stderr: %s",
				cmp.Diff(expStderr, act.stderr),
			)
		}
	})
}

// serveOpenAI is the fake OpenAI: its Advertiser API, which answers a
// request to read with the file under testdata/openai named after the
// request's path, with underscores for slashes, and after the campaign or
// the ad group a list is asked of. What is sent to change something is
// kept, as what it is of and what it sets.
func (f *fakeAPI) serveOpenAI(w http.ResponseWriter, r *http.Request, path string) {
	dir := filepath.Join(golden, "openai")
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
	if act, exp := r.Header.Get("Authorization"), "Bearer key"; act != exp {
		f.t.Errorf("header Authorization: %q; want %q", act, exp)
	}
	resource, ok := strings.CutPrefix(path, "v1/")
	if !ok {
		f.t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodPost {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			f.t.Error(err)
		}
		f.mutations = append(f.mutations, resource+" "+string(data))
		fmt.Fprint(w, `{}`)
		return
	}
	name := strings.ReplaceAll(resource, "/", "_")
	for _, of := range []string{"campaign_id", "ad_group_id"} {
		if id := r.URL.Query().Get(of); id != "" {
			name += "." + id
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, name+".json"))
	if err != nil {
		// An object read alone is found in the list it is of.
		f.t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		http.NotFound(w, r)
		return
	}
	base := "http://" + r.Host + "/openai"
	fmt.Fprint(w, strings.ReplaceAll(string(data), "{base}", base))
}
