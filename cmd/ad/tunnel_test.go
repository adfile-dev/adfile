package main

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v4"

	"adfile.dev/adfile/internal/relay"
	"adfile.dev/adfile/internal/tunnel"
)

func TestTunnelServe(t *testing.T) {
	for _, test := range []struct {
		name  string
		relay string

		expStderr string
	}{
		{
			name:      "a host and no URL",
			relay:     "relay.example",
			expStderr: "--relay: \"relay.example\" is not a relay's URL: write it as https://relay.example\n",
		},
		{
			name:      "a host and a port and no URL",
			relay:     "relay.example:8443",
			expStderr: "--relay: \"relay.example:8443\" is not a relay's URL: write it as https://relay.example\n",
		},
		{
			name:      "the address of a page",
			relay:     "https://relay.example/tunnel",
			expStderr: "--relay: \"https://relay.example/tunnel\" is not a relay's URL: write it as https://relay.example\n",
		},
		{
			name:      "a WebSocket's scheme",
			relay:     "wss://relay.example",
			expStderr: "--relay: \"wss://relay.example\" is not a relay's URL: write it as https://relay.example\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			out := run(t, scenario{
				args: []string{
					"tunnel", "serve", "--relay", test.relay,
				},
				noTerminal: true,
			})
			if exp := 2; out.exit != exp {
				t.Errorf("exit: %d; want %d", out.exit, exp)
			}
			if act, exp := out.stderr, test.expStderr; act != exp {
				t.Errorf("stderr: %q; want %q", act, exp)
			}
		})
	}
}

