package adfile

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestParseBudget(t *testing.T) {
	for _, test := range []struct {
		name string
		text string

		exp Budget

		// expText is what the budget is written as, where that is not
		// the text it was read from.
		expText string
		expErr  string
	}{
		{
			name: "a day's",
			text: "100/day",
			exp: Budget{
				Micros: 100_000_000,
				Period: "day",
			},
		},
		{
			name: "a part of a unit",
			text: "40.5/lifetime",
			exp: Budget{
				Micros: 40_500_000,
				Period: "lifetime",
			},
		},
		{
			name: "zeros that say nothing",
			text: "2.50/day",
			exp: Budget{
				Micros: 2_500_000,
				Period: "day",
			},
			expText: "2.5/day",
		},
		{
			name: "a millionth",
			text: "0.000001/day",
			exp: Budget{
				Micros: 1,
				Period: "day",
			},
		},
		{
			name:   "less than a millionth",
			text:   "0.0000001/day",
			expErr: "an amount has six digits after its point at most",
		},
		{
			name:   "no period",
			text:   "100",
			expErr: "it is an amount and its period, as 100/day",
		},
		{
			name:   "a period of nothing",
			text:   "100/",
			expErr: "it is an amount and its period, as 100/day",
		},
		{
			name:   "an amount below nothing",
			text:   "-5/day",
			expErr: "\"-5\" is not an amount",
		},
		{
			name:   "no amount",
			text:   "/day",
			expErr: "\"\" is not an amount",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			act, err := ParseBudget(test.text)
			if test.expErr != "" {
				if err == nil || !strings.Contains(err.Error(), test.expErr) {
					t.Fatalf("error: %v; want %q", err, test.expErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if act != test.exp {
				t.Errorf("budget: %+v; want %+v", act, test.exp)
			}
			exp := test.text
			if test.expText != "" {
				exp = test.expText
			}
			if act := act.String(); act != exp {
				t.Errorf("text: %q; want %q", act, exp)
			}
		})
	}
}

// TestBudgets holds what an account's limit counts: a campaign's budget,
// or else its ad groups', a sum for each period, and nothing of a
// campaign that writes none.
func TestBudgets(t *testing.T) {
	schema := PlatformSchema{
		Campaign: Schema{
			Type: TypeObject,
			Fields: []Field{
				{
					Name:   "budget",
					Budget: true,
				},
				{
					Name: "name",
				},
			},
		},
		Group: Schema{
			Type: TypeObject,
			Fields: []Field{
				{
					Name:   "budget",
					Budget: true,
				},
			},
		},
	}
	campaign := func(name, budget string, groups ...string) TreeCampaign {
		c := TreeCampaign{
			Name: name,
			Campaign: Campaign{
				Platforms: map[string]Block{
					"test": {
						"name": "100/day",
					},
				},
			},
		}
		if budget != "" {
			c.Campaign.Platforms["test"]["budget"] = budget
		}
		for _, budget := range groups {
			block := Block{}
			if budget != "" {
				block["budget"] = budget
			}
			c.Groups = append(c.Groups, TreeGroup{
				Name: "group",
				Group: Group{
					Platforms: map[string]Block{
						"test": block,
					},
				},
			})
		}
		return c
	}
	for _, test := range []struct {
		name      string
		campaigns []TreeCampaign
		limits    []Budget

		exp     []Budget
		expOver []string
		expErr  string
	}{
		{
			name: "the campaigns' own",
			campaigns: []TreeCampaign{
				campaign("a", "100/day"),
				campaign("b", "40.5/day"),
			},
			limits: []Budget{
				{
					Micros: 140_500_000,
					Period: "day",
				},
			},
			exp: []Budget{
				{
					Micros: 140_500_000,
					Period: "day",
				},
			},
		},
		{
			name: "a campaign's, and not its ad groups' too",
			campaigns: []TreeCampaign{
				campaign("a", "100/day", "30/day", "30/day"),
			},
			exp: []Budget{
				{
					Micros: 100_000_000,
					Period: "day",
				},
			},
		},
		{
			name: "the ad groups' of a campaign that writes none",
			campaigns: []TreeCampaign{
				campaign("a", "", "30/day", "", "500/lifetime"),
			},
			exp: []Budget{
				{
					Micros: 30_000_000,
					Period: "day",
				},
				{
					Micros: 500_000_000,
					Period: "lifetime",
				},
			},
		},
		{
			name: "a campaign that writes no budget is not counted",
			campaigns: []TreeCampaign{
				campaign("a", ""),
			},
			exp: []Budget{},
		},
		{
			name: "over the limit",
			campaigns: []TreeCampaign{
				campaign("a", "100/day"),
				campaign("b", "50.01/day"),
			},
			limits: []Budget{
				{
					Micros: 150_000_000,
					Period: "day",
				},
			},
			exp: []Budget{
				{
					Micros: 150_010_000,
					Period: "day",
				},
			},
			expOver: []string{
				"its campaigns' budgets are 150.01/day, over its max_budget of 150/day",
			},
		},
		{
			name: "a period that no limit is of",
			campaigns: []TreeCampaign{
				campaign("a", "100/day"),
				campaign("b", "900/lifetime"),
			},
			limits: []Budget{
				{
					Micros: 150_000_000,
					Period: "day",
				},
			},
			exp: []Budget{
				{
					Micros: 100_000_000,
					Period: "day",
				},
				{
					Micros: 900_000_000,
					Period: "lifetime",
				},
			},
			expOver: []string{
				"its campaigns' budgets are 900/lifetime, and max_budget has" +
					" no limit of that period",
			},
		},
		{
			name: "no limit",
			campaigns: []TreeCampaign{
				campaign("a", "1000000/day"),
			},
			exp: []Budget{
				{
					Micros: 1_000_000_000_000,
					Period: "day",
				},
			},
		},
		{
			name: "a budget that is none",
			campaigns: []TreeCampaign{
				campaign("a", "", "plenty"),
			},
			expErr: "a/group: test.budget: \"plenty\" is not a budget:" +
				" it is an amount and its period, as 100/day",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			tree := Tree{
				Campaigns: test.campaigns,
			}
			act, err := Budgets(schema, "test", tree)
			actErr := ""
			if err != nil {
				actErr = err.Error()
			}
			if actErr != test.expErr {
				t.Fatalf("error: %q; want %q", actErr, test.expErr)
			}
			if test.expErr != "" {
				return
			}
			if !cmp.Equal(test.exp, act) {
				t.Errorf(
					"budgets: %s",
					cmp.Diff(test.exp, act),
				)
			}
			account := Account{
				MaxBudget: test.limits,
			}
			if act := account.OverBudget(act); !cmp.Equal(test.expOver, act) {
				t.Errorf(
					"over: %s",
					cmp.Diff(test.expOver, act),
				)
			}
		})
	}
}
