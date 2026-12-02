// Package iso is the countries of ISO 3166-1 and the languages of ISO
// 639-1: what a configuration names places and languages by, and what each
// platform has its own names for.
//
// A country or a language is read from a text and written as one in a
// layout, as a time is:
//
//	c, err := iso.ParseCountry(iso.Alpha2, "it")
//	c == iso.Italy
//	c.Format(iso.Alpha3) == "ITA"
package iso

import (
	"fmt"
	"sort"
	"strings"
)

//go:generate sh -c "cd gen && go run . /usr/share/zoneinfo/iso3166.tab >../tables.go"

// Layout is a way a country or a language is written.
type Layout uint8

// The layouts.
const (
	// Alpha2 is the code of two letters: "IT" for a country, of ISO
	// 3166-1, and "it" for a language, of ISO 639-1. It is read in
	// whatever case.
	Alpha2 Layout = iota + 1

	// Alpha3 is the code of three letters: "ITA" for a country, of ISO
	// 3166-1, and "ita" for a language, of ISO 639-2. It is read in
	// whatever case.
	Alpha3

	// Numeric is the number of three digits a country has in ISO 3166-1:
	// "380". A language has none.
	Numeric

	// Name is the name in English, as the Unicode CLDR has it: "Italy",
	// "Italian". It is read in whatever case.
	Name
)

// String implements [fmt.Stringer].
func (l Layout) String() string {
	switch l {
	case Alpha2:
		return "alpha-2"
	case Alpha3:
		return "alpha-3"
	case Numeric:
		return "numeric"
	case Name:
		return "name"
	}
	return fmt.Sprintf("Layout(%d)", uint8(l))
}

// Country is a country of ISO 3166-1, as its code of two letters, in
// capitals. The zero value is no country.
//
// Every country is a constant of the package, by its English name:
// [Italy]. A value that is none of them is not a country, and is written
// as nothing.
type Country string

// ParseCountry reads a country written in a layout.
func ParseCountry(layout Layout, s string) (Country, error) {
	i, ok := find(countries[:], layout, s)
	if !ok {
		// The code people most often write for a country that has
		// another.
		if layout == Alpha2 && strings.EqualFold(s, "UK") {
			return "", fmt.Errorf(
				"iso: %q is not a country code of ISO 3166-1: the United Kingdom is GB",
				s,
			)
		}
		return "", fmt.Errorf(
			"iso: %q is not a country's %s of ISO 3166-1",
			s, layout,
		)
	}
	return Country(countries[i].alpha2), nil
}

// Format returns the country written in a layout. It is empty for what is
// not a country.
func (c Country) Format(layout Layout) string {
	i, ok := find(countries[:], Alpha2, string(c))
	if !ok {
		return ""
	}
	return countries[i].format(layout)
}

// String implements [fmt.Stringer]: the country's code of two letters.
func (c Country) String() string {
	return string(c)
}

// Countries returns every country, in the order of their codes.
func Countries() []Country {
	list := make([]Country, len(countries))
	for i, r := range countries {
		list[i] = Country(r.alpha2)
	}
	return list
}

// Language is a language of ISO 639-1, as its code of two letters, in
// small letters. The zero value is no language.
//
// Every language is a constant of the package, by its English name:
// [Italian]. A value that is none of them is not a language, and is
// written as nothing.
type Language string

// ParseLanguage reads a language written in a layout. No language is
// written in [Numeric].
func ParseLanguage(layout Layout, s string) (Language, error) {
	i, ok := find(languages[:], layout, s)
	if !ok || layout == Numeric {
		return "", fmt.Errorf(
			"iso: %q is not a language's %s of ISO 639",
			s, layout,
		)
	}
	return Language(languages[i].alpha2), nil
}

// Format returns the language written in a layout. It is empty for what is
// not a language, and in [Numeric].
func (l Language) Format(layout Layout) string {
	i, ok := find(languages[:], Alpha2, string(l))
	if !ok {
		return ""
	}
	return languages[i].format(layout)
}

// String implements [fmt.Stringer]: the language's code of two letters.
func (l Language) String() string {
	return string(l)
}

// Languages returns every language, in the order of their codes.
func Languages() []Language {
	list := make([]Language, len(languages))
	for i, r := range languages {
		list[i] = Language(r.alpha2)
	}
	return list
}

// record is a country or a language in every layout.
type record struct {
	alpha2  string
	alpha3  string
	numeric string
	name    string
}

func (r record) format(layout Layout) string {
	switch layout {
	case Alpha2:
		return r.alpha2
	case Alpha3:
		return r.alpha3
	case Numeric:
		return r.numeric
	case Name:
		return r.name
	}
	return ""
}

// find returns the place in a table of what s is in a layout. The table is
// in the order of its codes of two letters, which is how it is searched
// for one; any other layout is looked for record by record.
func find(table []record, layout Layout, s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	if layout == Alpha2 {
		i := sort.Search(len(table), func(i int) bool {
			return strings.ToLower(table[i].alpha2) >= strings.ToLower(s)
		})
		return i, i < len(table) && strings.EqualFold(table[i].alpha2, s)
	}
	for i, r := range table {
		if v := r.format(layout); v != "" && strings.EqualFold(v, s) {
			return i, true
		}
	}
	return 0, false
}
