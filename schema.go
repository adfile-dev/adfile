package adfile

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Type is the kind of value a [Schema] describes.
type Type uint8

// The types of a schema, each with the Go value that holds it in a [Block].
const (
	// TypeString is held as a string.
	TypeString Type = iota + 1

	// TypeBool is held as a bool.
	TypeBool

	// TypeInt is held as an int64.
	TypeInt

	// TypeDecimal is an exact decimal number, such as an amount of money,
	// held as a string in plain notation: "2.5".
	TypeDecimal

	// TypeList is held as a []any of the schema's Elem.
	TypeList

	// TypeObject is held as a map[string]any of the schema's Fields.
	TypeObject

	// TypeEnum is one of the schema's Variants, and held as that one is.
	TypeEnum

	// TypeAsset is an asset, held as a string: the asset's name in the
	// configuration, and its reference, as [AssetRef] gives it, where the
	// configuration is expanded for a platform.
	TypeAsset

	// TypeRef is an object of a section of shared objects, which the
	// schema's Ref names, held as a string: the object's name in the
	// configuration.
	TypeRef
)

// String returns the type's name as an error message prints it.
func (t Type) String() string {
	switch t {
	case TypeString:
		return "string"
	case TypeBool:
		return "bool"
	case TypeInt:
		return "int"
	case TypeDecimal:
		return "decimal"
	case TypeList:
		return "list"
	case TypeObject:
		return "object"
	case TypeEnum:
		return "enum"
	case TypeAsset:
		return "asset"
	case TypeRef:
		return "name"
	}
	return fmt.Sprintf("Type(%d)", uint8(t))
}

// Schema describes a value a platform accepts. A platform declares one per
// kind of object; the configuration is checked against it and rendered in
// its order, so nothing outside the platform's package knows its fields.
type Schema struct {
	Type        Type
	Description string

	// Value is an optional value of a string that is the only one it may
	// have: a constant. An enum of such strings is a value that is one of
	// a few words, and a field of an object that is such a string says
	// which of several things the object is.
	//
	// Zero means any string.
	Value string

	// Ref is the section a [TypeRef] names an object of
	// ([SharedSchema.Section]).
	Ref string

	// Elem describes the elements of a list.
	Elem *Schema

	// Fields describes the fields of an object, in the order they are
	// rendered.
	Fields []Field

	// Short is an optional name of the field of an object that a bare value
	// stands for, where the object has no other field: a headline is
	// written as its text, and as an object only to pin it. It is a matter
	// of how the configuration is written and read; an object is held as
	// an object whichever way it was written.
	Short string

	// Variants is the things a value of an enum may be, each a schema of
	// its own: a constant, an object, or anything else but another enum.
	Variants []Schema

	// Tag is an optional name of the field by which the variants of an
	// enum are told apart. Every variant is then an object that has the
	// field as a constant, and a value is the variant whose constant its
	// field has: an ad is the kind of ad its type says.
	//
	// Zero means that the variants are told apart by their shape: a
	// constant by its value, and anything else by its type, of which at
	// most one variant may then be. Objects are the exception: several
	// may be variants where each has a required field that no other has,
	// and a value is the one whose field it has, as a budget is
	// {amount: ...} or {shared: ...}. A bare value that is no variant
	// is the object variant whose Short it is.
	Tag string
}

// Field is a named field of an object.
type Field struct {
	Name string

	// Required says that an object is not whole without the field.
	Required bool

	// Immutable says that a platform does not change the field of an object it
	// has: another value takes another object.
	Immutable bool

	// Computed says that the field is the platform's to give, written in the
	// configuration for a person to read, such as the name of a place that is
	// targeted by its id. It is not compared and not sent.
	Computed bool

	// ReadOnly says that the platform lets the field be read and not set
	// by whoever speaks to it as adfile does, though a person may set
	// it there. It is compared, so that the plan says where the
	// configuration is not what the platform has, and it is never sent:
	// neither with an object that is created nor to one that is there.
	ReadOnly bool

	// Budget says that the field is the most its object spends, a text
	// as [ParseBudget] reads one: what an account's limit counts
	// ([Budgets]).
	Budget bool

	// Default is an optional value the field has in an object of the
	// configuration that does not write it, as the platform's docs have
	// the field of an object that was given none: false for a flag, an
	// empty list. Such a field is compared as any that is written, and
	// an apply sets it.
	//
	// Zero means the field is the platform's where it is not written:
	// it is not compared and not set.
	Default any

	Schema Schema
}

