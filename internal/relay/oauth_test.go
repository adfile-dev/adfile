package relay

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"adfile.dev/adfile/internal/tunnel"
)

// TestPairing holds the whole of a pairing: an agent sends a person to
// the relay's page, the person types the code there at the tunnel, the
// machine answers, and the agent exchanges what the person is sent back
// with for a token that reaches the tunnel.
func TestPairing(t *testing.T) {
	for _, test := range []struct {
		name string

		// grant is the grant the machine makes, none where empty.
		grant string

		// expLocation is what the address the person is sent back to
		// begins with. expStatus is what a tool's call with the token is
		// answered, where there is a token.
		expLocation string
		expStatus   int
	}{
		{
			name:        "the person lets the agent in",
			grant:       "g1",
			expLocation: "https://agent.example/callback?code=",
			expStatus:   http.StatusOK,
		},
		{
			name:        "the person says no",
			expLocation: "https://agent.example/callback?error=access_denied&iss=https%3A%2F%2Frelay.example&state=s1",
		},
		{
			name:        "the machine forgot the grant since",
			grant:       "g2",
			expLocation: "https://agent.example/callback?code=",
			expStatus:   http.StatusUnauthorized,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFixture(t, 0)
			srv := httptest.NewServer(f.relay.Handler(t.Context(), HandlerRequest{}))
			defer srv.Close()

			agent, location := f.pairOnce(t, srv, test.grant)
			if !strings.HasPrefix(location, test.expLocation) {
				t.Fatalf("location: %s; want it to begin with %s", location, test.expLocation)
			}
			if agent.Nonce == "" {
				t.Errorf("nonce: none; want one of the pairing")
			}
			exp := tunnel.Agent{
				ClientID:     agentID,
				ClientName:   "Agent",
				RedirectHost: "agent.example",
				Nonce:        agent.Nonce,
			}
			if *agent != exp {
				t.Errorf("agent: %+v; want %+v", *agent, exp)
			}
			if test.grant == "" {
				return
			}
			back, err := url.Parse(location)
			if err != nil {
				t.Fatal(err)
			}
			q := back.Query()
			if act, exp := q.Get("state"), "s1"; act != exp {
				t.Errorf("state: %q; want %q", act, exp)
			}
			if act, exp := q.Get("iss"), "https://relay.example"; act != exp {
				t.Errorf("iss: %q; want %q", act, exp)
			}
			status, answer := redeem(t, srv, q.Get("code"), map[string]string{
				"resource": "https://relay.example" + MCPPath,
			})
			if status != http.StatusOK {
				t.Fatalf("token status: %d; want %d", status, http.StatusOK)
			}
			if act, exp := answer["token_type"], "Bearer"; act != exp {
				t.Errorf("token type: %v; want %v", act, exp)
			}
			if act, exp := answer["expires_in"], float64(30*24*60*60); act != exp {
				t.Errorf("expires in: %v; want %v", act, exp)
			}
			token, _ := answer["access_token"].(string)

			req, err := http.NewRequest(http.MethodPost, srv.URL+MCPPath, strings.NewReader(call(1, "echo", "hello")))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("MCP-Protocol-Version", ProtocolVersion)
			req.Header.Set("Authorization", "Bearer "+token)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if res.StatusCode != test.expStatus {
				t.Errorf("status: %d; want %d", res.StatusCode, test.expStatus)
			}
		})
	}
}

