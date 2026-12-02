package tunnel

import (
	"net/url"
	"strings"

	"github.com/gobwas/glob"
)

// MatchAgentHost reports whether a host, as [AgentHost] returns it, is
// matched by one of the patterns: each a host in lower case, as
// chatgpt.com, or a glob of hosts, as *.example.com. A pattern matches
// a whole host and never a part of one: chatgpt.com is not matched by
// notchatgpt.com.
func MatchAgentHost(patterns []*glob.Pattern, host string) bool {
	for _, p := range patterns {
		if p.Match(host) {
			return true
		}
	}
	return false
}

// AgentHost returns the host an agent says who it is at, for its client
// id, in lower case, and the id itself where it is no address.
func AgentHost(clientID string) string {
	u, err := url.Parse(clientID)
	if err != nil || u.Hostname() == "" {
		return clientID
	}
	return strings.ToLower(u.Hostname())
}
