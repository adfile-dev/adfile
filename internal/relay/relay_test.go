package relay

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"adfile.dev/adfile/internal/tunnel"
	"adfile.dev/adfile/internal/tunnel/ws"
)

func TestDo(t *testing.T) {
	for _, test := range []struct {
		name string

		// away has no tunnel connected, and timeout is the relay's.
		away    bool
		timeout time.Duration

		grant   string
		message string

		// protocol is the revision the agent said, the latest unless
		// given; "none" is that it said none.
		protocol string

		// exp is what the response has, and expEmpty that there is none.
		exp      string
		expEmpty bool
		expErr   error

		// expCancelled is that the tool learns nobody waits.
		expCancelled bool
	}{
		{
			name:    "a tool is called",
			grant:   "g1",
			message: call(1, "echo", "hello"),
			exp:     `"text":"echo: hello"`,
		},
		{
			name:    "a tool is told whose request it is",
			grant:   "g1",
			message: call(1, "grant", ""),
			exp:     `"text":"grant: g1"`,
		},
		{
			name:    "an id that is a string",
			grant:   "g1",
			message: call(`"a"`, "echo", "hello"),
			exp:     `"id":"a"`,
		},
		{
			name:     "the handshake of an earlier revision",
			grant:    "g1",
			protocol: "none",
			message: `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25",` +
				`"capabilities":{},"clientInfo":{"name":"agent","version":"1"}}}`,
			exp: `"protocolVersion":"2025-11-25"`,
		},
		{
			name:     "what follows the handshake",
			grant:    "g1",
			protocol: "2025-11-25",
			message:  `{"jsonrpc":"2.0","method":"notifications/initialized"}`,
			expEmpty: true,
		},
		{
			name:     "a tool is called by an earlier revision, in a request of its own",
			grant:    "g1",
			protocol: "2025-11-25",
			message:  `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"echo","arguments":{"text":"hello"}}}`,
			exp:      `"text":"echo: hello"`,
		},
		{
			name:     "the tools are listed by an earlier revision",
			grant:    "g1",
			protocol: "2025-06-18",
			message:  `{"jsonrpc":"2.0","id":3,"method":"tools/list"}`,
			exp:      `"name":"echo"`,
		},
		{
			name:     "a tool is called by the first revision, which names none",
			grant:    "g1",
			protocol: "none",
			message:  `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"echo","arguments":{"text":"hello"}}}`,
			exp:      `"text":"echo: hello"`,
		},
		{
			name:     "a notification",
			grant:    "g1",
			message:  `{"jsonrpc":"2.0","method":"notifications/cancelled"}`,
			expEmpty: true,
		},
		{
			name:    "not JSON-RPC",
			grant:   "g1",
			message: `{"hello":1}`,
			exp:     `"error"`,
		},
		{
			name:    "a grant the machine does not have",
			grant:   "g2",
			message: call(1, "echo", "hello"),
			expErr:  ErrRefused,
		},
		{
			name:    "no tunnel",
			away:    true,
			grant:   "g1",
			message: call(1, "echo", "hello"),
			expErr:  ErrAway,
		},
		{
			name:         "a tool that does not answer in time",
			timeout:      50 * time.Millisecond,
			grant:        "g1",
			message:      call(1, "wait", ""),
			expErr:       ErrTimeout,
			expCancelled: true,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFixture(t, test.timeout)
			endpoint := f.endpoint
			if test.away {
				endpoint = endpointID(t, make(ed25519.PublicKey, ed25519.PublicKeySize), testName)
			}
			protocol := test.protocol
			switch protocol {
			case "":
				protocol = ProtocolVersion
			case "none":
				protocol = ""
			}
			act, err := f.relay.Do(t.Context(), DoRequest{
				Endpoint: endpoint,
				Grant:    test.grant,
				Protocol: protocol,
				Message:  []byte(test.message),
			})
			if !errors.Is(err, test.expErr) {
				t.Fatalf("error: %v; want %v", err, test.expErr)
			}
			if test.expEmpty && len(act) != 0 {
				t.Errorf("response: %s; want none", act)
			}
			if !strings.Contains(string(act), test.exp) {
				t.Errorf("response: %s; want it to have %s", act, test.exp)
			}
			if test.expCancelled {
				f.waitCancelled(t)
			}
		})
	}
}

