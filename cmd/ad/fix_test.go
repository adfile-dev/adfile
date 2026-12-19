package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestFix holds that fix writes UTM parameters where they are shared, in
// the files that have them, and changes no other line.
func TestFix(t *testing.T) {
	// What fix lists names files as the system writes a path.
	var (
		campaigns = named +
			"accounts:\n" +
			"  main:\n" +
			"    reddit:\n" +
			"      ad_account_id: a2_main\n" +
			"\n" +
			"# What runs.\n" +
			"campaigns:\n" +
			"  launch:\n" +
			"    groups:\n" +
			"    - use: builders\n" +
			"      ads:\n" +
			"      - one\n" +
			"      - two\n" +
			"    - use: keywords\n" +
			"      ads: [three, four]\n" +
			"    reddit:\n" +
			"      account: main\n" +
			"      objective: clicks\n" +
			"\n" +
			"groups:\n" +
			"  builders:\n" +
			"    reddit:\n" +
			"      name: Builders\n" +
			"  keywords:\n" +
			"    reddit:\n" +
			"      name: Keywords\n"
		ads = "" +
			"ads:\n" +
			"  one:\n" +
			"    utm:\n" +
			"      source: reddit\n" +
			"      campaign: builders\n" +
			"      content: one # the picture\n" +
			"    reddit:\n" +
			"      type: text\n" +
			"      headline: One\n" +
			"\n" +
			"  # The second of the builders'.\n" +
			"  two:\n" +
			"    utm: {source: reddit, campaign: builders, content: two}\n" +
			"    reddit:\n" +
			"      type: text\n" +
			"      headline: Two\n" +
			"\n" +
			"  three:\n" +
			"    utm:\n" +
			"      source: reddit\n" +
			"      campaign: keywords\n" +
			"    reddit:\n" +
			"      type: text\n" +
			"      headline: Three\n" +
			"\n" +
			"  four:\n" +
			"    utm:\n" +
			"      source: reddit\n" +
			"      campaign: keywords\n" +
			"    reddit:\n" +
			"      type: text\n" +
			"      headline: Four\n"

		fixedCampaigns = named +
			"accounts:\n" +
			"  main:\n" +
			"    reddit:\n" +
			"      ad_account_id: a2_main\n" +
			"\n" +
			"# What runs.\n" +
			"campaigns:\n" +
			"  launch:\n" +
			"    utm:\n" +
			"      source: reddit\n" +
			"    groups:\n" +
			"    - use: builders\n" +
			"      ads:\n" +
			"      - one\n" +
			"      - two\n" +
			"    - use: keywords\n" +
			"      ads: [three, four]\n" +
			"    reddit:\n" +
			"      account: main\n" +
			"      objective: clicks\n" +
			"\n" +
			"groups:\n" +
			"  builders:\n" +
			"    utm:\n" +
			"      campaign: builders\n" +
			"    reddit:\n" +
			"      name: Builders\n" +
			"  keywords:\n" +
			"    utm:\n" +
			"      campaign: keywords\n" +
			"    reddit:\n" +
			"      name: Keywords\n"
		fixedAds = "" +
			"ads:\n" +
			"  one:\n" +
			"    utm:\n" +
			"      content: one # the picture\n" +
			"    reddit:\n" +
			"      type: text\n" +
			"      headline: One\n" +
			"\n" +
			"  # The second of the builders'.\n" +
			"  two:\n" +
			"    utm:\n" +
			"      content: two\n" +
			"    reddit:\n" +
			"      type: text\n" +
			"      headline: Two\n" +
			"\n" +
			"  three:\n" +
			"    reddit:\n" +
			"      type: text\n" +
			"      headline: Three\n" +
			"\n" +
			"  four:\n" +
			"    reddit:\n" +
			"      type: text\n" +
			"      headline: Four\n"

		sameLock = "" +
			"reddit:\n" +
			"  launch: c1\n" +
			"  launch/builders: g1\n" +
			"  launch/builders/one: a1\n" +
			"  launch/keywords: g2\n" +
			"  launch/keywords/three: a3\n"

		listing = "" +
			filepath.Join("adfile.d", "ads.yaml") + "\n" +
			"  ~ ad four\n" +
			"      - utm.source: reddit\n" +
			"      - utm.campaign: keywords\n" +
			"  ~ ad one\n" +
			"      - utm.source: reddit\n" +
			"      - utm.campaign: builders\n" +
			"  ~ ad three\n" +
			"      - utm.source: reddit\n" +
			"      - utm.campaign: keywords\n" +
			"  ~ ad two\n" +
			"      - utm.source: reddit\n" +
			"      - utm.campaign: builders\n" +
			"adfile.yaml\n" +
			"  ~ campaign launch\n" +
			"      + utm.source: reddit\n" +
			"  ~ group builders\n" +
			"      + utm.campaign: builders\n" +
			"  ~ group keywords\n" +
			"      + utm.campaign: keywords\n" +
			"\n" +
			"Fix: 11 changes, in 2 files. Nothing on a platform changes.\n" +
			"\n"
	)
	for _, test := range []struct {
		name string
		scenario

		expStdout string
		expStderr string
		expExit   int

		// expFiles is the configuration's files afterwards.
		expFiles map[string]string
	}{
		{
			name: "agreed to",
			scenario: scenario{
				args: []string{
					"fix",
				},
				project: map[string]string{
					"adfile.yaml":       campaigns,
					"adfile.d/ads.yaml": ads,
				},
				answers: []string{
					"y",
				},
			},
			expStdout: listing,
			expStderr: "" +
				"Write 2 files? [y/N]: y\n" +
				"Wrote " + filepath.Join("adfile.d", "ads.yaml") + ".\n" +
				"Wrote adfile.yaml.\n",
			expFiles: map[string]string{
				"adfile.yaml":       fixedCampaigns,
				"adfile.d/ads.yaml": fixedAds,
			},
		},
		{
			name: "not agreed to",
			scenario: scenario{
				args: []string{
					"fix",
				},
				project: map[string]string{
					"adfile.yaml":       campaigns,
					"adfile.d/ads.yaml": ads,
				},
				answers: []string{
					"",
				},
			},
			expStdout: listing,
			expStderr: "" +
				"Write 2 files? [y/N]: \n" +
				"Nothing is written.\n",
			expFiles: map[string]string{
				"adfile.yaml":       campaigns,
				"adfile.d/ads.yaml": ads,
			},
		},
		{
			name: "without a terminal",
			scenario: scenario{
				args: []string{
					"fix",
				},
				project: map[string]string{
					"adfile.yaml":       campaigns,
					"adfile.d/ads.yaml": ads,
				},
				noTerminal: true,
			},
			expStdout: listing,
			expStderr: "nothing is written: pass --yes to write without being asked\n",
			expExit:   2,
			expFiles: map[string]string{
				"adfile.yaml":       campaigns,
				"adfile.d/ads.yaml": ads,
			},
		},
		{
			name: "without a terminal, told to",
			scenario: scenario{
				args: []string{
					"fix", "--yes",
				},
				project: map[string]string{
					"adfile.yaml":       campaigns,
					"adfile.d/ads.yaml": ads,
				},
				noTerminal: true,
			},
			expStdout: listing,
			expStderr: "" +
				"Wrote " + filepath.Join("adfile.d", "ads.yaml") + ".\n" +
				"Wrote adfile.yaml.\n",
			expFiles: map[string]string{
				"adfile.yaml":       fixedCampaigns,
				"adfile.d/ads.yaml": fixedAds,
			},
		},
		{
			name: "nothing to fix",
			scenario: scenario{
				args: []string{
					"fix",
				},
				project: map[string]string{
					"adfile.yaml":       fixedCampaigns,
					"adfile.d/ads.yaml": fixedAds,
				},
			},
			expStderr: "Nothing to fix in the configuration.\n",
			expFiles: map[string]string{
				"adfile.yaml":       fixedCampaigns,
				"adfile.d/ads.yaml": fixedAds,
			},
		},
		{
			// Three is one but for the parameter its group shares, and
			// is one once that is the group's. The lock has its ad by
			// the name of one afterwards, and the id it had.
			name: "ads that are the same once their parameters are shared",
			scenario: scenario{
				args: []string{
					"fix", "--yes",
				},
				project: map[string]string{
					"adfile.yaml": campaigns,
					"adfile.d/ads.yaml": strings.Replace(ads,
						"      campaign: keywords\n"+
							"    reddit:\n"+
							"      type: text\n"+
							"      headline: Three\n",
						"      campaign: keywords\n"+
							"      content: one\n"+
							"    reddit:\n"+
							"      type: text\n"+
							"      headline: One\n",
						1,
					),
					"adfile.lock": sameLock,
				},
				noTerminal: true,
			},
			expStdout: "" +
				filepath.Join("adfile.d", "ads.yaml") + "\n" +
				"  ~ ad four\n" +
				"      - utm.source: reddit\n" +
				"      - utm.campaign: keywords\n" +
				"  ~ ad one\n" +
				"      - utm.source: reddit\n" +
				"      - utm.campaign: builders\n" +
				"  - ad three: the same as ad one, which is linked in its place\n" +
				"  ~ ad two\n" +
				"      - utm.source: reddit\n" +
				"      - utm.campaign: builders\n" +
				"adfile.yaml\n" +
				"  ~ campaign launch\n" +
				"      + utm.source: reddit\n" +
				"      ~ ad three -> one\n" +
				"  ~ group builders\n" +
				"      + utm.campaign: builders\n" +
				"  ~ group keywords\n" +
				"      + utm.campaign: keywords\n" +
				"\n" +
				"Fix: 11 changes, in 2 files. Nothing on a platform changes.\n" +
				"\n",
			expStderr: "" +
				"Wrote " + filepath.Join("adfile.d", "ads.yaml") + ".\n" +
				"Wrote adfile.yaml.\n" +
				"Wrote adfile.lock: renamed 1 path.\n",
			expFiles: map[string]string{
				"adfile.yaml": strings.Replace(fixedCampaigns, "ads: [three, four]", "ads: [one, four]", 1),
				"adfile.d/ads.yaml": strings.Replace(fixedAds,
					""+
						"  three:\n"+
						"    reddit:\n"+
						"      type: text\n"+
						"      headline: Three\n"+
						"\n",
					"",
					1,
				),
				"adfile.lock": "" +
					"# Written by adfile: the id on each platform of every object of the\n" +
					"# configuration. Keep it with the configuration, and do not edit it.\n" +
					"reddit:\n" +
					"  launch: c1\n" +
					"  launch/builders: g1\n" +
					"  launch/builders/one: a1\n" +
					"  launch/keywords: g2\n" +
					"  launch/keywords/one: a3\n",
			},
		},
		{
			// No file has defaults: they are written to adfile.yaml,
			// after the project's name.
			name: "countries that every campaign has, and languages that one has",
			scenario: scenario{
				args: []string{
					"fix", "--yes",
				},
				project: map[string]string{
					"adfile.yaml": named,
					"adfile.d/reddit.yaml": "" +
						"accounts:\n" +
						"  main:\n" +
						"    reddit:\n" +
						"      ad_account_id: a2_main\n" +
						"\n" +
						"campaigns:\n" +
						"  launch:\n" +
						"    # Where it runs.\n" +
						"    geo:\n" +
						"    - IT\n" +
						"    - FR\n" +
						"    languages:\n" +
						"    - it\n" +
						"    reddit:\n" +
						"      account: main\n" +
						"      objective: clicks\n" +
						"\n" +
						"  relaunch:\n" +
						"    geo: [FR, IT]\n" +
						"    reddit:\n" +
						"      account: main\n" +
						"      objective: clicks\n",
				},
				noTerminal: true,
			},
			expStdout: "" +
				filepath.Join("adfile.d", "reddit.yaml") + "\n" +
				"  ~ campaign launch\n" +
				"      - geo: [IT, FR]\n" +
				"  ~ campaign relaunch\n" +
				"      - geo: [FR, IT]\n" +
				"adfile.yaml\n" +
				"  ~ defaults\n" +
				"      + geo: [IT, FR]\n" +
				"\n" +
				"Fix: 3 changes, in 2 files. Nothing on a platform changes.\n" +
				"\n",
			expStderr: "" +
				"Wrote " + filepath.Join("adfile.d", "reddit.yaml") + ".\n" +
				"Wrote adfile.yaml.\n",
			expFiles: map[string]string{
				"adfile.yaml": named +
					"defaults:\n" +
					"  geo:\n" +
					"  - IT\n" +
					"  - FR\n",
				"adfile.d/reddit.yaml": "" +
					"accounts:\n" +
					"  main:\n" +
					"    reddit:\n" +
					"      ad_account_id: a2_main\n" +
					"\n" +
					"campaigns:\n" +
					"  launch:\n" +
					"    languages:\n" +
					"    - it\n" +
					"    reddit:\n" +
					"      account: main\n" +
					"      objective: clicks\n" +
					"\n" +
					"  relaunch:\n" +
					"    reddit:\n" +
					"      account: main\n" +
					"      objective: clicks\n",
			},
		},
		{
			name: "an object that is written on one line",
			scenario: scenario{
				args: []string{
					"fix",
				},
				project: map[string]string{
					"adfile.yaml": campaigns,
					"adfile.d/ads.yaml": "" +
						"ads:\n" +
						"  one: {utm: {source: reddit}, reddit: {type: text, headline: One}}\n" +
						"  two: {utm: {source: reddit}, reddit: {type: text, headline: Two}}\n" +
						"  three: {utm: {source: reddit}, reddit: {type: text, headline: Three}}\n" +
						"  four: {utm: {source: reddit}, reddit: {type: text, headline: Four}}\n",
				},
			},
			expStderr: filepath.Join("adfile.d", "ads.yaml") +
				": line 5: ads.four: it is written on one line, which is not changed:" +
				" write each of its fields on a line of its own\n",
			expExit: 1,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			act := run(t, test.scenario)
			if act.exit != test.expExit {
				t.Errorf("exit: %d; want %d", act.exit, test.expExit)
			}
			if act.stdout != test.expStdout {
				t.Errorf(
					"stdout: %s",
					cmp.Diff(test.expStdout, act.stdout),
				)
			}
			if act.stderr != test.expStderr {
				t.Errorf(
					"stderr: %s",
					cmp.Diff(test.expStderr, act.stderr),
				)
			}
			for name, exp := range test.expFiles {
				if diff := cmp.Diff(exp, act.files[name]); diff != "" {
					t.Errorf("%s (-want +got):\n%s", name, diff)
				}
			}
		})
	}
}
