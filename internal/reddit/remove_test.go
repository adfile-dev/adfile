package reddit

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"adfile.dev/adfile"
	"github.com/google/go-cmp/cmp"
)

// TestRemove holds that what is removed for good is asked for as Reddit
// takes it: a campaign archived, and what goes with it not asked for at
// all.
func TestRemove(t *testing.T) {
	for _, test := range []struct {
		name    string
		delete  bool
		changes []adfile.Change

		exp []string
	}{
		{
			name:   "a campaign, with its ad group",
			delete: true,
			changes: []adfile.Change{
				{
					Action: adfile.ActionRemove,
					Kind:   adfile.KindCampaign,
					Path:   "old",
					ID:     "c1",
				},
				{
					Action:  adfile.ActionRemove,
					Kind:    adfile.KindGroup,
					Path:    "old/devs",
					ID:      "g1",
					Implied: true,
				},
			},
			exp: []string{
				`PATCH /api/v3/campaigns/c1 {"data":{"configured_status":"ARCHIVED"}}`,
			},
		},
		{
			name:   "an ad",
			delete: true,
			changes: []adfile.Change{
				{
					Action: adfile.ActionRemove,
					Kind:   adfile.KindAd,
					Path:   "launch/devs/promo",
					ID:     "a1",
				},
			},
			exp: []string{
				`PATCH /api/v3/ads/a1 {"data":{"configured_status":"DELETED"}}`,
			},
		},
		{
			name: "a campaign that is paused and left",
			changes: []adfile.Change{
				{
					Action: adfile.ActionRemove,
					Kind:   adfile.KindCampaign,
					Path:   "old",
					ID:     "c1",
				},
			},
			exp: []string{
				`PATCH /api/v3/campaigns/c1 {"data":{"configured_status":"PAUSED"}}`,
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var act []string
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/token" {
					fmt.Fprint(w, `{"access_token": "access", "expires_in": 3600}`)
					return
				}
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Errorf("unexpected error: %v", err)
				}
				if r.Method != http.MethodGet {
					act = append(act, r.Method+" "+r.URL.Path+" "+string(body))
				}
				fmt.Fprint(w, `{"data": {}}`)
			}))
			defer api.Close()

			p := &Platform{
				ClientID:      "app",
				ClientSecret:  "secret",
				RefreshToken:  "refresh",
				Endpoint:      api.URL,
				TokenEndpoint: api.URL + "/token",
			}
			_, err := p.Apply(t.Context(), adfile.ApplyRequest{
				Account: "main",
				Settings: adfile.Block{
					"ad_account_id": "a2_main",
				},
				Changes: test.changes,
				Delete:  test.delete,
			})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if diff := cmp.Diff(test.exp, act); diff != "" {
				t.Errorf("requests (-want +got):\n%s", diff)
			}
		})
	}
}
