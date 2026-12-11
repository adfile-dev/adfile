package diff

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestUnified holds that the difference of two texts is written as
// `diff -u` writes it, under the header git gives a file.
func TestUnified(t *testing.T) {
	// numbered returns n lines, each a letter, from "a".
	numbered := func(n int) []string {
		lines := make([]string, n)
		for i := range lines {
			lines[i] = string(rune('a' + i))
		}
		return lines
	}
	text := func(lines []string) string {
		return strings.Join(lines, "\n") + "\n"
	}
	// changed returns the lines with those at the indexes given another.
	changed := func(lines []string, at ...int) []string {
		lines = append([]string(nil), lines...)
		for _, i := range at {
			lines[i] = strings.ToUpper(lines[i])
		}
		return lines
	}
	for _, test := range []struct {
		name string
		old  string
		new  string
		exp  string
	}{
		{
			name: "the same",
			old:  "a\nb\n",
			new:  "a\nb\n",
		},
		{
			name: "a line changed, with three lines around it",
			old:  text(numbered(10)),
			new:  text(changed(numbered(10), 4)),
			exp: "--- a/file\n+++ b/file\n" +
				"@@ -2,7 +2,7 @@\n" +
				" b\n c\n d\n-e\n+E\n f\n g\n h\n",
		},
		{
			name: "lines changed far apart are two hunks",
			old:  text(numbered(20)),
			new:  text(changed(numbered(20), 1, 15)),
			exp: "--- a/file\n+++ b/file\n" +
				"@@ -1,5 +1,5 @@\n" +
				" a\n-b\n+B\n c\n d\n e\n" +
				"@@ -13,7 +13,7 @@\n" +
				" m\n n\n o\n-p\n+P\n q\n r\n s\n",
		},
		{
			name: "lines changed near each other are one hunk",
			old:  text(numbered(12)),
			new:  text(changed(numbered(12), 2, 8)),
			exp: "--- a/file\n+++ b/file\n" +
				"@@ -1,12 +1,12 @@\n" +
				" a\n b\n-c\n+C\n d\n e\n f\n g\n h\n-i\n+I\n j\n k\n l\n",
		},
		{
			name: "a line added at the end",
			old:  "a\nb\n",
			new:  "a\nb\nc\n",
			exp: "--- a/file\n+++ b/file\n" +
				"@@ -1,2 +1,3 @@\n" +
				" a\n b\n+c\n",
		},
		{
			name: "a line taken out",
			old:  "a\nb\nc\n",
			new:  "a\nc\n",
			exp: "--- a/file\n+++ b/file\n" +
				"@@ -1,3 +1,2 @@\n" +
				" a\n-b\n c\n",
		},
		{
			name: "a new file",
			new:  "a\nb\n",
			exp: "--- a/file\n+++ b/file\n" +
				"@@ -0,0 +1,2 @@\n" +
				"+a\n+b\n",
		},
		{
			name: "a line that ends the file with no new line",
			old:  "a\nb",
			new:  "a\nc\n",
			exp: "--- a/file\n+++ b/file\n" +
				"@@ -1,2 +1,2 @@\n" +
				" a\n-b\n\\ No newline at end of file\n+c\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			act := Unified(UnifiedRequest{
				Name: "file",
				Old:  test.old,
				New:  test.new,
			})
			if !cmp.Equal(test.exp, act) {
				t.Errorf(
					"diff: %s",
					cmp.Diff(test.exp, act),
				)
			}
		})
	}
}