// TestDoSameID holds that two agents may use one JSON-RPC id at a time.
func TestDoSameID(t *testing.T) {
	f := newFixture(t, 0)

	var wg sync.WaitGroup
	for _, text := range []string{"one", "two", "three"} {
		wg.Go(func() {
			act, err := f.relay.Do(t.Context(), DoRequest{
				Endpoint: f.endpoint,
				Grant:    "g1",
				Message:  []byte(call(1, "echo", text)),
			})
			if err != nil {
				t.Errorf("error: %v", err)
				return
			}
			if exp := `"text":"echo: ` + text + `"`; !strings.Contains(string(act), exp) {
				t.Errorf("response: %s; want it to have %s", act, exp)
			}
		})
	}
	wg.Wait()
}

// TestDoLeft holds that a tool learns that the agent no longer waits.
func TestDoLeft(t *testing.T) {
	f := newFixture(t, 0)

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		_, err := f.relay.Do(ctx, DoRequest{
			Endpoint: f.endpoint,
			Grant:    "g1",
			Message:  []byte(call(1, "wait", "")),
		})
		done <- err
	}()
	<-f.waiting
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("error: %v; want %v", err, context.Canceled)
	}
	f.waitCancelled(t)
}

// TestDoGone holds that a request to a tunnel that goes away is not
// waited for.
func TestDoGone(t *testing.T) {
	f := newFixture(t, 0)

	done := make(chan error, 1)
	go func() {
		_, err := f.relay.Do(t.Context(), DoRequest{
			Endpoint: f.endpoint,
			Grant:    "g1",
			Message:  []byte(call(1, "wait", "")),
		})
		done <- err
	}()
	<-f.waiting
	f.stop()
	if err := <-done; !errors.Is(err, ErrAway) {
		t.Errorf("error: %v; want %v", err, ErrAway)
	}
}

// TestHandler holds that a tunnel that dials a relay's WebSocket answers
// what is passed on to it.
func TestHandler(t *testing.T) {
	relay := &Relay{}
	srv := httptest.NewServer(relay.Handler(t.Context(), HandlerRequest{}))
	defer srv.Close()
	relay.Host = srv.Listener.Addr().String()

	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := ws.Dial(t.Context(), "ws://"+relay.Host+TunnelPath)
	if err != nil {
		t.Fatal(err)
	}
	client := &tunnel.Client{
		Key:  key,
		Host: relay.Host,
		Endpoints: []tunnel.Endpoint{
			newEndpoint(testName),
		},
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- client.Serve(ctx, conn)
	}()
	endpoint := endpointID(t, pub, testName)
	waitConnected(t, relay, endpoint)

	// A message larger than one read of the connection.
	text := strings.Repeat("long ", 20000)
	act, err := relay.Do(t.Context(), DoRequest{
		Endpoint: endpoint,
		Grant:    "g1",
		Message:  []byte(call(1, "echo", text)),
	})
	if err != nil {
		t.Fatal(err)
	}
	if exp := `"text":"echo: ` + text + `"`; !strings.Contains(string(act), exp) {
		t.Errorf("response: %d bytes; want it to have the text", len(act))
	}

	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("error: %v; want %v", err, context.Canceled)
	}
}

// TestHealth holds that a relay with nothing set says that it serves,
// and has no proxy keep the answer.
func TestHealth(t *testing.T) {
	relay := &Relay{}
	srv := httptest.NewServer(relay.Handler(t.Context(), HandlerRequest{}))
	defer srv.Close()

	resp, err := srv.Client().Get(srv.URL + HealthPath)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if act, exp := resp.StatusCode, http.StatusOK; act != exp {
		t.Errorf("status: %d; want %d", act, exp)
	}
	if act, exp := string(body), "ok\n"; act != exp {
		t.Errorf("body: %q; want %q", act, exp)
	}
	if act, exp := resp.Header.Get("Cache-Control"), "no-store"; act != exp {
		t.Errorf("Cache-Control: %q; want %q", act, exp)
	}
}

