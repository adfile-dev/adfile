package meta

import (
	"maps"
	"slices"
	"strings"

	"adfile.dev/adfile"
)

// plain is the fields of an ad set's block that are a list of the same
// name in the API's targeting, as it is.
var plain = []string{
	"publisher_platforms", "facebook_positions", "instagram_positions",
	"audience_network_positions", "messenger_positions", "device_platforms",
}

// genders is the API's number of each gender.
var genders = map[string]int64{
	"male":   1,
	"female": 2,
}

// targetingFields is the fields of an ad set's block that are of its
// targeting, which the API sets whole.
var targetingFields = append([]string{
	"countries", "excluded_countries", "locales", "age_min", "age_max",
	"genders", "custom_audiences", "excluded_custom_audiences",
	"advantage_audience",
}, plain...)

// readTargeting is an ad set's targeting as its block has it: the fields,
// the places it targets where they are countries alone, and what it has
// that the block has no field of, by its name in the API.
func readTargeting(t map[string]any) (block adfile.Block, countries []string, unread []string) {
	block = make(adfile.Block)
	for _, name := range slices.Sorted(maps.Keys(t)) {
		v := t[name]
		switch {
		case name == "geo_locations":
			places, _ := v.(map[string]any)
			for _, key := range slices.Sorted(maps.Keys(places)) {
				switch key {
				case "countries":
					countries = texts(places[key])
				case "location_types":
					// Whom of a place is targeted is as it was made.
				default:
					unread = append(unread, name+"."+key)
				}
			}
		case name == "excluded_geo_locations":
			places, _ := v.(map[string]any)
			for _, key := range slices.Sorted(maps.Keys(places)) {
				switch key {
				case "countries":
					block["excluded_countries"] = anys(texts(places[key]))
				case "location_types":
				default:
					unread = append(unread, name+"."+key)
				}
			}
		case name == "locales":
			list, _ := v.([]any)
			locales := make([]any, 0, len(list))
			for _, l := range list {
				locales = append(locales, whole(l))
			}
			block[name] = locales
		case name == "age_min", name == "age_max":
			block[name] = whole(v)
		case name == "genders":
			list, _ := v.([]any)
			out := make([]any, 0, len(list))
			for _, g := range list {
				for word, n := range genders {
					if whole(g) == n {
						out = append(out, word)
					}
				}
			}
			block[name] = out
		case name == "custom_audiences", name == "excluded_custom_audiences":
			list, _ := v.([]any)
			ids := make([]any, 0, len(list))
			for _, a := range list {
				audience, _ := a.(map[string]any)
				ids = append(ids, text(audience["id"]))
			}
			block[name] = ids
		case name == "targeting_automation":
			automation, _ := v.(map[string]any)
			if on, has := automation["advantage_audience"]; has {
				block["advantage_audience"] = whole(on) == 1
			}
		case slices.Contains(plain, name):
			block[name] = v
		default:
			unread = append(unread, name)
		}
	}
	return block, countries, unread
}

// setTargeting sets in an ad set's targeting what a field of its block
// says. What is not set is taken out, which is how the API has it.
func setTargeting(t map[string]any, field string, v any) {
	list, _ := v.([]any)
	within := func(name string) map[string]any {
		obj, _ := t[name].(map[string]any)
		if obj == nil {
			obj = make(map[string]any)
			t[name] = obj
		}
		return obj
	}
	// places sets the countries of one of the two lists of places, and
	// takes the list out where it has nothing left.
	places := func(name string) {
		obj := within(name)
		if len(list) == 0 {
			delete(obj, "countries")
		} else {
			obj["countries"] = uppers(list)
		}
		if len(obj) == 0 {
			delete(t, name)
		}
	}
	switch field {
	case "countries":
		places("geo_locations")
	case "excluded_countries":
		places("excluded_geo_locations")
	case "genders":
		if len(list) == 0 {
			delete(t, field)
			return
		}
		numbers := make([]any, len(list))
		for i, g := range list {
			numbers[i] = genders[text(g)]
		}
		t[field] = numbers
	case "custom_audiences", "excluded_custom_audiences":
		if len(list) == 0 {
			delete(t, field)
			return
		}
		audiences := make([]any, len(list))
		for i, id := range list {
			audiences[i] = map[string]any{
				"id": id,
			}
		}
		t[field] = audiences
	case "advantage_audience":
		on, _ := v.(bool)
		flag := 0
		if on {
			flag = 1
		}
		within("targeting_automation")["advantage_audience"] = flag
	case "age_min", "age_max":
		if v == nil {
			delete(t, field)
			return
		}
		t[field] = v
	default:
		if len(list) == 0 {
			delete(t, field)
			return
		}
		t[field] = list
	}
}

// whole is a whole number of the API, which JSON has as any number.
func whole(v any) int64 {
	switch v := v.(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case int:
		return int64(v)
	}
	return 0
}

// texts is a list of texts of the API.
func texts(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, e := range list {
		out = append(out, text(e))
	}
	return out
}

// text is a value that is a text, and empty for one that is not.
func text(v any) string {
	s, _ := v.(string)
	return s
}

// uppers is codes of countries as the API has them.
func uppers(list []any) []any {
	out := make([]any, len(list))
	for i, v := range list {
		out[i] = strings.ToUpper(text(v))
	}
	return out
}

func anys(list []string) []any {
	out := make([]any, len(list))
	for i, v := range list {
		out[i] = v
	}
	return out
}
