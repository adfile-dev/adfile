package yaml

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"adfile.dev/adfile"
	"adfile.dev/adfile/iso"
	"go.yaml.in/yaml/v4"
)

// Decode reads a configuration [Encode] or a person wrote. It is strict: a
// section, a platform or a field that is not known, a value of another type
// than its schema says and a name given twice are errors, each with its
// line. It does not check what takes the whole configuration to check, such
// as a link to a group that does not exist: that is the configuration's
// Validate.
func Decode(r io.Reader, schemas map[string]adfile.PlatformSchema) (c adfile.Config, err error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return c, err
	}
	// A file of nothing but comments is an empty configuration, where the
	// parser has no document to give.
	if blank(data) {
		return c, nil
	}
	var doc yaml.Node
	if err := yaml.Load(data, &doc); err != nil {
		return c, err
	}
	root := &doc
	if root.Kind == yaml.DocumentNode && len(root.Content) == 1 {
		root = root.Content[0]
	}
	// An empty file is an empty configuration.
	if root.Kind == 0 || root.Tag == "!!null" {
		return c, nil
	}
	d := decoder{
		schemas: schemas,
	}
	err = d.mapping(root, "", func(section string, n *yaml.Node) error {
		switch section {
		case "name":
			name, err := d.string(n, section)
			if err == nil && name == "" {
				err = errorf(n, section, "it is empty")
			}
			c.Name = name
			return err
		case "defaults":
			return d.mapping(n, section, func(key string, n *yaml.Node) (err error) {
				switch key {
				case "geo":
					c.Defaults.Geo, err = d.countries(n, join(section, key))
				case "languages":
					c.Defaults.Languages, err = d.languages(n, join(section, key))
				case "utm":
					c.Defaults.UTM, err = d.utm(n, join(section, key))
				default:
					err = errorf(n, join(section, key), "unknown field")
				}
				return err
			})
		case "accounts":
			c.Accounts = make(map[string]adfile.Account)
			return d.mapping(n, section, func(name string, n *yaml.Node) error {
				var a adfile.Account
				path := join(section, name)
				err := d.mapping(n, path, func(key string, n *yaml.Node) (err error) {
					if key == "max_budget" {
						a.MaxBudget, err = d.budgets(n, join(path, key))
						return err
					}
					return d.block(&a.Platforms, key, n, path, false, func(s *adfile.PlatformSchema) *adfile.Schema {
						return &s.Account
					})
				})
				c.Accounts[name] = a
				return err
			})
		case "assets":
			c.Assets = make(map[string]adfile.Asset)
			return d.mapping(n, section, func(name string, n *yaml.Node) error {
				var a adfile.Asset
				path := join(section, name)
				err := d.mapping(n, path, func(key string, n *yaml.Node) (err error) {
					switch key {
					case "file":
						a.File, err = d.string(n, join(path, key))
					case "url":
						a.URL, err = d.string(n, join(path, key))
					default:
						err = errorf(n, join(path, key), "unknown field")
					}
					return err
				})
				c.Assets[name] = a
				return err
			})
		case "campaigns":
			c.Campaigns = make(map[string]adfile.Campaign)
			return d.mapping(n, section, func(name string, n *yaml.Node) error {
				campaign, err := d.campaign(n, join(section, name))
				c.Campaigns[name] = campaign
				return err
			})
		case "groups":
			c.Groups = make(map[string]adfile.Group)
			return d.mapping(n, section, func(name string, n *yaml.Node) error {
				var g adfile.Group
				path := join(section, name)
				err := d.mapping(n, path, func(key string, n *yaml.Node) (err error) {
					if key == "utm" {
						g.UTM, err = d.utm(n, join(path, key))
						return err
					}
					return d.block(&g.Platforms, key, n, path, false, func(s *adfile.PlatformSchema) *adfile.Schema {
						return &s.Group
					})
				})
				c.Groups[name] = g
				return err
			})
		case "ads":
			c.Ads = make(map[string]adfile.Ad)
			return d.mapping(n, section, func(name string, n *yaml.Node) error {
				var a adfile.Ad
				path := join(section, name)
				err := d.mapping(n, path, func(key string, n *yaml.Node) (err error) {
					switch key {
					case "url":
						a.URL, err = d.string(n, join(path, key))
						return err
					case "utm":
						a.UTM, err = d.utm(n, join(path, key))
						return err
					}
					return d.block(&a.Platforms, key, n, path, false, func(s *adfile.PlatformSchema) *adfile.Schema {
						return &s.Ad
					})
				})
				c.Ads[name] = a
				return err
			})
		}
		// A section of what campaigns share, which a platform has.
		if slices.Contains(sharedSections(schemas), section) {
			if c.Shared == nil {
				c.Shared = make(map[string]map[string]adfile.Shared)
			}
			c.Shared[section] = make(map[string]adfile.Shared)
			return d.mapping(n, section, func(name string, n *yaml.Node) error {
				var shared adfile.Shared
				path := join(section, name)
				err := d.mapping(n, path, func(key string, n *yaml.Node) error {
					if s, has := schemas[key]; has && s.SharedOf(section) == nil {
						return errorf(n, join(path, key), "the platform has no %s", section)
					}
					return d.block(&shared.Platforms, key, n, path, false, func(s *adfile.PlatformSchema) *adfile.Schema {
						return &s.SharedOf(section).Schema
					})
				})
				c.Shared[section][name] = shared
				return err
			})
		}
		return errorf(n, section, "unknown section")
	})
	return c, err
}