// PlatformSchema describes a platform's block in each kind of object.
type PlatformSchema struct {
	Account  Schema
	Campaign Schema
	Group    Schema
	Ad       Schema

	// Shared is the kinds of object the platform has that campaigns
	// share, in the order a plan has them. It is optional.
	//
	// Zero means the platform has none.
	Shared []SharedSchema
}

// Check reports the first enum of the schemas whose variants cannot be told
// apart. A platform's schema is checked once, where it is written, so that
// no configuration is ever read by one that is ambiguous.
func (p *PlatformSchema) Check() error {
	errs := []error{
		p.Account.check("account"),
		p.Campaign.check("campaign"),
		p.Group.check("group"),
		p.Ad.check("ad"),
	}
	for i := range p.Shared {
		errs = append(errs, p.Shared[i].Schema.check(p.Shared[i].Kind))
	}
	return errors.Join(errs...)
}

// Of returns the schema of a value: the schema itself, or, of an enum, the
// variant the value is. It returns nil for a value that is none of them.
func (s *Schema) Of(v any) *Schema {
	if s.Type != TypeEnum {
		return s
	}
	if s.Tag != "" {
		obj, _ := v.(map[string]any)
		tag, _ := obj[s.Tag].(string)
		return s.Tagged(tag)
	}
	// A constant by its value, anything else by its type.
	if str, ok := v.(string); ok {
		for i := range s.Variants {
			if s.Variants[i].Type == TypeString && s.Variants[i].Value == str {
				return &s.Variants[i]
			}
		}
	}
	// Of several objects, the one whose own field the value has.
	if obj, ok := v.(map[string]any); ok && s.objects() > 1 {
		for i := range s.Variants {
			key := s.keyField(i)
			if _, has := obj[key]; has && key != "" {
				return &s.Variants[i]
			}
		}
		return nil
	}
	for i := range s.Variants {
		variant := &s.Variants[i]
		if variant.Value == "" && shape(variant.Type) == shapeOf(v) {
			return variant
		}
	}
	return nil
}

// objects is how many of the variants of an enum are objects.
func (s *Schema) objects() (n int) {
	for i := range s.Variants {
		if s.Variants[i].Type == TypeObject {
			n++
		}
	}
	return n
}

// Keyed returns the variant of an enum without a Tag that is the object
// told from the others by a field of the name, or nil where none is.
func (s *Schema) Keyed(name string) *Schema {
	for i := range s.Variants {
		if key := s.keyField(i); key != "" && key == name {
			return &s.Variants[i]
		}
	}
	return nil
}

// keyField returns the name of the field by which an object that is a
// variant of an enum without a Tag is told from the other objects: its
// first required field that none of them has. It is empty for a variant
// that has none.
func (s *Schema) keyField(i int) string {
	variant := &s.Variants[i]
	if variant.Type != TypeObject {
		return ""
	}
	for _, f := range variant.Fields {
		if !f.Required {
			continue
		}
		own := true
		for j := range s.Variants {
			other := &s.Variants[j]
			if j != i && other.Type == TypeObject && other.field(f.Name) != nil {
				own = false
			}
		}
		if own {
			return f.Name
		}
	}
	return ""
}

// ShortOf returns the object variant of an enum that a bare value stands
// for: the one that has a Short, where no variant is of the value's own
// shape. It is nil where there is none.
func (s *Schema) ShortOf() *Schema {
	if s.Type != TypeEnum || s.Tag != "" {
		return nil
	}
	for i := range s.Variants {
		if s.Variants[i].Type == TypeObject && s.Variants[i].Short != "" {
			return &s.Variants[i]
		}
	}
	return nil
}

