package relay

import (
	"bufio"
	"crypto/ed25519"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"adfile.dev/adfile/internal/tunnel"
)

// TestMCP holds what an agent is answered at a relay's address: a
// request with a token of the relay's is passed on to the token's tunnel,
// and the status says what became of it.
// resourceMetadata stands, in what a test expects of a header, for
// where the relay says the tokens taken at its address are from, and
// endpointMetadata for where it says those taken at the address of the
// endpoint of the test's tunnel are, whose id is of a key made for the
// test.
const (
	resourceMetadata = "the relay's resource metadata"
	endpointMetadata = "the endpoint's resource metadata"
)

func TestMCP(t *testing.T) {
	for _, test := range []struct {
		name string

		// token is which token the request has: good, none, garbage,
		// expired, another relay's, one signed with a key the relay does
		// not have, one of a grant the machine does not have, or one of
		// a tunnel that is not connected.
		token string

		// path is where the request is made, the relay's address unless
		// given, and "the endpoint's" for the address of the endpoint
		// the test's tunnel serves. method is POST unless given, and
		// header what the
		// request has beside its token, over the protocol's own.
		path   string
		method string
		header map[string]string
		body   string

		// timeout is the relay's.
		timeout time.Duration

		expStatus int

		// exp is what the body has, and expHeader what the response's
		// headers are.
		exp       string
		expHeader map[string]string
	}{
		{
			name:      "a tool is called",
			token:     "good",
			body:      call(1, "echo", "hello"),
			expStatus: http.StatusOK,
			exp:       `"text":"echo: hello"`,
			expHeader: map[string]string{
				"Content-Type": "application/json",
			},
		},
		{
			name:      "a notification",
			token:     "good",
			body:      `{"jsonrpc":"2.0","method":"notifications/cancelled"}`,
			expStatus: http.StatusAccepted,
		},
		{
			name:      "no token",
			token:     "none",
			body:      call(1, "echo", "hello"),
			expStatus: http.StatusUnauthorized,
			expHeader: map[string]string{
				"WWW-Authenticate": resourceMetadata,
			},
		},
		{
			name:      "at the endpoint's own address",
			token:     "good",
			path:      "the endpoint's",
			body:      call(1, "echo", "hello"),
			expStatus: http.StatusOK,
			exp:       `"text":"echo: hello"`,
		},
		{
			name:      "a token of another endpoint, at the endpoint's own address",
			token:     "another tunnel's",
			path:      "the endpoint's",
			body:      call(1, "echo", "hello"),
			expStatus: http.StatusUnauthorized,
			expHeader: map[string]string{
				"WWW-Authenticate": endpointMetadata,
			},
		},
		{
			name:      "no token, at the endpoint's own address",
			token:     "none",
			path:      "the endpoint's",
			body:      call(1, "echo", "hello"),
			expStatus: http.StatusUnauthorized,
			expHeader: map[string]string{
				"WWW-Authenticate": endpointMetadata,
			},
		},
		{
			name:      "what is no id of an endpoint",
			token:     "good",
			path:      MCPPath + "/adfile",
			body:      call(1, "echo", "hello"),
			expStatus: http.StatusNotFound,
		},
		{
			name:      "a token that is none",
			token:     "garbage",
			body:      call(1, "echo", "hello"),
			expStatus: http.StatusUnauthorized,
		},
		{
			name:      "a token that expired",
			token:     "expired",
			body:      call(1, "echo", "hello"),
			expStatus: http.StatusUnauthorized,
		},
		{
			name:      "a token of another relay",
			token:     "another relay's",
			body:      call(1, "echo", "hello"),
			expStatus: http.StatusUnauthorized,
		},
		{
			name:      "a token of a key the relay does not have",
			token:     "another key's",
			body:      call(1, "echo", "hello"),
			expStatus: http.StatusUnauthorized,
		},
		{
			name:      "a grant the machine does not have",
			token:     "another grant's",
			body:      call(1, "echo", "hello"),
			expStatus: http.StatusUnauthorized,
			expHeader: map[string]string{
				"WWW-Authenticate": resourceMetadata,
			},
		},
		{
			// A model is given what a tool that failed says, and so is
			// told what the person is to do.
			name:      "a tool is called of a tunnel that is not connected",
			token:     "another tunnel's",
			body:      call(7, "echo", "hello"),
			expStatus: http.StatusOK,
			exp:       `{"jsonrpc":"2.0","id":7,"result":{"content":[{"type":"text","text":` + strconv.Quote(awayMessage) + `}],"isError":true}}`,
			expHeader: map[string]string{
				"Content-Type": "application/json",
			},
		},
		{
			// The error is the response, and not a status that an
			// agent takes for a server that is broken.
			name:      "another request to a tunnel that is not connected",
			token:     "another tunnel's",
			body:      `{"jsonrpc":"2.0","id":7,"method":"tools/list"}`,
			expStatus: http.StatusOK,
			exp:       `{"jsonrpc":"2.0","id":7,"error":{"code":-32010,"message":` + strconv.Quote(awayMessage) + `}}`,
			expHeader: map[string]string{
				"Content-Type": "application/json",
			},
		},
		{
			name:      "a notification to a tunnel that is not connected",
			token:     "another tunnel's",
			body:      `{"jsonrpc":"2.0","method":"notifications/cancelled"}`,
			expStatus: http.StatusBadGateway,
		},
		{
			name:      "a tool that does not answer in time",
			token:     "good",
			body:      call(7, "wait", ""),
			timeout:   50 * time.Millisecond,
			expStatus: http.StatusOK,
			exp:       `{"jsonrpc":"2.0","id":7,"result":{"content":[{"type":"text","text":` + strconv.Quote(timeoutMessage) + `}],"isError":true}}`,
		},
		{
			name:  "a revision the relay does not speak",
			token: "good",
			header: map[string]string{
				"MCP-Protocol-Version": "1900-01-01",
			},
			body:      call(7, "echo", "hello"),
			expStatus: http.StatusBadRequest,
			exp: `{"jsonrpc":"2.0","id":7,"error":{"code":-32022,"message":"Unsupported protocol version",` +
				`"data":{"requested":"1900-01-01","supported":["2026-07-28","2025-11-25","2025-06-18","2025-03-26"]}}}`,
		},
		{
			name:  "the handshake of an earlier revision, which names none",
			token: "good",
			header: map[string]string{
				"MCP-Protocol-Version": "",
			},
			body: `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25",` +
				`"capabilities":{},"clientInfo":{"name":"agent","version":"1"}}}`,
			expStatus: http.StatusOK,
			exp:       `"protocolVersion":"2025-11-25"`,
			expHeader: map[string]string{
				"Mcp-Session-Id": "",
			},
		},
		{
			name:  "a tool is called by an earlier revision",
			token: "good",
			header: map[string]string{
				"MCP-Protocol-Version": "2025-11-25",
			},
			body:      `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"echo","arguments":{"text":"hello"}}}`,
			expStatus: http.StatusOK,
			exp:       `"text":"echo: hello"`,
		},
		{
			name:      "not JSON",
			token:     "good",
			body:      `hello`,
			expStatus: http.StatusBadRequest,
			exp:       `{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"Parse error"}}`,
		},
		{
			name:  "not said to be JSON",
			token: "good",
			header: map[string]string{
				"Content-Type": "text/plain",
			},
			body:      call(1, "echo", "hello"),
			expStatus: http.StatusUnsupportedMediaType,
		},
		{
			name:      "a message that is too large",
			token:     "good",
			body:      call(1, "echo", strings.Repeat("long ", maxBody/5)),
			expStatus: http.StatusRequestEntityTooLarge,
		},
		{
			name:      "a GET",
			token:     "good",
			method:    http.MethodGet,
			expStatus: http.StatusMethodNotAllowed,
			expHeader: map[string]string{
				"Allow": "POST",
			},
		},
		{
			name:  "a page of a browser",
			token: "good",
			header: map[string]string{
				"Origin": "https://example.com",
			},
			body:      call(1, "echo", "hello"),
			expStatus: http.StatusForbidden,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFixture(t, test.timeout)
			srv := httptest.NewServer(f.relay.Handler(t.Context(), HandlerRequest{}))
			defer srv.Close()

			method := test.method
			if method == "" {
				method = http.MethodPost
			}
			path := MCPPath
			switch test.path {
			case "":
			case "the endpoint's":
				path = EndpointPath(f.endpoint)
			default:
				path = test.path
			}
			req, err := http.NewRequestWithContext(t.Context(), method, srv.URL+path, strings.NewReader(test.body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			req.Header.Set("MCP-Protocol-Version", ProtocolVersion)
			if token := f.token(t, test.token); token != "" {
				req.Header.Set("Authorization", "Bearer "+token)
			}
			for name, value := range test.header {
				// A header that is given empty is not sent.
				if value == "" {
					req.Header.Del(name)
					continue
				}
				req.Header.Set(name, value)
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()

			if act, exp := res.StatusCode, test.expStatus; act != exp {
				t.Errorf("status: %d; want %d", act, exp)
			}
			for name, exp := range test.expHeader {
				switch exp {
				case resourceMetadata:
					exp = `Bearer resource_metadata="https://relay.example` +
						ResourceMetadataPath + MCPPath + `"`
				case endpointMetadata:
					exp = `Bearer resource_metadata="https://relay.example` +
						ResourceMetadataPath + EndpointPath(f.endpoint) + `"`
				}
				if act := res.Header.Get(name); act != exp {
					t.Errorf("%s: %q; want %q", name, act, exp)
				}
			}
			body, err := io.ReadAll(res.Body)
			if err != nil {
				t.Fatal(err)
			}
			if act := string(body); !strings.Contains(act, test.exp) {
				t.Errorf("body: %s; want it to have %s", act, test.exp)
			}
		})
	}
}

// TestMCPStream holds that what a tunnel says of a request before its
// response makes the answer a stream of events, which the response ends.
func TestMCPStream(t *testing.T) {
	for _, test := range []struct {
		name string

		// gone is that the tunnel goes away after the notification, and
		// does not answer.
		gone bool

		exp []string
	}{
		{
			name: "a notification and the response",
			exp: []string{
				`{"jsonrpc":"2.0","method":"notifications/progress"}`,
				`{"jsonrpc":"2.0","id":1,"result":{}}`,
			},
		},
		{
			name: "a notification and no response",
			gone: true,
			exp: []string{
				`{"jsonrpc":"2.0","method":"notifications/progress"}`,
				`{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":` + strconv.Quote(awayMessage) + `}],"isError":true}}`,
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			relay := &Relay{
				Host:    "relay.example",
				Signing: newSigning(),
			}
			pub, key, err := ed25519.GenerateKey(nil)
			if err != nil {
				t.Fatal(err)
			}
			endpoint := endpointID(t, pub, testName)
			// The tunnel is played by the test, message by message.
			a, b := tunnel.Pipe()
			go relay.ServeTunnel(t.Context(), a)
			go func() {
				hello, err := b.Read()
				if err != nil {
					return
				}
				b.Write(&tunnel.Message{
					Type:      tunnel.TypeAuth,
					Algorithm: tunnel.AlgorithmEd25519,
					Key:       tunnel.EncodeKey(pub),
					Endpoints: [][]string{
						testName,
					},
					Signature: tunnel.Prove(key, tunnel.ProveRequest{
						Host:  relay.Host,
						Nonce: hello.Nonce,
						Endpoints: []string{
							endpoint,
						},
					}),
				})
				b.Read() // ready
				req, err := b.Read()
				if err != nil {
					return
				}
				// A notification is written as a tunnel may, on lines.
				b.Write(&tunnel.Message{
					Type:    tunnel.TypeNotify,
					ID:      req.ID,
					Message: []byte("{\"jsonrpc\":\"2.0\",\n\"method\":\"notifications/progress\"}"),
				})
				if test.gone {
					b.Close()
					return
				}
				b.Write(&tunnel.Message{
					Type:    tunnel.TypeResponse,
					ID:      req.ID,
					Message: []byte(`{"jsonrpc":"2.0","id":1,"result":{}}`),
				})
			}()
			srv := httptest.NewServer(relay.Handler(t.Context(), HandlerRequest{}))
			defer srv.Close()

			token, err := relay.Signing.Sign(relay.Host, Token{
				Endpoint: endpoint,
				Grant:    "g1",
				Expires:  time.Now().Add(time.Hour),
			})
			if err != nil {
				t.Fatal(err)
			}
			// The tunnel proves its key while the request is made: it is
			// made again until the tunnel is there.
			var res *http.Response
			for {
				req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+MCPPath, strings.NewReader(call(1, "echo", "hello")))
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("MCP-Protocol-Version", ProtocolVersion)
				req.Header.Set("Authorization", "Bearer "+token)
				res, err = http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				// A tunnel that is not there yet is answered at once,
				// and with no stream.
				if res.Header.Get("Content-Type") == "text/event-stream" {
					break
				}
				res.Body.Close()
				time.Sleep(time.Millisecond)
			}
			defer res.Body.Close()

			if act, exp := res.StatusCode, http.StatusOK; act != exp {
				t.Fatalf("status: %d; want %d", act, exp)
			}
			if act, exp := res.Header.Get("Content-Type"), "text/event-stream"; act != exp {
				t.Errorf("Content-Type: %q; want %q", act, exp)
			}
			var act []string
			lines := bufio.NewScanner(res.Body)
			for lines.Scan() {
				if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok {
					act = append(act, data)
				}
			}
			if err := lines.Err(); err != nil {
				t.Fatal(err)
			}
			if strings.Join(act, "\n") != strings.Join(test.exp, "\n") {
				t.Errorf("events: %q; want %q", act, test.exp)
			}
		})
	}
}

func TestToken(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	endpoint := endpointID(t, make(ed25519.PublicKey, ed25519.PublicKeySize), testName)

	for _, test := range []struct {
		name string

		// host is where the token is shown, at is when, and change is
		// what is done to the token before.
		host   string
		at     time.Time
		change func(string) string

		expErr error
	}{
		{
			name: "the token as it was signed",
			host: "relay.example",
			at:   now,
		},
		{
			name: "the second before it expires",
			host: "relay.example",
			at:   now.Add(time.Hour - time.Second),
		},
		{
			name:   "the second it expires",
			host:   "relay.example",
			at:     now.Add(time.Hour),
			expErr: ErrToken,
		},
		{
			name:   "at another relay",
			host:   "other.example",
			at:     now,
			expErr: ErrToken,
		},
		{
			name: "a character changed",
			host: "relay.example",
			at:   now,
			change: func(s string) string {
				// The key of the test is zeros, which are As.
				return s[:20] + "B" + s[21:]
			},
			expErr: ErrToken,
		},
		{
			name: "cut short",
			host: "relay.example",
			at:   now,
			change: func(s string) string {
				return s[:10]
			},
			expErr: ErrToken,
		},
		{
			name: "not base64",
			host: "relay.example",
			at:   now,
			change: func(string) string {
				return "not a token!"
			},
			expErr: ErrToken,
		},
		{
			name: "longer than any token",
			host: "relay.example",
			at:   now,
			change: func(s string) string {
				return s + strings.Repeat("A", 400)
			},
			expErr: ErrToken,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			signing := newSigning()
			exp := Token{
				Endpoint: endpoint,
				Grant:    "g1",
				Expires:  now.Add(time.Hour),
			}
			token, err := signing.Sign("relay.example", exp)
			if err != nil {
				t.Fatal(err)
			}
			if test.change != nil {
				token = test.change(token)
			}
			act, err := signing.Verify(test.host, token, test.at)
			if err != test.expErr {
				t.Fatalf("error: %v; want %v", err, test.expErr)
			}
			if err == nil && act != exp {
				t.Errorf("token: %+v; want %+v", act, exp)
			}
		})
	}
}

