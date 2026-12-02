package google

import (
	"maps"
	"testing"

	"adfile.dev/adfile"
	"github.com/google/go-cmp/cmp"
)

func TestSchema(t *testing.T) {
	// The variants of every enum can be told apart.
	if err := schema.Check(); err != nil {
		t.Error(err)
	}
}

func TestParseMicros(t *testing.T) {
	for _, test := range []struct {
		name   string
		amount string
		exp    int64
		expErr string
	}{
		{
			name:   "whole",
			amount: "120",
			exp:    120_000_000,
		},
		{
			name:   "a fraction",
			amount: "2.5",
			exp:    2_500_000,
		},
		{
			name:   "zeros that say nothing",
			amount: "0.750",
			exp:    750_000,
		},
		{
			name:   "a micro",
			amount: "0.000001",
			exp:    1,
		},
		{
			name:   "less than a micro",
			amount: "0.0000001",
			expErr: `"0.0000001" has more than six decimal places`,
		},
		{
			name:   "not a number",
			amount: "cheap",
			expErr: `"cheap" is not an amount`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			act, err := parseMicros(test.amount)
			actErr := ""
			if err != nil {
				actErr = err.Error()
			}
			if actErr != test.expErr {
				t.Errorf("error: %q; want %q", actErr, test.expErr)
			}
			if act != test.exp {
				t.Errorf("micros: %d; want %d", act, test.exp)
			}
		})
	}
}

func TestTag(t *testing.T) {
	for _, test := range []struct {
		name  string
		block adfile.Block
		utm   adfile.UTM
		exp   adfile.Block
	}{
		{
			name: "the parameters are the url suffix, and nothing is added",
			block: adfile.Block{
				"type": "responsive_search_ad",
			},
			utm: adfile.UTM{
				"source":   "google",
				"campaign": "launch",
				"term":     "{keyword}",
			},
			exp: adfile.Block{
				"type":       "responsive_search_ad",
				"url_suffix": "utm_source=google&utm_campaign=launch&utm_term={keyword}",
			},
		},
		{
			name: "a value is escaped for a url",
			utm: adfile.UTM{
				"medium": "paid search",
			},
			exp: adfile.Block{
				"url_suffix": "utm_medium=paid+search",
			},
		},
		{
			name: "a parameter the configuration took out is left out",
			utm: adfile.UTM{
				"source": "google",
				"medium": "",
			},
			exp: adfile.Block{
				"url_suffix": "utm_source=google",
			},
		},
		{
			name: "parameters that were all taken out leave the ad as it is",
			block: adfile.Block{
				"type": "responsive_search_ad",
			},
			utm: adfile.UTM{
				"source": "",
			},
			exp: adfile.Block{
				"type": "responsive_search_ad",
			},
		},
		{
			name: "a suffix written in the configuration is kept",
			block: adfile.Block{
				"url_suffix": "ref=ad",
			},
			utm: adfile.UTM{
				"source": "google",
			},
			exp: adfile.Block{
				"url_suffix": "ref=ad",
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var (
				p     Platform
				block = maps.Clone(test.block)
				utm   = maps.Clone(test.utm)
			)
			ad := adfile.Ad{
				URL: "https://example.com",
				Platforms: map[string]adfile.Block{
					Name: block,
				},
			}
			act := p.Tag(ad, utm)
			if !cmp.Equal(test.exp, act.Platforms[Name]) {
				t.Errorf(
					"block: %s",
					cmp.Diff(test.exp, act.Platforms[Name]),
				)
			}
			if act, exp := act.URL, "https://example.com"; act != exp {
				t.Errorf("url: %q; want %q", act, exp)
			}
			// The configuration's own block and parameters are as they
			// were.
			if !cmp.Equal(test.block, block) {
				t.Errorf(
					"the configuration's block: %s",
					cmp.Diff(test.block, block),
				)
			}
			if !cmp.Equal(test.utm, utm) {
				t.Errorf(
					"the parameters: %s",
					cmp.Diff(test.utm, utm),
				)
			}
		})
	}
}
