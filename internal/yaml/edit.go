package yaml

import (
	"bytes"
	"fmt"
	"slices"
	"strings"

	"adfile.dev/adfile"
	"go.yaml.in/yaml/v4"
)

// SetUTM returns a configuration file with the UTM parameters of an object
// of it as given: the campaign, group or ad of the name, in the section.
// Nothing else of the file is written again: every other line is as it
// was, comments and all, so that the change is those lines in a diff.
//
// A file it cannot change so is an error, and is to be changed by hand: one
// that has the object on one line, in braces, or a parameter's value on
// several.
func SetUTM(src []byte, section, name string, utm adfile.UTM) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Load(src, &doc); err != nil {
		return nil, err
	}
	root := &doc
	if root.Kind == yaml.DocumentNode && len(root.Content) == 1 {
		root = root.Content[0]
	}
	path := section + "." + name
	_, object := field(valueOf(root, section), name)
	if object == nil {
		return nil, fmt.Errorf(
			"%s: there is none",
			path,
		)
	}
	if object.Kind != yaml.MappingNode || object.Style&yaml.FlowStyle != 0 || len(object.Content) == 0 {
		return nil, fmt.Errorf(
			"line %d: %s: it is written on one line, which is not changed: write each of its fields on a line of its own",
			object.Line, path,
		)
	}
	var (
		e = editor{
			lines: strings.SplitAfter(string(src), "\n"),
		}
		// indent is how far the object's fields are indented.
		indent = strings.Repeat(" ", object.Content[0].Column-1)

		// block is the parameters as the lines of a field.
		block = func() (lines []string) {
			if len(utm) == 0 {
				return nil
			}
			lines = append(lines, indent+"utm:\n")
			for _, name := range utm.Names() {
				lines = append(lines, indent+"  "+entry(name, utm[name]))
			}
			return lines
		}
	)
	key, value := field(object, "utm")
	switch {
	case key == nil:
		// The parameters go where the writer has them: after an ad's
		// url, and before everything else.
		at := first(object.Content[0])
		if section == adfile.SectionAds {
			if _, url := field(object, "url"); url != nil {
				last, err := lastLine(url)
				if err != nil {
					return nil, fmt.Errorf(
						"%s.url: %w",
						path, err,
					)
				}
				at = last + 1
			}
		}
		e.replace(at, at, block())

	case value.Kind == yaml.MappingNode && value.Style&yaml.FlowStyle == 0 && len(value.Content) > 0 && len(utm) > 0:
		// Each parameter is a line: one that is no longer there is taken
		// out, one that is new is put where its turn is, and the rest
		// are as they were.
		inner := strings.Repeat(" ", value.Content[0].Column-1)
		after := key.Line + 1
		for i := 0; i < len(value.Content); i += 2 {
			k, v := value.Content[i], value.Content[i+1]
			last, err := lastLine(v)
			if err != nil {
				return nil, fmt.Errorf(
					"%s.utm.%s: %w",
					path, k.Value, err,
				)
			}
			to, has := utm[k.Value]
			switch {
			case !has:
				e.replace(first(k), last+1, nil)
			case to != v.Value:
				e.replace(k.Line, last+1, []string{inner + entry(k.Value, to)})
			}
			after = last + 1
		}
		names := utm.Names()
		for _, name := range names {
			if _, v := field(value, name); v != nil {
				continue
			}
			// Before the first parameter that follows it in the order
			// they are written in, and after the last otherwise.
			at := after
			for i := 0; i < len(value.Content); i += 2 {
				k := value.Content[i]
				if _, kept := utm[k.Value]; kept && slices.Index(names, k.Value) > slices.Index(names, name) {
					at = first(k)
					break
				}
			}
			e.replace(at, at, []string{inner + entry(name, utm[name])})
		}

	default:
		// All of them, or parameters that are not a line each: the
		// field is written again whole.
		last, err := lastLine(value)
		if err != nil {
			return nil, fmt.Errorf(
				"%s.utm: %w",
				path, err,
			)
		}
		e.replace(first(key), last+1, block())
	}
	return e.bytes(), nil
}