// TestAuthorize holds what a person is shown where an agent sent them.
// Until the agent is known and the address it asks to be answered at is
// its own, the person is sent nowhere; after that the agent is told what
// is wrong with its request.
func TestAuthorize(t *testing.T) {
	for _, test := range []struct {
		name string

		// query is what the request has in place of a good one's.
		query map[string]string

		expStatus int

		// exp is what the page has, and expLocation where the person is
		// sent.
		exp         string
		expLocation string
	}{
		{
			name:      "an agent the relay pairs with",
			expStatus: http.StatusOK,
			exp:       "Agent asks to reach adfile on your machine",
		},
		{
			name: "an agent of a host the relay does not pair with",
			query: map[string]string{
				"client_id": "https://other.example/client.json",
			},
			expStatus: http.StatusBadRequest,
			exp:       "This relay does not pair with agents of other.example.",
		},
		{
			name: "a client id that is no https address",
			query: map[string]string{
				"client_id": "http://agent.example/client.json",
			},
			expStatus: http.StatusBadRequest,
			exp:       "The agent did not say who it is in a way this relay reads.",
		},
		{
			name: "a client id with no path",
			query: map[string]string{
				"client_id": "https://agent.example",
			},
			expStatus: http.StatusBadRequest,
			exp:       "The agent did not say who it is in a way this relay reads.",
		},
		{
			name: "a document of another client id",
			query: map[string]string{
				"client_id": "https://agent.example/wrong.json",
			},
			expStatus: http.StatusBadRequest,
			exp:       "What the agent says of itself does not hold.",
		},
		{
			name: "a document that cannot be read",
			query: map[string]string{
				"client_id": "https://agent.example/missing.json",
			},
			expStatus: http.StatusBadRequest,
			exp:       "What the agent says of itself could not be read.",
		},
		{
			name: "an address to answer at that is not the agent's",
			query: map[string]string{
				"redirect_uri": "https://evil.example/callback",
			},
			expStatus: http.StatusBadRequest,
			exp:       "The agent asked to be answered at an address that is not one of its own.",
		},
		{
			name: "an agent on the person's machine, at whatever port it listens on",
			query: map[string]string{
				"client_id":    "https://agent.example/local.json",
				"redirect_uri": "http://127.0.0.1:49152/callback",
			},
			expStatus: http.StatusOK,
			exp:       "Local agent asks to reach adfile on your machine",
		},
		{
			name: "the same by the machine's name",
			query: map[string]string{
				"client_id":    "https://agent.example/local.json",
				"redirect_uri": "http://localhost:49152/callback",
			},
			expStatus: http.StatusOK,
			exp:       "Local agent asks to reach adfile on your machine",
		},
		{
			name: "another path on the person's machine",
			query: map[string]string{
				"client_id":    "https://agent.example/local.json",
				"redirect_uri": "http://127.0.0.1:49152/other",
			},
			expStatus: http.StatusBadRequest,
			exp:       "The agent asked to be answered at an address that is not one of its own.",
		},
		{
			name: "another machine at another port",
			query: map[string]string{
				"client_id":    "https://agent.example/local.json",
				"redirect_uri": "http://evil.example:49152/callback",
			},
			expStatus: http.StatusBadRequest,
			exp:       "The agent asked to be answered at an address that is not one of its own.",
		},
		{
			name: "another port where the address is not of the person's machine",
			query: map[string]string{
				"redirect_uri": "https://agent.example:8443/callback",
			},
			expStatus: http.StatusBadRequest,
			exp:       "The agent asked to be answered at an address that is not one of its own.",
		},
		{
			name: "no challenge",
			query: map[string]string{
				"code_challenge": "",
			},
			expStatus:   http.StatusFound,
			expLocation: "https://agent.example/callback?error=invalid_request&iss=https%3A%2F%2Frelay.example&state=s1",
		},
		{
			name: "a challenge that is the verifier itself",
			query: map[string]string{
				"code_challenge_method": "plain",
			},
			expStatus:   http.StatusFound,
			expLocation: "https://agent.example/callback?error=invalid_request&iss=https%3A%2F%2Frelay.example&state=s1",
		},
		{
			name: "a token asked for at once",
			query: map[string]string{
				"response_type": "token",
			},
			expStatus:   http.StatusFound,
			expLocation: "https://agent.example/callback?error=unsupported_response_type&iss=https%3A%2F%2Frelay.example&state=s1",
		},
		{
			name: "a token for another server",
			query: map[string]string{
				"resource": "https://other.example/mcp",
			},
			expStatus:   http.StatusFound,
			expLocation: "https://agent.example/callback?error=invalid_target&iss=https%3A%2F%2Frelay.example&state=s1",
		},
		{
			name: "a token for what is no endpoint",
			query: map[string]string{
				"resource": "https://relay.example/mcp/adfile",
			},
			expStatus:   http.StatusFound,
			expLocation: "https://agent.example/callback?error=invalid_target&iss=https%3A%2F%2Frelay.example&state=s1",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFixture(t, 0)
			srv := httptest.NewServer(f.relay.Handler(t.Context(), HandlerRequest{}))
			defer srv.Close()

			status, body, location := authorize(t, srv, test.query)
			if status != test.expStatus {
				t.Errorf("status: %d; want %d", status, test.expStatus)
			}
			if !strings.Contains(body, test.exp) {
				t.Errorf("page: %s; want it to have %q", body, test.exp)
			}
			if location != test.expLocation {
				t.Errorf("location: %s; want %s", location, test.expLocation)
			}
		})
	}
}