// TestTunnelServeProjects holds that one tunnel serves several
// projects at one address, and that an agent that is paired with the
// profile reaches those it was let in to and no other, with what it
// may do in each.
func TestTunnelServeProjects(t *testing.T) {
	const (
		pairings = "g1=Agent@https://agent.example/client.json" +
			" g2=https://other.example/client.json" +
			" g4=https://nowhere.example/client.json"
		one = "g1=https://agent.example/client.json" + mayApply
		// A grant the profile does not have enters nothing, whatever
		// a project keeps of it.
		two = "g2=https://other.example/client.json g3=https://gone.example/client.json"
	)
	for _, test := range []struct {
		name string

		// grant is the grant the agent's token is of.
		grant     string
		tool      string
		arguments string

		// list has the agent ask for the tools in place of calling
		// one: the answer is then their names, in order, with spaces
		// between.
		list bool

		// message is the whole message the agent sends, in place of a
		// call of a tool, and protocol the revision it says it speaks,
		// in the header. It is optional.
		//
		// Zero means the latest revision, and a call of the tool.
		message  string
		protocol string

		expStatus int
		exp       string
		expError  bool
	}{
		{
			name:      "the projects an agent was let in to",
			grant:     "g1",
			tool:      "list_projects",
			arguments: `{}`,
			expStatus: http.StatusOK,
			exp: `{"projects":[` +
				`{"project":"one","profile":"default","accounts":[],"revisions":false,"apply":true}]}` + "\n",
		},
		{
			name:      "those of another agent, which may not apply",
			grant:     "g2",
			tool:      "list_projects",
			arguments: `{}`,
			expStatus: http.StatusOK,
			exp: `{"projects":[` +
				`{"project":"two","profile":"default","accounts":[],"revisions":false,"apply":false}]}` + "\n",
		},
		{
			name:      "a tool of the one project an agent has, which is not named",
			grant:     "g2",
			tool:      "list_files",
			arguments: `{}`,
			expStatus: http.StatusOK,
			exp:       "adfile.yaml\nadfile.d/more.yaml\n",
		},
		{
			name:      "a tool of a project the agent was not let in to",
			grant:     "g1",
			tool:      "list_files",
			arguments: `{"project":"two"}`,
			expStatus: http.StatusOK,
			exp:       `project: there is no project "two" for this agent; there is "one"`,
			expError:  true,
		},
		{
			// The tunnel answers, and the tool is not called.
			name:      "a tool the agent's grant does not allow in the project",
			grant:     "g2",
			tool:      "apply",
			arguments: `{"plan":"p1"}`,
			expStatus: http.StatusOK,
			exp: "The tunnel did not pass this call on: what this agent was" +
				" granted does not allow the tool \"apply\". The person who" +
				" let the agent in decides what it may call.",
			expError: true,
		},
		{
			// The call reaches the tool, which finds no such plan.
			name:      "the same tool of an agent whose grant allows it",
			grant:     "g1",
			tool:      "apply",
			arguments: `{"plan":"p1"}`,
			expStatus: http.StatusOK,
			exp: "the plan is not the one that id is of: the configuration or" +
				" the accounts changed since. Nothing is applied: see the plan again",
			expError: true,
		},
		{
			name:      "an agent that is paired and was let in to no project",
			grant:     "g4",
			tool:      "list_files",
			arguments: `{}`,
			expStatus: http.StatusOK,
			exp: "This agent is let in to no project that is served now. The" +
				" user lets it in by running this in the project's" +
				" directory:\n\n  ad tunnel allow nowhere.example\n\n" +
				"and serves the project with `ad tunnel serve`.",
			expError: true,
		},
		{
			// The tools are listed as they are on this machine: the
			// tunnel takes none out, and says of one that is not
			// allowed when it is called.
			name:      "the tools an agent is told of",
			grant:     "g2",
			list:      true,
			expStatus: http.StatusOK,
			exp: "apply edit_file list_accounts list_assets list_files list_projects" +
				" list_revisions plan pull read_file schema stats write_file",
		},
		{
			// An agent of the latest revision asks what the server
			// is before anything else.
			name:  "what the server speaks, asked in the latest revision",
			grant: "g2",
			message: `{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{"_meta":{` +
				`"io.modelcontextprotocol/protocolVersion":"2026-07-28",` +
				`"io.modelcontextprotocol/clientCapabilities":{}}}}`,
			expStatus: http.StatusOK,
			exp:       "speaks 2026-07-28 2025-11-25 2025-06-18 2025-03-26 2024-11-05",
		},
		{
			// An agent that does not say so in the request is told
			// there is no such method, as the revisions before had
			// none, and goes on with their handshake.
			name:      "the same asked as an earlier revision asks",
			grant:     "g2",
			protocol:  "2025-11-25",
			message:   `{"jsonrpc":"2.0","id":1,"method":"server/discover"}`,
			expStatus: http.StatusOK,
			exp:       `method not found: "server/discover"`,
		},
		{
			name:     "the handshake of an earlier revision",
			grant:    "g2",
			protocol: "2025-11-25",
			message: `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{` +
				`"protocolVersion":"2025-11-25","capabilities":{},` +
				`"clientInfo":{"name":"agent","version":"1"}}}`,
			expStatus: http.StatusOK,
			exp:       "settled on 2025-11-25",
		},
		{
			name:      "the tools, asked in an earlier revision",
			grant:     "g2",
			list:      true,
			protocol:  "2025-11-25",
			message:   `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
			expStatus: http.StatusOK,
			exp: "apply edit_file list_accounts list_assets list_files list_projects" +
				" list_revisions plan pull read_file schema stats write_file",
		},
		{
			// The schema is of no project, and takes none.
			name:      "the schema of a value",
			grant:     "g1",
			tool:      "schema",
			arguments: `{"path":"defaults.geo"}`,
			expStatus: http.StatusOK,
			exp: `{"type":"array","items":{"type":"string","pattern":"^[A-Za-z]{2}$"},` +
				`"$schema":"https://json-schema.org/draft/2020-12/schema",` +
				`"description":"Countries to target, each by its two letters of ISO 3166-1.` +
				` A campaign's replace the defaults' whole, and an empty list is none: what the account has is taken away."}` + "\n",
		},
		{
			// It says nothing of a project, so it is also an agent's
			// that was let in to none.
			name:      "the schema, for an agent that was let in to no project",
			grant:     "g4",
			tool:      "schema",
			arguments: `{"path":"defaults.geo"}`,
			expStatus: http.StatusOK,
			exp: `{"type":"array","items":{"type":"string","pattern":"^[A-Za-z]{2}$"},` +
				`"$schema":"https://json-schema.org/draft/2020-12/schema",` +
				`"description":"Countries to target, each by its two letters of ISO 3166-1.` +
				` A campaign's replace the defaults' whole, and an empty list is none: what the account has is taken away."}` + "\n",
		},
		{
			name:      "the schema of a value there is not",
			grant:     "g1",
			tool:      "schema",
			arguments: `{"path":"nope"}`,
			expStatus: http.StatusOK,
			exp:       "--path: nope: no such field: the file has accounts, ads, assets, budgets, campaigns, defaults, groups, name, negative_keywords",
			expError:  true,
		},
		{
			name:      "a grant a project keeps and the profile does not",
			grant:     "g3",
			tool:      "list_files",
			arguments: `{"project":"two"}`,
			expStatus: http.StatusUnauthorized,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			signing := &relay.Signing{
				Keys: relay.Keys{
					1: []byte("a secret of thirty-two bytes, yes"),
				},
				Key: 1,
			}
			r := &relay.Relay{
				Signing: signing,
			}
			srv := httptest.NewUnstartedServer(r.Handler(t.Context(), relay.HandlerRequest{}))
			addr := srv.Listener.Addr().String()
			r.Host = addr
			srv.Start()
			defer srv.Close()

			// The key of the settings is the one of a seed of zeros.
			key := ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))
			endpoint, err := tunnel.EndpointID(key.Public().(ed25519.PublicKey), tunnelEndpoint)
			if err != nil {
				t.Fatal(err)
			}
			token, err := signing.Sign(addr, relay.Token{
				Endpoint: endpoint,
				Grant:    test.grant,
				Expires:  time.Now().Add(time.Hour),
			})
			if err != nil {
				t.Fatal(err)
			}
			body := fmt.Sprintf(
				`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s,"_meta":{`+
					`"io.modelcontextprotocol/protocolVersion":"2026-07-28",`+
					`"io.modelcontextprotocol/clientCapabilities":{}}}}`,
				test.tool, test.arguments,
			)
			if test.list {
				body = `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{` +
					`"io.modelcontextprotocol/protocolVersion":"2026-07-28",` +
					`"io.modelcontextprotocol/clientCapabilities":{}}}}`
			}
			if test.message != "" {
				body = test.message
			}
			protocol := relay.ProtocolVersion
			if test.protocol != "" {
				protocol = test.protocol
			}
			type answer struct {
				status int
				text   string
				failed bool
			}
			// The agent asks until the tunnel is there, and the command
			// is stopped once it was answered.
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			answered := make(chan answer, 1)
			go func() {
				defer cancel()
				for ctx.Err() == nil {
					req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+relay.MCPPath, strings.NewReader(body))
					if err != nil {
						return
					}
					req.Header.Set("Content-Type", "application/json")
					req.Header.Set("MCP-Protocol-Version", protocol)
					req.Header.Set("Authorization", "Bearer "+token)
					res, err := http.DefaultClient.Do(req)
					if err != nil {
						return
					}
					var said struct {
						Result struct {
							Content []struct {
								Text string `json:"text"`
							} `json:"content"`
							IsError bool `json:"isError"`
							Tools   []struct {
								Name string `json:"name"`
							} `json:"tools"`
							SupportedVersions []string `json:"supportedVersions"`
							ProtocolVersion   string   `json:"protocolVersion"`
						} `json:"result"`
						Error struct {
							Message string `json:"message"`
						} `json:"error"`
					}
					json.NewDecoder(res.Body).Decode(&said)
					res.Body.Close()
					a := answer{
						status: res.StatusCode,
						failed: said.Result.IsError,
					}
					if len(said.Result.Content) > 0 {
						a.text = said.Result.Content[0].Text
					}
					if test.list {
						var names []string
						for _, tool := range said.Result.Tools {
							names = append(names, tool.Name)
						}
						slices.Sort(names)
						a.text = strings.Join(names, " ")
					}
					// Where there is no result, the answer is the
					// error of the protocol.
					if a.text == "" {
						a.text = said.Error.Message
					}
					// What a server says of itself is the revisions
					// it speaks, or the one a handshake settled on.
					if v := said.Result.SupportedVersions; len(v) > 0 {
						a.text = "speaks " + strings.Join(v, " ")
					}
					if v := said.Result.ProtocolVersion; v != "" {
						a.text = "settled on " + v
					}
					// A tunnel that is not there yet is said so by the
					// relay, as a tool that failed.
					if strings.Contains(a.text, "is not connected to the relay") {
						time.Sleep(time.Millisecond)
						continue
					}
					answered <- a
					return
				}
			}()
			// dir is the directory the command works in.
			var dir string
			out := run(t, scenario{
				args: []string{
					"tunnel", "serve", "--log-level", "off", "--relay", srv.URL, "--projects", "one,two,three",
				},
				ctx: ctx,
				// Nobody is let in to the third, which is said.
				project: map[string]string{
					"one/adfile.yaml":        "name: one\n",
					"two/adfile.yaml":        "name: two\n",
					"two/adfile.d/more.yaml": "# more\n",
					"three/adfile.yaml":      "name: three\n",
				},
				setup: func(cwd string) {
					dir = cwd
				},
				grants: map[string]string{
					"one": one,
					"two": two,
				},
				tunnelKey:  zeroKey,
				pairings:   pairings,
				noTerminal: true,
			})
			exp := "\nServing tunnel at http://<relay>" + relay.MCPPath + ":\n" +
				" - " + filepath.Join(dir, "one") + "\n" +
				" - " + filepath.Join(dir, "three") + "\n" +
				" - " + filepath.Join(dir, "two") + "\n" +
				"\n" +
				"No agent is let in to " + filepath.Join(dir, "three") + "." +
				" To let in those that are paired:\n" +
				"\n" +
				"  ad -C " + filepath.Join(dir, "three") +
				" tunnel allow agent.example nowhere.example other.example\n" +
				"\n" +
				"To pair an agent, add that address as a connector in it, and run\n" +
				"`ad tunnel pair --code <code>` with the code it shows.\n" +
				"\n"
			if act := strings.ReplaceAll(out.stderr, addr, "<relay>"); act != exp {
				t.Errorf("stderr: %q; want %q", act, exp)
			}
			var act answer
			select {
			case act = <-answered:
			default:
				t.Fatal("the agent was not answered")
			}
			if act.status != test.expStatus {
				t.Errorf("status: %d; want %d", act.status, test.expStatus)
			}
			if act.text != test.exp {
				t.Errorf("text: %q; want %q", act.text, test.exp)
			}
			if act.failed != test.expError {
				t.Errorf("failed: %t; want %t", act.failed, test.expError)
			}
		})
	}
}

