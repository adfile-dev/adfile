package yaml

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"adfile.dev/adfile"
	"github.com/google/jsonschema-go/jsonschema"
)

// The keywords a field has that JSON Schema has no word for. A field
// that is read-only or computed is readOnly as well, which it has.
const (
	// keywordImmutable is of a field the platform does not change once
	// the object is made.
	keywordImmutable = "x-immutable"

	// keywordComputed is of a field that is the platform's to give, and
	// is neither compared nor sent.
	keywordComputed = "x-computed"

	// keywordAsset is of a text that names an asset of the
	// configuration.
	keywordAsset = "x-asset"

	// keywordRef is of a text that names an object of a section of the
	// configuration, and is the section's name.
	keywordRef = "x-ref"
)

// JSONSchema returns the JSON Schema, of the 2020-12 draft, of a
// configuration file as [Decode] reads one with the platforms' schemas:
// what is the same on every platform, which is written here, and around
// it each platform's blocks, made of its schema. A platform's blocks
// are under $defs, as "google.campaign".
//
// It is stricter than Decode in one thing: Decode reads any scalar as a
// text where a text goes, as 2024, and the schema has it a string. And
// it has no word for a field left to the platform
// ([adfile.UnmanagedTag]), which is a tag of YAML's: its description
// says so.
func JSONSchema(schemas map[string]adfile.PlatformSchema) *jsonschema.Schema {
	b := builder{
		platforms: slices.Sorted(maps.Keys(schemas)),
		defs:      make(map[string]*jsonschema.Schema),
	}
	kinds := []struct {
		name string
		of   func(*adfile.PlatformSchema) *adfile.Schema
	}{
		{
			name: "account",
			of: func(s *adfile.PlatformSchema) *adfile.Schema {
				return &s.Account
			},
		},
		{
			name: "campaign",
			of: func(s *adfile.PlatformSchema) *adfile.Schema {
				return &s.Campaign
			},
		},
		{
			name: "group",
			of: func(s *adfile.PlatformSchema) *adfile.Schema {
				return &s.Group
			},
		},
		{
			name: "ad",
			of: func(s *adfile.PlatformSchema) *adfile.Schema {
				return &s.Ad
			},
		},
	}
	for _, platform := range b.platforms {
		s := schemas[platform]
		for _, kind := range kinds {
			b.defs[platform+"."+kind.name] = convert(kind.of(&s), false)
		}
		// A group that overrides another need not have what is
		// required. Where nothing is, it is the group's own schema.
		for i := range s.Shared {
			shared := &s.Shared[i]
			b.defs[platform+"."+shared.Kind] = convert(&shared.Schema, false)
		}
		whole := b.defs[platform+".group"]
		partial := convert(&s.Group, true)
		if !same(whole, partial) {
			b.defs[platform+".group.partial"] = partial
		}
	}

	utm := object()
	for _, name := range adfile.UTMNames() {
		property(utm, name, text("The value of utm_"+name+"."))
	}
	utm.Description = "UTM parameters added to the URL of each ad, over" +
		" those of what the object is in: the defaults, then the" +
		" campaign's, the group's and the ad's. An empty value takes a" +
		" parameter out. ${platform}, ${campaign}, ${group} and ${ad}" +
		" are filled in; other braces, as {keyword}, are left for the" +
		" platform."
	geo := &jsonschema.Schema{
		Type: "array",
		Description: "Countries to target, each by its two letters of" +
			" ISO 3166-1. A campaign's replace the defaults' whole, and" +
			" an empty list is none: what the account has is taken away.",
		Items: &jsonschema.Schema{
			Type:    "string",
			Pattern: "^[A-Za-z]{2}$",
		},
	}
	languages := &jsonschema.Schema{
		Type: "array",
		Description: "Languages to target, each by its two letters of" +
			" ISO 639-1. A campaign's replace the defaults' whole, and" +
			" an empty list is none: what the account has is taken away.",
		Items: &jsonschema.Schema{
			Type:    "string",
			Pattern: "^[A-Za-z]{2}$",
		},
	}

	defaults := object()
	defaults.Description = "What every campaign has unless it says" +
		" otherwise."
	// What several objects have is written once, beside the blocks.
	b.defs["geo"] = geo
	b.defs["languages"] = languages
	b.defs["utm"] = utm
	property(defaults, "geo", ref("geo"))
	property(defaults, "languages", ref("languages"))
	property(defaults, "utm", ref("utm"))

	account := object()
	account.Description = "Where a platform's campaigns are. It holds" +
		" no secret."
	// A limit is a budget as [adfile.ParseBudget] reads one.
	limit := func() *jsonschema.Schema {
		return &jsonschema.Schema{
			Type:    "string",
			Pattern: `^[0-9]+(\.[0-9]{1,6})?/\S+$`,
		}
	}
	limits := &jsonschema.Schema{
		Type:     "array",
		Items:    limit(),
		MinItems: new(1),
	}
	property(account, "max_budget", &jsonschema.Schema{
		Description: "The most the project's campaigns in the account" +
			" may be given to spend, as the sum of the budgets written" +
			" for them, in the account's currency: 300/day, or a list" +
			" with one limit for each period, as 300/day and" +
			" 5000/lifetime. An apply that would leave the budgets over" +
			" it changes nothing. It is a person's decision: ask before" +
			" changing it.",
		AnyOf: []*jsonschema.Schema{limit(), limits},
	})
	b.blocks(account, "account")

	asset := object()
	asset.Description = "A file that ads are made with: an image."
	property(asset, "file", text("The file's path from the directory of"+
		" adfile.yaml."))
	property(asset, "url", text("An address the same file is served at, for"+
		" a platform that takes an image from an address and no upload."))
	asset.Required = []string{"file"}

	use := object()
	use.Description = "A group of the campaign."
	property(use, "use", text("The name of the group, under groups."))
	property(use, "ads", &jsonschema.Schema{
		Type: "array",
		Description: "The names of the ads, under ads, that the group" +
			" has in this campaign.",
		Items: &jsonschema.Schema{
			Type: "string",
		},
	})
	with := object()
	with.Description = "What the group has otherwise in this campaign:" +
		" per platform, the fields to change, merged over the group's."
	for _, platform := range b.platforms {
		name := platform + ".group"
		if b.defs[name+".partial"] != nil {
			name += ".partial"
		}
		property(with, platform, ref(name))
	}
	property(use, "with", with)
	use.Required = []string{"use"}

	campaign := object()
	campaign.Description = "A campaign, on each platform it has a block" +
		" of."
	property(campaign, "geo", ref("geo"))
	property(campaign, "languages", ref("languages"))
	property(campaign, "utm", ref("utm"))
	property(campaign, "groups", &jsonschema.Schema{
		Type:        "array",
		Description: "The groups the campaign uses, each with its ads.",
		Items:       use,
	})
	b.blocks(campaign, "campaign")

	group := object()
	group.Description = "A group: a template of an ad group, which" +
		" every campaign that uses it has one of."
	property(group, "utm", ref("utm"))
	b.blocks(group, "group")

	ad := object()
	ad.Description = "An ad: a template, which every group it is" +
		" attached to has one of."
	property(ad, "url", text("The page the ad leads to."))
	property(ad, "utm", ref("utm"))
	b.blocks(ad, "ad")

	root := object()
	root.Schema = "https://json-schema.org/draft/2020-12/schema"
	root.Title = "adfile configuration"
	root.Description = "A file of an adfile project: adfile.yaml, or a" +
		" .yaml file of adfile.d beside it, which are read as one. A" +
		" name is defined in one file only. A field that is not" +
		" written is its default, where it has one, and is otherwise" +
		" not set: every field is compared, and what the account has" +
		" of one that is not set is taken away. In a link's with, null" +
		" unsets what the group has. A field of a platform's block," +
		" or of an object in one, may be written " + adfile.UnmanagedTag +
		" in place of its value, a YAML tag with nothing after it," +
		" which this schema has no word for: the field is then left" +
		" to the platform, neither compared nor set, and a required" +
		" one is written so. Nothing in a list is."
	name := text("The project's name. It is required in adfile.yaml and" +
		" is written in no other file.")
	name.MinLength = new(1)
	property(root, "name", name)
	property(root, "defaults", defaults)
	property(root, "accounts", named(account, "The accounts, by name."))
	property(root, "assets", named(asset, "The assets, by name."))
	// What campaigns share, of the platforms that have such a thing.
	for _, section := range sharedSections(schemas) {
		shared := object()
		for _, platform := range b.platforms {
			if s := schemas[platform]; s.SharedOf(section) != nil {
				property(shared, platform, ref(platform+"."+s.SharedOf(section).Kind))
			}
		}
		shared.Description = "An object of an account that campaigns" +
			" name and several may have at once."
		property(root, section, named(shared, "The "+
			strings.ReplaceAll(section, "_", " ")+" that campaigns share, by name."))
	}
	property(root, "campaigns", named(campaign, "The campaigns, by name."))
	property(root, "groups", named(group, "The groups, by name."))
	property(root, "ads", named(ad, "The ads, by name."))
	root.Defs = b.defs
	return root
}

