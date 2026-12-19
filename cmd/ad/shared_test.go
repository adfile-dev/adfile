package main

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"strings"
	"testing"

	"adfile.dev/adfile/internal/yaml"
	"github.com/google/go-cmp/cmp"
)

// TestShared holds what campaigns share, a budget and a list of negative
// keywords, through an import of testdata/sharing and the plans of what
// it wrote.
func TestShared(t *testing.T) {
	env := map[string]string{
		"ADFILE_GOOGLE_CLIENT_SECRET": "client-secret",
		"ADFILE_GOOGLE_REFRESH_TOKEN": "refresh-token",
	}
	rows := filepath.Join(golden, "sharing")
	imported := run(t, scenario{
		args: []string{
			"--google.client-id", "client",
			"import", "google",
			"--customer-id", "123-456-7890",
			"--login-customer-id", "111-222-3333",
			"--account", "side",
		},
		env:  env,
		rows: rows,
		project: map[string]string{
			"adfile.yaml": named,
		},
	})
	if imported.exit != 0 {
		t.Fatalf("import: exit %d: %s", imported.exit, imported.stderr)
	}
	var (
		config = imported.files["adfile.d/google.yaml"]
		lock   = imported.files["adfile.lock"]
	)
	if exp := sharingConfig; config != exp {
		t.Errorf(
			"adfile.d/google.yaml: %s",
			cmp.Diff(exp, config),
		)
	}
	if exp := sharingLock; lock != exp {
		t.Errorf(
			"adfile.lock: %s",
			cmp.Diff(exp, lock),
		)
	}
	if exp := sharingImported; imported.stderr != exp {
		t.Errorf(
			"stderr: %s",
			cmp.Diff(exp, imported.stderr),
		)
	}

	for _, test := range []struct {
		name string

		// args are the command's, "plan" when there are none, and edit
		// is pairs of what the imported file has and what it has in its
		// place.
		args []string
		edit []string

		expStdout string
		expStderr string
		expExit   int
	}{
		{
			name:      "what import wrote is what the account has",
			expStdout: "No changes: the accounts are as the configuration says.\n",
		},
		{
			name: "a shared budget of another amount",
			edit: []string{
				"amount: 200/day", "amount: 250/day",
			},
			expStdout: "google\n" +
				"  ~ budget search-us\n" +
				"      ~ amount: 200/day → 250/day\n" +
				"\n" +
				"Plan: 0 to create, 1 to change, 0 to remove.\n",
		},
		{
			name: "a keyword more in a list, and a list taken off a campaign",
			edit: []string{
				"      - text: jobs\n        match: broad\n",
				"      - text: jobs\n        match: broad\n" +
					"      - text: careers\n        match: broad\n",
				"      - shared: competitors\n      - shared: job-seekers\n",
				"      - shared: competitors\n",
			},
			expStdout: "google\n" +
				"  ~ negative_keyword_list job-seekers\n" +
				"      ~ keywords:\n" +
				"          + {text: careers, match: broad}\n" +
				"  ~ campaign generic-us\n" +
				"      ~ negative_keywords:\n" +
				"          - {shared: job-seekers}\n" +
				"\n" +
				"Plan: 0 to create, 2 to change, 0 to remove.\n",
		},
		{
			name: "a campaign that takes a budget of its own",
			edit: []string{
				"      name: Generic | US\n      type: search\n      budget:\n        shared: search-us\n",
				"      name: Generic | US\n      type: search\n      budget: 50/day\n",
			},
			expStdout: "google\n" +
				"  ~ campaign generic-us\n" +
				"      ~ budget: {shared: search-us} → 50/day\n" +
				"\n" +
				"Plan: 0 to create, 1 to change, 0 to remove.\n",
		},
		{
			name: "a budget the configuration no longer has",
			edit: []string{
				"  nobody-s-yet:\n    google:\n      account: side\n" +
					"      name: Nobody's yet\n      amount: 15/day\n\n",
				"",
			},
			expStdout: "google\n" +
				"  - budget nobody-s-yet {\n" +
				"      account: side\n" +
				"      name: Nobody's yet\n" +
				"      amount: 15/day\n" +
				"  }\n" +
				"\n" +
				"Plan: 0 to create, 0 to change, 1 to remove.\n",
		},
		{
			name: "a shared budget is counted once against the limit",
			// The two campaigns that share 200/day and the one that has
			// 30/day of its own: the budget no campaign has is not one
			// the campaigns may spend.
			edit: []string{
				"  side:\n",
				"  side:\n    max_budget: 280/day\n",
				"amount: 200/day", "amount: 250/day",
			},
			expStdout: "google\n" +
				"  ~ budget search-us\n" +
				"      ~ amount: 200/day → 250/day\n" +
				"\n" +
				"Plan: 0 to create, 1 to change, 0 to remove.\n",
		},
		{
			name: "and is over a lower one",
			edit: []string{
				"  side:\n",
				"  side:\n    max_budget: 279.99/day\n",
				"amount: 200/day", "amount: 250/day",
			},
			expStdout: "google\n" +
				"  ~ budget search-us\n" +
				"      ~ amount: 200/day → 250/day\n" +
				"\n" +
				"Plan: 0 to create, 1 to change, 0 to remove.\n",
			expStderr: "account \"side\": its campaigns' budgets are 280/day," +
				" over its max_budget of 279.99/day\n" +
				"This plan is not applied: write lower budgets, or a higher" +
				" max_budget for the account\n",
		},
		{
			name: "a budget no section has",
			edit: []string{
				"      name: Brand | US\n      type: search\n      budget:\n        shared: search-us\n",
				"      name: Brand | US\n      type: search\n      budget:\n        shared: search-eu\n",
			},
			expStderr: filepath.Join("adfile.d", "google.yaml") +
				": campaigns.brand-us.google: no budget \"search-eu\" in budgets\n",
			expExit: 1,
		},
		{
			name: "a list of another account",
			edit: []string{
				"  side:\n",
				"  other:\n    google:\n      customer_id: '5550001111'\n\n  side:\n",
				"      account: side\n      name: Competitors\n",
				"      account: other\n      name: Competitors\n",
			},
			expStderr: filepath.Join("adfile.d", "google.yaml") + ": campaigns.brand-us.google:" +
				" negative_keyword_list \"competitors\" is of account \"other\", and not of \"side\"\n",
			expExit: 1,
		},
		{
			name: "a field that is not written is its default, and is compared",
			edit: []string{
				"      name: Alone\n      paused: true\n",
				"      name: Alone\n",
				"      negative_keywords:\n      - text: free\n        match: broad\n" +
					"      - shared: competitors\n      - shared: job-seekers\n",
				"",
			},
			expStdout: "google\n" +
				"  ~ campaign alone\n" +
				"      ~ paused: true → false\n" +
				"  ~ campaign generic-us\n" +
				"      ~ negative_keywords:\n" +
				"          - {text: free, match: broad}\n" +
				"          - {shared: competitors}\n" +
				"          - {shared: job-seekers}\n" +
				"\n" +
				"Plan: 0 to create, 2 to change, 0 to remove.\n",
		},
		{
			name: "one that has to be there is an error where the file is read",
			edit: []string{
				"      name: Alone\n      paused: true\n      type: search\n      budget: 30/day\n",
				"      name: Alone\n      paused: true\n      type: search\n",
			},
			expStderr: filepath.Join("adfile.d", "google.yaml") +
				": line 44: campaigns.alone.google.budget: required\n",
			expExit: 1,
		},
		{
			name: "a budget and a campaign that are new",
			edit: []string{
				"budgets:\n",
				"budgets:\n  eu:\n    google:\n      account: side\n" +
					"      name: Search EU\n      amount: 80/day\n\n",
				"      name: Alone\n      paused: true\n      type: search\n      budget: 30/day\n",
				"      name: Alone\n      paused: true\n      type: search\n      budget:\n        shared: eu\n",
			},
			expStdout: "google\n" +
				"  + budget eu {\n" +
				"      account: side\n" +
				"      name: Search EU\n" +
				"      amount: 80/day\n" +
				"  }\n" +
				"  ~ campaign alone\n" +
				"      ~ budget: 30/day → {shared: eu}\n" +
				"\n" +
				"Plan: 1 to create, 1 to change, 0 to remove.\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			edited := config
			for i := 0; i+1 < len(test.edit); i += 2 {
				if strings.Count(edited, test.edit[i]) != 1 {
					t.Fatalf("the file has not once: %q", test.edit[i])
				}
				edited = strings.Replace(edited, test.edit[i], test.edit[i+1], 1)
			}
			args := test.args
			if args == nil {
				args = []string{"plan"}
			}
			act := run(t, scenario{
				args: append([]string{"--google.client-id", "client"}, args...),
				env:  env,
				rows: rows,
				project: map[string]string{
					"adfile.yaml":          named,
					"adfile.d/google.yaml": edited,
					"adfile.lock":          lock,
				},
			})
			if act.exit != test.expExit {
				t.Errorf("exit: %d; want %d", act.exit, test.expExit)
			}
			if act.stdout != test.expStdout {
				t.Errorf(
					"stdout: %s",
					cmp.Diff(test.expStdout, act.stdout),
				)
			}
			// The command that applies a plan is said with the plan's
			// id, which other tests hold.
			said, _, _ := strings.Cut(act.stderr, "\nTo apply this plan")
			if act := said; act != test.expStderr {
				t.Errorf(
					"stderr: %s",
					cmp.Diff(test.expStderr, act),
				)
			}
			if len(act.mutations) > 0 {
				t.Errorf("mutations: %q; want none", act.mutations)
			}
		})
	}
}