// DecodeName reads the name of the project from its configuration file
// and nothing else of it, so that a file that is wrong elsewhere still
// says which project it is of. A file that writes no name has "".
func DecodeName(r io.Reader) (string, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	if blank(data) {
		return "", nil
	}
	var doc yaml.Node
	if err := yaml.Load(data, &doc); err != nil {
		return "", err
	}
	root := &doc
	if root.Kind == yaml.DocumentNode && len(root.Content) == 1 {
		root = root.Content[0]
	}
	if root.Kind != yaml.MappingNode {
		return "", nil
	}
	key, value := field(root, "name")
	if key == nil {
		return "", nil
	}
	var d decoder
	return d.string(value, "name")
}

// blank reports whether data has no line but empty ones and comments.
func blank(data []byte) bool {
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			return false
		}
	}
	return true
}

type decoder struct {
	schemas map[string]adfile.PlatformSchema

	// lists is how many lists what is being read is in.
	lists int
}

func (d *decoder) campaign(n *yaml.Node, path string) (c adfile.Campaign, err error) {
	err = d.mapping(n, path, func(key string, n *yaml.Node) (err error) {
		switch key {
		case "geo":
			c.Geo, err = d.countries(n, join(path, key))
			return err
		case "languages":
			c.Languages, err = d.languages(n, join(path, key))
			return err
		case "utm":
			c.UTM, err = d.utm(n, join(path, key))
			return err
		case "groups":
			return d.sequence(n, join(path, key), func(i int, n *yaml.Node) error {
				var use adfile.GroupUse
				path := fmt.Sprintf("%s[%d]", join(path, key), i)
				err := d.mapping(n, path, func(key string, n *yaml.Node) (err error) {
					switch key {
					case "use":
						use.Use, err = d.string(n, join(path, key))
						return err
					case "ads":
						use.Ads, err = d.strings(n, join(path, key))
						return err
					case "with":
						path := join(path, key)
						return d.mapping(n, path, func(key string, n *yaml.Node) error {
							return d.block(&use.With, key, n, path, true, func(s *adfile.PlatformSchema) *adfile.Schema {
								return &s.Group
							})
						})
					}
					return errorf(n, join(path, key), "unknown field")
				})
				if err == nil && use.Use == "" {
					err = errorf(n, join(path, "use"), "required")
				}
				c.Groups = append(c.Groups, use)
				return err
			})
		}
		return d.block(&c.Platforms, key, n, path, false, func(s *adfile.PlatformSchema) *adfile.Schema {
			return &s.Campaign
		})
	})
	return c, err
}

