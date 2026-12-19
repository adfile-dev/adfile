package main

import (
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestMeta holds that a Meta Ads account is imported as configuration
// that a plan then finds nothing to change of, that changes of it are
// applied, and that its stats are shown under the names it was given.
func TestMeta(t *testing.T) {
	env := map[string]string{
		"ADFILE_META_ACCESS_TOKEN": "token",
	}
	imported := run(t, scenario{
		args: []string{
			"import", "meta",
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
		"Meta Ads accounts\n" +
		"  Acme Ads (1)\n" +
		"not imported: campaign \"Launch\", ad set \"Builders\": its targeting's flexible_spec, which is kept as the account has it\n" +
		"not imported: campaign \"Launch\", ad set \"Builders\": ad \"Demo\", which shows a video\n" +
		"Wrote " + filepath.Join("adfile.d", "meta.yaml") + " and adfile.lock: 1 campaign, 1 group, 1 ad.\n" +
		"Wrote 1 asset under assets.\n"
	if act := imported.stderr; act != expStderr {
		t.Errorf(
			"import: stderr: %s",
			cmp.Diff(expStderr, act),
		)
	}
	for name, golden := range map[string]string{
		"adfile.d/meta.yaml": "golden:../meta/adfile.yaml",
		"adfile.lock":        "golden:../meta/adfile.lock",
	} {
		act := imported.files[name]
		if exp := expected(t, golden, act); act != exp {
			t.Errorf(
				"import: %s: %s",
				name, cmp.Diff(exp, act),
			)
		}
	}
	if act, exp := imported.files["assets/focus.png"], readGolden(t, "meta", "media/h1.png"); act != exp {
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
		project["adfile.d/meta.yaml"] = strings.NewReplacer(
			"budget: 50/day", "budget: 75/day",
			"    - GB\n    - US\n", "    - US\n",
			"age_min: 21", "age_min: 25",
			"headline: Stay focused", "headline: Keep your focus",
		).Replace(project["adfile.d/meta.yaml"])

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
			"meta\n" +
			"  ~ campaign launch\n" +
			"      ~ geo:\n" +
			"          - GB\n" +
			"      ~ budget: 50/day → 75/day\n" +
			"  ~ group launch/builders\n" +
			"      ~ age_min: 21 → 25\n" +
			"  ~ ad launch/builders/focus\n" +
			"      ~ headline: Stay focused → Keep your focus\n" +
			"\n" +
			"Plan: 0 to create, 3 to change, 0 to remove.\n"
		if act.stdout != expStdout {
			t.Errorf(
				"stdout: %s",
				cmp.Diff(expStdout, act.stdout),
			)
		}
		// The fake has the ad set as it was for every read, so the age
		// is set in the targeting it had before its countries were.
		const targeting = `"flexible_spec":[{"interests":[{"id":"6003","name":"Software"}]}],` +
			`"geo_locations":{"countries":%s,"location_types":["home","recent"]},` +
			`"publisher_platforms":["facebook","instagram"],` +
			`"targeting_automation":{"advantage_audience":1}}`
		exp := []string{
			`POST g1 targeting={"age_max":65,"age_min":21,` + fmt.Sprintf(targeting, `["US"]`),
			`POST c1 daily_budget=7500`,
			`POST g1 targeting={"age_max":65,"age_min":25,` + fmt.Sprintf(targeting, `["US","GB"]`),
			`POST act_1/adcreatives name=focus` +
				` object_story_spec={"link_data":{"call_to_action":{"type":"LEARN_MORE","value":{"link":"https://example.com/"}},` +
				`"image_hash":"h1","link":"https://example.com/","message":"A simple message queue.","name":"Keep your focus"},"page_id":"p1"}` +
				` url_tags=utm_source=meta&utm_medium=cpc`,
			`POST a1 creative={"creative_id":"made_4"}`,
		}
		if diff := cmp.Diff(exp, act.mutations); diff != "" {
			t.Errorf("requests (-want +got):\n%s", diff)
		}
	})
	t.Run("an ad set made and an ad removed", func(t *testing.T) {
		project := maps.Clone(imported.files)
		project["adfile.d/meta.yaml"] = strings.NewReplacer(
			"    - use: builders\n      ads:\n      - focus\n",
			"    - use: builders\n    - use: founders\n      ads:\n      - focus\n",
			"\ngroups:\n",
			"\ngroups:\n"+
				"  founders:\n"+
				"    meta:\n"+
				"      budget: 20/day\n"+
				"      billing_event: IMPRESSIONS\n"+
				"      optimization_goal: LINK_CLICKS\n"+
				"      genders: [female]\n"+
				"      advantage_audience: false\n\n",
		).Replace(project["adfile.d/meta.yaml"])

		act := run(t, scenario{
			args: []string{
				"apply", "--yes",
			},
			env:        env,
			noTerminal: true,
			project:    project,
		})
		if act.exit != 0 {
			t.Errorf("exit %d: %s%s", act.exit, act.stdout, act.stderr)
		}
		exp := []string{
			`POST act_1/adsets billing_event=IMPRESSIONS campaign_id=c1 daily_budget=2000 name=founders optimization_goal=LINK_CLICKS status=ACTIVE` +
				` targeting={"age_max":65,"age_min":18,"genders":[2],"geo_locations":{"countries":["US","GB"]},"targeting_automation":{"advantage_audience":0}}`,
			`POST act_1/adcreatives name=Focus` +
				` object_story_spec={"link_data":{"call_to_action":{"type":"LEARN_MORE","value":{"link":"https://example.com/"}},` +
				`"image_hash":"h1","link":"https://example.com/","message":"A simple message queue.","name":"Stay focused"},"page_id":"p1"}` +
				` url_tags=utm_source=meta&utm_medium=cpc`,
			`POST act_1/ads adset_id=made_1 creative={"creative_id":"made_2"} name=Focus status=ACTIVE`,
			`DELETE a1`,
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
			"meta,launch,builders,Demo,false,40,1,0.40,0.00,USD\n" +
			"meta,launch,builders,focus,true,1200,30,12.50,0.00,USD\n"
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

// serveMeta is the fake Meta: its Graph API, which answers a request to
// read with the file under testdata/meta named after the request's path,
// with underscores for slashes. What is sent to change something is kept,
// as its method, what it is of and what it sets, and is answered with an
// id of what it made.
func (f *fakeAPI) serveMeta(w http.ResponseWriter, r *http.Request, path string) {
	dir := filepath.Join(golden, "meta")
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
	resource, ok := strings.CutPrefix(path, "v27.0/")
	if !ok {
		f.t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		http.NotFound(w, r)
		return
	}
	params := r.URL.Query()
	if r.Method == http.MethodPost {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			f.t.Error(err)
		}
		params, err = url.ParseQuery(string(data))
		if err != nil {
			f.t.Error(err)
		}
	}
	if act, exp := params.Get("access_token"), "token"; act != exp {
		f.t.Errorf("access_token: %q; want %q", act, exp)
	}
	if r.Method != http.MethodGet {
		sent := r.Method + " " + resource
		for _, name := range slices.Sorted(maps.Keys(params)) {
			if name != "access_token" {
				sent += " " + name + "=" + params.Get(name)
			}
		}
		f.mutations = append(f.mutations, sent)
		fmt.Fprintf(w, `{"id": "made_%d", "success": true}`, len(f.mutations))
		return
	}
	name := strings.ReplaceAll(resource, "/", "_")
	data, err := os.ReadFile(filepath.Join(dir, name+".json"))
	if err != nil {
		f.t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		http.NotFound(w, r)
		return
	}
	base := "http://" + r.Host + "/meta"
	fmt.Fprint(w, strings.ReplaceAll(string(data), "{base}", base))
}
