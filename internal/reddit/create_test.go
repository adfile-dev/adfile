package reddit

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"adfile.dev/adfile"
)

// TestCreateGroup holds that an ad group is made with a time it starts at,
// which Reddit makes none without: the one written, and otherwise now.
func TestCreateGroup(t *testing.T) {
	for _, test := range []struct {
		name  string
		block adfile.Block

		// campaign is what the plan changes of the group's campaign
		// before the group is made.
		campaign []adfile.FieldChange

		exp    string
		expGeo []string
	}{
		{
			name:  "no start time",
			block: adfile.Block{},
			exp:   "2026-12-01T19:30:00Z",
		},
		{
			name:  "a campaign that is given countries",
			block: adfile.Block{},
			campaign: []adfile.FieldChange{
				{
					Name: "geo",
					To:   []any{"IT", "US"},
				},
			},
			exp:    "2026-12-01T19:30:00Z",
			expGeo: []string{"IT", "US"},
		},
		{
			name: "a start time",
			block: adfile.Block{
				"start_time": "2027-01-01T00:00:00Z",
			},
			exp: "2027-01-01T00:00:00Z",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var sent struct {
				Data struct {
					StartTime string `json:"start_time"`
					Targeting struct {
						Geolocations []string `json:"geolocations"`
					} `json:"targeting"`
				} `json:"data"`
			}
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method + " " + r.URL.Path {
				case "POST /token":
					fmt.Fprint(w, `{"access_token": "access", "expires_in": 3600}`)
				case "POST /api/v3/ad_accounts/a2_main/ad_groups":
					if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
						t.Errorf("unexpected error: %v", err)
					}
					w.WriteHeader(http.StatusCreated)
					fmt.Fprint(w, `{"data": {"id": "g1"}}`)
				default:
					fmt.Fprint(w, `{"data": []}`)
				}
			}))
			defer api.Close()

			p := &Platform{
				ClientID:      "app",
				ClientSecret:  "secret",
				RefreshToken:  "refresh",
				Endpoint:      api.URL,
				TokenEndpoint: api.URL + "/token",
				now: func() time.Time {
					return time.Date(2026, 12, 1, 20, 30, 0, 0, time.FixedZone("CET", 3600))
				},
			}
			block := adfile.Block{
				"bid": map[string]any{
					"strategy": "bidless",
					"type":     "cpc",
				},
			}
			maps.Copy(block, test.block)
			var changes []adfile.Change
			if test.campaign != nil {
				changes = append(changes, adfile.Change{
					Action: adfile.ActionUpdate,
					Kind:   adfile.KindCampaign,
					Path:   "launch",
					ID:     "c1",
					Fields: test.campaign,
				})
			}
			changes = append(changes, adfile.Change{
				Action:   adfile.ActionCreate,
				Kind:     adfile.KindGroup,
				Path:     "launch/devs",
				ParentID: "c1",
				Block:    block,
			})
			res, err := p.Apply(t.Context(), adfile.ApplyRequest{
				Account: "main",
				Settings: adfile.Block{
					"ad_account_id": "a2_main",
				},
				Changes: changes,
			})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if act, exp := res.IDs["launch/devs"], "g1"; act != exp {
				t.Errorf("id: %q; want %q", act, exp)
			}
			if act := sent.Data.StartTime; act != test.exp {
				t.Errorf("start_time: %q; want %q", act, test.exp)
			}
			if act := sent.Data.Targeting.Geolocations; !slices.Equal(act, test.expGeo) {
				t.Errorf("geolocations: %q; want %q", act, test.expGeo)
			}
		})
	}
}

// TestCreateAd holds that an ad is made after the job that makes its post
// is done, however long that takes, and is not made of a job that fails.
func TestCreateAd(t *testing.T) {
	for _, test := range []struct {
		name string

		// statuses is what the job says each time it is asked after,
		// the first being the answer to its creation.
		statuses []string

		expID  string
		expErr string
	}{
		{
			name:     "a job that is done at once",
			statuses: []string{"SUCCESS"},
			expID:    "ad1",
		},
		{
			name:     "a job that takes a while",
			statuses: []string{"QUEUED", "PROCESSING", "SUCCESS"},
			expID:    "ad1",
		},
		{
			name:     "a job that fails",
			statuses: []string{"QUEUED", "CLIENT_ERROR"},
			expErr: "reddit ads: create post: the headline is too long" +
				" (ad launch/devs/new; 0 of 1 changes were made before it, and the account keeps them)",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var asked int
			job := func(w http.ResponseWriter) {
				status := test.statuses[min(asked, len(test.statuses)-1)]
				asked++
				switch status {
				case "SUCCESS":
					fmt.Fprintf(w, `{"data": {"id": "job1", "status": %q, "post_id": "t3_new", "error_message": null}}`, status)
				case "CLIENT_ERROR":
					fmt.Fprintf(w, `{"data": {"id": "job1", "status": %q, "post_id": null, "error_message": "the headline is too long"}}`, status)
				default:
					fmt.Fprintf(w, `{"data": {"id": "job1", "status": %q, "post_id": null, "error_message": null}}`, status)
				}
			}
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method + " " + r.URL.Path {
				case "POST /token":
					fmt.Fprint(w, `{"access_token": "access", "expires_in": 3600}`)
				case "POST /api/v3/profiles/t2_me/structured_posts/jobs":
					w.WriteHeader(http.StatusCreated)
					job(w)
				case "GET /api/v3/structured_posts/jobs/job1":
					job(w)
				case "POST /api/v3/ad_accounts/a2_main/ads":
					w.WriteHeader(http.StatusCreated)
					fmt.Fprint(w, `{"data": {"id": "ad1"}}`)
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
					http.NotFound(w, r)
				}
			}))
			defer api.Close()

			p := &Platform{
				ClientID:      "app",
				ClientSecret:  "secret",
				RefreshToken:  "refresh",
				Endpoint:      api.URL,
				TokenEndpoint: api.URL + "/token",
				poll:          time.Millisecond,
			}
			res, err := p.Apply(t.Context(), adfile.ApplyRequest{
				Account: "main",
				Settings: adfile.Block{
					"ad_account_id": "a2_main",
					"profile_id":    "t2_me",
				},
				Changes: []adfile.Change{
					{
						Action:   adfile.ActionCreate,
						Kind:     adfile.KindAd,
						Path:     "launch/devs/new",
						ParentID: "g1",
						Block: adfile.Block{
							"type":     "text",
							"headline": "A headline",
							"body":     "A body.",
						},
					},
				},
			})
			var actErr string
			if err != nil {
				actErr = err.Error()
			}
			if actErr != test.expErr {
				t.Fatalf("error: %q; want %q", actErr, test.expErr)
			}
			if act := res.IDs["launch/devs/new"]; act != test.expID {
				t.Errorf("id: %q; want %q", act, test.expID)
			}
			if act, exp := asked, len(test.statuses); act != exp {
				t.Errorf("job asked after %d times; want %d", act, exp)
			}
		})
	}
}
