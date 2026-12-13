package openai

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"adfile.dev/adfile"
	"adfile.dev/adfile/iso"
	"github.com/google/go-cmp/cmp"
)

// TestSchema holds that the platform's schema is one a configuration can
// be read by.
func TestSchema(t *testing.T) {
	schema := new(Platform).Schema()
	if err := schema.Check(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// TestImport holds that an account is read as the tree of its campaigns,
// without what is archived and what is of a kind that is not managed.
func TestImport(t *testing.T) {
	p, _ := fake(t, map[string]string{
		"GET /v1/campaigns": `{"data": [
			{
				"id": "cmpn_1", "name": "Launch", "status": "paused",
				"description": "The launch.", "bidding_type": "clicks",
				"start_time": 1798761600, "end_time": null,
				"budget": {"daily_spend_limit_micros": 50000000},
				"targeting": {
					"locations": {
						"countries": ["US", "GB"],
						"include": [
							{"id": "2000043", "type": "region", "country_code": "US", "name": "California"},
							{"id": "1000109", "type": "country", "country_code": "IT", "name": "Italy"},
							{"id": "1000232", "type": "country", "country_code": "US", "name": "United States"}
						]
					},
					"excluded_locations": {
						"countries": ["CA"],
						"include": [{"id": "1000076", "type": "country", "country_code": "FR", "name": "France"}]
					},
					"platforms": {"included": ["web", "ios_app"]}
				}
			},
			{"id": "cmpn_2", "name": "Old", "status": "archived", "budget": {}},
			{"id": "cmpn_3", "name": "Catalog", "status": "active", "mode": "product_feed", "budget": {}}
		], "last_id": "cmpn_3", "has_more": false}`,
		"GET /v1/ad_groups?campaign_id=cmpn_1": `{"data": [
			{
				"id": "adgrp_1", "name": "Builders", "status": "active",
				"description": null,
				"context_hints": ["message queues", "background jobs"],
				"bidding_config": {"billing_event_type": "click", "strategy": "fixed_bid", "max_bid_micros": 2500000}
			}
		], "has_more": false}`,
		"GET /v1/ads?ad_group_id=adgrp_1": `{"data": [
			{
				"id": "ad_1", "name": "Focus", "status": "active", "review_status": "approved",
				"creative": {
					"type": "chat_card", "title": "Stay focused", "body": "A simple message queue.",
					"file_id": "file_1", "image_url": "{base}/media/file_1.png",
					"target_url": "https://example.com/?ref=1&utm_medium=cpc&utm_source=chatgpt#top"
				}
			},
			{
				"id": "ad_2", "name": "Many", "status": "paused",
				"creative": {"type": "chat_card", "title": "Many", "body": "Images.", "images": [{}, {}, {}, {}]}
			},
			{"id": "ad_3", "name": "Gone", "status": "archived", "creative": {"type": "chat_card"}}
		], "has_more": false}`,
		"GET /media/file_1.png": "an image",
	})
	act, err := p.Import(t.Context(), adfile.ImportRequest{
		Account: "main",
		Settings: adfile.Block{
			"ad_account_id": "adacct_1",
		},
		Download: true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	exp := adfile.ImportResult{
		Tree: adfile.Tree{
			Campaigns: []adfile.TreeCampaign{
				{
					ID:   "cmpn_1",
					Name: "Launch",
					Campaign: adfile.Campaign{
						Geo: []iso.Country{
							iso.UnitedStates,
							iso.UnitedKingdom,
							iso.Italy,
						},
						Platforms: map[string]adfile.Block{
							Name: {
								"account":     "main",
								"name":        "Launch",
								"description": "The launch.",
								"paused":      true,
								"objective":   "clicks",
								"budget":      "50/day",
								"start_time":  "2027-01-01T00:00:00Z",
								"platforms": []any{
									"web", "ios_app",
								},
								"locations": []any{
									"2000043",
								},
								"excluded_countries": []any{
									"CA", "FR",
								},
							},
						},
					},
					Groups: []adfile.TreeGroup{
						{
							ID:   "adgrp_1",
							Name: "Builders",
							Group: adfile.Group{
								Platforms: map[string]adfile.Block{
									Name: {
										"name": "Builders",
										"bid": map[string]any{
											"event":    "click",
											"strategy": "fixed_bid",
											"amount":   "2.5",
										},
										"context_hints": []any{
											"message queues", "background jobs",
										},
									},
								},
							},
							Ads: []adfile.TreeAd{
								{
									ID:   "ad_1",
									Name: "Focus",
									Ad: adfile.Ad{
										URL: "https://example.com/?ref=1#top",
										Platforms: map[string]adfile.Block{
											Name: {
												"type":           "chat_card",
												"name":           "Focus",
												"title":          "Stay focused",
												"body":           "A simple message queue.",
												"image":          "file_1",
												"url_parameters": "utm_source=chatgpt&utm_medium=cpc",
												"review_status":  "approved",
											},
										},
									},
								},
							},
						},
					},
				},
			},
		},
		Assets: []adfile.ImportedAsset{
			{
				ID:   "file_1",
				Name: "Focus",
				Ext:  ".png",
				Data: []byte("an image"),
			},
		},
		Skipped: []string{
			`campaign "Launch", ad group "Builders": ad "Many", which has several images`,
			`campaign "Catalog", which is of the mode product_feed`,
		},
	}
	if diff := cmp.Diff(exp, act); diff != "" {
		t.Errorf("result (-want +got):\n%s", diff)
	}
}

// TestApply holds that changes are sent as the API takes them: an object
// by a POST, with what of it is set whole read first and sent back.
func TestApply(t *testing.T) {
	for _, test := range []struct {
		name    string
		changes []adfile.Change
		assets  map[string]adfile.ApplyAsset

		exp       []string
		expIDs    map[string]string
		expAssets map[string]string
	}{
		{
			name: "a campaign's budget, countries and platforms",
			changes: []adfile.Change{
				{
					Action: adfile.ActionUpdate,
					Kind:   adfile.KindCampaign,
					Path:   "launch",
					ID:     "cmpn_1",
					Fields: []adfile.FieldChange{
						{
							Name: "budget",
							To:   "75/day",
						},
						{
							Name: "paused",
							To:   false,
						},
						{
							Name: "geo",
							To:   []any{"us", "IT"},
						},
						{
							Name: "platforms",
							To:   []any{},
						},
					},
				},
			},
			exp: []string{
				`POST /v1/campaigns/cmpn_1 {"budget":{"daily_spend_limit_micros":75000000},"status":"active","targeting":{"custom_audiences":{"ids":["aud_1"]},"locations":{"countries":["US","IT"],"include":[{"id":"2000043","name":"California"}]},"platforms":null}}`,
			},
		},
		{
			name: "an ad group's bid amount",
			changes: []adfile.Change{
				{
					Action: adfile.ActionUpdate,
					Kind:   adfile.KindGroup,
					Path:   "launch/builders",
					ID:     "adgrp_1",
					Fields: []adfile.FieldChange{
						{
							Name: "bid.amount",
							To:   "3",
						},
						{
							Name: "context_hints",
							To:   []any{"queues"},
						},
					},
				},
			},
			exp: []string{
				`POST /v1/ad_groups/adgrp_1 {"bidding_config":{"billing_event_type":"click","max_bid_micros":3000000},"context_hints":["queues"]}`,
			},
		},
		{
			name: "an ad group's strategy",
			changes: []adfile.Change{
				{
					Action: adfile.ActionUpdate,
					Kind:   adfile.KindGroup,
					Path:   "launch/builders",
					ID:     "adgrp_1",
					Fields: []adfile.FieldChange{
						{
							Name: "bid.strategy",
							To:   "maximize_clicks",
						},
					},
				},
			},
			exp: []string{
				`POST /v1/ad_groups/adgrp_1 {"bidding_config":{"billing_event_type":"click","strategy":"maximize_clicks"}}`,
			},
		},
		{
			name: "an ad group's target",
			changes: []adfile.Change{
				{
					Action: adfile.ActionUpdate,
					Kind:   adfile.KindGroup,
					Path:   "launch/builders",
					ID:     "adgrp_1",
					Fields: []adfile.FieldChange{
						{
							Name: "bid.strategy",
							To:   "target_cpc",
						},
						{
							Name: "bid.amount",
							To:   "2",
						},
					},
				},
			},
			exp: []string{
				`POST /v1/ad_groups/adgrp_1 {"bidding_config":{"billing_event_type":"click","strategy":"target_cpc","target_micros":2000000}}`,
			},
		},
		{
			name: "an ad's title, parameters and image",
			changes: []adfile.Change{
				{
					Action: adfile.ActionUpdate,
					Kind:   adfile.KindAd,
					Path:   "launch/builders/focus",
					ID:     "ad_1",
					Fields: []adfile.FieldChange{
						{
							Name: "name",
							To:   "Focus 2",
						},
						{
							Name: "title",
							To:   "Keep your focus",
						},
						{
							Name: "url_parameters",
							To:   "utm_source=chatgpt",
						},
						{
							Name: "image",
							To:   "hero@abc",
						},
					},
				},
			},
			assets: map[string]adfile.ApplyAsset{
				"hero@abc": {
					Name: "hero",
					Data: []byte("\x89PNG\r\n\x1a\nan image"),
				},
			},
			exp: []string{
				`POST /v1/upload file=hero.png image/png 16`,
				`POST /v1/ads/ad_1 {"creative":{"body":"A simple message queue.","file_id":"file_new1","target_url":"https://example.com/?ref=1` + "\\u0026" + `utm_source=chatgpt","title":"Keep your focus","type":"chat_card"},"name":"Focus 2"}`,
			},
			expAssets: map[string]string{
				"file_new1": "hero@abc",
			},
		},
		{
			name: "a campaign made with what is under it",
			changes: []adfile.Change{
				{
					Action: adfile.ActionCreate,
					Kind:   adfile.KindCampaign,
					Path:   "new",
					Geo: []iso.Country{
						iso.UnitedStates,
					},
					Block: adfile.Block{
						"name":      "New",
						"objective": "clicks",
						"budget":    "500/lifetime",
						"platforms": []any{"web"},
					},
				},
				{
					Action: adfile.ActionCreate,
					Kind:   adfile.KindGroup,
					Path:   "new/builders",
					Block: adfile.Block{
						"paused": false,
						"bid": map[string]any{
							"event":    "click",
							"strategy": "fixed_bid",
							"amount":   "2",
						},
						"context_hints": []any{"queues"},
					},
				},
				{
					Action: adfile.ActionCreate,
					Kind:   adfile.KindAd,
					Path:   "new/builders/focus",
					URL:    "https://example.com/",
					Block: adfile.Block{
						"type":           "chat_card",
						"title":          "Stay focused",
						"body":           "A simple message queue.",
						"image":          "hero@abc",
						"url_parameters": "utm_source=chatgpt",
					},
				},
			},
			assets: map[string]adfile.ApplyAsset{
				"hero@abc": {
					ID:   "file_1",
					Name: "hero",
				},
			},
			exp: []string{
				`POST /v1/campaigns {"bidding_type":"clicks","budget":{"lifetime_spend_limit_micros":500000000},"name":"New","status":"active","targeting":{"locations":{"countries":["US"]},"platforms":{"included":["web"]}}}`,
				`POST /v1/ad_groups {"bidding_config":{"billing_event_type":"click","max_bid_micros":2000000,"strategy":"fixed_bid"},"campaign_id":"cmpn_new1","context_hints":["queues"],"name":"builders","status":"active"}`,
				`POST /v1/ads {"ad_group_id":"adgrp_new2","creative":{"body":"A simple message queue.","file_id":"file_1","target_url":"https://example.com/?utm_source=chatgpt","title":"Stay focused","type":"chat_card"},"name":"focus","status":"active"}`,
			},
			expIDs: map[string]string{
				"new":                "cmpn_new1",
				"new/builders":       "adgrp_new2",
				"new/builders/focus": "ad_new3",
			},
		},
		{
			name: "what goes with a campaign is not asked for",
			changes: []adfile.Change{
				{
					Action: adfile.ActionRemove,
					Kind:   adfile.KindCampaign,
					Path:   "launch",
					ID:     "cmpn_1",
				},
				{
					Action:  adfile.ActionRemove,
					Kind:    adfile.KindGroup,
					Path:    "launch/builders",
					ID:      "adgrp_1",
					Implied: true,
				},
			},
			exp: []string{
				`POST /v1/campaigns/cmpn_1/archive `,
			},
		},
		{
			name: "what is removed is archived",
			changes: []adfile.Change{
				{
					Action: adfile.ActionRemove,
					Kind:   adfile.KindAd,
					Path:   "launch/builders/focus",
					ID:     "ad_1",
				},
			},
			exp: []string{
				`POST /v1/ads/ad_1/archive `,
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			p, sent := fake(t, map[string]string{
				"GET /v1/campaigns/cmpn_1": `{
					"id": "cmpn_1",
					"targeting": {
						"locations": {
							"countries": ["US", "GB"],
							"include": [
								{"id": "2000043", "name": "California"},
								{"id": "1000109", "type": "country", "country_code": "IT", "name": "Italy"}
							]
						},
						"excluded_locations": null,
						"custom_audiences": {"ids": ["aud_1"]},
						"platforms": {"included": ["web"]}
					}
				}`,
				"GET /v1/ad_groups/adgrp_1": `{
					"id": "adgrp_1",
					"bidding_config": {"billing_event_type": "click", "strategy": "fixed_bid", "max_bid_micros": 2500000}
				}`,
				"GET /v1/ads/ad_1": `{
					"id": "ad_1",
					"creative": {
						"type": "chat_card", "title": "Stay focused", "body": "A simple message queue.",
						"file_id": "file_1",
						"target_url": "https://example.com/?ref=1&utm_medium=cpc"
					}
				}`,
			})
			res, err := p.Apply(t.Context(), adfile.ApplyRequest{
				Account: "main",
				Settings: adfile.Block{
					"ad_account_id": "adacct_1",
				},
				Changes: test.changes,
				Assets:  test.assets,
			})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if diff := cmp.Diff(test.exp, *sent); diff != "" {
				t.Errorf("requests (-want +got):\n%s", diff)
			}
			if test.expIDs == nil {
				test.expIDs = map[string]string{}
			}
			if diff := cmp.Diff(test.expIDs, res.IDs); diff != "" {
				t.Errorf("ids (-want +got):\n%s", diff)
			}
			if test.expAssets == nil {
				test.expAssets = map[string]string{}
			}
			if diff := cmp.Diff(test.expAssets, res.Assets); diff != "" {
				t.Errorf("assets (-want +got):\n%s", diff)
			}
		})
	}
}

// TestApplyOtherAccount holds that nothing is asked of an account that is
// not the one the key is of.
// TestIdempotencyKey holds that an object is made with the same key
// each time it is made as it is, so that the API gives the one it made,
// and with another where it says anything else or is another object.
func TestAdGroupBid(t *testing.T) {
	for _, test := range []struct {
		name        string
		body        string
		expStrategy string
		expAmount   int64
	}{
		{
			name:        "a fixed bid",
			body:        `{"bidding_config": {"billing_event_type": "click", "strategy": "fixed_bid", "max_bid_micros": 2000000}}`,
			expStrategy: "fixed_bid",
			expAmount:   2000000,
		},
		{
			name:        "a target",
			body:        `{"bidding_config": {"billing_event_type": "click", "target_strategy": "target_cpc", "target_micros": 2000000}}`,
			expStrategy: "target_cpc",
			expAmount:   2000000,
		},
		{
			name:        "one that maximizes",
			body:        `{"bidding_config": {"billing_event_type": "click", "strategy": "maximize_clicks"}}`,
			expStrategy: "maximize_clicks",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var g adGroup
			if err := json.Unmarshal([]byte(test.body), &g); err != nil {
				t.Fatal(err)
			}
			strategy, amount := g.bid()
			if act, exp := strategy, test.expStrategy; act != exp {
				t.Errorf("strategy: %q; want %q", act, exp)
			}
			if act, exp := amount, test.expAmount; act != exp {
				t.Errorf("amount: %d; want %d", act, exp)
			}
		})
	}
}

func TestIdempotencyKey(t *testing.T) {
	var keys []string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		fmt.Fprint(w, `{"id": "adgrp_1"}`)
	}))
	t.Cleanup(api.Close)
	p := &Platform{
		APIKey:   "key",
		Endpoint: api.URL,
	}
	for _, made := range []struct {
		object string
		body   map[string]any
	}{
		{
			object: "launch/openai/devs",
			body:   map[string]any{"name": "Devs", "campaign_id": "cmpn_1"},
		},
		{
			object: "launch/openai/devs",
			body:   map[string]any{"campaign_id": "cmpn_1", "name": "Devs"},
		},
		{
			object: "launch/openai/devs",
			body:   map[string]any{"name": "Developers", "campaign_id": "cmpn_1"},
		},
		{
			object: "launch/openai/devs",
			body:   map[string]any{"name": "Devs", "campaign_id": "cmpn_2"},
		},
		{
			object: "launch/openai/ops",
			body:   map[string]any{"name": "Devs", "campaign_id": "cmpn_1"},
		},
	} {
		_, err := create[map[string]any](t.Context(), p, "create group", "ad_groups", made.object, made.body)
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(keys) != 5 {
		t.Fatalf("requests: %d; want 5", len(keys))
	}
	if keys[0] == "" || len(keys[0]) > 255 {
		t.Errorf("key: %q; want 1 to 255 characters", keys[0])
	}
	if keys[1] != keys[0] {
		t.Errorf("key of the same object made again: %q; want %q", keys[1], keys[0])
	}
	for i, what := range map[int]string{
		2: "another name",
		3: "another parent",
		4: "another object",
	} {
		if keys[i] == keys[0] {
			t.Errorf("key of an object with %s: %q; want another", what, keys[i])
		}
	}
}

func TestApplyOtherAccount(t *testing.T) {
	p, sent := fake(t, nil)
	_, err := p.Apply(t.Context(), adfile.ApplyRequest{
		Account: "main",
		Settings: adfile.Block{
			"ad_account_id": "adacct_2",
		},
		Changes: []adfile.Change{
			{
				Action: adfile.ActionRemove,
				Kind:   adfile.KindCampaign,
				Path:   "launch",
				ID:     "cmpn_1",
			},
		},
	})
	exp := `openai ads: apply: the api key is of ad account "adacct_1", and the configuration has "adacct_2"`
	if err == nil || err.Error() != exp {
		t.Errorf("error: %v; want %s", err, exp)
	}
	if len(*sent) != 0 {
		t.Errorf("unexpected requests: %q", *sent)
	}
}

// TestNarrow holds what of a change is not made, and is said.
func TestNarrow(t *testing.T) {
	for _, test := range []struct {
		name   string
		change adfile.Change

		expOK   bool
		expLeft []string
	}{
		{
			name: "languages, and a budget's period",
			change: adfile.Change{
				Action: adfile.ActionUpdate,
				Kind:   adfile.KindCampaign,
				Fields: []adfile.FieldChange{
					{
						Name: "languages",
						To:   []any{"en"},
					},
					{
						Name: "budget",
						From: "50/day",
						To:   "500/lifetime",
					},
					{
						Name: "name",
						To:   "New",
					},
				},
			},
			expOK: true,
			expLeft: []string{
				"languages (OpenAI targets none)",
				"budget (a daily budget cannot be made one of a lifetime in place)",
			},
		},
		{
			name: "a campaign with no budget",
			change: adfile.Change{
				Action: adfile.ActionCreate,
				Kind:   adfile.KindCampaign,
				Block:  adfile.Block{},
			},
			expLeft: []string{
				"a campaign is not created without a budget",
			},
		},
		{
			name: "an ad group with no event to pay for",
			change: adfile.Change{
				Action: adfile.ActionCreate,
				Kind:   adfile.KindGroup,
				Block: adfile.Block{
					"bid": map[string]any{
						"amount": "2",
					},
				},
			},
			expLeft: []string{
				"an ad group is not created without bid.event: impression or click",
			},
		},
		{
			name: "an ad with no image",
			change: adfile.Change{
				Action: adfile.ActionCreate,
				Kind:   adfile.KindAd,
				URL:    "https://example.com",
				Block: adfile.Block{
					"title": "Ship faster",
					"body":  "Plan before you apply.",
				},
			},
			expLeft: []string{
				"an ad is not created without an image",
			},
		},
		{
			name: "an ad with an image",
			change: adfile.Change{
				Action: adfile.ActionCreate,
				Kind:   adfile.KindAd,
				URL:    "https://example.com",
				Block: adfile.Block{
					"title": "Ship faster",
					"body":  "Plan before you apply.",
					"image": "card@1a2b",
				},
			},
			expOK: true,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, ok, left := new(Platform).Narrow(test.change)
			if ok != test.expOK {
				t.Errorf("ok: %t; want %t", ok, test.expOK)
			}
			if diff := cmp.Diff(test.expLeft, left); diff != "" {
				t.Errorf("left (-want +got):\n%s", diff)
			}
		})
	}
}

