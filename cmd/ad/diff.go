package main

import (
	"fmt"
	"io"

	"adfile.dev/adfile/internal/color"
)

// What differs is printed one way by every command that shows it, the
// plan of a platform and the fix of a file alike: an object on a line of
// its own, under it a line for each field of it that differs, and under a
// list the elements it gains and loses. A line starts with a mark.

// mark is the sign in front of a line: what the line is of, an addition,
// a removal or a change.
type mark struct {
	sign  string
	color color.Color
}

var (
	added   = mark{"+", color.Green}
	removed = mark{"-", color.Red}
	changed = mark{"~", color.Yellow}
)

// The indents of a line: of an object, of a field under it, and of an
// element of a list under its field.
const (
	objectIndent = "  "
	fieldIndent  = "      "
	elemIndent   = "          "
)

// headed prints the line of an object, with no end of line: its sign and
// what is said of it, whole in the sign's colour.
func headed(w io.Writer, m mark, format string, args ...any) {
	color.Fprintf(w, m.color, objectIndent+m.sign+" "+format, args...)
}

// marked prints a line under an object: its indent, its sign in the sign's
// colour, and the text. What is taken away is in grey, as it is what will
// not be there to read.
func marked(w io.Writer, indent string, m mark, format string, args ...any) {
	fmt.Fprint(w, indent)
	color.Fprintf(w, m.color, "%s", m.sign)
	if m == removed {
		color.Fprintf(w, color.Grey, " "+format, args...)
		return
	}
	fmt.Fprintf(w, " "+format, args...)
}