// Tagged returns the variant of an enum whose Tag has a value, or nil.
func (s *Schema) Tagged(tag string) *Schema {
	for i := range s.Variants {
		if f := s.Variants[i].field(s.Tag); f != nil && f.Schema.Value == tag && tag != "" {
			return &s.Variants[i]
		}
	}
	return nil
}

// Union returns an object that has the fields of every variant of an enum
// whose variants are objects, none of them required: what an object is that
// overrides another without saying again which of them it is.
func (s *Schema) Union() *Schema {
	union := Schema{
		Type:        TypeObject,
		Description: s.Description,
	}
	for _, variant := range s.Variants {
		for _, f := range variant.Fields {
			if union.field(f.Name) != nil {
				continue
			}
			f.Required = false
			if f.Name == s.Tag {
				f.Schema.Value = ""
			}
			union.Fields = append(union.Fields, f)
		}
	}
	return &union
}

// Names returns what a value of an enum may be, as an error lists it: the
// constants of its Tag, or its variants' own constants and types, an
// object that is told from the others by a field as that field in braces.
func (s *Schema) Names() string {
	var names []string
	for i := range s.Variants {
		variant := &s.Variants[i]
		switch f := variant.field(s.Tag); {
		case f != nil:
			names = append(names, f.Schema.Value)
		case variant.Value != "":
			names = append(names, variant.Value)
		case s.objects() > 1 && s.keyField(i) != "":
			names = append(names, "{"+s.keyField(i)+"}")
		default:
			names = append(names, variant.Type.String())
		}
	}
	return strings.Join(names, ", ")
}

// field returns the field of an object with a name, or nil.
func (s *Schema) field(name string) *Field {
	for i := range s.Fields {
		if s.Fields[i].Name == name {
			return &s.Fields[i]
		}
	}
	return nil
}

// shape is what variants of an enum without a Tag are told apart by, where
// they are not constants. A string and a decimal are both written as text.
func shape(t Type) string {
	if t == TypeDecimal || t == TypeAsset || t == TypeRef {
		return TypeString.String()
	}
	return t.String()
}

func shapeOf(v any) string {
	switch v.(type) {
	case string:
		return TypeString.String()
	case bool:
		return TypeBool.String()
	case int64:
		return TypeInt.String()
	case []any:
		return TypeList.String()
	case map[string]any:
		return TypeObject.String()
	}
	return ""
}

// check reports the first enum in the schema whose variants cannot be told
// apart, or that has none.
func (s *Schema) check(path string) error {
	switch s.Type {
	case TypeList:
		return s.Elem.check(path + "[]")
	case TypeObject:
		for i := range s.Fields {
			if err := s.Fields[i].Schema.check(join(path, s.Fields[i].Name)); err != nil {
				return err
			}
		}
	case TypeEnum:
		if len(s.Variants) == 0 {
			return fmt.Errorf(
				"%s: an enum without variants",
				path,
			)
		}
		seen := make(map[string]bool)
		for i := range s.Variants {
			variant := &s.Variants[i]
			var key string
			switch {
			case variant.Type == TypeEnum:
				return fmt.Errorf(
					"%s: an enum as a variant of an enum",
					path,
				)
			case s.Tag != "":
				f := variant.field(s.Tag)
				if variant.Type != TypeObject || f == nil || f.Schema.Type != TypeString || f.Schema.Value == "" {
					return fmt.Errorf(
						"%s: variant %d is not an object with the constant %s",
						path, i, s.Tag,
					)
				}
				key = "=" + f.Schema.Value
			case variant.Type == TypeString && variant.Value != "":
				key = "=" + variant.Value
			case variant.Type == TypeObject && s.objects() > 1:
				// One of several objects, by a field of its own.
				field := s.keyField(i)
				if field == "" {
					return fmt.Errorf(
						"%s: variant %d is an object as another is, and has"+
							" no required field of its own to be told by",
						path, i,
					)
				}
				key = "." + field
			default:
				key = shape(variant.Type)
			}
			if seen[key] {
				return fmt.Errorf(
					"%s: two variants are %s, and cannot be told apart",
					path, strings.TrimPrefix(key, "="),
				)
			}
			seen[key] = true
			if err := variant.check(path); err != nil {
				return err
			}
		}
	}
	return nil
}