// TestStats holds that a report is asked for by whole days of the
// account's time zone, and that the result says so where the period is
// not of whole days.
func TestStats(t *testing.T) {
	p, sent := fake(t, map[string]string{
		"GET /v1/ad_account/insights": `{"data": [
			{
				"id": "r1", "campaign_id": "cmpn_1", "campaign_name": "Launch",
				"ad_group_id": "adgrp_1", "ad_group_name": "Builders",
				"impressions": 1200, "clicks": 30, "spend": 12.345678, "conversions": 2
			}
		], "last_id": "r1", "has_more": false}`,
	})
	var (
		since = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
		until = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	)
	act, err := p.Stats(t.Context(), adfile.StatsRequest{
		Account: "main",
		Settings: adfile.Block{
			"ad_account_id": "adacct_1",
		},
		Kind:  adfile.KindGroup,
		Since: since,
		Until: until,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	newYork, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	exp := adfile.StatsResult{
		Rows: []adfile.StatsRow{
			{
				CampaignID:   "cmpn_1",
				CampaignName: "Launch",
				GroupID:      "adgrp_1",
				GroupName:    "Builders",
				Stats: adfile.Stats{
					Impressions: 1200,
					Clicks:      30,
					CostMicros:  12345678,
					Currency:    "USD",
					Conversions: 2,
				},
			},
		},
		Since: time.Date(2026, 10, 31, 0, 0, 0, 0, newYork),
		Until: time.Date(2026, 12, 1, 0, 0, 0, 0, newYork),
	}
	if diff := cmp.Diff(exp, act); diff != "" {
		t.Errorf("result (-want +got):\n%s", diff)
	}
	expSent := []string{
		`GET /v1/ad_account/insights?aggregation_level=ad_group` +
			`&fields[]=campaign.id&fields[]=campaign.name` +
			`&fields[]=ad_group.impressions&fields[]=ad_group.clicks&fields[]=ad_group.spend` +
			`&fields[]=conversions&fields[]=ad_group.id&fields[]=ad_group.name` +
			`&includes[]=zero_impression_items&limit=2000&time_granularity=none` +
			`&time_ranges[]={"since":"2026-10-31","timezone":"America/New_York","type":"date_range","until":"2026-11-30"}`,
	}
	if diff := cmp.Diff(expSent, *sent); diff != "" {
		t.Errorf("requests (-want +got):\n%s", diff)
	}
}

// fake is a platform that speaks to an API which answers each request
// with the answer it is given for it, by its method and path, and by its
// query where an answer is given for that. It keeps what is sent that is
// no reading of an object, and the reports asked for. What it makes has
// an id of its kind and its turn.
func fake(t *testing.T, answers map[string]string) (p *Platform, sent *[]string) {
	sent = new([]string)
	var made int
	keys := make(map[string]bool)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		if !strings.HasPrefix(r.URL.Path, "/media/") {
			if act, exp := r.Header.Get("Authorization"), "Bearer key"; act != exp {
				t.Errorf("header Authorization: %q; want %q", act, exp)
			}
		}
		query, err := urlUnescape(r.URL.RawQuery)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}
		key := r.Method + " " + r.URL.Path
		switch {
		case key == "GET /v1/ad_account":
			fmt.Fprint(w, `{"id": "adacct_1", "name": "Acme", "timezone": "America/New_York", "currency_code": "USD"}`)
			return
		case key == "GET /v1/ad_account/insights":
			*sent = append(*sent, key+"?"+query)
		case key == "POST /v1/upload":
			file, header, err := r.FormFile("file")
			if err != nil {
				t.Errorf("unexpected error: %v", err)
				return
			}
			data, _ := io.ReadAll(file)
			*sent = append(*sent, fmt.Sprintf(
				"%s file=%s %s %d",
				key, header.Filename, header.Header.Get("Content-Type"), len(data),
			))
			made++
			fmt.Fprintf(w, `{"file_id": "file_new%d"}`, made)
			return
		case r.Method == http.MethodPost:
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("unexpected error: %v", err)
			}
			*sent = append(*sent, key+" "+string(body))
			kind, creates := map[string]string{
				"/v1/campaigns": "cmpn",
				"/v1/ad_groups": "adgrp",
				"/v1/ads":       "ad",
			}[r.URL.Path]
			if creates {
				// Each object is made with a key of its own, without
				// which one that bids by itself is not made
				// (TestIdempotencyKey).
				key := r.Header.Get("Idempotency-Key")
				if key == "" || keys[key] {
					t.Errorf("header Idempotency-Key: %q; want one no other request had", key)
				}
				keys[key] = true
				made++
				fmt.Fprintf(w, `{"id": "%s_new%d"}`, kind, made)
				return
			}
			fmt.Fprint(w, `{}`)
			return
		}
		answer, has := answers[key+"?"+query]
		if !has {
			answer, has = answers[key]
		}
		if !has {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, strings.ReplaceAll(answer, "{base}", base))
	}))
	t.Cleanup(api.Close)

	return &Platform{
		APIKey:   "key",
		Endpoint: api.URL,
	}, sent
}

// urlUnescape is a query as it reads, without the page it asks for.
func urlUnescape(query string) (string, error) {
	var kept []string
	for pair := range strings.SplitSeq(query, "&") {
		if strings.HasPrefix(pair, "limit=500") || pair == "" {
			continue
		}
		kept = append(kept, pair)
	}
	return url.QueryUnescape(strings.Join(kept, "&"))
}
