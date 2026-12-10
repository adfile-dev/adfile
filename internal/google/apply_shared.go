package google

import (
	"fmt"
	"slices"
	"strings"

	"adfile.dev/adfile"
)

// sharedCriterionRefsQuery reads the keywords of the lists of negative
// keywords, each with the name to remove it by.
const sharedCriterionRefsQuery = `SELECT shared_set.id,` +
	` shared_criterion.resource_name,` +
	` shared_criterion.keyword.text,` +
	` shared_criterion.keyword.match_type` +
	` FROM shared_criterion` +
	` WHERE shared_criterion.type = 'KEYWORD'` +
	` AND shared_set.type = 'NEGATIVE_KEYWORDS'` +
	` AND shared_set.status != 'REMOVED'`

// sharedApplied is the fields of each kind of object campaigns share
// that Apply sets on one that is there.
var sharedApplied = map[string][]string{
	kindBudget:              {"name", "amount"},
	kindNegativeKeywordList: {"name", "keywords"},
}

// collections is where the API keeps the objects of each section, as
// their resource names have it.
var collections = map[string]string{
	sectionBudgets:          "campaignBudgets",
	sectionNegativeKeywords: "sharedSets",
}

// sharedProblems says what a shared object to make or to change has
// that Google does not take, each in a few words.
func sharedProblems(c adfile.Change) (problems []string) {
	if c.Kind != kindBudget {
		return nil
	}
	amount := c.Block["amount"]
	for _, f := range c.Fields {
		if f.Name == "amount" {
			amount = f.To
		}
	}
	s, said := amount.(string)
	if !said {
		return nil
	}
	n, period, _ := strings.Cut(s, "/")
	if _, err := parseMicros(n); err != nil || period != "day" {
		problems = append(problems, "it takes an amount a day, as 100/day")
	}
	return problems
}

// sharedResource is the name the API knows a shared object by: the one
// it has within the request where the request creates it, or else that
// of the id the lock has for its name. One the lock does not have is
// named by its id, as the account was read.
func (l *lookups) sharedResource(section, name string) (string, error) {
	if resource, has := l.made[section+"/"+name]; has {
		return resource, nil
	}
	id, has := l.shared[section][name]
	if !has {
		id = name
	}
	digits := strings.Trim(id, "0123456789") == "" && id != ""
	if !digits {
		return "", fmt.Errorf(
			"google ads: %q of %s is not in the account, and is not made by this apply",
			name, section,
		)
	}
	return fmt.Sprintf("customers/%s/%s/%s", l.customerID, collections[section], id), nil
}

// sharedNames is the names of the lists a value of negative_keywords
// has among its keywords, and ownKeywords is the keywords.
func sharedNames(v any) (names []string) {
	list, _ := v.([]any)
	for _, e := range list {
		obj, _ := e.(map[string]any)
		if name, is := obj["shared"].(string); is {
			names = append(names, name)
		}
	}
	return names
}

func ownKeywords(v any) any {
	list, _ := v.([]any)
	own := make([]any, 0, len(list))
	for _, e := range list {
		if !namesShared(e) {
			own = append(own, e)
		}
	}
	return own
}

// linkOperations makes the lists of negative keywords a campaign has
// those the configuration names: it takes off the ones that are not
// named and puts on the ones that are not there. campaign is the
// campaign's resource name, and id its id, empty for one the request
// creates, which has no list yet.
func (l *lookups) linkOperations(campaign, id string, from, to any) (ops []operation, err error) {
	var (
		was  = sharedNames(from)
		want = sharedNames(to)
	)
	for _, name := range was {
		if slices.Contains(want, name) {
			continue
		}
		set, err := l.sharedResource(sectionNegativeKeywords, name)
		if err != nil {
			return nil, err
		}
		_, setID, _ := strings.Cut(set, "/sharedSets/")
		ops = append(ops, operation{
			"campaignSharedSetOperation": operation{
				"remove": fmt.Sprintf(
					"customers/%s/campaignSharedSets/%s~%s",
					l.customerID, id, setID,
				),
			},
		})
	}
	for _, name := range want {
		if slices.Contains(was, name) {
			continue
		}
		set, err := l.sharedResource(sectionNegativeKeywords, name)
		if err != nil {
			return nil, err
		}
		ops = append(ops, operation{
			"campaignSharedSetOperation": operation{
				"create": operation{
					"campaign":  campaign,
					"sharedSet": set,
				},
			},
		})
	}
	return ops, nil
}

