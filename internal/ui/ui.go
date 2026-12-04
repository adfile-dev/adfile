// Package ui asks the person at the terminal: for a line, a secret, a yes
// or a no, one of several. Every question a command has is asked here, so
// that all of them look alike and read their answers alike.
package ui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"adfile.dev/adfile/internal/color"
)

var (
	// ErrNoTerminal is the error of a question with nobody to ask.
	ErrNoTerminal = errors.New("ui: there is no terminal to ask on")

	// ErrNoAnswer is the error of a question that was asked as often as
	// one is and got no answer that can be taken.
	ErrNoAnswer = errors.New("ui: no answer")
)

// attempts is how many times a question is asked whose answer may be one
// that cannot be taken.
const attempts = 3

// Terminal is where a question is written and its answer read, which for
// a secret is not shown as it is typed.
type Terminal interface {
	ReadLine(ctx context.Context, prompt string) (string, error)
	ReadSecret(ctx context.Context, prompt string) (string, error)
}

// UI asks questions on a terminal.
type UI struct {
	// Term is the terminal a person sits at. It is optional.
	//
	// Zero means there is none, and a question is [ErrNoTerminal].
	Term Terminal

	// Out is where what is not a question is written: the lines that
	// explain one, and what was wrong with an answer.
	Out io.Writer
}

// Interactive reports whether there is somebody to ask.
func (u *UI) Interactive() bool {
	return u.Term != nil
}

// Hint prints lines that explain the question after them, indented as a
// question under a heading is and in grey.
func (u *UI) Hint(lines ...string) {
	for _, line := range lines {
		color.Fprintf(u.Out, color.Grey, "  %s\n", line)
	}
}

// LineRequest is a question a line answers.
type LineRequest struct {
	// Label is what the person is asked for.
	Label string

	// Default is what an empty answer means, shown after the label. It
	// is optional.
	//
	// Zero means an empty answer is an empty answer.
	Default string
}

// Line asks for a line.
func (u *UI) Line(ctx context.Context, req LineRequest) (string, error) {
	answer, err := u.ask(ctx, req.Label, req.Default, false)
	if err != nil {
		return "", err
	}
	if answer == "" {
		return req.Default, nil
	}
	return answer, nil
}

// SecretRequest is a question whose answer is not shown as it is typed.
type SecretRequest struct {
	// Label is what the person is asked for.
	Label string

	// Shown stands after the label for the secret there is already, as
	// much of it as may be shown. It is optional.
	//
	// Zero means nothing is shown.
	Shown string
}

// Secret asks for a secret. An empty answer is returned as it is: what
// it means is the caller's to say.
func (u *UI) Secret(ctx context.Context, req SecretRequest) (string, error) {
	return u.ask(ctx, req.Label, req.Shown, true)
}

// ConfirmRequest is a question a yes or a no answers.
type ConfirmRequest struct {
	// Question is what is asked, with its question mark.
	Question string

	// Default is what Enter means, and any answer that is neither a yes
	// nor a no. It is optional.
	//
	// Zero means no.
	Default bool

	// Phrase is a word to type in place of a yes, for what cannot be
	// undone: a key pressed out of habit does not say it. Nothing else
	// is a yes then, and Default is not looked at. It is optional.
	//
	// Zero means y or yes.
	Phrase string

	// To is what typing the phrase does, as the question says it after
	// the phrase: "confirm". It is optional.
	//
	// Zero means "go on".
	To string
}

// Confirm asks a question and reports whether the answer was yes.
func (u *UI) Confirm(ctx context.Context, req ConfirmRequest) (bool, error) {
	if req.Phrase != "" {
		to := req.To
		if to == "" {
			to = "go on"
		}
		label := fmt.Sprintf("%s Type %q to %s", req.Question, req.Phrase, to)
		answer, err := u.ask(ctx, label, "", false)
		return answer == req.Phrase, err
	}
	def := "y/N"
	if req.Default {
		def = "Y/n"
	}
	answer, err := u.ask(ctx, req.Question, def, false)
	if err != nil {
		return false, err
	}
	switch strings.ToLower(answer) {
	case "y", "yes":
		return true, nil
	case "n", "no":
		return false, nil
	}
	return req.Default, nil
}

// SelectRequest is a question the number of one of several answers. The
// several are listed by the caller, numbered from 1, before it asks.
type SelectRequest struct {
	// Label is what is chosen, as "Account".
	Label string

	// Count is how many there are to choose from.
	Count int

	// Default is the index of the one Enter means, from 0. It is
	// optional.
	//
	// Zero means the first.
	Default int
}

// Select asks which of several, and returns its index, from 0. A number
// that is none of them is asked for again, and after a few times the
// error is [ErrNoAnswer].
func (u *UI) Select(ctx context.Context, req SelectRequest) (int, error) {
	def := strconv.Itoa(req.Default + 1)
	for range attempts {
		answer, err := u.ask(ctx, req.Label, def, false)
		if err != nil {
			return 0, err
		}
		if answer == "" {
			answer = def
		}
		n, err := strconv.Atoi(answer)
		if err != nil || n < 1 || n > req.Count {
			fmt.Fprintf(u.Out, "Type a number from 1 to %d.\n", req.Count)
			continue
		}
		return n - 1, nil
	}
	return 0, ErrNoAnswer
}

// Prompt writes a question as [UI.Line] does and reads nothing: for an
// answer that is read elsewhere, as where lines are read all the while.
func (u *UI) Prompt(label string) {
	color.Fprintf(u.Out, color.Bold, "%s", label)
	fmt.Fprint(u.Out, ": ")
}

// ask writes a question: its label in bold, as what the person is asked
// for, and after it in grey what an empty answer means. It returns the
// answer as it was typed.
func (u *UI) ask(ctx context.Context, label, def string, secret bool) (string, error) {
	if u.Term == nil {
		return "", ErrNoTerminal
	}
	color.Fprintf(u.Out, color.Bold, "%s", label)
	if def != "" {
		color.Fprintf(u.Out, color.Grey, " [%s]", def)
	}
	if secret {
		return u.Term.ReadSecret(ctx, ": ")
	}
	return u.Term.ReadLine(ctx, ": ")
}