// TestTokenEndpoint holds what an agent is answered when it exchanges
// what a person was sent back with: a token once, to the agent that
// proves it began the pairing, and an OAuth error otherwise.
func TestTokenEndpoint(t *testing.T) {
	for _, test := range []struct {
		name string

		// form is what the request has in place of a good one's, and
		// twice says that the exchange is made a second time.
		form  map[string]string
		twice bool

		expStatus int
		expError  string
	}{
		{
			name:      "the agent that began the pairing",
			expStatus: http.StatusOK,
		},
		{
			name:      "a second time",
			twice:     true,
			expStatus: http.StatusBadRequest,
			expError:  "invalid_grant",
		},
		{
			name: "another verifier",
			form: map[string]string{
				"code_verifier": "another-verifier-of-forty-three-characters-0",
			},
			expStatus: http.StatusBadRequest,
			expError:  "invalid_grant",
		},
		{
			name: "another agent",
			form: map[string]string{
				"client_id": "https://agent.example/other.json",
			},
			expStatus: http.StatusBadRequest,
			expError:  "invalid_grant",
		},
		{
			name: "another address to answer at",
			form: map[string]string{
				"redirect_uri": "https://agent.example/elsewhere",
			},
			expStatus: http.StatusBadRequest,
			expError:  "invalid_grant",
		},
		{
			name: "no such code",
			form: map[string]string{
				"code": "nothing",
			},
			expStatus: http.StatusBadRequest,
			expError:  "invalid_grant",
		},
		{
			name: "a refresh token, which there is none of",
			form: map[string]string{
				"grant_type": "refresh_token",
			},
			expStatus: http.StatusBadRequest,
			expError:  "unsupported_grant_type",
		},
		{
			name: "a token for another server",
			form: map[string]string{
				"resource": "https://other.example/mcp",
			},
			expStatus: http.StatusBadRequest,
			expError:  "invalid_target",
		},
		{
			name: "a token for another endpoint than the machine let it in to",
			form: map[string]string{
				"resource": "https://relay.example/mcp/aaaaaaaaaaaaaaaaaaaaaaaaaa",
			},
			expStatus: http.StatusBadRequest,
			expError:  "invalid_target",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFixture(t, 0)
			srv := httptest.NewServer(f.relay.Handler(t.Context(), HandlerRequest{}))
			defer srv.Close()

			_, location := f.pairOnce(t, srv, "g1")
			back, err := url.Parse(location)
			if err != nil {
				t.Fatal(err)
			}
			code := back.Query().Get("code")
			if test.twice {
				redeem(t, srv, code, nil)
			}
			status, answer := redeem(t, srv, code, test.form)
			if status != test.expStatus {
				t.Errorf("status: %d; want %d", status, test.expStatus)
			}
			act, _ := answer["error"].(string)
			if act != test.expError {
				t.Errorf("error: %q; want %q", act, test.expError)
			}
		})
	}
}

