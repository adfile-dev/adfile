package google

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestClientSearch(t *testing.T) {
	for _, test := range []struct {
		name string

		// pages are the responses to the search requests, in order: a
		// status and a body each.
		pages []response

		// token is the response to the token exchange.
		token response

		exp    []string
		expErr string
	}{
		{
			name: "pages are followed to the last",
			token: response{
				status: http.StatusOK,
				body:   `{"access_token": "access", "expires_in": 3600}`,
			},
			pages: []response{
				{
					status: http.StatusOK,
					body: `{"results": [{"campaign": {"id": "1", "name": "a"}}],` +
						` "nextPageToken": "page-1"}`,
				},
				{
					status: http.StatusOK,
					body:   `{"results": [{"campaign": {"id": 2, "name": "b"}}]}`,
				},
			},
			exp: []string{"1 a", "2 b"},
		},
		{
			name: "an api error names its details and request",
			token: response{
				status: http.StatusOK,
				body:   `{"access_token": "access", "expires_in": 3600}`,
			},
			pages: []response{
				{
					status: http.StatusBadRequest,
					body: `{"error": {"code": 400, "message": "Request contains an invalid argument.",` +
						` "details": [{"errors": [{"message": "Unrecognized field."}],` +
						` "requestId": "abc"}]}}`,
				},
			},
			expErr: "google ads: search: Request contains an invalid argument.:" +
				" Unrecognized field. (request abc)",
		},
		{
			name: "an answer that is not the api's is printed as it is",
			token: response{
				status: http.StatusOK,
				body:   `{"access_token": "access", "expires_in": 3600}`,
			},
			pages: []response{
				{
					status: http.StatusBadGateway,
					body:   "upstream is down\n",
				},
			},
			expErr: "google ads: search: 502 Bad Gateway: upstream is down",
		},
		{
			name: "a refused refresh token",
			token: response{
				status: http.StatusBadRequest,
				body:   `{"error": "invalid_grant", "error_description": "Token has been expired or revoked."}`,
			},
			expErr: "google ads: refresh access token: 400 Bad Request" +
				" invalid_grant Token has been expired or revoked.",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var (
				tokens     int
				pages      int
				pageTokens []string
			)
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/token" {
					tokens++
					w.WriteHeader(test.token.status)
					fmt.Fprint(w, test.token.body)
					return
				}
				var body struct {
					PageToken string `json:"pageToken"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				pageTokens = append(pageTokens, body.PageToken)
				if pages == len(test.pages) {
					t.Errorf("unexpected request %d", pages+1)
					return
				}
				w.WriteHeader(test.pages[pages].status)
				fmt.Fprint(w, test.pages[pages].body)
				pages++
			}))
			defer api.Close()

			c := &Platform{
				Endpoint:      api.URL,
				TokenEndpoint: api.URL + "/token",
			}
			var (
				act    []string
				actErr string
			)
			rows := c.search(t.Context(), searchRequest{
				CustomerID: "1234567890",
				Query:      "SELECT campaign.id FROM campaign",
			})
			for r, err := range rows {
				if err != nil {
					actErr = err.Error()
					break
				}
				act = append(act, fmt.Sprintf("%d %s", r.Campaign.ID, r.Campaign.Name))
			}
			if actErr != test.expErr {
				t.Errorf("error: %q; want %q", actErr, test.expErr)
			}
			if !cmp.Equal(test.exp, act) {
				t.Errorf(
					"rows: %s",
					cmp.Diff(test.exp, act),
				)
			}
			if act, exp := pages, len(test.pages); act != exp {
				t.Errorf("requests: %d; want %d", act, exp)
			}
			// Each request carries the token the page before it returned.
			for i, act := range pageTokens {
				exp := ""
				if i > 0 {
					exp = fmt.Sprintf("page-%d", i)
				}
				if act != exp {
					t.Errorf("page token of request %d: %q; want %q", i+1, act, exp)
				}
			}
			if tokens > 1 {
				t.Errorf("token exchanges: %d; want at most 1", tokens)
			}
		})
	}
}

func TestDecimal(t *testing.T) {
	for _, test := range []struct {
		name   string
		micros integer
		exp    string
	}{
		{
			name:   "whole",
			micros: 100_000_000,
			exp:    "100",
		},
		{
			name:   "cents",
			micros: 2_550_000,
			exp:    "2.55",
		},
		{
			name:   "a micro",
			micros: 1,
			exp:    "0.000001",
		},
		{
			name: "zero",
			exp:  "0",
		},
		{
			name:   "negative",
			micros: -1_500_000,
			exp:    "-1.5",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			if act := decimal(test.micros); act != test.exp {
				t.Errorf("decimal: %q; want %q", act, test.exp)
			}
		})
	}
}

type response struct {
	status int
	body   string
}