// builder makes the schema of a file for some platforms.
type builder struct {
	// platforms are the platforms' names, in their order.
	platforms []string

	// defs are the platforms' blocks, each by the platform's name and
	// the kind of object it is a block of.
	defs map[string]*jsonschema.Schema
}

// blocks adds to an object each platform's block of a kind.
func (b *builder) blocks(obj *jsonschema.Schema, kind string) {
	for _, platform := range b.platforms {
		property(obj, platform, ref(platform+"."+kind))
	}
}

// convert returns the JSON Schema of a value a platform's schema
// describes. With partial, an object need not have its required fields,
// nor the objects in it; the elements of a list are whole all the same.
func convert(s *adfile.Schema, partial bool) *jsonschema.Schema {
	var js *jsonschema.Schema
	switch s.Type {
	case adfile.TypeString:
		js = &jsonschema.Schema{
			Type: "string",
		}
		if s.Value != "" {
			js = &jsonschema.Schema{
				Const: constant(s.Value),
			}
		}
	case adfile.TypeAsset:
		js = &jsonschema.Schema{
			Type: "string",
			Extra: map[string]any{
				keywordAsset: true,
			},
		}
	case adfile.TypeRef:
		js = &jsonschema.Schema{
			Type: "string",
			Extra: map[string]any{
				keywordRef: s.Ref,
			},
		}
	case adfile.TypeBool:
		js = &jsonschema.Schema{
			Type: "boolean",
		}
	case adfile.TypeInt:
		js = &jsonschema.Schema{
			Type: "integer",
		}
	case adfile.TypeDecimal:
		js = &jsonschema.Schema{
			Type: "number",
		}
	case adfile.TypeList:
		js = &jsonschema.Schema{
			Type:  "array",
			Items: convert(s.Elem, false),
		}
	case adfile.TypeObject:
		js = convertObject(s, partial)
	case adfile.TypeEnum:
		js = convertEnum(s, partial)
	default:
		panic("yaml: unexpected schema type: " + s.Type.String())
	}
	js.Description = s.Description
	return js
}

