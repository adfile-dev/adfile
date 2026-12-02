// Package color prints text in colour where the destination shows it.
package color

import (
	"fmt"
	"io"
	"os"
	"strings"

	"adfile.dev/adfile/internal/term"
)

// Color is a colour of text. Each is a style or a palette slot of the
// terminal, never a fixed value: only the user's theme knows the background.
type Color uint8

const (
	// Grey is the terminal's faint style: text that explains, read after
	// what it stands next to.
	Grey Color = iota + 1

	// Bold is the terminal's bold style: what a person is asked for.
	Bold

	// Green, Yellow and Red are the terminal's own: what is added, what is
	// changed and what is removed.
	Green
	Yellow
	Red
)

// sequence is the escape sequence that turns the colour on.
func (c Color) sequence() string {
	switch c {
	case Grey:
		return "\x1b[2m"
	case Bold:
		return "\x1b[1m"
	case Green:
		return "\x1b[32m"
	case Yellow:
		return "\x1b[33m"
	case Red:
		return "\x1b[31m"
	}
	return ""
}

// reset turns every colour off.
const reset = "\x1b[0m"

// Sprintf formats as [fmt.Sprintf] does and returns the text in the colour,
// whatever it is printed on: it is for a caller that knows its destination
// shows colour. A newline at the end stays outside the colour.
func Sprintf(c Color, format string, args ...any) string {
	s := fmt.Sprintf(format, args...)
	seq := c.sequence()
	if seq == "" || s == "" {
		return s
	}
	text := strings.TrimRight(s, "\n")
	return seq + text + reset + s[len(text):]
}

// Fprintf formats as [fmt.Fprintf] does and writes the text to w, in the
// colour when w shows colour: it is a terminal, and NO_COLOR is not set.
// Anything else gets the same text without it.
func Fprintf(w io.Writer, c Color, format string, args ...any) (n int, err error) {
	if !Enabled(w) {
		return fmt.Fprintf(w, format, args...)
	}
	return io.WriteString(w, Sprintf(c, format, args...))
}

// Printf is [Fprintf] to stdout.
func Printf(c Color, format string, args ...any) (n int, err error) {
	return Fprintf(os.Stdout, c, format, args...)
}

// Enabled reports whether w shows colour, for a caller that makes its
// text with [Sprintf] before it writes it.
func Enabled(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	// https://no-color.org: any value but the empty one turns colour off.
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	return term.IsTerminal(f)
}
