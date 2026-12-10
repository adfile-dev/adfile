package yaml

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

// JSONSchemaAt returns the schema of the value at a path in a
// configuration file, of the file's schema as [JSONSchema] returns it.
// A path is written as an error of [Decode] writes one, a dot before a
// field and brackets after a list, as
// campaigns.launch.google.keywords[0].match: a name of a campaign, a
// group or the like is any, and so is what is in the brackets, which
// may be nothing. An empty path is the file.
//
// The schema is one of its own: it has the $defs it refers to. Where
// the value is of several things, as a field that ads of several types
// have each their own way, it is any of them.
func JSONSchemaAt(root *jsonschema.Schema, path string) (*jsonschema.Schema, error) {
	steps, err := pathSteps(path)
	if err != nil {
		return nil, err
	}
	at := []*jsonschema.Schema{root}
	var walked string
	for _, step := range steps {
		var next []*jsonschema.Schema
		for _, s := range at {
			for _, found := range stepInto(root, s, step) {
				if !slices.Contains(next, found) {
					next = append(next, found)
				}
			}
		}
		here := walked + step.String()
		if walked != "" && !step.index {
			here = walked + "." + step.String()
		}
		if len(next) == 0 {
			return nil, noStep(root, at, walked, here, step)
		}
		at, walked = next, here
	}
	// The same thing found several ways is one thing.
	var (
		distinct []*jsonschema.Schema
		seen     []*jsonschema.Schema
	)
	for _, s := range at {
		s = deref(root, s)
		if slices.ContainsFunc(seen, func(other *jsonschema.Schema) bool {
			return same(s, other)
		}) {
			continue
		}
		seen = append(seen, s)
		distinct = append(distinct, s)
	}
	var out jsonschema.Schema
	if len(distinct) == 1 {
		out = *distinct[0]
	} else {
		for _, s := range distinct {
			// Each is written once in the schema it is returned in.
			branch := *s
			out.AnyOf = append(out.AnyOf, &branch)
		}
	}
	out.Schema = root.Schema
	out.Defs = nil
	for _, name := range refs(&out, nil) {
		if out.Defs == nil {
			out.Defs = make(map[string]*jsonschema.Schema)
		}
		out.Defs[name] = root.Defs[name]
	}
	return &out, nil
}

// pathStep is a step of a path: into a field by its name, or into the
// elements of a list.
type pathStep struct {
	name  string
	index bool
}

func (s pathStep) String() string {
	if s.index {
		return "[]"
	}
	return s.name
}

// pathSteps reads a path as its steps.
func pathSteps(path string) ([]pathStep, error) {
	var steps []pathStep
	if path == "" {
		return nil, nil
	}
	for part := range strings.SplitSeq(path, ".") {
		name, rest, _ := strings.Cut(part, "[")
		if name == "" {
			return nil, fmt.Errorf(
				"%q is no path: a name is missing, as in"+
					" campaigns.launch.google.keywords[0].match",
				path,
			)
		}
		steps = append(steps, pathStep{
			name: name,
		})
		for rest != "" {
			_, after, closed := strings.Cut(rest, "]")
			if !closed {
				return nil, fmt.Errorf(
					"%q is no path: a bracket is not closed",
					path,
				)
			}
			steps = append(steps, pathStep{
				index: true,
			})
			if after == "" {
				break
			}
			if !strings.HasPrefix(after, "[") {
				return nil, fmt.Errorf(
					"%q is no path: a dot is missing after a bracket",
					path,
				)
			}
			rest = after[1:]
		}
	}
	return steps, nil
}

// deref returns the schema a reference is to, and a schema that is none
// as it is.
func deref(root, s *jsonschema.Schema) *jsonschema.Schema {
	for s.Ref != "" {
		def := root.Defs[strings.TrimPrefix(s.Ref, "#/$defs/")]
		if def == nil {
			return s
		}
		s = def
	}
	return s
}

// stepInto returns what a step from a schema comes to: the field or the
// elements of each thing the value may be.
func stepInto(root, s *jsonschema.Schema, step pathStep) []*jsonschema.Schema {
	s = deref(root, s)
	var found []*jsonschema.Schema
	for _, branch := range slices.Concat(s.AnyOf, s.OneOf) {
		found = append(found, stepInto(root, branch, step)...)
	}
	switch {
	case step.index:
		if s.Items != nil {
			found = append(found, s.Items)
		}
	case s.Properties[step.name] != nil:
		found = append(found, s.Properties[step.name])
	case s.AdditionalProperties != nil && s.AdditionalProperties.Not == nil:
		// Things by their names: any name is one's.
		found = append(found, s.AdditionalProperties)
	}
	return found
}

// noStep is the error of a step that comes to nothing, which says what
// there is in its place.
func noStep(root *jsonschema.Schema, at []*jsonschema.Schema, walked, here string, step pathStep) error {
	if walked == "" {
		walked = "the file"
	}
	var names []string
	var collect func(s *jsonschema.Schema)
	collect = func(s *jsonschema.Schema) {
		s = deref(root, s)
		for _, branch := range slices.Concat(s.AnyOf, s.OneOf) {
			collect(branch)
		}
		for _, name := range slices.Sorted(maps.Keys(s.Properties)) {
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	list := false
	for _, s := range at {
		collect(s)
		list = list || deref(root, s).Items != nil
	}
	slices.Sort(names)
	switch {
	case step.index:
		return fmt.Errorf(
			"%s: %s is no list",
			here, walked,
		)
	case list:
		return fmt.Errorf(
			"%s: %s is a list: its elements are %s[]",
			here, walked, walked,
		)
	case len(names) == 0:
		return fmt.Errorf(
			"%s: %s has no fields",
			here, walked,
		)
	}
	return fmt.Errorf(
		"%s: no such field: %s has %s",
		here, walked, strings.Join(names, ", "),
	)
}

// refs returns the names of what a schema refers to under $defs, with
// those given, each once and in the order they are found.
func refs(s *jsonschema.Schema, names []string) []string {
	if s == nil {
		return names
	}
	if name, is := strings.CutPrefix(s.Ref, "#/$defs/"); is && !slices.Contains(names, name) {
		names = append(names, name)
	}
	for _, name := range slices.Sorted(maps.Keys(s.Properties)) {
		names = refs(s.Properties[name], names)
	}
	names = refs(s.AdditionalProperties, names)
	names = refs(s.Items, names)
	for _, branch := range slices.Concat(s.AnyOf, s.OneOf) {
		names = refs(branch, names)
	}
	return names
}
