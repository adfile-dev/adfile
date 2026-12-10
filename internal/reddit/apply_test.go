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

// TestApplyOwnPlaces holds that an ad group that no longer writes places
// of its own is left with its campaign's: those the campaign's change
// gave every ad group, or none.
func TestApplyOwnPlaces(t *testing.T) {
	const groups = `[` +
		`{"id": "g1", "campaign_id": "c1", "configured_status": "ACTIVE",` +
		` "targeting": {"geolocations": ["US"]}},` +
		`{"id": "g2", "campaign_id": "c1", "configured_status": "ACTIVE",` +
		` "targeting": {"geolocations": ["DE"]}}]`
	own := adfile.Change{
		Action: adfile.ActionUpdate,
		Kind:   adfile.KindGroup,
		Path:   "launch/ops",
		ID:     "g2",
		Fields: []adfile.FieldChange{
			{
				Name: "geolocations",
				From: []any{"DE"},
			},
		},
	}
	for _, test := range []struct {
		name    string
		changes []adfile.Change

		exp []string
	}{
		{
			name: "a campaign that has countries gave them to its ad groups",
			changes: []adfile.Change{
				{
					Action: adfile.ActionUpdate,
					Kind:   adfile.KindCampaign,
					Path:   "launch",
					ID:     "c1",
					Fields: []adfile.FieldChange{
						{
							Name: "geo",
							To:   []any{"US"},
						},
					},
				},
				own,
			},
			exp: []string{
				`PATCH /api/v3/ad_groups/g1 {"data":{"targeting":{"geolocations":["US"]}}}`,
				`PATCH /api/v3/ad_groups/g2 {"data":{"targeting":{"geolocations":["US"]}}}`,
			},
		},
		{
			name: "a campaign that has none leaves the ad group with none",
			changes: []adfile.Change{
				own,
			},
			exp: []string{
				`PATCH /api/v3/ad_groups/g2 {"data":{"targeting":{"geolocations":[]}}}`,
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
					fmt.Fprintf(w, `{"data": %s}`, groups)
					return
				}
				act = append(act, r.Method+" "+r.URL.Path+" "+string(body))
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
			if err != nil {
				t.Fatal(err)
			}
			if !cmp.Equal(test.exp, act) {
				t.Errorf(
					"requests: %s",
					cmp.Diff(test.exp, act),
				)
			}
		})
	}
}