// TestTunnelForget holds that forget takes back what the agents it
// names were given of the project it runs in and keeps what the others
// were. It opens no settings and dials no relay.
func TestTunnelForget(t *testing.T) {
	const (
		claude  = "one=https://claude.ai/oauth/client.json"
		chatgpt = "two=ChatGPT@https://chatgpt.com/oauth/client.json"
		other   = "zed=https://agent.example/client.json"
	)
	for _, test := range []struct {
		name  string
		hosts []string

		// all is that the pairing is to be forgotten, with --all.
		all bool

		expExit   int
		expStderr string

		// expGrants is what the project keeps, "" for none, and
		// expPairings what the profile does, which has both before
		// and a third agent that was let in to no project.
		expGrants   string
		expPairings string

		// expElsewhere is that another project, which had let ChatGPT
		// in, has forgotten it too.
		expElsewhere bool
	}{
		{
			// What another project has of the agent is gone with the
			// machine's grant.
			name:  "the pairing, with --all",
			all:   true,
			hosts: []string{"chatgpt.com"},
			expStderr: "Forgot ChatGPT (https://chatgpt.com/oauth/client.json)," +
				" which was paired with this machine.\n",
			expGrants:    claude,
			expPairings:  claude + " " + other,
			expElsewhere: true,
		},
		{
			name:  "the pairing of an agent that was let in to no project here",
			all:   true,
			hosts: []string{"agent.example"},
			expStderr: "Forgot https://agent.example/client.json," +
				" which was paired with this machine.\n",
			expGrants:   claude + " " + chatgpt,
			expPairings: claude + " " + chatgpt,
		},
		{
			name:        "the pairing of an agent that is not paired",
			all:         true,
			hosts:       []string{"gemini.google.com"},
			expExit:     1,
			expStderr:   "no agent that is paired with this machine matches \"gemini.google.com\"\n",
			expGrants:   claude + " " + chatgpt,
			expPairings: claude + " " + chatgpt + " " + other,
		},
		{
			name:      "an agent by its host",
			hosts:     []string{"chatgpt.com"},
			expStderr: "Forgot ChatGPT (https://chatgpt.com/oauth/client.json).\n",
			expGrants: claude,
		},
		{
			name:      "an agent by a glob of its host",
			hosts:     []string{"claude.*"},
			expStderr: "Forgot https://claude.ai/oauth/client.json.\n",
			expGrants: chatgpt,
		},
		{
			name:  "two hosts",
			hosts: []string{"claude.ai", "ChatGPT.com"},
			expStderr: "Forgot https://claude.ai/oauth/client.json.\n" +
				"Forgot ChatGPT (https://chatgpt.com/oauth/client.json).\n",
		},
		{
			name:  "all",
			hosts: []string{"*"},
			expStderr: "Forgot https://claude.ai/oauth/client.json.\n" +
				"Forgot ChatGPT (https://chatgpt.com/oauth/client.json).\n",
		},
		{
			name:      "a word that is no host",
			hosts:     []string{"claude"},
			expExit:   1,
			expStderr: "no agent that was let in to the project in <dir> matches \"claude\"\n",
			expGrants: claude + " " + chatgpt,
		},
		{
			name:      "a host that only ends as an agent's does",
			hosts:     []string{"gpt.com"},
			expExit:   1,
			expStderr: "no agent that was let in to the project in <dir> matches \"gpt.com\"\n",
			expGrants: claude + " " + chatgpt,
		},
		{
			name:      "an agent that was not let in",
			hosts:     []string{"agent.example"},
			expExit:   1,
			expStderr: "no agent that was let in to the project in <dir> matches \"agent.example\"\n",
			expGrants: claude + " " + chatgpt,
		},
		{
			name:      "no glob",
			hosts:     []string{"["},
			expExit:   2,
			expStderr: "\"[\" is not a host or a glob of hosts: ",
			expGrants: claude + " " + chatgpt,
		},
		{
			name:      "no host",
			expExit:   2,
			expStderr: "it takes the hosts of the agents: ad tunnel forget chatgpt.com\n",
			expGrants: claude + " " + chatgpt,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir, elsewhere := newProjectDir(t), newProjectDir(t)
			args := []string{"-C", dir, "tunnel", "forget"}
			if test.all {
				args = append(args, "--all")
			}
			out := run(t, scenario{
				args:     append(args, test.hosts...),
				pairings: claude + " " + chatgpt + " " + other,
				grants: map[string]string{
					dir:       claude + " " + chatgpt,
					elsewhere: chatgpt,
				},
			})
			if act, exp := grantsOf(t, out.machine, elsewhere) == "", test.expElsewhere; act != exp {
				t.Errorf("forgotten elsewhere: %t; want %t", act, exp)
			}
			// A project's forgetting leaves the profile's as it was.
			expPairings := test.expPairings
			if !test.all {
				expPairings = claude + " " + chatgpt + " " + other
			}
			if act := pairingsOf(t, out.machine); act != expPairings {
				t.Errorf("pairings: %q; want %q", act, expPairings)
			}
			if out.exit != test.expExit {
				t.Errorf("exit: %d; want %d", out.exit, test.expExit)
			}
			// What a glob has wrong is the library's to word.
			act := strings.ReplaceAll(out.stderr, dir, "<dir>")
			if exp := test.expStderr; !strings.HasPrefix(act, exp) || strings.HasSuffix(exp, "\n") && act != exp {
				t.Errorf("stderr: %q; want %q", act, exp)
			}
			if act, exp := grantsOf(t, out.machine, dir), test.expGrants; act != exp {
				t.Errorf("grants: %q; want %q", act, exp)
			}
		})
	}
}