// convertObject returns the JSON Schema of an object: its fields, or,
// where a bare value stands for it, either that or its fields.
func convertObject(s *adfile.Schema, partial bool) *jsonschema.Schema {
	obj := object()
	var short *jsonschema.Schema
	for i := range s.Fields {
		f := &s.Fields[i]
		js := convert(&f.Schema, partial)
		if f.ReadOnly || f.Computed {
			js.ReadOnly = true
		}
		if f.Immutable {
			extra(js, keywordImmutable)
		}
		if f.Computed {
			extra(js, keywordComputed)
		}
		// What the field is where it is not written. An override
		// writes what differs, and leaves the rest as the group's.
		if f.Default != nil && !partial {
			js.Default, _ = json.Marshal(f.Default)
		}
		// An override may write a field null, which leaves it not set.
		switch {
		case !partial:
		case js.Type != "" && js.Type != "object":
			js.Types = []string{js.Type, "null"}
			js.Type = ""
		default:
			js = &jsonschema.Schema{
				Description: js.Description,
				AnyOf: []*jsonschema.Schema{
					js,
					{Type: "null"},
				},
			}
		}
		property(obj, f.Name, js)
		if f.Required && !partial {
			obj.Required = append(obj.Required, f.Name)
		}
		if f.Name == s.Short {
			short = convert(&f.Schema, false)
		}
	}
	if short == nil {
		return obj
	}
	return &jsonschema.Schema{
		AnyOf: []*jsonschema.Schema{
			short,
			obj,
		},
	}
}