// TestSharedApply holds what an apply sends to make what campaigns share
// what the files say, and what the lock has of it afterwards.
func TestSharedApply(t *testing.T) {
	const (
		prefix = "customers/1234567890/"
		ok     = "\nChecking account \"side\" on Google Ads... ok\n" +
			"Applying to account \"side\" on Google Ads... ok\n"
	)
	for _, test := range []struct {
		name string

		// edit is pairs of what the imported file has and what it has
		// in its place.
		edit []string

		// expOps is the operations of the request, each as it is sent.
		// expLock is the paths the lock has after and had not before,
		// with their ids, and expForgotten those it has no longer.
		expOps       []string
		expLock      map[string]string
		expForgotten []string
		expStderr    string
	}{
		{
			name: "a shared budget of another amount and name",
			edit: []string{
				"      name: Search US\n      amount: 200/day\n",
				"      name: Search\n      amount: 250/day\n",
			},
			expOps: []string{
				`{"campaignBudgetOperation":{"update":{"amountMicros":250000000,"name":"Search",` +
					`"resourceName":"` + prefix + `campaignBudgets/900"},"updateMask":"name,amount_micros"}}`,
			},
			expStderr: ok + "Applied 1 change. `ad plan` shows what is left.\n",
		},
		{
			name: "a list's keywords, and a list taken off a campaign",
			edit: []string{
				"      - text: acme rival\n        match: phrase\n",
				"      - text: acme rival\n        match: exact\n",
				"      - shared: competitors\n      - shared: job-seekers\n",
				"      - shared: competitors\n",
			},
			// A keyword of another match type is another keyword.
			expOps: []string{
				`{"sharedCriterionOperation":{"remove":"` + prefix + `sharedCriteria/700~1"}}`,
				`{"sharedCriterionOperation":{"create":{"keyword":{"matchType":"EXACT","text":"acme rival"},` +
					`"sharedSet":"` + prefix + `sharedSets/700"}}}`,
				`{"campaignSharedSetOperation":{"remove":"` + prefix + `campaignSharedSets/202~701"}}`,
			},
			expStderr: ok + "Applied 2 changes. `ad plan` shows what is left.\n",
		},
		{
			name: "a new budget, and a campaign that takes it for its own",
			edit: []string{
				"budgets:\n",
				"budgets:\n  eu:\n    google:\n      account: side\n" +
					"      name: Search EU\n      amount: 80/day\n\n",
				"      name: Alone\n      paused: true\n      type: search\n      budget: 30/day\n",
				"      name: Alone\n      paused: true\n      type: search\n      budget:\n        shared: eu\n",
			},
			expOps: []string{
				`{"campaignBudgetOperation":{"create":{"amountMicros":80000000,"explicitlyShared":true,` +
					`"name":"Search EU","resourceName":"` + prefix + `campaignBudgets/-1"}}}`,
				`{"campaignOperation":{"update":{"campaignBudget":"` + prefix + `campaignBudgets/-1",` +
					`"resourceName":"` + prefix + `campaigns/203"},"updateMask":"campaign_budget"}}`,
			},
			expLock: map[string]string{
				"@budget/eu": "9000",
			},
			expStderr: ok + "Applied 2 changes. `ad plan` shows what is left.\n",
		},
		{
			name: "a campaign that leaves a shared budget for one of its own",
			edit: []string{
				"      name: Generic | US\n      type: search\n      budget:\n        shared: search-us\n",
				"      name: Generic | US\n      type: search\n      budget: 50/day\n",
			},
			expOps: []string{
				`{"campaignBudgetOperation":{"create":{"amountMicros":50000000,"deliveryMethod":"STANDARD",` +
					`"explicitlyShared":false,"name":"Generic | US budget",` +
					`"resourceName":"` + prefix + `campaignBudgets/-1"}}}`,
				`{"campaignOperation":{"update":{"campaignBudget":"` + prefix + `campaignBudgets/-1",` +
					`"resourceName":"` + prefix + `campaigns/202"},"updateMask":"campaign_budget"}}`,
			},
			expStderr: ok + "Applied 1 change. `ad plan` shows what is left.\n",
		},
		{
			name: "a new list with its keywords, put on a campaign",
			edit: []string{
				"negative_keywords:\n  competitors:\n",
				"negative_keywords:\n  cheap:\n    google:\n      account: side\n      name: Cheap\n" +
					"      keywords:\n      - text: free\n        match: broad\n\n  competitors:\n",
				"      - shared: competitors\n\n",
				"      - shared: competitors\n      - shared: cheap\n\n",
			},
			expOps: []string{
				`{"sharedSetOperation":{"create":{"name":"Cheap","resourceName":"` + prefix + `sharedSets/-1",` +
					`"type":"NEGATIVE_KEYWORDS"}}}`,
				`{"sharedCriterionOperation":{"create":{"keyword":{"matchType":"BROAD","text":"free"},` +
					`"sharedSet":"` + prefix + `sharedSets/-1"}}}`,
				`{"campaignSharedSetOperation":{"create":{"campaign":"` + prefix + `campaigns/201",` +
					`"sharedSet":"` + prefix + `sharedSets/-1"}}}`,
			},
			expLock: map[string]string{
				"@negative_keyword_list/cheap": "5000",
			},
			expStderr: ok + "Applied 2 changes. `ad plan` shows what is left.\n",
		},
		{
			name: "a budget and a list taken out of the files",
			edit: []string{
				"  nobody-s-yet:\n    google:\n      account: side\n" +
					"      name: Nobody's yet\n      amount: 15/day\n\n",
				"",
				"  job-seekers:\n    google:\n      account: side\n      name: Job seekers\n" +
					"      keywords:\n      - text: jobs\n        match: broad\n\n",
				"",
				"      - shared: competitors\n      - shared: job-seekers\n",
				"      - shared: competitors\n",
			},
			// The campaign lets go of the list before the list goes.
			expOps: []string{
				`{"campaignSharedSetOperation":{"remove":"` + prefix + `campaignSharedSets/202~701"}}`,
				`{"campaignBudgetOperation":{"remove":"` + prefix + `campaignBudgets/905"}}`,
				`{"sharedSetOperation":{"remove":"` + prefix + `sharedSets/701"}}`,
			},
			expForgotten: []string{
				"@budget/nobody-s-yet",
				"@negative_keyword_list/job-seekers",
			},
			expStderr: "\n2 objects taken out of the configuration will be removed for good," +
				" with what is under them. This cannot be undone: to stop one and keep it," +
				" leave it in the configuration with `paused: true`.\n" +
				ok + "Applied 3 changes. `ad plan` shows what is left.\n",
		},
		{
			name: "a new campaign that shares a budget and a list",
			edit: []string{
				"campaigns:\n",
				"campaigns:\n  aaa:\n    geo:\n    - US\n    google:\n      account: side\n" +
					"      name: New\n      type: search\n      budget:\n        shared: search-us\n" +
					"      bidding:\n        strategy: manual_cpc\n      networks:\n      - google_search\n" +
					"      eu_political_ads: false\n      negative_keywords:\n      - shared: competitors\n\n",
			},
			// No budget is made for it, and the list is put on it once
			// it is there.
			expOps: []string{
				`{"campaignOperation":{"create":{"advertisingChannelType":"SEARCH",` +
					`"campaignBudget":"` + prefix + `campaignBudgets/900",` +
					`"containsEuPoliticalAdvertising":"DOES_NOT_CONTAIN_EU_POLITICAL_ADVERTISING",` +
					`"manualCpc":{},"name":"New","networkSettings":{"targetContentNetwork":false,` +
					`"targetGoogleSearch":true,"targetPartnerSearchNetwork":false,"targetSearchNetwork":false},` +
					`"resourceName":"` + prefix + `campaigns/-2","status":"ENABLED"}}}`,
				`{"campaignCriterionOperation":{"create":{"campaign":"` + prefix + `campaigns/-2",` +
					`"location":{"geoTargetConstant":"geoTargetConstants/2840"}}}}`,
				`{"campaignSharedSetOperation":{"create":{"campaign":"` + prefix + `campaigns/-2",` +
					`"sharedSet":"` + prefix + `sharedSets/700"}}}`,
			},
			expLock: map[string]string{
				"aaa": "6000",
			},
			expStderr: ok + "Applied 1 change. `ad plan` shows what is left.\n",
		},
		{
			name: "a budget that is not by the day",
			edit: []string{
				"amount: 200/day", "amount: 6000/month",
			},
			expStderr: "\nNot applied by this version of adfile:\n" +
				"  budget search-us: it takes an amount a day, as 100/day\n" +
				"\nNothing to apply.\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			config, lock := importSharing(t)
			for i := 0; i+1 < len(test.edit); i += 2 {
				if strings.Count(config, test.edit[i]) != 1 {
					t.Fatalf("the file has not once: %q", test.edit[i])
				}
				config = strings.Replace(config, test.edit[i], test.edit[i+1], 1)
			}
			act := run(t, scenario{
				args: []string{
					"--google.client-id", "client",
					"apply", "--yes",
				},
				env:        sharingEnv,
				rows:       filepath.Join(golden, "sharing"),
				noTerminal: true,
				project: map[string]string{
					"adfile.yaml":          named,
					"adfile.d/google.yaml": config,
					"adfile.lock":          lock,
				},
			})
			if act.exit != 0 {
				t.Errorf("exit: %d; want 0", act.exit)
			}
			if act.stderr != test.expStderr {
				t.Errorf(
					"stderr: %s",
					cmp.Diff(test.expStderr, act.stderr),
				)
			}
			// The request is sent twice, to be checked and to be made,
			// and is the same but for that.
			var ops []string
			if len(act.mutations) > 0 {
				var made struct {
					MutateOperations []json.RawMessage `json:"mutateOperations"`
				}
				last := act.mutations[len(act.mutations)-1]
				if err := json.Unmarshal([]byte(last), &made); err != nil {
					t.Fatal(err)
				}
				for _, op := range made.MutateOperations {
					ops = append(ops, string(op))
				}
			}
			if !cmp.Equal(test.expOps, ops) {
				t.Errorf(
					"operations: %s",
					cmp.Diff(test.expOps, ops),
				)
			}
			before, err := yaml.DecodeLock(strings.NewReader(lock))
			if err != nil {
				t.Fatal(err)
			}
			after, err := yaml.DecodeLock(strings.NewReader(act.files["adfile.lock"]))
			if err != nil {
				t.Fatal(err)
			}
			exp := before["google"]
			maps.Copy(exp, test.expLock)
			for _, path := range test.expForgotten {
				delete(exp, path)
			}
			if !cmp.Equal(exp, after["google"]) {
				t.Errorf(
					"lock: %s",
					cmp.Diff(exp, after["google"]),
				)
			}
		})
	}
}

