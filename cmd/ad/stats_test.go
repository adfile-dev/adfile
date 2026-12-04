package main

import (
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestStats holds that stats asks each platform for the period, and prints
// what it is told under the names the configuration has.
func TestStats(t *testing.T) {
	var (
		googleConfig = readGolden(t, "shared", "adfile.yaml")
		googleLock   = readGolden(t, "shared", "adfile.lock")
		redditConfig = readGolden(t, "reddit", "adfile.yaml")
		redditLock   = readGolden(t, "reddit", "adfile.lock")
		image        = readGolden(t, "reddit", "media/promo.png")
	)
	for _, test := range []struct {
		name string
		scenario

		expStdout string
		expStderr string
		expExit   int

		// expReports is the reports that are asked for.
		expReports []string
	}{
		{
			// A campaign the lock does not have is named as Google names
			// it, and one that Google has no row of has a row of nothing.
			// The account is of New York: November of UTC starts there
			// at eight in the evening of a day and ends at seven of
			// another, of which the hours within are added to the days
			// between.
			name: "the campaigns of a Google Ads account",
			scenario: scenario{
				args: []string{
					"--google.client-id", "client",
					"stats", "--since", "2026-11-01", "--until", "2026-12-01", "--utc",
				},
				project: map[string]string{
					"adfile.yaml": googleConfig,
					"adfile.lock": googleLock,
				},
			},
			expStdout: "" +
				"PLATFORM  CAMPAIGN            IMPRESSIONS  CLICKS  CTR   COST    CPC   CONVERSIONS  CURRENCY\n" +
				"google    Made by hand        500          5       1.00  2.50    0.50  0.00         USD\n" +
				"google    launch-search-us    12050        305     2.53  153.50  0.50  12.50        USD\n" +
				"google    manual              0            0       -     0.00    -     0.00         -\n" +
				"google    retarget-search-us  4000         0       -     0.00    -     0.00         USD\n",
			expStderr: "Stats of 2026-11-01 00:00 to 2026-12-01 00:00 UTC, by campaign.\n",
			expReports: []string{
				"google 1234567890 FROM campaign WHERE segments.date = '2026-10-31'",
				"google 1234567890 FROM campaign WHERE segments.date = '2026-11-30'",
				"google 1234567890 FROM campaign WHERE segments.date BETWEEN '2026-11-01' AND '2026-11-29'",
			},
		},
		{
			// Google has an ad's numbers by the day: the days of New York
			// that the period has a part of.
			name: "the ads of a Google Ads account, as JSON",
			scenario: scenario{
				args: []string{
					"--google.client-id", "client",
					"stats", "--by", "ad", "--since", "2026-11-01", "--until", "2026-12-01", "--utc",
					"-o", "json", "--compact",
				},
				project: map[string]string{
					"adfile.yaml": googleConfig,
					"adfile.lock": googleLock,
				},
			},
			expStdout: "" +
				`{"platform":"google","account":"main","campaign":"launch-search-us","group":"brand","ad":"9777","managed":false,"impressions":3000,"clicks":50,"ctr":1.67,"cost":30.5,"cpc":0.61,"cpm":10.17,"conversions":2.5,"cpa":12.2,"currency":"USD"}` + "\n" +
				`{"platform":"google","account":"main","campaign":"launch-search-us","group":"brand","ad":"ship-faster","managed":true,"impressions":9000,"clicks":250,"ctr":2.78,"cost":120,"cpc":0.48,"cpm":13.33,"conversions":10,"cpa":12,"currency":"USD"}` + "\n" +
				`{"platform":"google","account":"main","campaign":"launch-search-us","group":"generic","ad":"ship-faster","managed":true,"impressions":0,"clicks":0,"cost":0,"conversions":0}` + "\n" +
				`{"platform":"google","account":"main","campaign":"retarget-search-us","group":"brand","ad":"ship-faster-2","managed":true,"impressions":0,"clicks":0,"cost":0,"conversions":0}` + "\n",
			expStderr: "" +
				"Stats of 2026-11-01 00:00 to 2026-12-01 00:00 UTC, by ad.\n" +
				"Account \"main\" has these by the day alone: its rows are of 2026-10-31 00:00 to 2026-12-01 00:00 EST.\n",
			expReports: []string{
				"google 1234567890 FROM ad_group_ad WHERE segments.date BETWEEN '2026-10-31' AND '2026-11-30'",
			},
		},
		{
			// It is twenty past ten of UTC, so now is eleven, and the
			// person reads it an hour ahead.
			name: "the ad groups of a Reddit Ads account, of a time ago, as CSV",
			scenario: scenario{
				args: []string{
					"--reddit.client-id", "app",
					"stats", "--by", "group", "--since", "2d", "--until", "1d",
					"--output", "csv", "--columns", "campaign,group,removed,clicks,cost,cpa,currency",
				},
				env: map[string]string{
					"ADFILE_REDDIT_CLIENT_SECRET": "app-secret",
					"ADFILE_REDDIT_REFRESH_TOKEN": "refresh-token",
				},
				project: map[string]string{
					"adfile.yaml":      redditConfig,
					"adfile.lock":      redditLock,
					"assets/promo.png": image,
				},
			},
			expStdout: "" +
				"campaign,group,removed,clicks,cost,cpa,currency\n" +
				"brand,brand,,0,0.00,,\n" +
				"launch,devs,,310,82.10,20.52,EUR\n" +
				"launch,g9,true,40,9.50,,EUR\n" +
				"launch,ops,true,95,31.40,,EUR\n",
			expStderr: "Stats of 2026-11-30 12:00 to 2026-12-01 12:00 CET, by group.\n",
			// An ad group that was removed is asked for of its own, as
			// the report has no row of it: g9, which no listing names
			// any more. One the report has too is counted once, and is
			// said to be removed all the same.
			expReports: []string{
				`reddit a2_main {"data":{"breakdowns":["CAMPAIGN_ID","AD_GROUP_ID"],"ends_at":"2026-12-01T11:00:00Z","fields":["IMPRESSIONS","CLICKS","SPEND","CURRENCY","KEY_CONVERSION_TOTAL_COUNT"],"filter":"ad_group:effective_status==DELETED,ad_group:effective_status==ARCHIVED","starts_at":"2026-11-30T11:00:00Z"}}`,
				`reddit a2_main {"data":{"breakdowns":["CAMPAIGN_ID","AD_GROUP_ID"],"ends_at":"2026-12-01T11:00:00Z","fields":["IMPRESSIONS","CLICKS","SPEND","CURRENCY","KEY_CONVERSION_TOTAL_COUNT"],"starts_at":"2026-11-30T11:00:00Z"}}`,
			},
		},
		{
			// A day is the person's: yesterday starts at eleven in the
			// evening of UTC.
			name: "yesterday, as the person has it",
			scenario: scenario{
				args: []string{
					"--reddit.client-id", "app",
					"stats", "--since", "yesterday", "--until", "today",
					"--output", "csv", "--columns", "campaign,clicks",
				},
				env: map[string]string{
					"ADFILE_REDDIT_CLIENT_SECRET": "app-secret",
					"ADFILE_REDDIT_REFRESH_TOKEN": "refresh-token",
				},
				project: map[string]string{
					"adfile.yaml":      redditConfig,
					"adfile.lock":      redditLock,
					"assets/promo.png": image,
				},
			},
			expStdout: "" +
				"campaign,clicks\n" +
				"brand,0\n" +
				"launch,12\n",
			expStderr: "Stats of 2026-12-01 00:00 to 2026-12-02 00:00 CET, by campaign.\n",
			expReports: []string{
				`reddit a2_main {"data":{"breakdowns":["CAMPAIGN_ID"],"ends_at":"2026-12-01T23:00:00Z","fields":["IMPRESSIONS","CLICKS","SPEND","CURRENCY","KEY_CONVERSION_TOTAL_COUNT"],"starts_at":"2026-11-30T23:00:00Z"}}`,
			},
		},
		{
			name: "a time that is none",
			scenario: scenario{
				args: []string{
					"stats", "--since", "soon",
				},
				project: map[string]string{
					"adfile.yaml": googleConfig,
					"adfile.lock": googleLock,
				},
			},
			expStderr: "--since: \"soon\" is not a time: write how long ago, as 2d or 36h, a day, as 2026-11-01, a day and a time, as '2026-11-01 15:00', or now, today or yesterday\n",
			expExit:   2,
		},
		{
			name: "a kind that is none",
			scenario: scenario{
				args: []string{
					"stats", "--by", "keyword",
				},
				project: map[string]string{
					"adfile.yaml": googleConfig,
					"adfile.lock": googleLock,
				},
			},
			expStderr: "--by: \"keyword\" is not a kind of object: there are campaign, group and ad\n",
			expExit:   2,
		},
		{
			name: "a period that ends before it starts",
			scenario: scenario{
				args: []string{
					"stats", "--since", "2026-11-30", "--until", "2026-11-01",
				},
				project: map[string]string{
					"adfile.yaml": googleConfig,
					"adfile.lock": googleLock,
				},
			},
			expStderr: "--since 2026-11-30 00:00 is not before --until 2026-11-01 00:00\n",
			expExit:   2,
		},
		{
			// No credentials of Google are given, and none are needed.
			name: "a platform that is not named is not asked",
			scenario: scenario{
				args: []string{
					"stats", "--platform", "reddit",
					"--since", "2026-11-01", "--until", "2026-12-01", "--utc",
				},
				project: map[string]string{
					"adfile.yaml": googleConfig,
					"adfile.lock": googleLock,
				},
				noTerminal: true,
			},
			expStdout: "PLATFORM  CAMPAIGN  IMPRESSIONS  CLICKS  CTR  COST  CPC  CONVERSIONS  CURRENCY\n",
			expStderr: "The configuration has no account of \"reddit\".\n" +
				"Stats of 2026-11-01 00:00 to 2026-12-01 00:00 UTC, by campaign.\n",
		},
		{
			name: "a platform that is none",
			scenario: scenario{
				args: []string{
					"stats", "--platform", "google,bing",
				},
				project: map[string]string{
					"adfile.yaml": googleConfig,
					"adfile.lock": googleLock,
				},
			},
			expStderr: "--platform: \"bing\" is not a platform: there are google, openai, reddit\n",
			expExit:   2,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			if test.scenario.env == nil {
				test.scenario.env = map[string]string{
					"ADFILE_GOOGLE_CLIENT_SECRET": "client-secret",
					"ADFILE_GOOGLE_REFRESH_TOKEN": "refresh-token",
				}
			}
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
			slices.Sort(act.reports)
			if diff := cmp.Diff(test.expReports, act.reports); diff != "" {
				t.Errorf("reports (-want +got):\n%s", diff)
			}
		})
	}
}
