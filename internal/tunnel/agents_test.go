package tunnel

import (
	"testing"

	"github.com/gobwas/glob"
)

// TestMatchAgentHost holds that a pattern is of a whole host: a host
// that only ends or begins as the pattern does is another's.
func TestMatchAgentHost(t *testing.T) {
	for _, test := range []struct {
		name     string
		patterns []string
		clientID string
		exp      bool
	}{
		{
			name:     "the host itself",
			patterns: []string{"chatgpt.com"},
			clientID: "https://chatgpt.com/oauth/codex/client.json",
			exp:      true,
		},
		{
			name:     "the host in another case",
			patterns: []string{"chatgpt.com"},
			clientID: "https://CHATGPT.COM/client.json",
			exp:      true,
		},
		{
			name:     "a host that ends as the pattern does",
			patterns: []string{"chatgpt.com"},
			clientID: "https://notchatgpt.com/client.json",
		},
		{
			name:     "a host that begins as the pattern does",
			patterns: []string{"chatgpt.com"},
			clientID: "https://chatgpt.com.example/client.json",
		},
		{
			name:     "a host below the pattern's",
			patterns: []string{"chatgpt.com"},
			clientID: "https://a.chatgpt.com/client.json",
		},
		{
			name:     "a dot that is a dot",
			patterns: []string{"chatgpt.com"},
			clientID: "https://chatgptxcom/client.json",
		},
		{
			name:     "the pattern's host in the path of another",
			patterns: []string{"chatgpt.com"},
			clientID: "https://agent.example/chatgpt.com",
		},
		{
			name:     "the pattern's host as the user of another",
			patterns: []string{"chatgpt.com"},
			clientID: "https://chatgpt.com@agent.example/client.json",
		},
		{
			name:     "a glob of the hosts below one",
			patterns: []string{"*.example.com"},
			clientID: "https://agent.example.com/client.json",
			exp:      true,
		},
		{
			name:     "a glob of the hosts below one, and the one",
			patterns: []string{"*.example.com"},
			clientID: "https://example.com/client.json",
		},
		{
			name:     "the second of two",
			patterns: []string{"claude.ai", "chatgpt.com"},
			clientID: "https://chatgpt.com/client.json",
			exp:      true,
		},
		{
			name:     "any",
			patterns: []string{"*"},
			clientID: "https://agent.example/client.json",
			exp:      true,
		},
		{
			name:     "none",
			clientID: "https://chatgpt.com/client.json",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var patterns []*glob.Pattern
			for _, s := range test.patterns {
				p, err := glob.Compile(s)
				if err != nil {
					t.Fatal(err)
				}
				patterns = append(patterns, p)
			}
			act := MatchAgentHost(patterns, AgentHost(test.clientID))
			if act != test.exp {
				t.Errorf("match: %t; want %t", act, test.exp)
			}
		})
	}
}
