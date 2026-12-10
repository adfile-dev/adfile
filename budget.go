package adfile

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// Budget is an amount of an account's currency for a period, as every
// platform's configuration writes one: "100/day", "500/lifetime".
type Budget struct {
	// Micros is the amount, in millionths.
	Micros int64

	// Period is what the amount is for, a word: "day", "lifetime".
	Period string
}

// ParseBudget reads a budget as the configuration writes it.
func ParseBudget(s string) (b Budget, err error) {
	amount, period, ok := strings.Cut(s, "/")
	if !ok || period == "" || strings.TrimSpace(period) != period {
		return b, fmt.Errorf(
			"%q is not a budget: it is an amount and its period, as 100/day",
			s,
		)
	}
	whole, frac, _ := strings.Cut(amount, ".")
	if len(frac) > 6 {
		return b, fmt.Errorf(
			"%q is not a budget: an amount has six digits after its point"+
				" at most",
			s,
		)
	}
	digits := whole + frac + strings.Repeat("0", 6-len(frac))
	if whole == "" || strings.Trim(digits, "0123456789") != "" {
		return b, fmt.Errorf(
			"%q is not a budget: %q is not an amount",
			s, amount,
		)
	}
	micros, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return b, fmt.Errorf(
			"%q is not a budget: %q is not an amount",
			s, amount,
		)
	}
	return Budget{
		Micros: micros,
		Period: period,
	}, nil
}

// String returns the budget as the configuration writes it.
func (b Budget) String() string {
	s := fmt.Sprintf(
		"%d.%06d",
		b.Micros/1e6, b.Micros%1e6,
	)
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".") + "/" + b.Period
}

// Budgets returns the most the campaigns of a tree are let to spend, as
// the configuration writes it, a sum for each period: a campaign's
// budget, or where it writes none those of its ad groups. A budget is a
// field the platform's schema says is one ([Field.Budget]); a campaign
// that writes none anywhere is not counted, as its budget is not the
// configuration's.
func Budgets(ps PlatformSchema, platform string, t Tree) ([]Budget, error) {
	var (
		sums = make(map[string]int64)

		// shared is the shared objects that were counted, each once
		// however many campaigns name it.
		shared = make(map[[2]string]bool)
	)
	// of adds the budgets a block writes, and reports whether it has
	// one: a text that is an amount, or an object of which a field is
	// one, or names a shared object that has one. where is what an
	// error names a field after.
	var of func(s *Schema, block Block, where string) (has bool, err error)
	of = func(s *Schema, block Block, where string) (has bool, err error) {
		if s = s.Of(block); s == nil {
			return false, nil
		}
		for i := range s.Fields {
			f := &s.Fields[i]
			if !f.Budget {
				continue
			}
			name := where + f.Name
			switch v := block[f.Name].(type) {
			case string:
				b, err := ParseBudget(v)
				if err != nil {
					return false, fmt.Errorf(
						"%s: %w",
						name, err,
					)
				}
				sums[b.Period] += b.Micros
				has = true
			case map[string]any:
				inner, err := of(&f.Schema, v, name+".")
				if err != nil {
					return false, err
				}
				has = has || inner
				MapRefs(&f.Schema, v, func(section, ref string) string {
					key := [2]string{section, ref}
					at := slices.IndexFunc(t.Shared, func(ts TreeShared) bool {
						return ts.Section == section && ts.Name == ref
					})
					kind := ps.SharedOf(section)
					switch {
					case shared[key]:
						has = true
					case at >= 0 && kind != nil && err == nil:
						shared[key] = true
						has = true
						_, err = of(&kind.Schema, t.Shared[at].Block, fmt.Sprintf(
							"%s.%s: %s.",
							section, ref, platform,
						))
					}
					return ref
				})
				if err != nil {
					return false, err
				}
			}
		}
		return has, nil
	}
	for _, c := range t.Campaigns {
		has, err := of(&ps.Campaign, c.Campaign.Platforms[platform], Path(c.Name)+": "+platform+".")
		if err != nil {
			return nil, err
		}
		if has {
			continue
		}
		for _, g := range c.Groups {
			_, err := of(&ps.Group, g.Group.Platforms[platform], Path(c.Name, g.Name)+": "+platform+".")
			if err != nil {
				return nil, err
			}
		}
	}
	list := make([]Budget, 0, len(sums))
	for _, period := range slices.Sorted(maps.Keys(sums)) {
		list = append(list, Budget{
			Micros: sums[period],
			Period: period,
		})
	}
	return list, nil
}

// OverBudget says, a line for each, where budgets are more than an
// account's limits let them be: a sum that is over the limit of its
// period, and one of a period that no limit is of, as a limit that some
// budgets are not counted by is none. An account with no limits has
// nothing said of it.
func (a Account) OverBudget(budgets []Budget) (over []string) {
	if len(a.MaxBudget) == 0 {
		return nil
	}
	for _, b := range budgets {
		at := slices.IndexFunc(a.MaxBudget, func(max Budget) bool {
			return max.Period == b.Period
		})
		switch {
		case at < 0:
			over = append(over, fmt.Sprintf(
				"its campaigns' budgets are %s, and max_budget has no limit"+
					" of that period",
				b,
			))
		case b.Micros > a.MaxBudget[at].Micros:
			over = append(over, fmt.Sprintf(
				"its campaigns' budgets are %s, over its max_budget of %s",
				b, a.MaxBudget[at],
			))
		}
	}
	return over
}
