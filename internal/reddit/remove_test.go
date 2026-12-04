package reddit

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"adfile.dev/adfile"
	"github.com/google/go-cmp/cmp"
)

// TestRemove holds that what is removed is asked for as Reddit takes
// it: a campaign archived, what goes with it not asked for at all, and
// an ad paused before it is deleted.
func TestRemove(t *testing.T) {
	for _, test := range []struct {
		name    string
		changes []adfile.Change

		// refused says that Reddit deletes nothing, and ads is the ads
		// it lists then, as JSON.
		refused bool
		ads     string

		exp []string
	}{
		{
			name: "a campaign, with its ad group",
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
			name: "an ad",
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
			// Reddit deletes no ad that runs, so one it refuses is
			// paused and asked for again, and is left to an apply
			// after where that is refused too.
			name:    "an ad that runs, which is refused",
			refused: true,
			ads:     `[{"id": "a1", "configured_status": "ACTIVE"}]`,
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
				`PATCH /api/v3/ads/a1 {"data":{"configured_status":"PAUSED"}}`,
				`PATCH /api/v3/ads/a1 {"data":{"configured_status":"DELETED"}}`,
			},
		},
		{
			// To pause is to change, and what was changed lately is
			// not deleted: one that is paused is not paused again.
			name:    "an ad that is paused, which is refused",
			refused: true,
			ads:     `[{"id": "a1", "configured_status": "PAUSED"}]`,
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
				if r.Method == http.MethodGet {
					fmt.Fprintf(w, `{"data": %s}`, test.ads)
					return
				}
				act = append(act, r.Method+" "+r.URL.Path+" "+string(body))
				if test.refused && strings.Contains(string(body), "DELETED") {
					w.WriteHeader(http.StatusBadRequest)
					fmt.Fprint(w, `{"error": {"message": "Bad request"}}`)
					return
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
			})
			if (err != nil) != test.refused {
				t.Fatalf("error: %v; want one: %t", err, test.refused)
			}
			if diff := cmp.Diff(test.exp, act); diff != "" {
				t.Errorf("requests (-want +got):\n%s", diff)
			}
		})
	}
}