// TestPairCodes holds whose a code is: the key's that claimed it first
// and no other's, once, and for as long as the relay keeps one.
func TestPairCodes(t *testing.T) {
	// The steps are of one pairing, in their order. A step is a claim
	// unless it answers.
	type step struct {
		name string

		// other says that the step is another machine's, with a key of
		// its own, and host is the host the step is signed for, the
		// relay's where empty.
		other bool
		host  string

		// wrong says that the code sent is one of no agent.
		wrong bool

		answer bool

		// nonce is what an answer is signed with in place of the nonce
		// the relay gave when the code was claimed.
		nonce string

		// after is how long after the pairing began the step is made.
		after time.Duration

		// expReason is the reason the relay does not take the step for,
		// empty where it takes it.
		expReason string
	}
	for _, test := range []struct {
		name  string
		steps []step
	}{
		{
			name: "a code is of the key that claimed it",
			steps: []step{
				{
					name: "the machine claims",
				},
				{
					name: "the machine claims again, as after a lost answer",
				},
				{
					name:      "another machine claims",
					other:     true,
					expReason: tunnel.ReasonCode,
				},
				{
					name:      "another machine answers",
					other:     true,
					answer:    true,
					expReason: tunnel.ReasonCode,
				},
				{
					name:   "the machine answers",
					answer: true,
				},
				{
					name:      "the machine answers again",
					answer:    true,
					expReason: tunnel.ReasonCode,
				},
				{
					name:      "the machine claims what it answered",
					expReason: tunnel.ReasonCode,
				},
			},
		},
		{
			// An answer that was made for an earlier pairing, which
			// had the same code, is of none.
			name: "an answer is of the pairing whose nonce it is signed with",
			steps: []step{
				{
					name: "the machine claims",
				},
				{
					name:      "the machine answers with the nonce of another pairing",
					answer:    true,
					nonce:     "ANOTHERPAIRINGSNONCEOFTWENTYSIX",
					expReason: tunnel.ReasonCode,
				},
				{
					name: "the machine claims again, and is given the same nonce",
				},
				{
					name:   "the machine answers",
					answer: true,
				},
			},
		},
		{
			name: "a code that nobody claimed is not answered",
			steps: []step{
				{
					name:      "the machine answers",
					answer:    true,
					expReason: tunnel.ReasonCode,
				},
			},
		},
		{
			name: "a code is good for five minutes",
			steps: []step{
				{
					name:      "the machine claims too late",
					after:     5 * time.Minute,
					expReason: tunnel.ReasonCode,
				},
			},
		},
		{
			name: "an answer is as late as a claim",
			steps: []step{
				{
					name: "the machine claims",
				},
				{
					name:      "the machine answers too late",
					answer:    true,
					after:     5 * time.Minute,
					expReason: tunnel.ReasonCode,
				},
			},
		},
		{
			name: "a signature is for the relay it is sent to",
			steps: []step{
				{
					name:      "the machine claims with what it signed for another relay",
					host:      "other.example",
					expReason: tunnel.ReasonProof,
				},
				{
					name: "the machine claims",
				},
			},
		},
		{
			name: "a key that guesses is stopped, and no other is",
			steps: []step{
				{
					name:      "a first code of no agent",
					wrong:     true,
					expReason: tunnel.ReasonCode,
				},
				{
					name:      "a second",
					wrong:     true,
					expReason: tunnel.ReasonCode,
				},
				{
					name:      "a third",
					wrong:     true,
					expReason: tunnel.ReasonCode,
				},
				{
					name:      "a fourth",
					wrong:     true,
					expReason: tunnel.ReasonCode,
				},
				{
					name:      "a fifth",
					wrong:     true,
					expReason: tunnel.ReasonCode,
				},
				{
					name:      "the code, after five that were of no agent",
					expReason: tunnel.ReasonCodes,
				},
				{
					name:  "the code, from another machine",
					other: true,
				},
			},
		},
		{
			name: "a key that guessed may try again later",
			steps: []step{
				{
					name:      "a first code of no agent",
					wrong:     true,
					expReason: tunnel.ReasonCode,
				},
				{
					name:      "a second",
					wrong:     true,
					expReason: tunnel.ReasonCode,
				},
				{
					name:      "a third",
					wrong:     true,
					expReason: tunnel.ReasonCode,
				},
				{
					name:      "a fourth",
					wrong:     true,
					expReason: tunnel.ReasonCode,
				},
				{
					name:      "a fifth",
					wrong:     true,
					expReason: tunnel.ReasonCode,
				},
				{
					name:      "a sixth, five minutes later, which is counted anew",
					wrong:     true,
					after:     5 * time.Minute,
					expReason: tunnel.ReasonCode,
				},
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFixture(t, 0)
			began := time.Now()
			now := began
			f.relay.Now = func() time.Time {
				return now
			}
			srv := httptest.NewServer(f.relay.Handler(t.Context(), HandlerRequest{}))
			defer srv.Close()

			_, other, err := ed25519.GenerateKey(nil)
			if err != nil {
				t.Fatal(err)
			}
			_, page, _ := authorize(t, srv, nil)
			_, code := pairingOf(t, page)
			// nonce is what the relay gave the machine for the code.
			var nonce string
			for _, step := range test.steps {
				now = began.Add(step.after)
				p := f.pairer(srv)
				if step.other {
					p.Key = other
				}
				if step.host != "" {
					p.Host = step.host
				}
				sent := code
				if step.wrong {
					sent = "WRONGWRG"
				}
				if step.answer {
					with := nonce
					if step.nonce != "" {
						with = step.nonce
					}
					err = p.Answer(t.Context(), tunnel.AnswerRequest{
						Code:  sent,
						Nonce: with,
						Grant: "g1",
					})
				} else {
					var agent *tunnel.Agent
					agent, err = p.Claim(t.Context(), tunnel.ClaimRequest{
						Code: sent,
					})
					// The code said again is answered with the same.
					if err == nil && nonce != "" && agent.Nonce != nonce {
						t.Errorf("%s: nonce: %q; want %q", step.name, agent.Nonce, nonce)
					}
					if err == nil {
						nonce = agent.Nonce
					}
				}
				var act string
				var perr *tunnel.PairError
				switch {
				case errors.As(err, &perr):
					act = perr.Reason
				case err != nil:
					t.Fatalf("%s: %v", step.name, err)
				}
				if act != step.expReason {
					t.Errorf("%s: reason: %q; want %q", step.name, act, step.expReason)
				}
			}
		})
	}
}

