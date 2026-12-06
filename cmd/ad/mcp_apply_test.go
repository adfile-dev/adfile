package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// TestMCPApply holds what the one tool that changes an account does: it
// makes the plan whose id it is given, for an agent a person allowed,
// and nothing otherwise; and where it is asked to, it saves what it
// applied as a revision, which it is sure of before any account is
// changed.
func TestMCPApply(t *testing.T) {
	var (
		config = named + readGolden(t, "shared", "adfile.yaml")
		lock   = readGolden(t, "shared", "adfile.lock")
		plan   = planID(readGolden(t, "shared", "plan-edited.txt"))
	)
	for _, test := range []struct {
		name string

		// allowed says the command was told the agent may apply.
		allowed bool

		// arguments is what apply is called with, as JSON, with
		// "<plan>" for the id of the plan there is.
		arguments string

		// repository says the project is in a git repository, all of
		// it committed but the change to apply, and staged a file
		// beside the project's that is staged there.
		repository bool
		staged     string

		// expError says the result is a failure, and expTexts what its
		// texts have, each in some text.
		expError bool
		expTexts []string

		// expApplied says the account was changed.
		expApplied bool

		// expCommit is the first line of the latest commit's message,
		// where there is a repository.
		expCommit string
	}{
		{
			name:      "an agent that was not allowed",
			arguments: `{"plan":"<plan>"}`,
			expError:  true,
			expTexts: []string{
				"This agent is not allowed to change the accounts",
			},
		},
		{
			name:      "the plan that was shown",
			allowed:   true,
			arguments: `{"plan":"<plan>"}`,
			expTexts: []string{
				"Applied 6 changes.",
			},
			expApplied: true,
		},
		{
			name:      "a plan that is another by now",
			allowed:   true,
			arguments: `{"plan":"0000000000000000"}`,
			expError:  true,
			expTexts: []string{
				"the plan is not the one that id is of",
			},
		},
		{
			name:      "no plan named",
			allowed:   true,
			arguments: `{}`,
			expError:  true,
			expTexts: []string{
				"plan",
			},
		},
		{
			name:      "a revision where none are kept",
			allowed:   true,
			arguments: `{"plan":"<plan>","commit":true}`,
			expError:  true,
			expTexts: []string{
				"No revisions of this project are kept",
				"Nothing is applied",
			},
		},
		{
			name:       "a revision of what was applied",
			allowed:    true,
			arguments:  `{"plan":"<plan>","commit":true,"message":"Raise the budget for the launch"}`,
			repository: true,
			expTexts: []string{
				"Applied 6 changes.",
				"Saved as revision ",
			},
			expApplied: true,
			expCommit:  "Raise the budget for the launch",
		},
		{
			name:       "a revision with nothing said of it",
			allowed:    true,
			arguments:  `{"plan":"<plan>","commit":true}`,
			repository: true,
			expTexts: []string{
				"Saved as revision ",
			},
			expApplied: true,
			expCommit:  "Apply the plan " + plan,
		},
		{
			name:       "a revision while something else is staged",
			allowed:    true,
			arguments:  `{"plan":"<plan>","commit":true}`,
			repository: true,
			staged:     "notes.txt",
			expError:   true,
			expTexts: []string{
				"nothing is applied",
				"notes.txt",
			},
			expCommit: "start",
		},
		{
			name:       "no revision unless asked",
			allowed:    true,
			arguments:  `{"plan":"<plan>"}`,
			repository: true,
			expTexts: []string{
				"Applied 6 changes.",
			},
			expApplied: true,
			expCommit:  "start",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := fmt.Sprintf(
				`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"apply","arguments":%s,"_meta":{`+
					`"io.modelcontextprotocol/protocolVersion":"2026-07-28",`+
					`"io.modelcontextprotocol/clientCapabilities":{}}}}`,
				strings.ReplaceAll(test.arguments, "<plan>", plan),
			)
			agent := newAgent(request + "\n")
			args := []string{
				"--google.client-id", "client",
				"mcp",
			}
			if test.allowed {
				args = append(args, "--allow-apply")
			}
			var repo *gogit.Repository
			out := run(t, scenario{
				args: args,
				env: map[string]string{
					"ADFILE_GOOGLE_CLIENT_SECRET": "client-secret",
					"ADFILE_GOOGLE_REFRESH_TOKEN": "refresh-token",
				},
				project: map[string]string{
					"adfile.yaml": config,
					"adfile.lock": lock,
				},
				setup: func(dir string) {
					if test.repository {
						repo = commitAll(t, dir, test.staged)
					}
					// The change to apply is made after what there is
					// was committed.
					file := filepath.Join(dir, "adfile.yaml")
					if err := os.WriteFile(file, []byte(edit(config)), 0644); err != nil {
						t.Fatal(err)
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
			// An account is checked and then changed, a request each.
			expRequests := 0
			if test.expApplied {
				expRequests = 2
			}
			if act := len(out.mutations); act != expRequests {
				t.Errorf("requests to change: %d; want %d: %q", act, expRequests, out.mutations)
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
			if !strings.Contains(head.Message, "Applied-by: adfile") {
				t.Errorf("message: %q; want it to say who applied", head.Message)
			}
		})
	}
}

// commitAll makes a git repository of a directory with a project in it,
// commits what is there as "start" in the name the repository has for
// whoever commits, and leaves beside the project a file that is not
// committed: staged, where it is the one named, and otherwise untracked.
func commitAll(t *testing.T, dir, staged string) *gogit.Repository {
	t.Helper()
	repo, err := gogit.PlainInit(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := repo.Config()
	if err != nil {
		t.Fatal(err)
	}
	cfg.User.Name = "Ann"
	cfg.User.Email = "ann@example.com"
	if err := repo.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	err = wt.AddWithOptions(&gogit.AddOptions{
		All: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = wt.Commit("start", &gogit.CommitOptions{
		Author: &object.Signature{
			Name:  "Ann",
			Email: "ann@example.com",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"notes.txt", "other.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("notes\n"), 0644); err != nil {
			t.Fatal(err)
		}
		if name != staged {
			continue
		}
		if _, err := wt.Add(name); err != nil {
			t.Fatal(err)
		}
	}
	return repo
}