// TestTunnelAllow holds that allow lets agents that are paired with
// the profile in to the project it runs in, asking of each what a
// pairing asks, and that it opens no settings and dials no relay.
func TestTunnelAllow(t *testing.T) {
	const (
		claude  = "one=https://claude.ai/oauth/client.json"
		chatgpt = "two=ChatGPT@https://chatgpt.com/oauth/client.json"
		// The same agent as the first, paired again and a third time.
		// Grants are kept in the order of their ids.
		again = "three=https://claude.ai/oauth/client.json"
		third = "four=https://claude.ai/oauth/client.json"
	)
	const (
		askThrice = "\n" +
			"An agent that is paired can be let in to this project:\n" +
			"\n" +
			"  Agent:   https://claude.ai/oauth/client.json\n" +
			"  Project: <dir>\n" +
			"  Paired:  3 times, and the answer is of them all\n" +
			"\n" +
			"It will read and write the project's configuration, and see its\n" +
			"plan and statistics. Changing the accounts is asked next, of its own.\n" +
			"\n" +
			"Let it in? [y/N]: "
		ask = "\n" +
			"An agent that is paired can be let in to this project:\n" +
			"\n" +
			"  Agent:   https://claude.ai/oauth/client.json\n" +
			"  Project: <dir>\n" +
			"\n" +
			"It will read and write the project's configuration, and see its\n" +
			"plan and statistics. Changing the accounts is asked next, of its own.\n" +
			"\n" +
			"Let it in? [y/N]: "
		in = "\n" +
			"An agent is let in to this project already:\n" +
			"\n" +
			"  Agent:   https://claude.ai/oauth/client.json\n" +
			"  Project: <dir>\n"
		apply = "\n" +
			"It can also be let to apply the plan: to change the accounts, with\n" +
			"no confirmations here again. What it changes can spend money.\n" +
			"On any other answer it changes nothing, so you run `ad apply` yourself.\n" +
			"\n" +
			"Allow the agent to apply plans? Type \"it may spend my money\" to confirm: "
	)
	for _, test := range []struct {
		name  string
		hosts []string

		// grants is what the project keeps before, "" for none.
		grants  string
		answers []string

		// pairings is what the machine is paired with. It is optional.
		//
		// Zero means the two agents, once each.
		pairings string

		noTerminal bool

		expExit   int
		expStderr string
		expGrants string
	}{
		{
			name:    "an agent that is paired, which may not apply",
			hosts:   []string{"claude.ai"},
			answers: []string{"y", ""},
			expStderr: ask + "y\n" + apply + "\n" +
				"Let https://claude.ai/oauth/client.json in to the project in <dir>." +
				" It may not change the accounts: you run `ad apply`.\n",
			expGrants: claude,
		},
		{
			name:    "an agent that is paired, which may apply",
			hosts:   []string{"claude.*"},
			answers: []string{"y", "it may spend my money"},
			expStderr: ask + "y\n" + apply + "it may spend my money\n" +
				"Let https://claude.ai/oauth/client.json in to the project in <dir>." +
				" It may apply the plan to the accounts.\n",
			expGrants: claude + mayApply,
		},
		{
			name:      "the person says no",
			hosts:     []string{"claude.ai"},
			grants:    chatgpt,
			answers:   []string{"n"},
			expStderr: ask + "n\nNot let in.\n",
			expGrants: chatgpt,
		},
		{
			name:    "an agent that is let in already is asked only whether it may apply",
			hosts:   []string{"claude.ai"},
			grants:  claude,
			answers: []string{"it may spend my money"},
			expStderr: in + apply + "it may spend my money\n" +
				"Let https://claude.ai/oauth/client.json in to the project in <dir>." +
				" It may apply the plan to the accounts.\n",
			expGrants: claude + mayApply,
		},
		{
			name:    "an agent that is let in already, and the answer is no",
			hosts:   []string{"claude.ai"},
			grants:  claude,
			answers: []string{"no"},
			expStderr: in + apply + "no\n" +
				"Nothing is changed: it may not change the accounts.\n",
			expGrants: claude,
		},
		{
			name:   "an agent that may apply already",
			hosts:  []string{"claude.ai"},
			grants: claude + mayApply,
			expStderr: "https://claude.ai/oauth/client.json is let in to the project" +
				" in <dir> already, and may apply the plan.\n",
			expGrants: claude + mayApply,
		},
		{
			name:   "an agent that gave a name, by the name and its id",
			hosts:  []string{"chatgpt.com"},
			grants: chatgpt + mayApply,
			expStderr: "ChatGPT (https://chatgpt.com/oauth/client.json) is let in to" +
				" the project in <dir> already, and may apply the plan.\n",
			expGrants: chatgpt + mayApply,
		},
		{
			// Its connector was added again and again: it is one
			// agent, and the answer is of every pairing.
			name:     "an agent that was paired several times is asked of once",
			hosts:    []string{"claude.ai"},
			pairings: third + " " + claude + " " + again + " " + chatgpt,
			answers:  []string{"y", "it may spend my money"},
			expStderr: askThrice + "y\n" + apply + "it may spend my money\n" +
				"Let https://claude.ai/oauth/client.json in to the project in <dir>." +
				" It may apply the plan to the accounts.\n",
			expGrants: third + mayApply + " " + claude + mayApply + " " + again + mayApply,
		},
		{
			// The pairing that is in keeps what it has, and the
			// others are let in as the answer says.
			name:     "one of its pairings is in already, and it may not apply",
			hosts:    []string{"claude.ai"},
			pairings: third + " " + claude + " " + again + " " + chatgpt,
			grants:   again + mayApply,
			answers:  []string{"y", ""},
			expStderr: askThrice + "y\n" + apply + "\n" +
				"Let https://claude.ai/oauth/client.json in to the project in <dir>." +
				" It may not change the accounts: you run `ad apply`.\n",
			expGrants: third + " " + claude + " " + again + mayApply,
		},
		{
			name:     "every pairing of it may apply already",
			hosts:    []string{"claude.ai"},
			pairings: third + " " + claude + " " + again + " " + chatgpt,
			grants:   third + mayApply + " " + claude + mayApply + " " + again + mayApply,
			expStderr: "https://claude.ai/oauth/client.json is let in to the project" +
				" in <dir> already, and may apply the plan.\n",
			expGrants: third + mayApply + " " + claude + mayApply + " " + again + mayApply,
		},
		{
			name:    "an agent that is not paired",
			hosts:   []string{"agent.example"},
			expExit: 1,
			expStderr: "no agent that is paired with this machine matches" +
				" \"agent.example\": one is paired with `ad tunnel pair`\n",
		},
		{
			name:       "nobody to ask",
			hosts:      []string{"claude.ai"},
			noTerminal: true,
			expExit:    2,
			expStderr:  "an agent is let in by a person, and there is no terminal to ask on\n",
		},
		{
			name:      "no host",
			expExit:   2,
			expStderr: "it takes the hosts of the agents: ad tunnel allow chatgpt.com\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := newProjectDir(t)
			var grants map[string]string
			if test.grants != "" {
				grants = map[string]string{
					dir: test.grants,
				}
			}
			pairings := claude + " " + chatgpt
			if test.pairings != "" {
				pairings = test.pairings
			}
			out := run(t, scenario{
				args:       append([]string{"-C", dir, "tunnel", "allow"}, test.hosts...),
				pairings:   pairings,
				grants:     grants,
				answers:    test.answers,
				noTerminal: test.noTerminal,
			})
			if out.exit != test.expExit {
				t.Errorf("exit: %d; want %d", out.exit, test.expExit)
			}
			if act, exp := strings.ReplaceAll(out.stderr, dir, "<dir>"), test.expStderr; act != exp {
				t.Errorf("stderr: %q; want %q", act, exp)
			}
			if act, exp := grantsOf(t, out.machine, dir), test.expGrants; act != exp {
				t.Errorf("grants: %q; want %q", act, exp)
			}
			// The pairings are the profile's, and are as they were.
			if act, exp := pairingsOf(t, out.machine), pairings; act != exp {
				t.Errorf("pairings: %q; want %q", act, exp)
			}
		})
	}
}