// RemoveField returns a configuration file without a field of an object of
// it, such as a campaign's geo, with the comment above it. Every other
// line is as it was.
func RemoveField(src []byte, section, name, fieldName string) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Load(src, &doc); err != nil {
		return nil, err
	}
	root := &doc
	if root.Kind == yaml.DocumentNode && len(root.Content) == 1 {
		root = root.Content[0]
	}
	path := section + "." + name
	_, object := field(valueOf(root, section), name)
	key, value := field(object, fieldName)
	if key == nil {
		return nil, fmt.Errorf(
			"%s.%s: there is none",
			path, fieldName,
		)
	}
	if object.Style&yaml.FlowStyle != 0 {
		return nil, fmt.Errorf(
			"line %d: %s: it is written on one line, which is not changed: write each of its fields on a line of its own",
			object.Line, path,
		)
	}
	last, err := lastLine(value)
	if err != nil {
		return nil, fmt.Errorf(
			"%s.%s: %w",
			path, fieldName, err,
		)
	}
	e := editor{
		lines: strings.SplitAfter(string(src), "\n"),
	}
	e.replace(first(key), last+1, nil)
	return e.bytes(), nil
}

// SetDefault returns a configuration file whose defaults have a list, of
// countries or of languages, by the field's name: "geo". A file without
// defaults is given them, before all it has but the project's name, and
// so is one that is empty or not there. Every other line is as it was.
func SetDefault(src []byte, fieldName string, values []string) ([]byte, error) {
	var (
		e = editor{
			lines: strings.SplitAfter(string(src), "\n"),
		}
		// list is the field as lines, indented as given.
		list = func(indent string) (lines []string) {
			lines = append(lines, indent+fieldName+":\n")
			for _, v := range values {
				lines = append(lines, indent+"- "+scalar(v)+"\n")
			}
			return lines
		}
		section = func() []string {
			return append([]string{"defaults:\n"}, list("  ")...)
		}
	)
	if blank(src) {
		// A file of nothing but comments keeps them.
		kept := string(src)
		if kept != "" && !strings.HasSuffix(kept, "\n") {
			kept += "\n"
		}
		return []byte(kept + strings.Join(section(), "")), nil
	}
	var doc yaml.Node
	if err := yaml.Load(src, &doc); err != nil {
		return nil, err
	}
	root := &doc
	if root.Kind == yaml.DocumentNode && len(root.Content) == 1 {
		root = root.Content[0]
	}
	if root.Kind != yaml.MappingNode || len(root.Content) == 0 {
		return []byte(strings.Join(section(), "") + "\n" + string(src)), nil
	}
	_, defaults := field(root, "defaults")
	switch {
	case defaults == nil:
		// Before the first section, and the comment above it. The
		// project's name, where it is the first thing written, stays
		// so: a file that has it and no section is given the defaults
		// after all it has.
		at := root.Content[0]
		if at.Value == "name" {
			if len(root.Content) == 2 {
				kept := strings.TrimRight(string(src), "\n")
				return []byte(kept + "\n\n" + strings.Join(section(), "")), nil
			}
			at = root.Content[2]
		}
		line := first(at)
		e.replace(line, line, append(section(), "\n"))

	case defaults.Kind != yaml.MappingNode || defaults.Style&yaml.FlowStyle != 0 || len(defaults.Content) == 0:
		return nil, fmt.Errorf(
			"line %d: defaults: they are written on one line, which is not changed: write each of their fields on a line of its own",
			defaults.Line,
		)

	default:
		indent := strings.Repeat(" ", defaults.Content[0].Column-1)
		if key, value := field(defaults, fieldName); key != nil {
			last, err := lastLine(value)
			if err != nil {
				return nil, fmt.Errorf(
					"defaults.%s: %w",
					fieldName, err,
				)
			}
			e.replace(first(key), last+1, list(indent))
			break
		}
		// In the order the writer has them: the countries, the
		// languages, and then all else.
		at := first(defaults.Content[0])
		if key, value := field(defaults, adfile.FieldGeo); key != nil && fieldName != adfile.FieldGeo {
			last, err := lastLine(value)
			if err != nil {
				return nil, fmt.Errorf(
					"defaults.%s: %w",
					adfile.FieldGeo, err,
				)
			}
			at = last + 1
		}
		e.replace(at, at, list(indent))
	}
	return e.bytes(), nil
}

