// Package diff says how two texts differ, line by line, in the unified
// format that `diff -u` and git write.
package diff

import (
	"fmt"
	"strings"

	gitdiff "github.com/go-git/go-git/v5/utils/diff"
	"github.com/sergi/go-diff/diffmatchpatch"
)

// context is how many lines that are the same are shown around those
// that differ, which is what git shows.
const context = 3

// UnifiedRequest is two texts of one file to compare.
type UnifiedRequest struct {
	// Name is the file's name, as the header has it.
	Name string

	// Old and New are what the file said and what it says.
	Old string
	New string
}

// Unified returns how a file's text differs from what it was, in the
// unified format, with the header git gives it. It is empty where the
// two are the same.
func Unified(req UnifiedRequest) string {
	lines := split(req)
	var b strings.Builder
	for start := 0; start < len(lines); {
		// A hunk starts at the first line that differs, less its
		// context, and ends where enough lines are the same after one.
		first := start
		for first < len(lines) && lines[first].op == ' ' {
			first++
		}
		if first == len(lines) {
			break
		}
		var (
			from = max(first-context, start)
			end  = first + 1
			same int
		)
		for i := first + 1; i < len(lines) && same <= 2*context; i++ {
			if lines[i].op == ' ' {
				same++
				continue
			}
			same = 0
			end = i + 1
		}
		end = min(end+context, len(lines))

		if b.Len() == 0 {
			fmt.Fprintf(&b, "--- a/%s\n+++ b/%s\n", req.Name, req.Name)
		}
		hunk := lines[from:end]
		var olds, news int
		for _, l := range hunk {
			if l.op != '+' {
				olds++
			}
			if l.op != '-' {
				news++
			}
		}
		fmt.Fprintf(&b, "@@ -%s +%s @@\n",
			span(lines[from].old, olds),
			span(lines[from].new, news),
		)
		for _, l := range hunk {
			b.WriteByte(l.op)
			b.WriteString(l.text)
			if !strings.HasSuffix(l.text, "\n") {
				b.WriteString("\n\\ No newline at end of file\n")
			}
		}
		start = end
	}
	return b.String()
}

// line is a line of either text.
type line struct {
	// op is ' ' for a line both texts have, '-' for one of the old text
	// alone and '+' for one of the new.
	op byte

	// text is the line with the new line it ends with, where it has
	// one.
	text string

	// old and new are the numbers of the line in the two texts, from
	// one: of a line a text does not have, the number of its next.
	old, new int
}

// split returns the lines of the two texts in the order a diff has
// them.
func split(req UnifiedRequest) []line {
	var (
		lines    []line
		old, new = 1, 1
	)
	for _, d := range gitdiff.Do(req.Old, req.New) {
		op := byte(' ')
		switch d.Type {
		case diffmatchpatch.DiffDelete:
			op = '-'
		case diffmatchpatch.DiffInsert:
			op = '+'
		}
		for _, text := range strings.SplitAfter(d.Text, "\n") {
			if text == "" {
				continue
			}
			lines = append(lines, line{
				op:   op,
				text: text,
				old:  old,
				new:  new,
			})
			if op != '+' {
				old++
			}
			if op != '-' {
				new++
			}
		}
	}
	return lines
}

// span writes where a hunk is in a text: the number of its first line
// and how many it has, as the format has them.
func span(start, count int) string {
	switch count {
	case 0:
		// A hunk that has no line of a text is after the line before.
		return fmt.Sprintf("%d,0", start-1)
	case 1:
		return fmt.Sprint(start)
	}
	return fmt.Sprintf("%d,%d", start, count)
}