// TestTunnelPair holds a pairing from the machine's end, against a
// relay: the code is claimed, the person is asked about the agent the
// relay names, and the grant is kept only where they said yes and the
// relay was told.
func TestTunnelPair(t *testing.T) {
	const question = "\n" +
		"An agent asks to reach this project:\n" +
		"\n" +
		"  Agent:      Agent\n" +
		"  Project:    <dir>\n" +
		"  ID:         https://agent.example/client.json\n" +
		"  Returns to: agent.example\n" +
		"\n" +
		"It will read and write the project's configuration, and see its\n" +
		"plan and statistics. Changing the accounts is asked next, of its own.\n" +
		"\n" +
		"Let it in? [y/N]: "
	// Where the pairing is stored is said as the system writes a path.
	var (
		apply = "\n" +
			"It can also be let to apply the plan: to change the accounts, with\n" +
			"no confirmations here again. What it changes can spend money.\n" +
			"On any other answer it changes nothing, so you run `ad apply` yourself.\n" +
			"\n" +
			"Allow the agent to apply plans? Type \"it may spend my money\" to confirm: "
		applies  = "It may apply the plan to the accounts.\n"
		appliesN = "It may not change the accounts: you run `ad apply`.\n"
		stored   = "\n" +
			"✓ Paired with Agent. The pairing is stored in " + filepath.Join("<machine>", "tunnel.yaml") + ".\n"
		allow = "To let it in to another project, with the connector it has, there:\n" +
			"\n" +
			"  ad tunnel allow agent.example\n" +
			"\n"
	)
	next := "\n" +
		"The agent is answered only while this runs:\n" +
		"\n" +
		"  ad -C <dir> tunnel serve --relay http://<relay>\n" +
		"\n" +
		allow +
		"To take it back:\n" +
		"\n" +
		"  ad -C <dir> tunnel forget agent.example\n" +
		"\n"
	paired := stored + appliesN + next
	for _, test := range []struct {
		name string

		// code is what the command is given for the page's code: as it
		// is where nil.
		code func(code string) []string

		// here says that the command runs in the project's directory,
		// and is not told of it with -C.
		here bool

		// serve says that the command is `ad tunnel serve --pair-code`,
		// which then serves until it is stopped: the test stops it
		// once the relay has the answer.
		serve bool

		answers    []string
		noTerminal bool

		// noKey says the machine has no key yet, as one no agent was
		// paired with.
		noKey bool

		expExit   int
		expStderr string

		// expGrant says that the settings keep a grant of the agent, and
		// expLocation is what the address the person at the page is sent
		// back to begins with, empty where they are not sent yet.
		expGrant    bool
		expLocation string

		// expApply says that the grant may apply.
		expApply bool
	}{
		{
			name:        "the person says yes, and no to changing the accounts",
			answers:     []string{"y", "n"},
			expStderr:   question + "y\n" + apply + "n\n" + paired,
			expGrant:    true,
			expLocation: "https://agent.example/callback?code=",
		},
		{
			name:        "the person types that it may change the accounts",
			answers:     []string{"y", "it may spend my money"},
			expStderr:   question + "y\n" + apply + "it may spend my money\n" + stored + applies + next,
			expGrant:    true,
			expLocation: "https://agent.example/callback?code=",
			expApply:    true,
		},
		{
			name:        "a yes is not the phrase",
			answers:     []string{"y", "y"},
			expStderr:   question + "y\n" + apply + "y\n" + paired,
			expGrant:    true,
			expLocation: "https://agent.example/callback?code=",
		},
		{
			name:        "nothing said of the accounts is no",
			answers:     []string{"y", ""},
			expStderr:   question + "y\n" + apply + "\n" + paired,
			expGrant:    true,
			expLocation: "https://agent.example/callback?code=",
		},
		{
			name: "the code as it is read aloud",
			code: func(code string) []string {
				return []string{"--code", strings.ToLower(code[:4]) + " " + code[4:]}
			},
			answers:     []string{"yes", "no"},
			expStderr:   question + "yes\n" + apply + "no\n" + paired,
			expGrant:    true,
			expLocation: "https://agent.example/callback?code=",
		},
		{
			name:    "in the project's directory the commands to run next name none",
			here:    true,
			answers: []string{"y", "n"},
			expStderr: question + "y\n" + apply + "n\n" +
				stored + appliesN +
				"\n" +
				"The agent is answered only while this runs in the project's directory:\n" +
				"\n" +
				"  ad tunnel serve --relay http://<relay>\n" +
				"\n" +
				allow +
				"To take it back:\n" +
				"\n" +
				"  ad tunnel forget agent.example\n" +
				"\n",
			expGrant:    true,
			expLocation: "https://agent.example/callback?code=",
		},
		{
			// No settings are opened, and none are made: a project no
			// account was connected to is let an agent in to.
			name:    "the key is made where there is none",
			noKey:   true,
			answers: []string{"y", ""},
			expStderr: "Made this machine's tunnel key and saved it in " + filepath.Join("<machine>", "tunnel.key") + ".\n" +
				question + "y\n" + apply + "\n" + paired,
			expGrant:    true,
			expLocation: "https://agent.example/callback?code=",
		},
		{
			// No other command is named to run: this one serves, until
			// it is stopped, which is the exit code of one that was.
			name:    "serve pairs first, and then serves",
			serve:   true,
			answers: []string{"y", "it may spend my money"},
			expExit: 130,
			expStderr: question + "y\n" + apply + "it may spend my money\n" +
				stored + applies +
				"\n" +
				"The agent is answered only while this command runs.\n" +
				"\n" +
				allow +
				"To take it back:\n" +
				"\n" +
				"  ad -C <dir> tunnel forget agent.example\n" +
				"\n",
			expGrant:    true,
			expLocation: "https://agent.example/callback?code=",
			expApply:    true,
		},
		{
			name:        "serve serves all the same where the person says no",
			serve:       true,
			answers:     []string{"n"},
			expExit:     130,
			expStderr:   question + "n\nNot paired.\n",
			expLocation: "https://agent.example/callback?error=access_denied",
		},
		{
			name:  "serve with a code of no agent does not serve",
			serve: true,
			code: func(string) []string {
				return []string{"--pair-code", "WRONGWRG"}
			},
			expExit: 1,
			expStderr: "relay \"<relay>\": that code is of no agent that waits: it was mistyped," +
				" was used, or is too old; start again from the agent\n",
		},
		{
			name:       "serve with nobody to ask, and the code is not spent",
			serve:      true,
			noTerminal: true,
			expExit:    2,
			expStderr:  "--pair-code: an agent is let in by a person, and there is no terminal to ask on\n",
		},
		{
			name:        "the person says no",
			answers:     []string{"n"},
			expStderr:   question + "n\nNot paired.\n",
			expLocation: "https://agent.example/callback?error=access_denied",
		},
		{
			name:        "the person says nothing, which is no",
			answers:     []string{""},
			expStderr:   question + "\nNot paired.\n",
			expLocation: "https://agent.example/callback?error=access_denied",
		},
		{
			name: "a code of no agent",
			code: func(string) []string {
				return []string{"--code", "WRONGWRG"}
			},
			expExit: 1,
			expStderr: "relay \"<relay>\": that code is of no agent that waits: it was mistyped," +
				" was used, or is too old; start again from the agent\n",
		},
		{
			name: "no code",
			code: func(string) []string {
				return nil
			},
			expExit:   2,
			expStderr: "no code: pass --code with the one the relay's page shows\n",
		},
		{
			name: "a code that is no option's",
			code: func(code string) []string {
				return []string{code}
			},
			expExit:   2,
			expStderr: "unexpected argument \"<code>\": pass --code\n",
		},
		{
			name:       "nobody to ask, and the code is not spent",
			noTerminal: true,
			expExit:    2,
			expStderr:  "an agent is let in by a person, and there is no terminal to ask on\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := &relay.Relay{
				Agents: func(host string) bool {
					return host == "agent.example"
				},
				Fetch: func(_ context.Context, id string) (*relay.Client, error) {
					return &relay.Client{
						ID:           id,
						Name:         "Agent",
						RedirectURIs: []string{"https://agent.example/callback"},
					}, nil
				},
			}
			srv := httptest.NewUnstartedServer(r.Handler(t.Context(), relay.HandlerRequest{}))
			addr := srv.Listener.Addr().String()
			r.Host = addr
			srv.Start()
			defer srv.Close()

			id, code := beginPairing(t, srv.URL)
			// location is where the relay sends the person at its page,
			// empty while it has no answer.
			location := func() string {
				res, err := http.Get(srv.URL + relay.AuthorizePath + "/status?id=" + id)
				if err != nil {
					return ""
				}
				defer res.Body.Close()
				var status struct {
					Location string `json:"location"`
				}
				json.NewDecoder(res.Body).Decode(&status)
				return status.Location
			}
			args := []string{"--code", code}
			if test.serve {
				args = []string{"--pair-code", code}
			}
			if test.code != nil {
				args = test.code(code)
			}
			dir := newProjectDir(t)
			command := []string{"tunnel", "pair", "--relay", srv.URL}
			ctx := t.Context()
			if test.serve {
				command = []string{"tunnel", "serve", "--log-level", "off", "--relay", srv.URL}
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 10*time.Second)
				defer cancel()
				go func() {
					for ctx.Err() == nil {
						if location() != "" {
							cancel()
							return
						}
						time.Sleep(10 * time.Millisecond)
					}
				}()
			}
			args = append(command, args...)
			if !test.here {
				args = append([]string{"-C", dir}, args...)
			}
			key := zeroKey
			if test.noKey {
				key = ""
			}
			out := run(t, scenario{
				args: args,
				ctx:  ctx,
				project: map[string]string{
					"adfile.yaml": named,
				},
				setup: func(cwd string) {
					if !test.here {
						return
					}
					var err error
					dir, err = projectPath(filepath.Join(cwd, defaultFile))
					if err != nil {
						t.Fatal(err)
					}
				},
				tunnelKey:  key,
				answers:    test.answers,
				noTerminal: test.noTerminal,
			})
			if out.exit != test.expExit {
				t.Errorf("exit: %d; want %d", out.exit, test.expExit)
			}
			act := strings.NewReplacer(addr, "<relay>", dir, "<dir>", code, "<code>").Replace(out.stderr)
			if exp := test.expStderr; act != exp {
				t.Errorf("stderr: %q; want %q", act, exp)
			}
			// The grant is the project's, of the agent, under an id made
			// for it, and in a directory git leaves alone.
			var expGrant string
			if test.expGrant {
				expGrant = "Agent@https://agent.example/client.json"
			}
			// Who is let in is the machine's to keep, and no file of
			// the project's.
			if _, err := os.Stat(filepath.Join(dir, ".adfile")); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf(".adfile: %v; want none", err)
			}
			if test.expApply {
				expGrant += mayApply
			}
			grantID, grant, _ := strings.Cut(grantsOf(t, out.machine, dir), "=")
			if grant != expGrant {
				t.Errorf("grant: %q; want %q", grant, expGrant)
			}
			// The pairing is the profile's, under the same id, and says
			// nothing of what the agent may do in a project.
			var expPairing string
			if test.expGrant {
				expPairing = grantID + "=Agent@https://agent.example/client.json"
			}
			if act := pairingsOf(t, out.machine); act != expPairing {
				t.Errorf("pairing: %q; want %q", act, expPairing)
			}

			if act, exp := location(), test.expLocation; !strings.HasPrefix(act, exp) || exp == "" && act != "" {
				t.Errorf("location: %q; want it to begin with %q", act, exp)
			}
			// A code that was not claimed is still the next machine's
			// to claim.
			if test.noTerminal {
				_, key, err := ed25519.GenerateKey(nil)
				if err != nil {
					t.Fatal(err)
				}
				p := &tunnel.Pairer{
					Key:  key,
					URL:  srv.URL,
					Host: addr,
				}
				_, err = p.Claim(t.Context(), tunnel.ClaimRequest{
					Code: code,
				})
				if err != nil {
					t.Errorf("claim after: %v; want the code still good", err)
				}
			}
		})
	}
}