// RemoveObject returns a configuration file without an object of it: the
// group or ad of the name, in the section, with the comment above it. A
// section that has nothing else goes with it. Every other line is as it
// was.
func RemoveObject(src []byte, section, name string) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Load(src, &doc); err != nil {
		return nil, err
	}
	root := &doc
	if root.Kind == yaml.DocumentNode && len(root.Content) == 1 {
		root = root.Content[0]
	}
	sectionKey, objects := field(root, section)
	key, _ := field(objects, name)
	if key == nil {
		return nil, fmt.Errorf(
			"%s.%s: there is none",
			section, name,
		)
	}
	if objects.Style&yaml.FlowStyle != 0 {
		return nil, fmt.Errorf(
			"line %d: %s: it is written on one line, which is not changed: write each of its objects on lines of its own",
			objects.Line, section,
		)
	}
	e := editor{
		lines: strings.SplitAfter(string(src), "\n"),
	}
	// An object is its lines up to what follows it: the next of its
	// section, the next section, or the end of the file.
	var (
		from = first(key)
		to   = len(e.lines) + 1
	)
	if len(objects.Content) == 2 {
		from = first(sectionKey)
	} else if next := following(objects, key); next != nil {
		to = first(next)
	}
	if to > len(e.lines) || len(objects.Content) == 2 {
		if next := following(root, sectionKey); next != nil {
			to = first(next)
		}
	}
	if to > len(e.lines) {
		// Nothing follows: the empty lines that were before it are
		// after nothing now.
		for from > 1 && strings.TrimSpace(e.lines[from-2]) == "" {
			from--
		}
	}
	e.replace(from, to, nil)
	return e.bytes(), nil
}

// RenameUses returns a configuration file whose campaigns link a group or
// an ad by another name: section says which, "groups" or "ads". The name
// is changed where it is written and nothing else of its line.
func RenameUses(src []byte, section, from, to string) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Load(src, &doc); err != nil {
		return nil, err
	}
	root := &doc
	if root.Kind == yaml.DocumentNode && len(root.Content) == 1 {
		root = root.Content[0]
	}
	var uses []*yaml.Node
	if campaigns := valueOf(root, adfile.SectionCampaigns); campaigns != nil && campaigns.Kind == yaml.MappingNode {
		for i := 1; i < len(campaigns.Content); i += 2 {
			links := valueOf(campaigns.Content[i], "groups")
			if links == nil {
				continue
			}
			for _, link := range links.Content {
				switch section {
				case adfile.SectionGroups:
					if use := valueOf(link, "use"); use != nil {
						uses = append(uses, use)
					}
				case adfile.SectionAds:
					if ads := valueOf(link, "ads"); ads != nil {
						uses = append(uses, ads.Content...)
					}
				}
			}
		}
	}
	// From the end of a line, so that what is before on it is where it
	// was when its turn comes.
	slices.SortFunc(uses, func(a, b *yaml.Node) int {
		if a.Line != b.Line {
			return b.Line - a.Line
		}
		return b.Column - a.Column
	})
	lines := strings.SplitAfter(string(src), "\n")
	for _, use := range uses {
		if use.Kind != yaml.ScalarNode || use.Value != from {
			continue
		}
		line := lines[use.Line-1]
		at := use.Column - 1
		var written string
		for _, w := range []string{from, "'" + from + "'", `"` + from + `"`} {
			if at <= len(line) && strings.HasPrefix(line[at:], w) {
				written = w
				break
			}
		}
		if written == "" {
			return nil, fmt.Errorf(
				"line %d: %q is not written as a name is, and is not changed: change it by hand",
				use.Line, from,
			)
		}
		lines[use.Line-1] = line[:at] + scalar(to) + line[at+len(written):]
	}
	return []byte(strings.Join(lines, "")), nil
}