func TestServeTunnel(t *testing.T) {
	for _, test := range []struct {
		name string

		// host is the relay the tunnel takes itself to have dialed.
		host string

		// names are the endpoints a tunnel names that is no client of
		// this package's, nil for one that is.
		names [][]string

		expReason string
	}{
		{
			name:      "a proof made for another relay",
			host:      "other.example",
			expReason: tunnel.ReasonProof,
		},
		{
			name:      "a second tunnel of the endpoint",
			host:      "relay.example",
			expReason: tunnel.ReasonReplaced,
		},
		{
			name:      "no endpoint",
			host:      "relay.example",
			names:     [][]string{},
			expReason: tunnel.ReasonEndpoint,
		},
		{
			name: "a name with a word of nothing",
			host: "relay.example",
			names: [][]string{
				{"test", ""},
			},
			expReason: tunnel.ReasonEndpoint,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			relay := &Relay{
				Host: "relay.example",
			}
			pub, key, err := ed25519.GenerateKey(nil)
			if err != nil {
				t.Fatal(err)
			}
			if test.names != nil {
				// What a client of this package would not send.
				act := prove(t, relay, key, tunnel.AlgorithmEd25519, test.names)
				if act.Type != tunnel.TypeBye || act.Reason != test.expReason {
					t.Errorf(
						"answer: %q %q; want %q %q",
						act.Type, act.Reason, tunnel.TypeBye, test.expReason,
					)
				}
				return
			}
			client := &tunnel.Client{
				Key:  key,
				Host: test.host,
				Endpoints: []tunnel.Endpoint{
					newEndpoint(testName),
				},
			}
			first := connect(t, relay, client)
			if test.expReason == tunnel.ReasonReplaced {
				// The second is the one that connects after the first.
				waitConnected(t, relay, endpointID(t, pub, testName))
				connect(t, relay, client)
			}
			var bye *tunnel.ByeError
			if err := <-first; !errors.As(err, &bye) {
				t.Fatalf("error: %v; want a bye", err)
			}
			if act, exp := bye.Reason, test.expReason; act != exp {
				t.Errorf("reason: %q; want %q", act, exp)
			}
		})
	}
}

// TestServeTunnelEndpoints holds that two tunnels of one key serve at
// once where their endpoints are others, each asked what is its own,
// and that a tunnel is not asked for an endpoint of another key.
func TestServeTunnelEndpoints(t *testing.T) {
	relay := &Relay{
		Host: "relay.example",
	}
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	names := [][]string{
		{"one"},
		{"two", "three"},
		{},
	}
	var ends []<-chan error
	for _, name := range names {
		e := newEndpoint(name)
		// Each says which it is by the grant it has.
		e.HasGrant = func(grant string) bool {
			return grant == strings.Join(name, "/")
		}
		ends = append(ends, connect(t, relay, &tunnel.Client{
			Key:  key,
			Host: relay.Host,
			Endpoints: []tunnel.Endpoint{
				e,
			},
		}))
	}
	message := []byte(call(1, "echo", "hello"))
	for _, name := range names {
		endpoint := endpointID(t, pub, name)
		for {
			_, err := relay.Do(t.Context(), DoRequest{
				Endpoint: endpoint,
				Grant:    strings.Join(name, "/"),
				Message:  message,
			})
			if err == nil {
				break
			}
			if !errors.Is(err, ErrAway) {
				t.Fatalf("endpoint %q: %v", name, err)
			}
			time.Sleep(time.Millisecond)
		}
		// The grant of another endpoint is none of this one's.
		_, err := relay.Do(t.Context(), DoRequest{
			Endpoint: endpoint,
			Grant:    "another",
			Message:  message,
		})
		if !errors.Is(err, ErrRefused) {
			t.Errorf("endpoint %q: %v; want %v", name, err, ErrRefused)
		}
	}
	other, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = relay.Do(t.Context(), DoRequest{
		Endpoint: endpointID(t, other, names[0]),
		Grant:    "one",
		Message:  message,
	})
	if !errors.Is(err, ErrAway) {
		t.Errorf("another key's endpoint: %v; want %v", err, ErrAway)
	}
	for _, end := range ends {
		select {
		case err := <-end:
			t.Errorf("a tunnel ended: %v", err)
		default:
		}
	}
}