// TestPairEndpoint holds which endpoint an agent is let in to. One that
// asked at the relay's address, or said nothing, is let in to the
// endpoint of the machine its code is typed at, and its token reaches
// that one. One that asked at an endpoint's own address is let in to
// that endpoint alone: a machine of another is told so, and the code is
// left for the one it is of.
func TestPairEndpoint(t *testing.T) {
	for _, test := range []struct {
		name string

		// asked is what the agent said it wants a token for: nothing,
		// "the relay's" address, or "the endpoint's", the one the
		// fixture's tunnel serves.
		asked string

		// expReason is what a machine of another endpoint of the key is
		// answered when the code is typed at it. Where it is let in,
		// the code is not typed at the tunnel's machine.
		expReason string

		// exp is what the agent is answered a call with at the relay's
		// address, with the token it has in the end.
		exp string
	}{
		{
			name:  "the agent asked at the relay's address",
			asked: "the relay's",
			exp:   "The user's machine is not connected to the relay",
		},
		{
			name: "the agent said nothing",
			exp:  "The user's machine is not connected to the relay",
		},
		{
			name:      "the agent asked at the endpoint's address",
			asked:     "the endpoint's",
			expReason: tunnel.ReasonEndpoint,
			exp:       `"text":"echo: hello"`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFixture(t, 0)
			srv := httptest.NewServer(f.relay.Handler(t.Context(), HandlerRequest{}))
			defer srv.Close()

			var query map[string]string
			switch test.asked {
			case "the relay's":
				query = map[string]string{
					"resource": "https://relay.example" + MCPPath,
				}
			case "the endpoint's":
				query = map[string]string{
					"resource": "https://relay.example" + EndpointPath(f.endpoint),
				}
			}
			_, page, _ := authorize(t, srv, query)
			id, code := pairingOf(t, page)

			p := f.pairer(srv)
			p.Endpoint = []string{"another"}
			agent, err := p.Claim(t.Context(), tunnel.ClaimRequest{
				Code: code,
			})
			var act string
			var perr *tunnel.PairError
			switch {
			case errors.As(err, &perr):
				act = perr.Reason
			case err != nil:
				t.Fatal(err)
			}
			if act != test.expReason {
				t.Fatalf("reason: %q; want %q", act, test.expReason)
			}
			if act != "" {
				// The code is still good at the machine it is of.
				p = f.pairer(srv)
				agent, err = p.Claim(t.Context(), tunnel.ClaimRequest{
					Code: code,
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			err = p.Answer(t.Context(), tunnel.AnswerRequest{
				Code:  code,
				Nonce: agent.Nonce,
				Grant: "g1",
			})
			if err != nil {
				t.Fatal(err)
			}
			res, err := http.Get(srv.URL + AuthorizePath + "/status?id=" + id)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			var s struct {
				Location string `json:"location"`
			}
			if err := json.NewDecoder(res.Body).Decode(&s); err != nil {
				t.Fatal(err)
			}
			back, err := url.Parse(s.Location)
			if err != nil {
				t.Fatal(err)
			}
			status, answer := redeem(t, srv, back.Query().Get("code"), nil)
			if status != http.StatusOK {
				t.Fatalf("token status: %d; want %d", status, http.StatusOK)
			}
			token, _ := answer["access_token"].(string)

			req, err := http.NewRequest(http.MethodPost, srv.URL+MCPPath, strings.NewReader(call(1, "echo", "hello")))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("MCP-Protocol-Version", ProtocolVersion)
			req.Header.Set("Authorization", "Bearer "+token)
			asked, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer asked.Body.Close()
			if act, exp := asked.StatusCode, http.StatusOK; act != exp {
				t.Errorf("status: %d; want %d", act, exp)
			}
			body, err := io.ReadAll(asked.Body)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(body), test.exp) {
				t.Errorf("body: %s; want it to have %s", body, test.exp)
			}
		})
	}
}

// TestPairMessages holds what a relay answers what is no pairing
// message of a key it takes.
func TestPairMessages(t *testing.T) {
	for _, test := range []struct {
		name string
		body string

		expStatus int
		expReason string
	}{
		{
			name:      "no JSON",
			body:      "code=ABCDEFGH",
			expStatus: http.StatusBadRequest,
		},
		{
			name:      "a key of an algorithm the relay does not take",
			body:      `{"algorithm":"ml-dsa-65","key":"AAAA","code":"ABCDEFGH","signature":"AAAA"}`,
			expStatus: http.StatusBadRequest,
			expReason: tunnel.ReasonAlgorithm,
		},
		{
			name:      "what is no key",
			body:      `{"algorithm":"ed25519","key":"AAAA","code":"ABCDEFGH","signature":"AAAA"}`,
			expStatus: http.StatusUnauthorized,
			expReason: tunnel.ReasonProof,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFixture(t, 0)
			srv := httptest.NewServer(f.relay.Handler(t.Context(), HandlerRequest{}))
			defer srv.Close()

			res, err := http.Post(srv.URL+tunnel.PairPath, "application/json", strings.NewReader(test.body))
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if res.StatusCode != test.expStatus {
				t.Errorf("status: %d; want %d", res.StatusCode, test.expStatus)
			}
			var answer tunnel.PairError
			json.NewDecoder(res.Body).Decode(&answer)
			if answer.Reason != test.expReason {
				t.Errorf("reason: %q; want %q", answer.Reason, test.expReason)
			}
		})
	}
}