// TestTokenRotation holds that a relay given a new key still takes the
// tokens of the one before, and no longer once that is taken away.
func TestTokenRotation(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	old := newSigning()
	token, err := old.Sign("relay.example", Token{
		Endpoint: endpointID(t, make(ed25519.PublicKey, ed25519.PublicKeySize), testName),
		Grant:    "g1",
		Expires:  now.Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	both := &Signing{
		Keys: Keys{
			1: old.Keys[1],
			2: []byte("another secret of thirty-two bytes"),
		},
		Key: 2,
	}
	if _, err := both.Verify("relay.example", token, now); err != nil {
		t.Errorf("with both keys: %v; want the token taken", err)
	}
	delete(both.Keys, 1)
	if _, err := both.Verify("relay.example", token, now); err != ErrToken {
		t.Errorf("with the new key alone: %v; want %v", err, ErrToken)
	}
}

// newSigning returns keys for a test, which are no secret.
func newSigning() *Signing {
	return &Signing{
		Keys: Keys{
			1: []byte("a secret of thirty-two bytes, yes"),
		},
		Key: 1,
	}
}

// away returns the id of an endpoint no tunnel serves.
func away(t *testing.T) string {
	t.Helper()
	return endpointID(t, make(ed25519.PublicKey, ed25519.PublicKeySize), testName)
}

// token returns the token a request of a test has, by what it is.
func (f *fixture) token(t *testing.T, which string) string {
	t.Helper()
	var (
		signing = f.relay.Signing
		host    = f.relay.Host
		token   = Token{
			Endpoint: f.endpoint,
			Grant:    "g1",
			Expires:  time.Now().Add(time.Hour),
		}
	)
	switch which {
	case "none":
		return ""
	case "garbage":
		return "garbage"
	case "good":
	case "expired":
		token.Expires = time.Now().Add(-time.Second)
	case "another relay's":
		host = "other.example"
	case "another key's":
		signing = &Signing{
			Keys: Keys{
				1: []byte("another secret of thirty-two bytes"),
			},
			Key: 1,
		}
	case "another grant's":
		token.Grant = "g2"
	case "another tunnel's":
		token.Endpoint = away(t)
	default:
		t.Fatalf("unknown token: %q", which)
	}
	s, err := signing.Sign(host, token)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
