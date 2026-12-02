package openai

import (
	"maps"
	"slices"
	"strings"

	"adfile.dev/adfile"
)

// Tag implements [adfile.Platform]. OpenAI has no place for parameters
// beside an ad's URL: they are part of it. The configuration keeps them
// apart all the same, in the block's url_parameters, which apply writes
// into the URL it sends and import reads out of the one an account has. An
// ad with such parameters written in the configuration keeps them.
func (p *Platform) Tag(ad adfile.Ad, utm adfile.UTM) adfile.Ad {
	block := ad.Platforms[Name]
	if _, written := block["url_parameters"]; written {
		return ad
	}
	query := utm.Query()
	if query == "" {
		return ad
	}
	block = maps.Clone(block)
	if block == nil {
		block = make(adfile.Block)
	}
	block["url_parameters"] = query
	ad.Platforms = map[string]adfile.Block{
		Name: block,
	}
	return ad
}

// Untag implements [adfile.Platform]: the parameters are the ad's
// parameters of a click's URL, where they are nothing but them.
func (p *Platform) Untag(ad adfile.Ad) (adfile.Ad, adfile.UTM) {
	return adfile.Untag(ad, Name, "url_parameters")
}

// utmOrder is the UTM parameters in the order [adfile.UTM.Query] writes
// them, which those of a URL are read in, so that what the configuration
// says of them and what an account has are compared alike.
var utmOrder = []string{
	"utm_source", "utm_medium", "utm_campaign", "utm_term", "utm_content",
	"utm_id",
}

// tagged is a URL with parameters added to its query, after those it has
// and before its fragment: the reverse of [untagged], and how an ad's URL
// is sent.
func tagged(target, parameters string) string {
	if parameters == "" {
		return target
	}
	rest, fragment := target, ""
	if i := strings.IndexByte(rest, '#'); i >= 0 {
		rest, fragment = rest[:i], rest[i:]
	}
	sep := "?"
	if strings.Contains(rest, "?") {
		sep = "&"
	}
	return rest + sep + parameters + fragment
}

// untagged is where a click on an ad goes, as the configuration has it:
// the URL without its UTM parameters, and those parameters, in their
// order.
func untagged(target string) (cleaned string, parameters string) {
	rest, fragment := target, ""
	if i := strings.IndexByte(rest, '#'); i >= 0 {
		rest, fragment = rest[:i], rest[i:]
	}
	rest, query, _ := strings.Cut(rest, "?")
	var kept, utm []string
	for pair := range strings.SplitSeq(query, "&") {
		switch {
		case pair == "":
		case strings.HasPrefix(pair, "utm_"):
			utm = append(utm, pair)
		default:
			kept = append(kept, pair)
		}
	}
	rank := func(pair string) int {
		name, _, _ := strings.Cut(pair, "=")
		if i := slices.Index(utmOrder, name); i >= 0 {
			return i
		}
		return len(utmOrder)
	}
	slices.SortStableFunc(utm, func(a, b string) int {
		return rank(a) - rank(b)
	})
	cleaned = rest
	if len(kept) > 0 {
		cleaned += "?" + strings.Join(kept, "&")
	}
	return cleaned + fragment, strings.Join(utm, "&")
}