// TestMetadata holds the two documents an agent learns from where to get
// a token and how (RFC 9728, RFC 8414, and what the MCP specification
// asks of them).
func TestMetadata(t *testing.T) {
	for _, test := range []struct {
		name string
		path string
		exp  string
	}{
		{
			name: "the protected resource, by the path of the relay's address",
			path: "/.well-known/oauth-protected-resource/mcp",
			exp: `{"authorization_servers":["https://relay.example"],"bearer_methods_supported":["header"],` +
				`"resource":"https://relay.example/mcp"}`,
		},
		{
			// An endpoint's is said whether or not a tunnel serves it:
			// the relay has no list of them.
			name: "the protected resource, by the path of an endpoint",
			path: "/.well-known/oauth-protected-resource/mcp/aaaaaaaaaaaaaaaaaaaaaaaaaa",
			exp: `{"authorization_servers":["https://relay.example"],"bearer_methods_supported":["header"],` +
				`"resource":"https://relay.example/mcp/aaaaaaaaaaaaaaaaaaaaaaaaaa"}`,
		},
		{
			name: "the protected resource of what is no endpoint",
			path: "/.well-known/oauth-protected-resource/mcp/adfile",
			exp:  "404 page not found",
		},
		{
			name: "the protected resource of no path",
			path: "/.well-known/oauth-protected-resource",
			exp:  "404 page not found",
		},
		{
			name: "the authorization server",
			path: "/.well-known/oauth-authorization-server",
			exp: `{"authorization_endpoint":"https://relay.example/authorize",` +
				`"authorization_response_iss_parameter_supported":true,` +
				`"client_id_metadata_document_supported":true,` +
				`"code_challenge_methods_supported":["S256"],` +
				`"grant_types_supported":["authorization_code"],` +
				`"issuer":"https://relay.example",` +
				`"response_types_supported":["code"],` +
				`"token_endpoint":"https://relay.example/token",` +
				`"token_endpoint_auth_methods_supported":["none"]}`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFixture(t, 0)
			srv := httptest.NewServer(f.relay.Handler(t.Context(), HandlerRequest{}))
			defer srv.Close()

			res, err := http.Get(srv.URL + test.path)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			body, err := io.ReadAll(res.Body)
			if err != nil {
				t.Fatal(err)
			}
			if act := strings.TrimSpace(string(body)); act != test.exp {
				t.Errorf("document: %s; want %s", act, test.exp)
			}
		})
	}
}

