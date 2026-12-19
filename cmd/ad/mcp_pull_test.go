package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
)

// TestMCPPull holds what pull does where it is asked to save what it
// wrote as a revision: it is sure that it can before any file is
// written, and saves nothing where it wrote nothing.
func TestMCPPull(t *testing.T) {
	var (
		config = named + readGolden(t, "shared", "adfile.yaml")
		lock   = readGolden(t, "shared", "adfile.lock")

		// changed is the configuration with a budget that the account
		// has otherwise.
		changed = strings.Replace(config, "budget: 100/day", "budget: 120/day", 1)
	)
	for _, test := range []struct {
		name string

		// file is the configuration the project has.
		file string

		// arguments is what pull is called with, as JSON.
		arguments string

		// repository says the project is in a git repository, all of
		// it committed, and staged a file beside the project's that is
		// staged there.
		repository bool
		staged     string

		// expError says the result is a failure, and expTexts what its
		// texts have, each in some text.
		expError bool
		expTexts []string

		// expFile is the configuration afterwards.
		expFile string

		// expCommit is the first line of the latest commit's message,
		// where there is a repository.
		expCommit string
	}{
		{
			name:      "a revision where none are kept",
			file:      changed,
			arguments: `{"commit":true}`,
			expError:  true,
			expTexts: []string{
				"No revisions of this project are kept",
				"Nothing is written",
			},
			expFile: changed,
		},
		{
			name:       "a revision of what was written",
			file:       changed,
			arguments:  `{"commit":true,"message":"Keep the budget the account has"}`,
			repository: true,
			expTexts: []string{
				"google.budget: 100/day",
				"Saved as revision ",
			},
			expFile:   config,
			expCommit: "Keep the budget the account has",
		},
		{
			name:       "a revision with nothing said of it",
			file:       changed,
			arguments:  `{"commit":true}`,
			repository: true,
			expTexts: []string{
				"Saved as revision ",
			},
			expFile:   config,
			expCommit: "Pull what the accounts have",
		},
		{
			name:       "a revision while something else is staged",
			file:       changed,
			arguments:  `{"commit":true}`,
			repository: true,
			staged:     "notes.txt",
			expError:   true,
			expTexts: []string{
				"nothing is written",
				"notes.txt",
			},
			expFile:   changed,
			expCommit: "start",
		},
		{
			name:       "a revision of what would be written",
			file:       changed,
			arguments:  `{"commit":true,"dry_run":true}`,
			repository: true,
			expError:   true,
			expTexts: []string{
				"dry_run",
			},
			expFile:   changed,
			expCommit: "start",
		},
		{
			name:       "no revision where nothing was written",
			file:       config,
			arguments:  `{"commit":true}`,
			repository: true,
			expFile:    config,
			expCommit:  "start",
		},
		{
			name:       "no revision unless asked",
			file:       changed,
			arguments:  `{}`,
			repository: true,
			expFile:    config,
			expCommit:  "start",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := fmt.Sprintf(
				`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"pull","arguments":%s,"_meta":{`+
					`"io.modelcontextprotocol/protocolVersion":"2026-07-28",`+
					`"io.modelcontextprotocol/clientCapabilities":{}}}}`,
				test.arguments,
			)
			agent := newAgent(request + "\n")
			var (
				repo *gogit.Repository
				file string
			)
			out := run(t, scenario{
				args: []string{
					"--google.client-id", "client",
					"mcp",
				},
				env: map[string]string{
					"ADFILE_GOOGLE_CLIENT_SECRET": "client-secret",
					"ADFILE_GOOGLE_REFRESH_TOKEN": "refresh-token",
				},
				project: map[string]string{
					"adfile.yaml": test.file,
					"adfile.lock": lock,
				},
				setup: func(dir string) {
					file = filepath.Join(dir, "adfile.yaml")
					if test.repository {
						repo = commitAll(t, dir, test.staged)
					}
				},
				noTerminal: true,
				stdin:      agent,
				stdout:     agent,
			})
			if exp := 0; out.exit != exp {
				t.Fatalf("exit: %d; want %d; stderr: %s", out.exit, exp, out.stderr)
			}
			var res struct {
				Error *struct {
					Message string `json:"message"`
				} `json:"error"`
				Result struct {
					Content []struct {
						Text string `json:"text"`
					} `json:"content"`
					IsError bool `json:"isError"`
				} `json:"result"`
			}
			if err := json.Unmarshal([]byte(out.stdout), &res); err != nil {
				t.Fatalf("stdout: %v: %q", err, out.stdout)
			}
			// A tool fails in a result, or in an error of the call:
			// either is a failure to the agent.
			var texts []string
			failed := res.Result.IsError
			if res.Error != nil {
				failed = true
				texts = append(texts, res.Error.Message)
			}
			for _, c := range res.Result.Content {
				texts = append(texts, c.Text)
			}
			all := strings.Join(texts, "\n")
			if failed != test.expError {
				t.Errorf("failed: %t; want %t: %s", failed, test.expError, all)
			}
			for _, exp := range test.expTexts {
				if !strings.Contains(all, exp) {
					t.Errorf("texts: %q; want %q in them", all, exp)
				}
			}
			// Nothing of an account is changed, whatever is written.
			if act := len(out.mutations); act != 0 {
				t.Errorf("requests to change: %d; want 0: %q", act, out.mutations)
			}
			act, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if string(act) != test.expFile {
				t.Errorf("adfile.yaml: %q; want %q", act, test.expFile)
			}
			if repo == nil {
				return
			}
			ref, err := repo.Head()
			if err != nil {
				t.Fatal(err)
			}
			head, err := repo.CommitObject(ref.Hash())
			if err != nil {
				t.Fatal(err)
			}
			subject, _, _ := strings.Cut(head.Message, "\n")
			if subject != test.expCommit {
				t.Errorf("latest commit: %q; want %q", subject, test.expCommit)
			}
			if test.expCommit == "start" {
				return
			}
			// The revision is of the project's files and of nothing
			// else that was there to commit.
			stats, err := head.Stats()
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range stats {
				if s.Name != "adfile.yaml" && s.Name != "adfile.lock" {
					t.Errorf("the revision has %s; want the project's files alone", s.Name)
				}
			}
			if !strings.Contains(head.Message, "Pulled-by: adfile") {
				t.Errorf("message: %q; want it to say who pulled", head.Message)
			}
		})
	}
}