// TestGrantsRefresh holds that a project's grants are what the
// machine's file has of it now, as another command may write it while a
// tunnel runs, and that they are of that project, by its directory and
// its name, and of no other.
func TestGrantsRefresh(t *testing.T) {
	const (
		one = "one=https://claude.ai/oauth/client.json"
		two = "two=https://chatgpt.com/oauth/client.json"
	)
	for _, test := range []struct {
		name string

		// written is what the file is written with of the project after
		// the grants were read with one in them, and elsewhere what it
		// is written with of another project. remove says that the file
		// is removed, renamed that the project has another name than
		// it had when the grant was given, and unpaired that the file
		// is written with the machine's own grant of one gone.
		written   string
		elsewhere string
		remove    bool
		renamed   bool
		unpaired  bool

		// exp is the ids of one and two that are grants then.
		exp []bool
	}{
		{
			name: "a file nobody wrote",
			exp:  []bool{true, false},
		},
		{
			name:    "a grant was added",
			written: one + " " + two,
			exp:     []bool{true, true},
		},
		{
			name:    "a grant was taken back, and another added",
			written: two,
			exp:     []bool{false, true},
		},
		{
			name:   "all were taken back with the file",
			remove: true,
			exp:    []bool{false, false},
		},
		{
			name:      "a grant of another project",
			elsewhere: two,
			exp:       []bool{true, false},
		},
		{
			name:    "the project was named anew since",
			renamed: true,
			exp:     []bool{false, false},
		},
		{
			// What the project keeps of it is nobody's grant.
			name:     "the machine forgot the pairing",
			unpaired: true,
			exp:      []bool{false, false},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			machine := filepath.Join(t.TempDir(), "adfile")
			t.Setenv("XDG_CONFIG_HOME", filepath.Dir(machine))
			path := filepath.Join(machine, pairingsFile)
			dir := newProjectDir(t)
			// Both agents are paired with the machine.
			const pairings = one + " " + two
			writeGrantsFile(t, path, pairings, map[string]string{
				dir: one,
			})
			file := filepath.Join(dir, defaultFile)
			if test.renamed {
				if err := os.WriteFile(file, []byte("name: another\n"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			grants, err := openGrants(file)
			if err != nil {
				t.Fatal(err)
			}
			if test.written != "" {
				writeGrantsFile(t, path, pairings, map[string]string{
					dir: test.written,
				})
			}
			if test.elsewhere != "" {
				writeGrantsFile(t, path, pairings, map[string]string{
					dir:              one,
					newProjectDir(t): test.elsewhere,
				})
			}
			if test.unpaired {
				writeGrantsFile(t, path, two, map[string]string{
					dir: one,
				})
			}
			if test.remove {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
			act := []bool{grants.Has("one"), grants.Has("two")}
			if act[0] != test.exp[0] || act[1] != test.exp[1] {
				t.Errorf("grants: %v; want %v", act, test.exp)
			}
		})
	}
}

// TestTunnelKey holds that the first run makes the machine's key, keeps
// it in a file of the machine's and proves it to the relay, and that a
// relay which does not take the proof ends the command.
func TestTunnelKey(t *testing.T) {
	// The relay takes itself to be at another name than it is dialed at,
	// so no proof made for it holds.
	r := &relay.Relay{
		Host: "relay.example",
	}
	srv := httptest.NewServer(r.Handler(t.Context(), relay.HandlerRequest{}))
	defer srv.Close()
	addr := srv.Listener.Addr().String()

	out := run(t, scenario{
		args: []string{
			"tunnel", "serve", "--relay", "http://" + addr,
		},
		project: map[string]string{
			"adfile.yaml": named,
		},
		file: map[string]map[string]string{
			"google": {
				"client-id": "client",
			},
		},
	})
	if exp := 1; out.exit != exp {
		t.Errorf("exit: %d; want %d", out.exit, exp)
	}
	exp := "Made this machine's tunnel key and saved it in " + filepath.Join("<machine>", "tunnel.key") + ".\n" +
		"relay \"<relay>\": the relay ended the connection: proof\n"
	if act := strings.ReplaceAll(out.stderr, addr, "<relay>"); act != exp {
		t.Errorf("stderr: %q; want %q", act, exp)
	}
	// The key is no setting of a profile's.
	data, err := os.ReadFile(out.path)
	if err != nil {
		t.Fatal(err)
	}
	if act := string(data); strings.Contains(act, "tunnel") {
		t.Errorf("settings: %q; want no key of the tunnel's in them", act)
	}
	if _, err := os.Stat(filepath.Join(out.machine, "tunnel.key")); err != nil {
		t.Errorf("the key's file: %v", err)
	}
}

// TestTunnelServeProfiles holds that one tunnel serves projects of
// several profiles, and opens the settings of each before it dials:
// each passphrase is asked for, in the projects' order, and none is
// tried on the file of another.
func TestTunnelServeProfiles(t *testing.T) {
	// The relay takes no proof, so the command ends once it dialed.
	r := &relay.Relay{
		Host: "relay.example",
	}
	srv := httptest.NewServer(r.Handler(t.Context(), relay.HandlerRequest{}))
	defer srv.Close()
	addr := srv.Listener.Addr().String()

	const hint = "The projects are worked on with 2 profiles that are each" +
		" opened with a passphrase, asked for in turn. Settings that are" +
		" encrypted to an age key file are opened with nothing asked: see" +
		" --identity of `ad connect`.\n"
	for _, test := range []struct {
		name string

		// agency is the passphrase of the profile one project
		// remembers, empty for settings that are not encrypted. The
		// default profile's is "one".
		agency  string
		answers []string

		expExit   int
		expStderr string
	}{
		{
			name:    "two passphrases",
			agency:  "two",
			answers: []string{"two", "one"},
			expExit: 1,
			expStderr: hint +
				"Profile: agency (" + filepath.Join("agency", ".adfile", "profile") + ")\n" +
				"Passphrase for " + filepath.Join("<machine>", "profiles", "agency", "settings.yaml") + ": \n" +
				"Passphrase for <config>: \n" +
				"relay \"<relay>\": the relay ended the connection: proof\n",
		},
		{
			name:    "one passphrase, and settings in the clear",
			answers: []string{"one"},
			expExit: 1,
			expStderr: "Profile: agency (" + filepath.Join("agency", ".adfile", "profile") + ")\n" +
				"Passphrase for <config>: \n" +
				"relay \"<relay>\": the relay ended the connection: proof\n",
		},
		{
			// What opens one file is not tried on the other: it is
			// asked for again.
			name:    "the passphrase of the other profile first",
			agency:  "two",
			answers: []string{"one", "two", "one"},
			expExit: 1,
			expStderr: hint +
				"Profile: agency (" + filepath.Join("agency", ".adfile", "profile") + ")\n" +
				"Passphrase for " + filepath.Join("<machine>", "profiles", "agency", "settings.yaml") + ": \n" +
				"Incorrect passphrase.\n" +
				"Passphrase for " + filepath.Join("<machine>", "profiles", "agency", "settings.yaml") + ": \n" +
				"Passphrase for <config>: \n" +
				"relay \"<relay>\": the relay ended the connection: proof\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			out := run(t, scenario{
				args: []string{
					"tunnel", "serve", "--log-level", "off",
					"--relay", "http://" + addr,
					"--projects", "agency,own",
				},
				project: map[string]string{
					"agency/adfile.yaml":     "name: agency\n",
					"agency/.adfile/profile": "agency\n",
					"own/adfile.yaml":        "name: own\n",
				},
				file: map[string]map[string]string{
					"google": {
						"client-id": "own",
					},
				},
				passphrase: "one",
				profiles: map[string]profileSettings{
					"agency": {
						file: map[string]map[string]string{
							"google": {
								"client-id": "agency",
							},
						},
						passphrase: test.agency,
					},
				},
				tunnelKey: zeroKey,
				answers:   test.answers,
			})
			if out.exit != test.expExit {
				t.Errorf("exit: %d; want %d", out.exit, test.expExit)
			}
			act := strings.ReplaceAll(out.stderr, addr, "<relay>")
			if exp := test.expStderr; act != exp {
				t.Errorf("stderr: %q; want %q", act, exp)
			}
		})
	}
}