// TestServeTunnelAlgorithm holds that a tunnel says what its key is a
// key of, and that a relay ends one whose algorithm it does not take,
// with that as the reason, whatever the proof.
func TestServeTunnelAlgorithm(t *testing.T) {
	for _, test := range []struct {
		name      string
		algorithm string
		expReason string
	}{
		{
			name:      "an algorithm the relay does not take",
			algorithm: "ml-dsa-65",
			expReason: tunnel.ReasonAlgorithm,
		},
		{
			name:      "no algorithm",
			expReason: tunnel.ReasonAlgorithm,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			relay := &Relay{
				Host: "relay.example",
			}
			_, key, err := ed25519.GenerateKey(nil)
			if err != nil {
				t.Fatal(err)
			}
			bye := prove(t, relay, key, test.algorithm, [][]string{
				testName,
			})
			if bye.Type != tunnel.TypeBye || bye.Reason != test.expReason {
				t.Errorf(
					"answer: %q %q; want %q %q",
					bye.Type, bye.Reason, tunnel.TypeBye, test.expReason,
				)
			}
		})
	}
}

// TestServeTunnelAllows holds that a tunnel asks its endpoint whether a
// grant may call a tool, with the tool's name and arguments, and that a
// call it does not allow is answered as a tool that failed and does
// not reach the server, while the tools are listed as the server has
// them.
func TestServeTunnelAllows(t *testing.T) {
	for _, test := range []struct {
		name string

		grant   string
		message string

		// exp is the text of the tool's result, and expError that the
		// tool failed. expTools are the tools that are listed.
		exp      string
		expError bool
		expTools string
	}{
		{
			name:    "a tool the grant may call",
			grant:   "reader",
			message: call(1, "echo", "hello"),
			exp:     "echo: hello",
		},
		{
			name:    "a tool the grant may not call",
			grant:   "reader",
			message: call(1, "grant", ""),
			exp: "The tunnel did not pass this call on: what this agent was" +
				" granted does not allow the tool \"grant\". The person who" +
				" let the agent in decides what it may call.",
			expError: true,
		},
		{
			name:    "the same tool of another grant",
			grant:   "owner",
			message: call(1, "grant", ""),
			exp:     "grant: owner",
		},
		{
			name:    "a tool that is refused for its arguments",
			grant:   "reader",
			message: call(1, "echo", "secret"),
			exp: "The tunnel did not pass this call on: what this agent was" +
				" granted does not allow the tool \"echo\". The person who" +
				" let the agent in decides what it may call.",
			expError: true,
		},
		{
			name:  "the tools are listed whole",
			grant: "reader",
			message: `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{` +
				`"io.modelcontextprotocol/protocolVersion":"2026-07-28",` +
				`"io.modelcontextprotocol/clientCapabilities":{}}}}`,
			expTools: "echo grant wait",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			relay := &Relay{
				Host: "relay.example",
			}
			pub, key, err := ed25519.GenerateKey(nil)
			if err != nil {
				t.Fatal(err)
			}
			e := newEndpoint(testName)
			e.Allows = func(ctx context.Context, req tunnel.AllowsRequest) bool {
				if tunnel.Grant(ctx) == "owner" {
					return true
				}
				return req.Tool == "echo" && !strings.Contains(string(req.Arguments), "secret")
			}
			connect(t, relay, &tunnel.Client{
				Key:  key,
				Host: relay.Host,
				Endpoints: []tunnel.Endpoint{
					e,
				},
			})
			var data json.RawMessage
			for {
				data, err = relay.Do(t.Context(), DoRequest{
					Endpoint: endpointID(t, pub, testName),
					Grant:    test.grant,
					Message:  []byte(test.message),
				})
				if err == nil {
					break
				}
				if !errors.Is(err, ErrAway) {
					t.Fatal(err)
				}
				time.Sleep(time.Millisecond)
			}
			var res struct {
				ID     int `json:"id"`
				Result struct {
					Content []struct {
						Text string `json:"text"`
					} `json:"content"`
					IsError bool `json:"isError"`
					Tools   []struct {
						Name string `json:"name"`
					} `json:"tools"`
				} `json:"result"`
			}
			if err := json.Unmarshal(data, &res); err != nil {
				t.Fatalf("response: %v: %s", err, data)
			}
			if act, exp := res.ID, 1; act != exp {
				t.Errorf("id: %d; want %d", act, exp)
			}
			var act string
			if len(res.Result.Content) > 0 {
				act = res.Result.Content[0].Text
			}
			if act != test.exp {
				t.Errorf("text: %q; want %q", act, test.exp)
			}
			if act, exp := res.Result.IsError, test.expError; act != exp {
				t.Errorf("failed: %t; want %t", act, exp)
			}
			var tools []string
			for _, tool := range res.Result.Tools {
				tools = append(tools, tool.Name)
			}
			if act, exp := strings.Join(tools, " "), test.expTools; act != exp {
				t.Errorf("tools: %q; want %q", act, exp)
			}
		})
	}
}