// sharingEnv is the credentials the tests of testdata/sharing run with.
var sharingEnv = map[string]string{
	"ADFILE_GOOGLE_CLIENT_SECRET": "client-secret",
	"ADFILE_GOOGLE_REFRESH_TOKEN": "refresh-token",
}

// importSharing imports testdata/sharing into a project and returns the
// configuration and the lock it wrote.
func importSharing(t *testing.T) (config, lock string) {
	t.Helper()
	act := run(t, scenario{
		args: []string{
			"--google.client-id", "client",
			"import", "google",
			"--customer-id", "123-456-7890",
			"--login-customer-id", "111-222-3333",
			"--account", "side",
		},
		env:  sharingEnv,
		rows: filepath.Join(golden, "sharing"),
		project: map[string]string{
			"adfile.yaml": named,
		},
	})
	if act.exit != 0 {
		t.Fatalf("import: exit %d: %s", act.exit, act.stderr)
	}
	return act.files["adfile.d/google.yaml"], act.files["adfile.lock"]
}

// sharingConfig is what an import of testdata/sharing writes.
const sharingConfig = `accounts:
  side:
    google:
      customer_id: '1234567890'
      login_customer_id: '1112223333'

budgets:
  nobody-s-yet:
    google:
      account: side
      name: Nobody's yet
      amount: 15/day

  search-us:
    google:
      account: side
      name: Search US
      amount: 200/day

negative_keywords:
  competitors:
    google:
      account: side
      name: Competitors
      keywords:
      - text: acme rival
        match: phrase
      - text: other tool
        match: exact

  job-seekers:
    google:
      account: side
      name: Job seekers
      keywords:
      - text: jobs
        match: broad

campaigns:
  alone:
    geo:
    - US
    google:
      account: side
      name: Alone
      paused: true
      type: search
      budget: 30/day
      bidding:
        strategy: manual_cpc
      networks:
      - google_search

  brand-us:
    geo:
    - US
    google:
      account: side
      name: Brand | US
      type: search
      budget:
        shared: search-us
      bidding:
        strategy: manual_cpc
      networks:
      - google_search
      negative_keywords:
      - shared: competitors

  generic-us:
    geo:
    - US
    google:
      account: side
      name: Generic | US
      type: search
      budget:
        shared: search-us
      bidding:
        strategy: manual_cpc
      networks:
      - google_search
      negative_keywords:
      - text: free
        match: broad
      - shared: competitors
      - shared: job-seekers
`

const sharingLock = `# Written by adfile: the id on each platform of every object of the
# configuration. Keep it with the configuration, and do not edit it.
google:
  '@budget/nobody-s-yet': '905'
  '@budget/search-us': '900'
  '@negative_keyword_list/competitors': '700'
  '@negative_keyword_list/job-seekers': '701'
  alone: '203'
  brand-us: '201'
  generic-us: '202'
`

var sharingImported = "Wrote " + filepath.Join("adfile.d", "google.yaml") + " and adfile.lock:" +
	" 3 campaigns, 0 groups, 0 ads.\n"
