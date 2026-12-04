package main

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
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

		// file is the settings before the run, nil for none.
		file map[string]map[string]string

		expStderr string
	}{
		{
			name:  "no settings to keep the key in, and nobody to ask",
			relay: "https://relay.example",
			expStderr: "there is no <config> to keep the tunnel's key in, and nobody to" +
				" ask for a passphrase to encrypt it with: set" +
				" ADFILE_PASSPHRASE, or pass --identity\n",
		},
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
				file:       test.file,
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

// TestTunnelForget holds that forget takes back what the agents it
// names were given of the project it runs in and keeps what the others
// were. It opens no settings and dials no relay.
func TestTunnelForget(t *testing.T) {
	const (
		claude  = "one=https://claude.ai/oauth/client.json"
		chatgpt = "two=https://chatgpt.com/oauth/client.json"
	)
	for _, test := range []struct {
		name  string
		hosts []string

		expExit   int
		expStderr string

		// expGrants is what the project keeps, "" for none.
		expGrants string
	}{
		{
			name:      "an agent by its host",
			hosts:     []string{"chatgpt.com"},
			expStderr: "Forgot https://chatgpt.com/oauth/client.json.\n",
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
				"Forgot https://chatgpt.com/oauth/client.json.\n",
		},
		{
			name:  "all",
			hosts: []string{"*"},
			expStderr: "Forgot https://claude.ai/oauth/client.json.\n" +
				"Forgot https://chatgpt.com/oauth/client.json.\n",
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
			dir := newProjectDir(t)
			writeGrants(t, dir, claude+" "+chatgpt)
			out := run(t, scenario{
				args: append([]string{"-C", dir, "tunnel", "forget"}, test.hosts...),
			})
			if out.exit != test.expExit {
				t.Errorf("exit: %d; want %d", out.exit, test.expExit)
			}
			// What a glob has wrong is the library's to word.
			act := strings.ReplaceAll(out.stderr, dir, "<dir>")
			if exp := test.expStderr; !strings.HasPrefix(act, exp) || strings.HasSuffix(exp, "\n") && act != exp {
				t.Errorf("stderr: %q; want %q", act, exp)
			}
			if act, exp := grantsOf(t, dir), test.expGrants; act != exp {
				t.Errorf("grants: %q; want %q", act, exp)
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
	const (
		apply = "\n" +
			"It can also be let to apply the plan: to change the accounts, with\n" +
			"no confirmations here again. What it changes can spend money.\n" +
			"On any other answer it changes nothing, so you run `ad apply` yourself.\n" +
			"\n" +
			"Allow the agent to apply plans? Type \"it may spend my money\" to confirm: "
		applies  = "It may apply the plan to the accounts.\n"
		appliesN = "It may not change the accounts: you run `ad apply`.\n"
		stored   = "\n" +
			"✓ Paired with Agent. The grant is stored in <dir>/.adfile/tunnel.yaml.\n"
	)
	const next = "\n" +
		"The agent is answered only while this runs:\n" +
		"\n" +
		"  ad -C <dir> tunnel serve --relay http://<relay>\n" +
		"\n" +
		"To take it back:\n" +
		"\n" +
		"  ad -C <dir> tunnel forget agent.example\n" +
		"\n"
	const paired = stored + appliesN + next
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

		// noSettings says there is no settings file yet, as on a
		// machine no account was connected on.
		noSettings bool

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
				"To take it back:\n" +
				"\n" +
				"  ad tunnel forget agent.example\n" +
				"\n",
			expGrant:    true,
			expLocation: "https://agent.example/callback?code=",
		},
		{
			name:       "the settings are made where there are none",
			noSettings: true,
			answers:    []string{"pass", "pass", "y", ""},
			expStderr: "There are no settings yet: <config> is made, to keep this machine's tunnel key in.\n" +
				"The file is encrypted with a passphrase, asked for when a command reads it.\n" +
				"New passphrase: \n" +
				"Repeat passphrase: \n" +
				"Made this machine's tunnel key and saved it in <config>.\n" +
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
			settings := map[string]map[string]string{
				"tunnel": {
					"key": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
				},
			}
			if test.noSettings {
				settings = nil
			}
			out := run(t, scenario{
				args: args,
				ctx:  ctx,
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
				file:       settings,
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
				expGrant = "https://agent.example/client.json"
				ignore, err := os.ReadFile(filepath.Join(dir, ".adfile", ".gitignore"))
				if act, exp := string(ignore), "*\n"; err != nil || act != exp {
					t.Errorf(".gitignore: %q, %v; want %q", act, err, exp)
				}
			}
			if test.expApply {
				expGrant += mayApply
			}
			_, grant, _ := strings.Cut(grantsOf(t, dir), "=")
			if grant != expGrant {
				t.Errorf("grant: %q; want %q", grant, expGrant)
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

// TestGrantsRefresh holds that a project's grants are what its file has
// now, as another command may write it while a tunnel runs, and that
// they are of that project and of no other.
func TestGrantsRefresh(t *testing.T) {
	const (
		one = "one=https://claude.ai/oauth/client.json"
		two = "two=https://chatgpt.com/oauth/client.json"
	)
	for _, test := range []struct {
		name string

		// written is what the file is written with after the grants
		// were read with one in them, and elsewhere what another
		// project's is. remove says that the file is removed.
		written   string
		elsewhere string
		remove    bool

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
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := newProjectDir(t)
			writeGrants(t, dir, one)
			grants, err := openGrants(filepath.Join(dir, defaultFile))
			if err != nil {
				t.Fatal(err)
			}
			if test.written != "" {
				writeGrants(t, dir, test.written)
			}
			if test.elsewhere != "" {
				writeGrants(t, newProjectDir(t), test.elsewhere)
			}
			if test.remove {
				if err := os.Remove(filepath.Join(dir, ".adfile", "tunnel.yaml")); err != nil {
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
// it in the settings and proves it to the relay, and that a relay which
// does not take the proof ends the command.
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
		file: map[string]map[string]string{
			"google": {
				"client-id": "client",
			},
		},
	})
	if exp := 1; out.exit != exp {
		t.Errorf("exit: %d; want %d", out.exit, exp)
	}
	exp := "Made this machine's tunnel key and saved it in <config>.\n" +
		"relay \"<relay>\": the relay ended the connection: proof\n"
	if act := strings.ReplaceAll(out.stderr, addr, "<relay>"); act != exp {
		t.Errorf("stderr: %q; want %q", act, exp)
	}
	data, err := os.ReadFile(out.path)
	if err != nil {
		t.Fatal(err)
	}
	if act := string(data); !strings.Contains(act, "tunnel:\n") || !strings.Contains(act, "key: ") {
		t.Errorf("settings: %q; want the tunnel's key in them", act)
	}
}

var (
	pairingCode = regexp.MustCompile(`ad tunnel pair --code ([A-Z0-9]{4})-([A-Z0-9]{4})<`)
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

// newProjectDir returns a directory for a project, named as a person
// is shown it.
func newProjectDir(t *testing.T) string {
	t.Helper()
	dir, err := projectPath(filepath.Join(t.TempDir(), defaultFile))
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// grantsDoc is a project's file of grants, as the documentation has it.
type grantsDoc struct {
	Grants map[string]string `yaml:"grants"`
	Apply  []string          `yaml:"apply,omitempty"`
}

// mayApply is what follows the client id of a grant that may apply,
// where a test writes grants or reads them.
const mayApply = "+apply"

// writeGrants writes a project's file of grants: each an id and a
// client id with = between, and a space between two.
func writeGrants(t *testing.T, dir, grants string) {
	t.Helper()
	doc := grantsDoc{
		Grants: make(map[string]string),
	}
	for s := range strings.FieldsSeq(grants) {
		id, clientID, _ := strings.Cut(s, "=")
		clientID, apply := strings.CutSuffix(clientID, mayApply)
		doc.Grants[id] = clientID
		if apply {
			doc.Apply = append(doc.Apply, id)
		}
	}
	data, err := yaml.Dump(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".adfile"), 0700); err != nil {
		t.Fatal(err)
	}
	err = os.WriteFile(filepath.Join(dir, ".adfile", "tunnel.yaml"), data, 0600)
	if err != nil {
		t.Fatal(err)
	}
}

// grantsOf returns the grants a project's file keeps, as writeGrants
// takes them and by their ids, empty for none and for no file.
func grantsOf(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, ".adfile", "tunnel.yaml"))
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	var doc grantsDoc
	if err := yaml.Load(data, &doc); err != nil {
		t.Fatal(err)
	}
	var grants []string
	for _, id := range slices.Sorted(maps.Keys(doc.Grants)) {
		grant := id + "=" + doc.Grants[id]
		if slices.Contains(doc.Apply, id) {
			grant += mayApply
		}
		grants = append(grants, grant)
	}
	return strings.Join(grants, " ")
}