// utm reads UTM parameters: names and their values.
func (d *decoder) utm(n *yaml.Node, path string) (utm adfile.UTM, err error) {
	utm = make(adfile.UTM)
	err = d.mapping(n, path, func(key string, n *yaml.Node) (err error) {
		utm[key], err = d.string(n, join(path, key))
		return err
	})
	return utm, err
}

// block reads a platform's block of an object into its blocks: key is the
// platform's name, and path the object's. A partial block overrides
// another, and need not have the fields that are required.
func (d *decoder) block(
	blocks *map[string]adfile.Block,
	key string,
	n *yaml.Node,
	path string,
	partial bool,
	kind func(*adfile.PlatformSchema) *adfile.Schema,
) error {
	s, has := d.schemas[key]
	if !has {
		return errorf(n, join(path, key), "unknown field or platform")
	}
	v, err := d.value(kind(&s), n, join(path, key), partial)
	if err != nil {
		return err
	}
	if *blocks == nil {
		*blocks = make(map[string]adfile.Block)
	}
	(*blocks)[key] = v.(adfile.Block)
	return nil
}

// value reads a node as its schema says. With partial, an object need not
// have its required fields, nor the objects in it; the elements of a list
// are whole all the same.
func (d *decoder) value(s *adfile.Schema, n *yaml.Node, path string, partial bool) (any, error) {
	if s.Type == adfile.TypeEnum {
		return d.enum(s, n, path, partial)
	}
	// A bare value where an object goes is the object's short field.
	if s.Type == adfile.TypeObject && s.Short != "" && n.Kind == yaml.ScalarNode {
		for i := range s.Fields {
			f := &s.Fields[i]
			if f.Name != s.Short {
				continue
			}
			v, err := d.value(&f.Schema, n, path, false)
			if err != nil {
				return nil, err
			}
			return adfile.Block{
				s.Short: v,
			}, nil
		}
	}
	switch s.Type {
	case adfile.TypeString:
		v, err := d.string(n, path)
		if err == nil && s.Value != "" && v != s.Value {
			err = errorf(n, path, "%q is not %q", v, s.Value)
		}
		return v, err
	case adfile.TypeAsset, adfile.TypeRef:
		return d.string(n, path)
	case adfile.TypeBool:
		if n.Kind == yaml.ScalarNode && n.Tag == "!!bool" {
			if v, err := strconv.ParseBool(n.Value); err == nil {
				return v, nil
			}
		}
		return nil, errorf(n, path, "want true or false")
	case adfile.TypeInt:
		if n.Kind == yaml.ScalarNode {
			if v, err := strconv.ParseInt(n.Value, 10, 64); err == nil {
				return v, nil
			}
		}
		return nil, errorf(n, path, "want a whole number")
	case adfile.TypeDecimal:
		// The digits as written are the number: 2.50 is not read as a
		// float on the way.
		if n.Kind == yaml.ScalarNode {
			if err := s.Validate(n.Value); err == nil {
				return n.Value, nil
			}
		}
		return nil, errorf(n, path, "want a number, as 2.5")
	case adfile.TypeList:
		list := []any{}
		d.lists++
		defer func() { d.lists-- }()
		err := d.sequence(n, path, func(i int, n *yaml.Node) error {
			v, err := d.value(s.Elem, n, fmt.Sprintf("%s[%d]", path, i), false)
			list = append(list, v)
			return err
		})
		return list, err
	case adfile.TypeObject:
		return d.object(s, n, path, partial, "")
	}
	panic(fmt.Sprintf("yaml: unexpected schema type: %s", s.Type))
}