// following is the key of the field after one of a mapping, or nil.
func following(n, key *yaml.Node) *yaml.Node {
	for i := 0; i+2 < len(n.Content); i += 2 {
		if n.Content[i] == key {
			return n.Content[i+2]
		}
	}
	return nil
}

// scalar is a text as it is written in a file.
func scalar(s string) string {
	var dumped bytes.Buffer
	d, err := yaml.NewDumper(&dumped, yaml.WithIndent(2))
	if err == nil {
		if err = d.Dump(stringNode(s)); err == nil {
			err = d.Close()
		}
	}
	if err != nil {
		panic(fmt.Sprintf("yaml: unexpected error: %v", err))
	}
	return strings.TrimSuffix(dumped.String(), "\n")
}

// editor is the lines of a file and what is to replace some of them.
type editor struct {
	lines []string
	edits []edit
}

// edit is lines in place of those from one line up to another, the first
// being 1. From and to the same line, it is lines put before that line.
type edit struct {
	from, to int
	lines    []string

	// n is the edit's turn, which those put at one line keep.
	n int
}

func (e *editor) replace(from, to int, lines []string) {
	e.edits = append(e.edits, edit{
		from:  from,
		to:    to,
		lines: lines,
		n:     len(e.edits),
	})
}

// bytes is the file with the edits made.
func (e *editor) bytes() []byte {
	// From the end of the file, so that a line's number is still its
	// number when its turn comes.
	slices.SortStableFunc(e.edits, func(a, b edit) int {
		if a.from != b.from {
			return b.from - a.from
		}
		return b.n - a.n
	})
	lines := e.lines
	for _, edit := range e.edits {
		from, to := min(edit.from-1, len(lines)), min(edit.to-1, len(lines))
		// What is put after a last line that does not end is on a
		// line of its own all the same.
		if from > 0 && len(edit.lines) > 0 && !strings.HasSuffix(lines[from-1], "\n") {
			lines[from-1] += "\n"
		}
		lines = slices.Replace(lines, from, to, edit.lines...)
	}
	return []byte(strings.Join(lines, ""))
}

// valueOf is the value of a field of a mapping, or nil.
func valueOf(n *yaml.Node, name string) *yaml.Node {
	_, v := field(n, name)
	return v
}

// field is a field of a mapping: its key and its value, or nil.
func field(n *yaml.Node, name string) (key, value *yaml.Node) {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil, nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == name {
			return n.Content[i], n.Content[i+1]
		}
	}
	return nil, nil
}

// first is the line a field starts at: its key's, or that of the comment
// above it, which is the field's and goes where it goes.
func first(key *yaml.Node) int {
	if key.HeadComment == "" {
		return key.Line
	}
	return key.Line - 1 - strings.Count(key.HeadComment, "\n")
}

// lastLine is the line a value ends at. A value that the lines of cannot
// be told is an error.
func lastLine(n *yaml.Node) (int, error) {
	switch n.Kind {
	case yaml.ScalarNode:
		if n.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 || strings.Contains(n.Value, "\n") {
			return 0, fmt.Errorf(
				"line %d: a text of several lines is not changed: change it by hand",
				n.Line,
			)
		}
		return n.Line, nil

	case yaml.MappingNode, yaml.SequenceNode:
		last := n.Line
		for _, c := range n.Content {
			l, err := lastLine(c)
			if err != nil {
				return 0, err
			}
			last = max(last, l)
		}
		return last, nil
	}
	return 0, fmt.Errorf(
		"line %d: it is not changed: change it by hand",
		n.Line,
	)
}

// entry is a parameter as a line, without what it is indented by.
func entry(name, value string) string {
	var dumped bytes.Buffer
	d, err := yaml.NewDumper(&dumped, yaml.WithIndent(2))
	if err == nil {
		m := mapping()
		add(m, name, stringNode(value))
		if err = d.Dump(m); err == nil {
			err = d.Close()
		}
	}
	if err != nil {
		panic(fmt.Sprintf("yaml: unexpected error: %v", err))
	}
	return dumped.String()
}