// Validate reports the first way v departs from the schema: a value of
// another type or that is none of an enum's variants, a field the schema
// does not have, or a required field that is absent.
func (s *Schema) Validate(v any) error {
	return s.validate("", v)
}

func (s *Schema) validate(path string, v any) error {
	var ok bool
	switch s.Type {
	case TypeString:
		var str string
		str, ok = v.(string)
		if ok && s.Value != "" && str != s.Value {
			return fmt.Errorf(
				"%s: %q is not %q",
				path, str, s.Value,
			)
		}
	case TypeAsset, TypeRef:
		_, ok = v.(string)
	case TypeBool:
		_, ok = v.(bool)
	case TypeInt:
		_, ok = v.(int64)
	case TypeDecimal:
		var d string
		d, ok = v.(string)
		ok = ok && isDecimal(d)
	case TypeList:
		var list []any
		list, ok = v.([]any)
		for i, e := range list {
			// A list is compared and set whole, so nothing in one is
			// the platform's.
			if hasUnmanaged(e) {
				return fmt.Errorf(
					"%s[%d]: nothing in a list is left to the platform",
					path, i,
				)
			}
			err := s.Elem.validate(fmt.Sprintf("%s[%d]", path, i), e)
			if err != nil {
				return err
			}
		}
	case TypeObject:
		var obj map[string]any
		obj, ok = v.(map[string]any)
		if ok {
			return s.validateFields(path, obj)
		}
	case TypeEnum:
		if variant := s.Of(v); variant != nil {
			return variant.validate(path, v)
		}
		return s.none(path, v)
	}
	if !ok {
		return fmt.Errorf(
			"%s: %T is not a %s",
			path, v, s.Type,
		)
	}
	return nil
}

// none is the error of a value that is none of an enum's variants.
func (s *Schema) none(path string, v any) error {
	if s.Tag != "" {
		obj, isObject := v.(map[string]any)
		if !isObject {
			return fmt.Errorf(
				"%s: %T is not an object",
				path, v,
			)
		}
		tag, said := obj[s.Tag].(string)
		if !said {
			return fmt.Errorf(
				"%s: required: one of %s",
				join(path, s.Tag), s.Names(),
			)
		}
		return fmt.Errorf(
			"%s: %q is not one of %s",
			join(path, s.Tag), tag, s.Names(),
		)
	}
	if str, isString := v.(string); isString {
		return fmt.Errorf(
			"%s: %q is not one of %s",
			path, str, s.Names(),
		)
	}
	return fmt.Errorf(
		"%s: %T is not one of %s",
		path, v, s.Names(),
	)
}

func (s *Schema) validateFields(path string, obj map[string]any) error {
	for _, name := range slices.Sorted(maps.Keys(obj)) {
		if s.field(name) == nil {
			return fmt.Errorf(
				"%s: unknown field",
				join(path, name),
			)
		}
	}
	for _, f := range s.Fields {
		v, has := obj[f.Name]
		if !has {
			if f.Required {
				return fmt.Errorf(
					"%s: required",
					join(path, f.Name),
				)
			}
			continue
		}
		// A field left to the platform is written, and has no value to
		// be of a type.
		if isUnmanaged(v) {
			continue
		}
		if err := f.Schema.validate(join(path, f.Name), v); err != nil {
			return err
		}
	}
	return nil
}

// join extends a path with a field name.
func join(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

// isDecimal reports whether s is a decimal number in plain notation: digits,
// then optionally a point and more digits.
func isDecimal(s string) bool {
	digits, points := 0, 0
	for i, r := range s {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == '.' && points == 0 && i > 0 && i < len(s)-1:
			points++
		case r == '-' && i == 0:
		default:
			return false
		}
	}
	return digits > 0
}