// convertEnum returns the JSON Schema of a value that is one of
// several: a few words, objects that a field tells apart, or values of
// several types.
func convertEnum(s *adfile.Schema, partial bool) *jsonschema.Schema {
	if s.Tag != "" {
		// An object that overrides another need not say again what it
		// is, and may have a field of any of them.
		if partial {
			return convertObject(s.Union(), true)
		}
		js := &jsonschema.Schema{}
		for i := range s.Variants {
			js.OneOf = append(js.OneOf, convert(&s.Variants[i], false))
		}
		return js
	}
	words := &jsonschema.Schema{
		Type: "string",
	}
	var others []*jsonschema.Schema
	for i := range s.Variants {
		variant := &s.Variants[i]
		if variant.Type == adfile.TypeString && variant.Value != "" {
			words.Enum = append(words.Enum, variant.Value)
			continue
		}
		others = append(others, convert(variant, partial))
	}
	switch {
	case len(others) == 0:
		return words
	case len(words.Enum) == 0 && len(others) == 1:
		return others[0]
	case len(words.Enum) == 0:
		return &jsonschema.Schema{
			AnyOf: others,
		}
	}
	return &jsonschema.Schema{
		AnyOf: append([]*jsonschema.Schema{words}, others...),
	}
}

// object returns an object that has no field but those added to it.
func object() *jsonschema.Schema {
	return &jsonschema.Schema{
		Type:       "object",
		Properties: make(map[string]*jsonschema.Schema),
		AdditionalProperties: &jsonschema.Schema{
			Not: &jsonschema.Schema{},
		},
	}
}

// property adds a field to an object, after those it has.
func property(obj *jsonschema.Schema, name string, s *jsonschema.Schema) {
	obj.Properties[name] = s
	obj.PropertyOrder = append(obj.PropertyOrder, name)
}

// named returns an object of things by their names.
func named(of *jsonschema.Schema, description string) *jsonschema.Schema {
	return &jsonschema.Schema{
		Type:                 "object",
		Description:          description,
		AdditionalProperties: of,
	}
}

// text returns a string with a description.
func text(description string) *jsonschema.Schema {
	return &jsonschema.Schema{
		Type:        "string",
		Description: description,
	}
}

// ref returns a reference to what is under $defs by a name.
func ref(name string) *jsonschema.Schema {
	return &jsonschema.Schema{
		Ref: "#/$defs/" + name,
	}
}

// constant returns the one value a string may have.
func constant(value string) *any {
	v := any(value)
	return &v
}

// extra sets a keyword JSON Schema does not have.
func extra(s *jsonschema.Schema, keyword string) {
	if s.Extra == nil {
		s.Extra = make(map[string]any)
	}
	s.Extra[keyword] = true
}

// same reports whether two schemas are written the same.
func same(a, b *jsonschema.Schema) bool {
	x, errA := json.Marshal(a)
	y, errB := json.Marshal(b)
	return errA == nil && errB == nil && string(x) == string(y)
}