// testName is the name of the endpoint a test's tunnel serves.
var testName = []string{"test"}

// endpointID returns the id of an endpoint of a key.
func endpointID(t *testing.T, key ed25519.PublicKey, name []string) string {
	t.Helper()
	id, err := tunnel.EndpointID(key, name)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// newEndpoint returns an endpoint that answers with the tools of
// [newServer] and has every grant.
func newEndpoint(name []string) tunnel.Endpoint {
	return tunnel.Endpoint{
		Name:   name,
		Server: newServer(nil, nil),
		HasGrant: func(string) bool {
			return true
		},
	}
}

// prove connects to a relay as a tunnel that names endpoints as they
// are given, proves its key, and returns what the relay answers.
func prove(t *testing.T, relay *Relay, key ed25519.PrivateKey, algorithm string, names [][]string) *tunnel.Message {
	t.Helper()
	a, b := tunnel.Pipe()
	go relay.ServeTunnel(t.Context(), a)

	hello, err := b.Read()
	if err != nil {
		t.Fatal(err)
	}
	pub := key.Public().(ed25519.PublicKey)
	var ids []string
	for _, name := range names {
		// A name that is none has no id, and is signed as nothing.
		id, _ := tunnel.EndpointID(pub, name)
		ids = append(ids, id)
	}
	err = b.Write(&tunnel.Message{
		Type:      tunnel.TypeAuth,
		Algorithm: algorithm,
		Key:       tunnel.EncodeKey(pub),
		Endpoints: names,
		Signature: tunnel.Prove(key, tunnel.ProveRequest{
			Host:      relay.Host,
			Nonce:     hello.Nonce,
			Endpoints: ids,
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	answer, err := b.Read()
	if err != nil {
		t.Fatal(err)
	}
	return answer
}

// fixture is a relay with one tunnel connected, whose machine gave the
// grant g1.
type fixture struct {
	relay *Relay
	stop  context.CancelFunc

	// key is the tunnel's public key, as it is written, and endpoint
	// the id of the endpoint it serves, which is named [testName].
	key      string
	endpoint string

	// waiting has a value when the wait tool was called, and cancelled
	// when it learned that nobody waits.
	waiting   chan struct{}
	cancelled chan struct{}

	// private is the tunnel's key, which the machine pairs with.
	private ed25519.PrivateKey
}

func newFixture(t *testing.T, timeout time.Duration) *fixture {
	t.Helper()
	f := &fixture{
		relay: &Relay{
			Host:    "relay.example",
			Timeout: timeout,
			Signing: newSigning(),
			Agents: func(host string) bool {
				return host == "agent.example"
			},
			Fetch: fetchClient,
		},
		waiting:   make(chan struct{}, 1),
		cancelled: make(chan struct{}, 1),
	}
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	f.key = tunnel.EncodeKey(pub)
	f.endpoint = endpointID(t, pub, testName)
	f.private = key

	ctx, cancel := context.WithCancel(t.Context())
	f.stop = cancel
	t.Cleanup(cancel)

	a, b := tunnel.Pipe()
	go f.relay.ServeTunnel(ctx, a)
	client := &tunnel.Client{
		Key:  key,
		Host: f.relay.Host,
		Endpoints: []tunnel.Endpoint{
			{
				Name:   testName,
				Server: newServer(f.waiting, f.cancelled),
				HasGrant: func(grant string) bool {
					return grant == "g1"
				},
			},
		},
	}
	go client.Serve(ctx, b)

	waitConnected(t, f.relay, f.endpoint)
	return f
}

// waitConnected returns when a relay has the tunnel that serves an
// endpoint: when a message is passed on to it.
func waitConnected(t *testing.T, relay *Relay, endpoint string) {
	t.Helper()
	for {
		_, err := relay.Do(t.Context(), DoRequest{
			Endpoint: endpoint,
			Grant:    "g1",
			Message:  []byte(`{"jsonrpc":"2.0","method":"notifications/cancelled"}`),
		})
		if err == nil {
			return
		}
		if !errors.Is(err, ErrAway) {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
}

func (f *fixture) waitCancelled(t *testing.T) {
	t.Helper()
	select {
	case <-f.cancelled:
	case <-time.After(5 * time.Second):
		t.Error("the tool did not learn that nobody waits")
	}
}

// connect connects a tunnel to a relay over a pipe and returns where the
// error it ends with comes.
func connect(t *testing.T, relay *Relay, client *tunnel.Client) <-chan error {
	t.Helper()
	a, b := tunnel.Pipe()
	done := make(chan error, 1)
	go relay.ServeTunnel(t.Context(), a)
	go func() {
		done <- client.Serve(t.Context(), b)
	}()
	return done
}

type arguments struct {
	Text string `json:"text,omitempty"`
}

// newServer returns an MCP server with the tool echo, which answers with
// its text, and the tool wait, which answers when nobody waits.
func newServer(waiting, cancelled chan struct{}) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{
		Name:    "test",
		Version: "1",
	}, nil)
	mcp.AddTool(s,
		&mcp.Tool{
			Name: "echo",
		},
		func(_ context.Context, _ *mcp.CallToolRequest, args arguments) (*mcp.CallToolResult, any, error) {
			res := &mcp.CallToolResult{
				Content: []mcp.Content{
					&mcp.TextContent{
						Text: "echo: " + args.Text,
					},
				},
			}
			return res, nil, nil
		},
	)
	mcp.AddTool(s,
		&mcp.Tool{
			Name: "grant",
		},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ arguments) (*mcp.CallToolResult, any, error) {
			res := &mcp.CallToolResult{
				Content: []mcp.Content{
					&mcp.TextContent{
						Text: "grant: " + tunnel.Grant(ctx),
					},
				},
			}
			return res, nil, nil
		},
	)
	mcp.AddTool(s,
		&mcp.Tool{
			Name: "wait",
		},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ arguments) (*mcp.CallToolResult, any, error) {
			waiting <- struct{}{}
			<-ctx.Done()
			cancelled <- struct{}{}
			return nil, nil, ctx.Err()
		},
	)
	return s
}

// call returns the message that calls a tool, of the protocol's revision
// that has no handshake.
func call(id any, tool, text string) string {
	return fmt.Sprintf(
		`{"jsonrpc":"2.0","id":%v,"method":"tools/call","params":{"name":%q,"arguments":{"text":%q},"_meta":{`+
			`"io.modelcontextprotocol/protocolVersion":"2026-07-28",`+
			`"io.modelcontextprotocol/clientCapabilities":{}}}}`,
		id, tool, text,
	)
}