const (
	agentID       = "https://agent.example/client.json"
	agentRedirect = "https://agent.example/callback"
	agentVerifier = "a-verifier-of-forty-three-characters-or-so-0"
)

// fetchClient stands in for the network the documents of agents are read
// from.
func fetchClient(_ context.Context, id string) (*Client, error) {
	switch id {
	case agentID:
		return &Client{
			ID:           agentID,
			Name:         "Agent",
			RedirectURIs: []string{agentRedirect},
		}, nil
	case "https://agent.example/local.json":
		return &Client{
			ID:   id,
			Name: "Local agent",
			RedirectURIs: []string{
				"http://127.0.0.1/callback",
				"http://localhost/callback",
			},
		}, nil
	case "https://agent.example/wrong.json":
		return &Client{
			ID:           agentID,
			Name:         "Agent",
			RedirectURIs: []string{agentRedirect},
		}, nil
	}
	return nil, errors.New("no such document")
}

// authorize is an agent sending a person to the relay's page, with a
// good request but for what query has otherwise. It returns the status,
// the page and where the person is sent instead of one.
func authorize(t *testing.T, srv *httptest.Server, query map[string]string) (int, string, string) {
	t.Helper()
	challenge := sha256.Sum256([]byte(agentVerifier))
	all := map[string]string{
		"response_type":         "code",
		"client_id":             agentID,
		"redirect_uri":          agentRedirect,
		"state":                 "s1",
		"code_challenge":        base64.RawURLEncoding.EncodeToString(challenge[:]),
		"code_challenge_method": "S256",
	}
	maps.Copy(all, query)
	q := make(url.Values)
	for name, value := range all {
		q.Set(name, value)
	}
	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	res, err := client.Get(srv.URL + AuthorizePath + "?" + q.Encode())
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(body), res.Header.Get("Location")
}