// object reads an object. What it is of, where it is a variant of an enum,
// is said of a field it does not have: " of a type \"image\"".
func (d *decoder) object(s *adfile.Schema, n *yaml.Node, path string, partial bool, of string) (any, error) {
	obj := adfile.Block{}
	err := d.mapping(n, path, func(key string, n *yaml.Node) error {
		for i := range s.Fields {
			f := &s.Fields[i]
			if f.Name != key {
				continue
			}
			// A field written null is not set, as one that is not
			// written: in a part of an object it is kept, to unset what
			// the part is laid over. A key with nothing after it is no
			// null, and is read as the value it lacks.
			if n.Kind == yaml.ScalarNode && n.Tag == "!!null" && n.Value != "" {
				if partial {
					obj[key] = nil
				}
				return nil
			}
			// A field left to the platform is the tag alone, and is of
			// nothing in a list, which is compared and set whole.
			if n.Tag == adfile.UnmanagedTag {
				if n.Kind != yaml.ScalarNode || n.Value != "" {
					return errorf(n, join(path, key), "%s has no value after it", adfile.UnmanagedTag)
				}
				if d.lists > 0 {
					return errorf(n, join(path, key), "nothing in a list is left to the platform")
				}
				obj[key] = adfile.Unmanaged{}
				return nil
			}
			v, err := d.value(&f.Schema, n, join(path, key), partial)
			obj[key] = v
			return err
		}
		return errorf(n, join(path, key), "unknown field%s", of)
	})
	if err != nil {
		return nil, err
	}
	for _, f := range s.Fields {
		if _, has := obj[f.Name]; f.Required && !has && !partial {
			return nil, errorf(n, join(path, f.Name), "required")
		}
	}
	return obj, nil
}

// enum reads a value that is one of an enum's variants. Where the variants
// have a tag, the value is an object, and the variant is the one whose tag
// the object has, wherever among its fields it is written. Where they have
// none, a word is the constant it is, and anything else the variant of its
// shape: text, a list or an object.
func (d *decoder) enum(s *adfile.Schema, n *yaml.Node, path string, partial bool) (any, error) {
	if s.Tag != "" {
		if n.Kind != yaml.MappingNode {
			return nil, errorf(n, path, "want fields, as \"name: value\"")
		}
		var tag *yaml.Node
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == s.Tag && n.Content[i+1].Kind == yaml.ScalarNode {
				tag = n.Content[i+1]
			}
		}
		switch {
		case tag == nil && partial:
			// An object that overrides another need not say again what
			// it is, and may have a field of any of them.
			return d.object(s.Union(), n, path, true, "")
		case tag == nil:
			return nil, errorf(n, join(path, s.Tag), "required: one of %s", s.Names())
		}
		variant := s.Tagged(tag.Value)
		if variant == nil {
			return nil, errorf(tag, join(path, s.Tag), "%q is not one of %s", tag.Value, s.Names())
		}
		return d.object(variant, n, path, partial, fmt.Sprintf(" of a %s %q", s.Tag, tag.Value))
	}
	// A constant first, as a word may also be read as text.
	if n.Kind == yaml.ScalarNode {
		for i := range s.Variants {
			if v := &s.Variants[i]; v.Type == adfile.TypeString && v.Value != "" && v.Value == n.Value {
				return n.Value, nil
			}
		}
	}
	// An object with the field that only one variant has is that one,
	// and what is wrong with it is said of it.
	if n.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(n.Content); i += 2 {
			if variant := s.Keyed(n.Content[i].Value); variant != nil {
				return d.value(variant, n, path, partial)
			}
		}
	}
	for i := range s.Variants {
		variant := &s.Variants[i]
		var fits bool
		switch variant.Type {
		case adfile.TypeList:
			fits = n.Kind == yaml.SequenceNode
		case adfile.TypeObject:
			fits = n.Kind == yaml.MappingNode || (variant.Short != "" && n.Kind == yaml.ScalarNode)
		default:
			fits = n.Kind == yaml.ScalarNode && variant.Value == ""
		}
		if !fits {
			continue
		}
		if v, err := d.value(variant, n, path, partial); err == nil {
			return v, nil
		}
	}
	if n.Kind == yaml.ScalarNode {
		return nil, errorf(n, path, "%q is not one of %s", n.Value, s.Names())
	}
	return nil, errorf(n, path, "is not one of %s", s.Names())
}

// string reads a scalar as text, whatever YAML would take it for: a keyword
// written 2024 is the text "2024".
func (d *decoder) string(n *yaml.Node, path string) (string, error) {
	if n.Kind != yaml.ScalarNode || n.Tag == "!!null" {
		return "", errorf(n, path, "want text")
	}
	return n.Value, nil
}