// criterionOperations adds keywords to a list, each as the configuration
// writes it.
func criterionOperations(set string, keywords []any) (ops []operation) {
	for _, e := range keywords {
		k, _ := e.(map[string]any)
		match, _ := k["match"].(string)
		ops = append(ops, operation{
			"sharedCriterionOperation": operation{
				"create": operation{
					"sharedSet": set,
					"keyword": operation{
						"text":      k["text"],
						"matchType": strings.ToUpper(match),
					},
				},
			},
		})
	}
	return ops
}

// sharedOperations is the operations that make, change or remove what
// campaigns share. The first of those that create is the one that
// creates the object, by the name it is given within the request.
func (l *lookups) sharedOperations(c adfile.Change) (ops []operation, err error) {
	if problems := sharedProblems(c); len(problems) > 0 {
		return nil, fmt.Errorf(
			"google ads: %s %q: %s",
			c.Kind, c.Name(), strings.Join(problems, "; "),
		)
	}
	section, operationKind := sectionBudgets, "campaignBudgetOperation"
	if c.Kind == kindNegativeKeywordList {
		section, operationKind = sectionNegativeKeywords, "sharedSetOperation"
	}
	resource := fmt.Sprintf("customers/%s/%s/%s", l.customerID, collections[section], c.ID)
	switch c.Action {
	case adfile.ActionRemove:
		return []operation{
			{
				operationKind: operation{
					"remove": resource,
				},
			},
		}, nil
	case adfile.ActionCreate:
		l.temporary--
		resource = fmt.Sprintf("customers/%s/%s/%d", l.customerID, collections[section], l.temporary)
		l.made[section+"/"+c.Name()] = resource
		create := operation{
			"resourceName": resource,
			"name":         c.Block["name"],
		}
		if c.Kind == kindBudget {
			amount, _, _ := strings.Cut(c.Block["amount"].(string), "/")
			micros, err := parseMicros(amount)
			if err != nil {
				return nil, err
			}
			create["amountMicros"] = micros
			create["explicitlyShared"] = true
		} else {
			create["type"] = "NEGATIVE_KEYWORDS"
		}
		ops = append(ops, operation{
			operationKind: operation{
				"create": create,
			},
		})
		keywords, _ := c.Block["keywords"].([]any)
		return append(ops, criterionOperations(resource, keywords)...), nil
	}
	var u update
	for _, f := range c.Fields {
		switch f.Name {
		case "name":
			u.set("name", f.To)
		case "amount":
			amount, _, _ := strings.Cut(f.To.(string), "/")
			micros, err := parseMicros(amount)
			if err != nil {
				return nil, err
			}
			u.set("amount_micros", micros)
		case "keywords":
			// A keyword of a list is added or removed, and never changed.
			if err := l.readCriteria(); err != nil {
				return nil, err
			}
			list, _ := f.To.([]any)
			kept := make([]bool, len(list))
			for _, live := range l.criteria[c.ID] {
				i := slices.IndexFunc(list, func(e any) bool {
					k, _ := e.(map[string]any)
					return k["text"] == live.text && k["match"] == live.match
				})
				if i >= 0 {
					kept[i] = true
					continue
				}
				ops = append(ops, operation{
					"sharedCriterionOperation": operation{
						"remove": live.resource,
					},
				})
			}
			var added []any
			for i, e := range list {
				if !kept[i] {
					added = append(added, e)
				}
			}
			ops = append(ops, criterionOperations(resource, added)...)
		}
	}
	return append(u.op(operationKind, resource), ops...), nil
}

// readCriteria reads the keywords of every list, once.
func (l *lookups) readCriteria() error {
	if l.criteria != nil {
		return nil
	}
	l.criteria = make(map[string][]keywordRef)
	for r, err := range l.search(sharedCriterionRefsQuery) {
		if err != nil {
			return err
		}
		id := r.SharedSet.ID.String()
		l.criteria[id] = append(l.criteria[id], keywordRef{
			resource: r.SharedCriterion.ResourceName,
			text:     r.SharedCriterion.Keyword.Text,
			match:    lower(r.SharedCriterion.Keyword.MatchType),
		})
	}
	return nil
}
