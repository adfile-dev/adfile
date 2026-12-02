package iso_test

import (
	"testing"

	"adfile.dev/adfile/iso"
)

func TestParseCountry(t *testing.T) {
	for _, test := range []struct {
		name   string
		layout iso.Layout
		s      string

		exp    iso.Country
		expErr string
	}{
		{
			name:   "two letters",
			layout: iso.Alpha2,
			s:      "IT",
			exp:    iso.Italy,
		},
		{
			name:   "two letters in small",
			layout: iso.Alpha2,
			s:      "gb",
			exp:    iso.UnitedKingdom,
		},
		{
			name:   "the first of the table",
			layout: iso.Alpha2,
			s:      "AD",
			exp:    iso.Andorra,
		},
		{
			name:   "the last of the table",
			layout: iso.Alpha2,
			s:      "ZW",
			exp:    iso.Zimbabwe,
		},
		{
			name:   "three letters",
			layout: iso.Alpha3,
			s:      "usa",
			exp:    iso.UnitedStates,
		},
		{
			name:   "a number",
			layout: iso.Numeric,
			s:      "380",
			exp:    iso.Italy,
		},
		{
			name:   "a name",
			layout: iso.Name,
			s:      "norway",
			exp:    iso.Norway,
		},
		{
			name:   "three letters where two are read",
			layout: iso.Alpha2,
			s:      "ITA",
			expErr: `iso: "ITA" is not a country's alpha-2 of ISO 3166-1`,
		},
		{
			name:   "a code no country has",
			layout: iso.Alpha2,
			s:      "XX",
			expErr: `iso: "XX" is not a country's alpha-2 of ISO 3166-1`,
		},
		{
			name:   "the code the United Kingdom does not have",
			layout: iso.Alpha2,
			s:      "UK",
			expErr: `iso: "UK" is not a country code of ISO 3166-1: the United Kingdom is GB`,
		},
		{
			name:   "nothing",
			layout: iso.Alpha2,
			expErr: `iso: "" is not a country's alpha-2 of ISO 3166-1`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			act, err := iso.ParseCountry(test.layout, test.s)
			var actErr string
			if err != nil {
				actErr = err.Error()
			}
			if actErr != test.expErr {
				t.Fatalf("error: %q; want %q", actErr, test.expErr)
			}
			if act != test.exp {
				t.Errorf("country: %q; want %q", act, test.exp)
			}
		})
	}
}

func TestParseLanguage(t *testing.T) {
	for _, test := range []struct {
		name   string
		layout iso.Layout
		s      string

		exp    iso.Language
		expErr string
	}{
		{
			name:   "two letters",
			layout: iso.Alpha2,
			s:      "en",
			exp:    iso.English,
		},
		{
			name:   "two letters in capitals",
			layout: iso.Alpha2,
			s:      "DE",
			exp:    iso.German,
		},
		{
			name:   "three letters",
			layout: iso.Alpha3,
			s:      "ita",
			exp:    iso.Italian,
		},
		{
			name:   "a name",
			layout: iso.Name,
			s:      "Norwegian",
			exp:    iso.Norwegian,
		},
		{
			name:   "a code that was taken back",
			layout: iso.Alpha2,
			s:      "iw",
			expErr: `iso: "iw" is not a language's alpha-2 of ISO 639`,
		},
		{
			name:   "a number, which no language has",
			layout: iso.Numeric,
			s:      "380",
			expErr: `iso: "380" is not a language's numeric of ISO 639`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			act, err := iso.ParseLanguage(test.layout, test.s)
			var actErr string
			if err != nil {
				actErr = err.Error()
			}
			if actErr != test.expErr {
				t.Fatalf("error: %q; want %q", actErr, test.expErr)
			}
			if act != test.exp {
				t.Errorf("language: %q; want %q", act, test.exp)
			}
		})
	}
}

func TestFormat(t *testing.T) {
	for layout, exp := range map[iso.Layout]string{
		iso.Alpha2:  "IT",
		iso.Alpha3:  "ITA",
		iso.Numeric: "380",
		iso.Name:    "Italy",
	} {
		if act := iso.Italy.Format(layout); act != exp {
			t.Errorf("Italy in %s: %q; want %q", layout, act, exp)
		}
	}
	for layout, exp := range map[iso.Layout]string{
		iso.Alpha2:  "it",
		iso.Alpha3:  "ita",
		iso.Numeric: "",
		iso.Name:    "Italian",
	} {
		if act := iso.Italian.Format(layout); act != exp {
			t.Errorf("Italian in %s: %q; want %q", layout, act, exp)
		}
	}
	if act := iso.Country("XX").Format(iso.Alpha2); act != "" {
		t.Errorf("what is no country: %q; want nothing", act)
	}
}

// TestTables holds that every country and every language is read back
// from each layout it is written in, as itself.
func TestTables(t *testing.T) {
	countries := iso.Countries()
	if act, exp := len(countries), 249; act != exp {
		t.Errorf("countries: %d; want %d", act, exp)
	}
	for _, c := range countries {
		for _, layout := range []iso.Layout{iso.Alpha2, iso.Alpha3, iso.Numeric, iso.Name} {
			act, err := iso.ParseCountry(layout, c.Format(layout))
			if err != nil || act != c {
				t.Errorf("country %s in %s: read back as %q, %v", c, layout, act, err)
			}
		}
	}
	languages := iso.Languages()
	if act, exp := len(languages), 184; act != exp {
		t.Errorf("languages: %d; want %d", act, exp)
	}
	for _, l := range languages {
		for _, layout := range []iso.Layout{iso.Alpha2, iso.Alpha3, iso.Name} {
			act, err := iso.ParseLanguage(layout, l.Format(layout))
			if err != nil || act != l {
				t.Errorf("language %s in %s: read back as %q, %v", l, layout, act, err)
			}
		}
	}
}
