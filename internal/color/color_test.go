package color

import (
	"bytes"
	"testing"
)

func TestSprintf(t *testing.T) {
	for _, test := range []struct {
		name   string
		color  Color
		format string
		args   []any
		exp    string
	}{
		{
			name:   "grey is faint",
			color:  Grey,
			format: "about %d things",
			args:   []any{3},
			exp:    "\x1b[2mabout 3 things\x1b[0m",
		},
		{
			name:   "bold",
			color:  Bold,
			format: "Client ID",
			exp:    "\x1b[1mClient ID\x1b[0m",
		},
		{
			name:   "newlines at the end stay outside the colour",
			color:  Grey,
			format: "  a line\n\n",
			exp:    "\x1b[2m  a line\x1b[0m\n\n",
		},
		{
			name:  "nothing is not coloured",
			color: Grey,
		},
		{
			name:   "no colour",
			format: "as it is",
			exp:    "as it is",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			act := Sprintf(test.color, test.format, test.args...)
			if act != test.exp {
				t.Errorf("text: %q; want %q", act, test.exp)
			}
		})
	}
}

func TestFprintf(t *testing.T) {
	// What is not a terminal gets the text alone.
	var buf bytes.Buffer
	n, err := Fprintf(&buf, Grey, "a %s\n", "line")
	if err != nil {
		t.Fatal(err)
	}
	if act, exp := buf.String(), "a line\n"; act != exp {
		t.Errorf("text: %q; want %q", act, exp)
	}
	if act, exp := n, len("a line\n"); act != exp {
		t.Errorf("written: %d; want %d", act, exp)
	}
}
