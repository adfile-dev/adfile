package relay

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"adfile.dev/adfile/internal/tunnel"
)

// TestClientAddr holds which address a request is counted for.
func TestClientAddr(t *testing.T) {
	for _, test := range []struct {
		name string

		// header is the header the relay is told a proxy writes, and
		// values what a request has under it.
		header string
		values []string
		remote string

		exp string
	}{
		{
			name:   "where it came from",
			remote: "192.0.2.1:5555",
			exp:    "192.0.2.1",
		},
		{
			name:   "a header the relay was not told of is anybody's",
			values: []string{"198.51.100.7"},
			remote: "192.0.2.1:5555",
			exp:    "192.0.2.1",
		},
		{
			name:   "the proxy's word",
			header: "X-Forwarded-For",
			values: []string{"198.51.100.7"},
			remote: "192.0.2.1:5555",
			exp:    "198.51.100.7",
		},
		{
			name:   "the last address, which the proxy wrote, and not what the client wrote before it",
			header: "X-Forwarded-For",
			values: []string{"203.0.113.9, 198.51.100.7"},
			remote: "192.0.2.1:5555",
			exp:    "198.51.100.7",
		},
		{
			name:   "the last header of two",
			header: "X-Forwarded-For",
			values: []string{"203.0.113.9", "198.51.100.7"},
			remote: "192.0.2.1:5555",
			exp:    "198.51.100.7",
		},
		{
			name:   "no such header on the request",
			header: "X-Forwarded-For",
			remote: "192.0.2.1:5555",
			exp:    "192.0.2.1",
		},
		{
			name:   "an IPv6 address is its network",
			remote: "[2001:db8:1:2:3:4:5:6]:5555",
			exp:    "2001:db8:1:2::/64",
		},
		{
			name:   "an IPv4 address written as IPv6",
			remote: "[::ffff:192.0.2.1]:5555",
			exp:    "192.0.2.1",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := &Relay{
				AddrHeader: test.header,
			}
			hr := httptest.NewRequest(http.MethodGet, "/", nil)
			hr.RemoteAddr = test.remote
			for _, v := range test.values {
				hr.Header.Add("X-Forwarded-For", v)
			}
			if act := r.clientAddr(hr); act != test.exp {
				t.Errorf("address: %q; want %q", act, test.exp)
			}
		})
	}
}

// TestLimits holds what of a relay is limited by address, and that an
// agent's requests at the MCP endpoint are not.
func TestLimits(t *testing.T) {
	for _, test := range []struct {
		name   string
		method string
		path   string

		// expKind is the kind the request is counted as, empty where it
		// is not counted.
		expKind string
	}{
		{
			name:    "a tunnel",
			method:  http.MethodGet,
			path:    TunnelPath,
			expKind: LimitTunnel,
		},
		{
			name:    "a pairing begun",
			method:  http.MethodGet,
			path:    AuthorizePath,
			expKind: LimitAuthorize,
		},
		{
			name:    "a code claimed",
			method:  http.MethodPost,
			path:    tunnel.PairPath,
			expKind: LimitPair,
		},
		{
			name:    "a code answered",
			method:  http.MethodPost,
			path:    tunnel.PairAnswerPath,
			expKind: LimitPair,
		},
		{
			name:    "a token",
			method:  http.MethodPost,
			path:    TokenPath,
			expKind: LimitToken,
		},
		{
			name:   "what an agent asks",
			method: http.MethodPost,
			path:   MCPPath + "/aaaaaaaaaaaaaaaaaaaaaaaaaa",
		},
		{
			name:   "what the pairing page asks over and over",
			method: http.MethodGet,
			path:   AuthorizePath + "/status",
		},
		{
			name:   "where to get a token",
			method: http.MethodGet,
			path:   ResourceMetadataPath + MCPPath + "/aaaaaaaaaaaaaaaaaaaaaaaaaa",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			limiter := &refusing{}
			r := &Relay{
				Host:    "relay.example",
				Limiter: limiter,
			}
			srv := httptest.NewServer(r.Handler(t.Context(), HandlerRequest{}))
			defer srv.Close()

			hr, err := http.NewRequest(test.method, srv.URL+test.path, strings.NewReader("{}"))
			if err != nil {
				t.Fatal(err)
			}
			res, err := http.DefaultClient.Do(hr)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			exp := Limited{}
			if test.expKind != "" {
				exp = Limited{
					Kind: test.expKind,
					Addr: "127.0.0.1",
				}
			}
			if act := limiter.asked; act != exp {
				t.Errorf("asked: %+v; want %+v", act, exp)
			}
			refused := res.StatusCode == http.StatusTooManyRequests
			if exp := test.expKind != ""; refused != exp {
				t.Errorf("status: %d; refused %t, want %t", res.StatusCode, refused, exp)
			}
		})
	}
}

// refusing is a limiter that allows nothing and keeps what it was asked.
type refusing struct {
	asked Limited
}

var _ Limiter = (*refusing)(nil)

func (l *refusing) Allow(what Limited) bool {
	l.asked = what
	return false
}