var (
	pairingCode = regexp.MustCompile(`<p class="code"><code>([A-Z0-9]{4})-([A-Z0-9]{4})<`)
	pairingID   = regexp.MustCompile(`var id = "([A-Z0-9]+)"`)
)

// beginPairing is an agent sending a person to a relay's page, and
// returns the pairing the page is of, as its script names it, and the
// code the person reads there.
func beginPairing(t *testing.T, relayURL string) (id, code string) {
	t.Helper()
	q := url.Values{
		"client_id":             {"https://agent.example/client.json"},
		"redirect_uri":          {"https://agent.example/callback"},
		"response_type":         {"code"},
		"code_challenge":        {"challenge"},
		"code_challenge_method": {"S256"},
		"state":                 {"s1"},
	}
	res, err := http.Get(relayURL + relay.AuthorizePath + "?" + q.Encode())
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	page, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	c := pairingCode.FindSubmatch(page)
	i := pairingID.FindSubmatch(page)
	if c == nil || i == nil {
		t.Fatalf("page: %s; want it to have a code", page)
	}
	return string(i[1]), string(c[1]) + string(c[2])
}

// newProjectDir returns the directory of a new project that says
// nothing yet, named as a person is shown it.
func newProjectDir(t *testing.T) string {
	t.Helper()
	dir, err := projectPath(filepath.Join(t.TempDir(), defaultFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, defaultFile), []byte(named), 0644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// grantsDoc is the machine's file of grants, as the documentation has
// it: those of its key, and of each project, by its directory, those
// that may enter it.
type grantsDoc struct {
	Grants   map[string]grantDoc   `yaml:"grants"`
	Projects map[string]projectDoc `yaml:"projects,omitempty"`
}

// projectDoc is what the file has of a project: its name, and the
// grants that may enter it.
type projectDoc struct {
	Name   string              `yaml:"name"`
	Grants map[string]entryDoc `yaml:"grants"`
}

// entryDoc is what a project has of a grant: the tools it may call
// there. Whose it is the machine's grant of the id says.
type entryDoc struct {
	Allow []string `yaml:"allow,omitempty"`
}

// grantDoc is a grant as its file has it: the agent's client id, and
// the tools it may call beside those every agent may.
type grantDoc struct {
	Client string   `yaml:"client"`
	Name   string   `yaml:"name,omitempty"`
	Allow  []string `yaml:"allow,omitempty"`
}

// zeroKey is the machine's key of a seed of zeros, as its file has it.
const zeroKey = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

// mayApply is what follows the client id of a grant that may apply,
// where a test writes grants or reads them.
const mayApply = "+apply"

// writeGrantsFile writes the machine's file of grants: those of its
// key, and those of each project, by the project's directory, with the
// name the project has. Grants are each an id and a client id with =
// between, and a space between two. An agent that has a name has it
// before its client id, with @ between.
func writeGrantsFile(t *testing.T, path, pairings string, projects map[string]string) {
	t.Helper()
	doc := grantsDoc{
		Grants: grantDocs(pairings),
	}
	for dir, grants := range projects {
		file := filepath.Join(dir, defaultFile)
		name, err := projectName(file)
		if err != nil {
			t.Fatal(err)
		}
		dir, err := projectPath(file)
		if err != nil {
			t.Fatal(err)
		}
		if doc.Projects == nil {
			doc.Projects = make(map[string]projectDoc)
		}
		entries := make(map[string]entryDoc)
		for id, grant := range grantDocs(grants) {
			entries[id] = entryDoc{
				Allow: grant.Allow,
			}
		}
		doc.Projects[dir] = projectDoc{
			Name:   name,
			Grants: entries,
		}
	}
	data, err := yaml.Dump(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

// grantDocs returns grants as their file has them, of what
// writeGrantsFile takes.
func grantDocs(grants string) map[string]grantDoc {
	docs := make(map[string]grantDoc)
	for s := range strings.FieldsSeq(grants) {
		id, clientID, _ := strings.Cut(s, "=")
		clientID, apply := strings.CutSuffix(clientID, mayApply)
		var name string
		if before, after, ok := strings.Cut(clientID, "@"); ok {
			name, clientID = before, after
		}
		grant := grantDoc{
			Client: clientID,
			Name:   name,
		}
		if apply {
			grant.Allow = []string{"apply"}
		}
		docs[id] = grant
	}
	return docs
}

// grantsOf returns the grants the machine keeps of a project, by the
// project's directory, as writeGrantsFile takes them and by their ids,
// empty for none and for no file.
func grantsOf(t *testing.T, machine, dir string) string {
	t.Helper()
	doc := grantsIn(t, machine)
	grants := make(map[string]grantDoc)
	for id, entry := range doc.Projects[dir].Grants {
		// Whose a grant is the machine's says, and one it does not
		// have reads as nobody's.
		grant := doc.Grants[id]
		grant.Allow = entry.Allow
		grants[id] = grant
	}
	return grantsText(grants)
}

// pairingsOf returns the grants the machine keeps of its key, in the
// directory of what is its own, as grantsOf does a project's.
func pairingsOf(t *testing.T, machine string) string {
	t.Helper()
	return grantsText(grantsIn(t, machine).Grants)
}

// grantsIn returns what the machine's file of grants keeps.
func grantsIn(t *testing.T, machine string) grantsDoc {
	t.Helper()
	var doc grantsDoc
	data, err := os.ReadFile(filepath.Join(machine, pairingsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return doc
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Load(data, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

// grantsText returns grants as writeGrantsFile takes them.
func grantsText(docs map[string]grantDoc) string {
	var grants []string
	for _, id := range slices.Sorted(maps.Keys(docs)) {
		grant := id + "="
		if name := docs[id].Name; name != "" {
			grant += name + "@"
		}
		grant += docs[id].Client
		if slices.Contains(docs[id].Allow, "apply") {
			grant += mayApply
		}
		grants = append(grants, grant)
	}
	return strings.Join(grants, " ")
}