var (
	pageCode = regexp.MustCompile(`<p class="code"><code>([A-Z0-9]{4})-([A-Z0-9]{4})<`)
	pageID   = regexp.MustCompile(`var id = "([A-Z0-9]+)"`)
)

// pairingOf returns the pairing a page is of, as its script names it,
// and the code a person reads on it.
func pairingOf(t *testing.T, page string) (id, code string) {
	t.Helper()
	c := pageCode.FindStringSubmatch(page)
	i := pageID.FindStringSubmatch(page)
	if c == nil || i == nil {
		t.Fatalf("page: %s; want it to have a code", page)
	}
	return i[1], c[1] + c[2]
}

// pairer returns what the machine of the fixture's tunnel pairs with,
// at a server of the relay's.
func (f *fixture) pairer(srv *httptest.Server) *tunnel.Pairer {
	return &tunnel.Pairer{
		Key:      f.private,
		Endpoint: testName,
		URL:      srv.URL,
		Host:     f.relay.Host,
	}
}

// pairOnce is a person sent to the page, their machine claiming the
// page's code and answering with a grant, none where it is empty, and
// the page learning where to send them back to. It returns the agent
// the machine was told of and that address.
func (f *fixture) pairOnce(t *testing.T, srv *httptest.Server, grant string) (*tunnel.Agent, string) {
	t.Helper()
	// The agent asks at the relay's address, and says so.
	status, page, _ := authorize(t, srv, map[string]string{
		"resource": "https://relay.example" + MCPPath,
	})
	if status != http.StatusOK {
		t.Fatalf("authorize status: %d; want %d", status, http.StatusOK)
	}
	id, code := pairingOf(t, page)
	p := f.pairer(srv)
	agent, err := p.Claim(t.Context(), tunnel.ClaimRequest{
		Code: code,
	})
	if err != nil {
		t.Fatal(err)
	}
	err = p.Answer(t.Context(), tunnel.AnswerRequest{
		Code:  code,
		Nonce: agent.Nonce,
		Grant: grant,
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.Get(srv.URL + AuthorizePath + "/status?id=" + id)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var s struct {
		Location string `json:"location"`
	}
	if err := json.NewDecoder(res.Body).Decode(&s); err != nil {
		t.Fatal(err)
	}
	return agent, s.Location
}

// redeem is an agent exchanging a code for a token, with a good request
// but for what form has otherwise.
func redeem(t *testing.T, srv *httptest.Server, code string, form map[string]string) (int, map[string]any) {
	t.Helper()
	all := map[string]string{
		"grant_type":    "authorization_code",
		"code":          code,
		"client_id":     agentID,
		"redirect_uri":  agentRedirect,
		"code_verifier": agentVerifier,
	}
	maps.Copy(all, form)
	values := make(url.Values)
	for name, value := range all {
		values.Set(name, value)
	}
	res, err := http.PostForm(srv.URL+TokenPath, values)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var answer map[string]any
	if err := json.NewDecoder(res.Body).Decode(&answer); err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, answer
}
