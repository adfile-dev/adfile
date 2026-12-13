package main

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestPull holds that the files are given what the account has of every
// field a plan would set, in the lines of that field alone, and that the
// plan of what is written sets none.
// TestPullDryRun holds that what would be written is shown and nothing
// is, by the flag's name and by its letter.
func TestPullDryRun(t *testing.T) {
	var (
		config = named + readGolden(t, "shared", "adfile.yaml")
		lock   = readGolden(t, "shared", "adfile.lock")
		edited = strings.Replace(config, "budget: 100/day", "budget: 120/day", 1)
	)
	for _, test := range []struct {
		name string
		flag string
	}{
		{
			name: "by its name",
			flag: "--dry-run",
		},
		{
			name: "by its letter",
			flag: "-n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			act := run(t, scenario{
				args: []string{
					"--google.client-id", "client",
					"pull", test.flag,
				},
				env: map[string]string{
					"ADFILE_GOOGLE_CLIENT_SECRET": "client-secret",
					"ADFILE_GOOGLE_REFRESH_TOKEN": "refresh-token",
				},
				project: map[string]string{
					"adfile.yaml": edited,
					"adfile.lock": lock,
				},
				noTerminal: true,
			})
			if act.exit != 0 {
				t.Fatalf("exit: %d; want 0: %s", act.exit, act.stderr)
			}
			expStdout := "adfile.yaml\n" +
				"  ~ campaign launch-search-us\n" +
				"      + google.budget: 100/day\n" +
				"\n" +
				"Pull: 1 field to write as the accounts have them, in 1 file." +
				" Nothing on a platform changes.\n\n"
			if act.stdout != expStdout {
				t.Errorf(
					"stdout: %s",
					cmp.Diff(expStdout, act.stdout),
				)
			}
			if exp, act := edited, act.files["adfile.yaml"]; act != exp {
				t.Errorf(
					"adfile.yaml: %s",
					cmp.Diff(exp, act),
				)
			}
		})
	}
}

func TestPull(t *testing.T) {
	var (
		config = named + readGolden(t, "shared", "adfile.yaml")
		lock   = readGolden(t, "shared", "adfile.lock")
	)
	for _, test := range []struct {
		name string

		// edit is pairs of what the imported file has and what a person
		// wrote in its place, and exp pairs of what the imported file
		// has and what is there after.
		edit []string
		exp  []string

		// expStdout is what it says it writes, and expPlan the plan of
		// the files as they are after.
		expStdout string
		expPlan   string
		expStderr string
	}{
		{
			name: "fields of a campaign are as they were",
			edit: []string{
				"budget: 100/day", "budget: 120/day",
				"        target_cpa: 12.5\n", "",
				"      name: Manual\n", "      name: Manual\n      url_suffix: a=b\n",
				"      - google_search\n      - search_partners\n", "      - google_search\n",
			},
			expStdout: "adfile.yaml\n" +
				"  ~ campaign launch-search-us\n" +
				"      + google.budget: 100/day\n" +
				"      + google.bidding.target_cpa: 12.5\n" +
				"      + google.networks: [google_search, search_partners]\n" +
				"  ~ campaign manual\n" +
				"      - google.url_suffix\n" +
				"\n" +
				"Pull: 4 fields to write as the accounts have them, in 1 file." +
				" Nothing on a platform changes.\n\n",
			expPlan:   "No changes: the accounts are as adfile.yaml says.\n",
			expStderr: "Wrote adfile.yaml.\n",
		},
		{
			name: "what an ad group has otherwise than its group is the link's",
			edit: []string{
				"      cpc: 0.75\n", "      cpc: 0.9\n",
			},
			exp: []string{
				"      cpc: 0.75\n", "      cpc: 0.9\n",
				"  manual:\n    groups:\n    - use: exact\n",
				"  manual:\n    groups:\n    - use: exact\n      with:\n        google:\n          cpc: 0.75\n",
			},
			expStdout: "adfile.yaml\n" +
				"  ~ campaign manual\n" +
				"      + groups[0].with.google.cpc: 0.75\n" +
				"\n" +
				"Pull: 1 field to write as the accounts have them, in 1 file." +
				" Nothing on a platform changes.\n\n",
			expPlan:   "No changes: the accounts are as adfile.yaml says.\n",
			expStderr: "Wrote adfile.yaml.\n",
		},
		{
			name: "an object to make is left to be made",
			edit: []string{
				"    - use: exact\n", "    - use: exact\n    - use: generic\n      ads: [ship-faster]\n",
			},
			exp: []string{
				"    - use: exact\n", "    - use: exact\n    - use: generic\n      ads: [ship-faster]\n",
			},
			expPlan: "golden:plan-pull-create.txt",
			expStderr: "Not written: 2 objects that the plan creates or removes." +
				" What it creates is the configuration's to make, with `ad apply`;" +
				" what it removes is taken out of the lock by hand, or kept by" +
				" writing it again.\n" +
				"Nothing to write in adfile.yaml.\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			replace := func(pairs []string) string {
				s := config
				for i := 0; i+1 < len(pairs); i += 2 {
					if !strings.Contains(s, pairs[i]) {
						t.Fatalf("the file has not: %q", pairs[i])
					}
					s = strings.Replace(s, pairs[i], pairs[i+1], 1)
				}
				return s
			}
			env := map[string]string{
				"ADFILE_GOOGLE_CLIENT_SECRET": "client-secret",
				"ADFILE_GOOGLE_REFRESH_TOKEN": "refresh-token",
			}
			act := run(t, scenario{
				args: []string{
					"--google.client-id", "client",
					"pull", "--yes",
				},
				env: env,
				project: map[string]string{
					"adfile.yaml": replace(test.edit),
					"adfile.lock": lock,
				},
				noTerminal: true,
			})
			if act.exit != 0 {
				t.Fatalf("exit: %d; want 0: %s", act.exit, act.stderr)
			}
			if act.stderr != test.expStderr {
				t.Errorf(
					"stderr: %s",
					cmp.Diff(test.expStderr, act.stderr),
				)
			}
			if exp, act := replace(test.exp), act.files["adfile.yaml"]; act != exp {
				t.Errorf(
					"adfile.yaml: %s",
					cmp.Diff(exp, act),
				)
			}
			if act.stdout != test.expStdout {
				t.Errorf(
					"stdout: %s",
					cmp.Diff(test.expStdout, act.stdout),
				)
			}
			if act.files["adfile.lock"] != lock {
				t.Errorf("the lock is another")
			}
			again := run(t, scenario{
				args: []string{
					"--google.client-id", "client",
					"plan",
				},
				env: env,
				project: map[string]string{
					"adfile.yaml": act.files["adfile.yaml"],
					"adfile.lock": lock,
				},
			})
			exp := test.expPlan
			if name, golden := strings.CutPrefix(exp, "golden:"); golden {
				exp = readGolden(t, "shared", name)
			}
			if again.stdout != exp {
				t.Errorf(
					"plan after: %s",
					cmp.Diff(exp, again.stdout),
				)
			}
		})
	}
}