// countries reads a list of countries, each by its two letters of ISO
// 3166-1, in whatever case.
func (d *decoder) countries(n *yaml.Node, path string) (list []iso.Country, err error) {
	list = []iso.Country{}
	err = d.sequence(n, path, func(i int, n *yaml.Node) error {
		path := fmt.Sprintf("%s[%d]", path, i)
		s, err := d.string(n, path)
		if err != nil {
			return err
		}
		c, err := iso.ParseCountry(iso.Alpha2, s)
		if err != nil {
			return errorf(n, path, "%s", strings.TrimPrefix(err.Error(), "iso: "))
		}
		list = append(list, c)
		return nil
	})
	return list, err
}

// languages reads a list of languages, each by its two letters of ISO
// 639-1, in whatever case.
func (d *decoder) languages(n *yaml.Node, path string) (list []iso.Language, err error) {
	list = []iso.Language{}
	err = d.sequence(n, path, func(i int, n *yaml.Node) error {
		path := fmt.Sprintf("%s[%d]", path, i)
		s, err := d.string(n, path)
		if err != nil {
			return err
		}
		l, err := iso.ParseLanguage(iso.Alpha2, s)
		if err != nil {
			return errorf(n, path, "%s", strings.TrimPrefix(err.Error(), "iso: "))
		}
		list = append(list, l)
		return nil
	})
	return list, err
}

func (d *decoder) strings(n *yaml.Node, path string) (list []string, err error) {
	// A list that is written is one, also when nothing is in it.
	list = []string{}
	err = d.sequence(n, path, func(i int, n *yaml.Node) error {
		s, err := d.string(n, fmt.Sprintf("%s[%d]", path, i))
		list = append(list, s)
		return err
	})
	return list, err
}

// budgets reads the limits of an account: one budget, or a list of
// them, each of a period of its own.
func (d *decoder) budgets(n *yaml.Node, path string) (list []adfile.Budget, err error) {
	one := func(n *yaml.Node, path string) error {
		s, err := d.string(n, path)
		if err != nil {
			return err
		}
		b, err := adfile.ParseBudget(s)
		if err != nil {
			return errorf(n, path, "%v", err)
		}
		for _, other := range list {
			if other.Period == b.Period {
				return errorf(n, path, "a second limit for a %s", b.Period)
			}
		}
		list = append(list, b)
		return nil
	}
	if n.Kind != yaml.SequenceNode {
		return list, one(n, path)
	}
	err = d.sequence(n, path, func(i int, n *yaml.Node) error {
		return one(n, fmt.Sprintf("%s[%d]", path, i))
	})
	if err == nil && len(list) == 0 {
		err = errorf(n, path, "want a budget, as 300/day")
	}
	return list, err
}

// mapping calls fn for each key of a mapping and its value, and refuses a
// key given twice.
func (d *decoder) mapping(n *yaml.Node, path string, fn func(key string, n *yaml.Node) error) error {
	if n.Kind != yaml.MappingNode {
		return errorf(n, path, "want fields, as \"name: value\"")
	}
	seen := make(map[string]bool)
	for i := 0; i+1 < len(n.Content); i += 2 {
		key, v := n.Content[i], n.Content[i+1]
		if key.Kind != yaml.ScalarNode {
			return errorf(key, path, "want a name")
		}
		if seen[key.Value] {
			return errorf(key, join(path, key.Value), "given twice")
		}
		seen[key.Value] = true
		if err := fn(key.Value, v); err != nil {
			return err
		}
	}
	return nil
}

// sequence calls fn for each element of a list.
func (d *decoder) sequence(n *yaml.Node, path string, fn func(i int, n *yaml.Node) error) error {
	if n.Kind != yaml.SequenceNode {
		return errorf(n, path, "want a list")
	}
	for i, e := range n.Content {
		if err := fn(i, e); err != nil {
			return err
		}
	}
	return nil
}

// errorf is an error at a node: its line, the path of what is there and
// what is wrong with it.
func errorf(n *yaml.Node, path, format string, args ...any) error {
	return fmt.Errorf(
		"line %d: %s: %s",
		n.Line, path, fmt.Sprintf(format, args...),
	)
}

// join extends a path with a field name.
func join(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}
