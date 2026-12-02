// Package term asks a person questions on the terminal.
package term

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

// Terminal is a terminal a person sits at: questions are written to Out and
// the answers are read from In.
type Terminal struct {
	In  *os.File
	Out io.Writer
}

// IsTerminal reports whether f is a terminal.
func IsTerminal(f *os.File) bool {
	return term.IsTerminal(int(f.Fd()))
}

// Open returns the terminal on stdin and stderr, or false when stdin is not
// one: a pipe, a file or nothing at all.
func Open() (*Terminal, bool) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return nil, false
	}
	return &Terminal{
		In:  os.Stdin,
		Out: os.Stderr,
	}, true
}

// ReadLine prints the prompt and returns the line typed after it, without
// the spaces around it.
func (t *Terminal) ReadLine(ctx context.Context, prompt string) (string, error) {
	fmt.Fprint(t.Out, prompt)
	return t.read(ctx, func() (string, error) {
		// A byte at a time, to leave what follows the line unread for the
		// next question.
		var (
			line []byte
			b    [1]byte
		)
		for {
			n, err := t.In.Read(b[:])
			if n == 1 && b[0] == '\n' {
				return string(line), nil
			}
			if n == 1 {
				line = append(line, b[0])
			}
			if err != nil {
				return "", err
			}
		}
	})
}

// ReadSecret is ReadLine with the typing not shown.
func (t *Terminal) ReadSecret(ctx context.Context, prompt string) (string, error) {
	fmt.Fprint(t.Out, prompt)
	defer fmt.Fprintln(t.Out)
	return t.read(ctx, func() (string, error) {
		p, err := term.ReadPassword(int(t.In.Fd()))
		return string(p), err
	})
}

// read runs fn until it returns or the context is cancelled, then puts the
// terminal back as it was: a read interrupted half way leaves the echo off.
func (t *Terminal) read(ctx context.Context, fn func() (string, error)) (string, error) {
	fd := int(t.In.Fd())
	state, err := term.GetState(fd)
	if err != nil {
		return "", err
	}
	type result struct {
		s   string
		err error
	}
	done := make(chan result, 1)
	go func() {
		s, err := fn()
		done <- result{s, err}
	}()
	select {
	case r := <-done:
		return strings.TrimSpace(r.s), r.err
	case <-ctx.Done():
		term.Restore(fd, state)
		fmt.Fprintln(t.Out)
		return "", ctx.Err()
	}
}
