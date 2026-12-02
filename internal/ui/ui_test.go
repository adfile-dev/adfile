package ui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"testing"
)

func TestConfirm(t *testing.T) {
	for _, test := range []struct {
		name   string
		req    ConfirmRequest
		answer string

		exp       bool
		expAsked  string
		expNobody bool
	}{
		{
			name: "yes",
			req: ConfirmRequest{
				Question: "Write 2 files?",
			},
			answer:   "y",
			exp:      true,
			expAsked: "Write 2 files? [y/N]: ",
		},
		{
			name: "yes in full and in capitals",
			req: ConfirmRequest{
				Question: "Write 2 files?",
			},
			answer:   "YES",
			exp:      true,
			expAsked: "Write 2 files? [y/N]: ",
		},
		{
			name: "enter is no by default",
			req: ConfirmRequest{
				Question: "Write 2 files?",
			},
			expAsked: "Write 2 files? [y/N]: ",
		},
		{
			name: "anything else is the default",
			req: ConfirmRequest{
				Question: "Write 2 files?",
			},
			answer:   "maybe",
			expAsked: "Write 2 files? [y/N]: ",
		},
		{
			name: "enter is yes where yes is the default",
			req: ConfirmRequest{
				Question: "Set up Google Ads?",
				Default:  true,
			},
			exp:      true,
			expAsked: "Set up Google Ads? [Y/n]: ",
		},
		{
			name: "no where yes is the default",
			req: ConfirmRequest{
				Question: "Set up Google Ads?",
				Default:  true,
			},
			answer:   "n",
			expAsked: "Set up Google Ads? [Y/n]: ",
		},
		{
			name: "the phrase",
			req: ConfirmRequest{
				Question: "Apply 3 changes?",
				Phrase:   "delete",
			},
			answer:   "delete",
			exp:      true,
			expAsked: "Apply 3 changes? Type \"delete\" to go on: ",
		},
		{
			name: "a yes where a phrase is asked for",
			req: ConfirmRequest{
				Question: "Apply 3 changes?",
				Phrase:   "delete",
			},
			answer:   "y",
			expAsked: "Apply 3 changes? Type \"delete\" to go on: ",
		},
		{
			name: "enter where a phrase is asked for, whatever the default",
			req: ConfirmRequest{
				Question: "Apply 3 changes?",
				Phrase:   "delete",
				Default:  true,
			},
			expAsked: "Apply 3 changes? Type \"delete\" to go on: ",
		},
		{
			name: "nobody to ask",
			req: ConfirmRequest{
				Question: "Write 2 files?",
			},
			expNobody: true,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var out bytes.Buffer
			u := &UI{
				Out: &out,
			}
			if !test.expNobody {
				u.Term = &terminal{
					out:     &out,
					answers: []string{test.answer},
				}
			}
			act, err := u.Confirm(t.Context(), test.req)
			if test.expNobody != errors.Is(err, ErrNoTerminal) || err != nil && !test.expNobody {
				t.Fatalf("error: %v", err)
			}
			if act != test.exp {
				t.Errorf("yes: %t; want %t", act, test.exp)
			}
			if act := out.String(); act != test.expAsked {
				t.Errorf("asked: %q; want %q", act, test.expAsked)
			}
		})
	}
}

func TestSelect(t *testing.T) {
	for _, test := range []struct {
		name    string
		req     SelectRequest
		answers []string

		exp      int
		expErr   error
		expAsked string
	}{
		{
			name: "a number",
			req: SelectRequest{
				Label: "Account",
				Count: 3,
			},
			answers:  []string{"2"},
			exp:      1,
			expAsked: "Account [1]: ",
		},
		{
			name: "enter is the first by default",
			req: SelectRequest{
				Label: "Account",
				Count: 3,
			},
			answers:  []string{""},
			expAsked: "Account [1]: ",
		},
		{
			name: "enter is the default",
			req: SelectRequest{
				Label:   "Account",
				Count:   3,
				Default: 2,
			},
			answers:  []string{""},
			exp:      2,
			expAsked: "Account [3]: ",
		},
		{
			name: "a number that is none of them, then one that is",
			req: SelectRequest{
				Label: "Account",
				Count: 3,
			},
			answers: []string{"4", "x", "3"},
			exp:     2,
			expAsked: "Account [1]: Type a number from 1 to 3.\n" +
				"Account [1]: Type a number from 1 to 3.\n" +
				"Account [1]: ",
		},
		{
			name: "no number that is one of them",
			req: SelectRequest{
				Label: "Account",
				Count: 3,
			},
			answers: []string{"0", "0", "0"},
			expErr:  ErrNoAnswer,
			expAsked: "Account [1]: Type a number from 1 to 3.\n" +
				"Account [1]: Type a number from 1 to 3.\n" +
				"Account [1]: Type a number from 1 to 3.\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var out bytes.Buffer
			u := &UI{
				Term: &terminal{
					out:     &out,
					answers: test.answers,
				},
				Out: &out,
			}
			act, err := u.Select(t.Context(), test.req)
			if !errors.Is(err, test.expErr) {
				t.Fatalf("error: %v; want %v", err, test.expErr)
			}
			if act != test.exp {
				t.Errorf("index: %d; want %d", act, test.exp)
			}
			if act := out.String(); act != test.expAsked {
				t.Errorf("asked: %q; want %q", act, test.expAsked)
			}
		})
	}
}

func TestLine(t *testing.T) {
	for _, test := range []struct {
		name   string
		req    LineRequest
		secret bool
		answer string

		exp      string
		expAsked string
	}{
		{
			name: "an answer",
			req: LineRequest{
				Label:   "Client id",
				Default: "old",
			},
			answer:   "new",
			exp:      "new",
			expAsked: "Client id [old]: ",
		},
		{
			name: "enter keeps the default",
			req: LineRequest{
				Label:   "Client id",
				Default: "old",
			},
			exp:      "old",
			expAsked: "Client id [old]: ",
		},
		{
			name: "no default",
			req: LineRequest{
				Label: "Address",
			},
			expAsked: "Address: ",
		},
		{
			name: "a secret, of which enter is an empty one",
			req: LineRequest{
				Label:   "Client secret",
				Default: "…cret",
			},
			secret:   true,
			expAsked: "Client secret […cret]: ",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var out bytes.Buffer
			u := &UI{
				Term: &terminal{
					out:     &out,
					answers: []string{test.answer},
				},
				Out: &out,
			}
			var (
				act string
				err error
			)
			if test.secret {
				act, err = u.Secret(t.Context(), SecretRequest{
					Label: test.req.Label,
					Shown: test.req.Default,
				})
			} else {
				act, err = u.Line(t.Context(), test.req)
			}
			if err != nil {
				t.Fatal(err)
			}
			if act != test.exp {
				t.Errorf("answer: %q; want %q", act, test.exp)
			}
			if act := out.String(); act != test.expAsked {
				t.Errorf("asked: %q; want %q", act, test.expAsked)
			}
		})
	}
}

// terminal answers the questions in order with what a test has typed.
type terminal struct {
	out     io.Writer
	answers []string
}

var _ Terminal = (*terminal)(nil)

func (f *terminal) ReadLine(_ context.Context, prompt string) (string, error) {
	fmt.Fprint(f.out, prompt)
	if len(f.answers) == 0 {
		return "", io.EOF
	}
	answer := f.answers[0]
	f.answers = f.answers[1:]
	return answer, nil
}

func (f *terminal) ReadSecret(ctx context.Context, prompt string) (string, error) {
	return f.ReadLine(ctx, prompt)
}
