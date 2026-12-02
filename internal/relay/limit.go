package relay

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// The kinds of thing a relay has limited, each by the address it is
// asked from. What an agent asks at the MCP endpoint is none of them:
// the agents of one vendor come from few addresses, and each has a
// token.
const (
	// LimitPair is a machine's post of a pairing: a code claimed or
	// answered.
	LimitPair = "pair"

	// LimitAuthorize is a pairing begun: a page shown, for which an
	// agent's document was fetched.
	LimitAuthorize = "authorize"

	// LimitToken is an exchange for a token. It is an agent's, and so
	// comes from the few addresses of a vendor.
	LimitToken = "token"

	// LimitTunnel is a tunnel's connection.
	LimitTunnel = "tunnel"
)

// Limited is what a relay asks a [Limiter] about: a kind of thing, and
// the address it is asked from.
type Limited struct {
	// Kind is one of the kinds, as [LimitPair].
	Kind string

	// Addr is the address, or the network of one that is IPv6.
	Addr string
}

// Limiter reports whether one more thing may be done now. How much may
// be, and where it is counted, is not the relay's to know.
type Limiter interface {
	Allow(Limited) bool
}

// clientAddr returns the address a request is counted for: the one it
// came from, or, where the relay is told the header a proxy before it
// writes that in, the last one the header has, which is the proxy's own
// word and not the client's. An IPv6 address is its network of 64 bits,
// which is what one subscriber has.
func (r *Relay) clientAddr(hr *http.Request) string {
	addr := hr.RemoteAddr
	if host, _, err := net.SplitHostPort(addr); err == nil {
		addr = host
	}
	if r.AddrHeader != "" {
		values := hr.Header.Values(r.AddrHeader)
		if len(values) > 0 {
			list := strings.Split(values[len(values)-1], ",")
			if last := strings.TrimSpace(list[len(list)-1]); last != "" {
				addr = last
			}
		}
	}
	ip, err := netip.ParseAddr(addr)
	if err != nil {
		return addr
	}
	ip = ip.Unmap()
	if ip.Is6() {
		if prefix, err := ip.Prefix(64); err == nil {
			return prefix.String()
		}
	}
	return ip.String()
}

// limit returns a handler that answers 429 where the address a request
// is counted for did too much of a kind, and passes it on otherwise.
func (r *Relay) limit(kind string, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, hr *http.Request) {
		what := Limited{
			Kind: kind,
			Addr: r.clientAddr(hr),
		}
		if r.Limiter != nil && !r.Limiter.Allow(what) {
			http.Error(w, "too many requests from this address: try again in a minute", http.StatusTooManyRequests)
			return
		}
		h.ServeHTTP(w, hr)
	})
}
