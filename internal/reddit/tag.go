package reddit

import (
	"maps"
	"slices"
	"strings"

	"adfile.dev/adfile"
)

// Tag implements [adfile.Platform]. The parameters go to the ad's
// `url_parameters`, as they are and none added, which leaves the `url`
// itself as it is; apply writes them in the URL it sends. An ad that has
// such parameters written in the configuration keeps them.
//
// An ad that shows a text post has no URL a click goes to, and so no
// parameters: Reddit refuses both of one. It is left as it is.
func (p *Platform) Tag(ad adfile.Ad, utm adfile.UTM) adfile.Ad {
	block := ad.Platforms[Name]
	if _, written := block["url_parameters"]; written {
		return ad
	}
	if text(block["type"]) == "text" {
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
// them, which the parameters of a click's URL are read in, so that what
// the configuration says of them and what an account has are compared
// alike.
var utmOrder = []string{
	"utm_source", "utm_medium", "utm_campaign", "utm_term", "utm_content",
	"utm_id",
}

// tagged is a URL with parameters added to its query, after those it has
// and before its fragment: the reverse of [click], and how an ad's URL is
// sent to Reddit.
func tagged(clickURL, parameters string) string {
	if parameters == "" {
		return clickURL
	}
	rest, fragment := clickURL, ""
	if i := strings.IndexByte(rest, '#'); i >= 0 {
		rest, fragment = rest[:i], rest[i:]
	}
	sep := "?"
	if strings.Contains(rest, "?") {
		sep = "&"
	}
	return rest + sep + parameters + fragment
}

// click is where a click on an ad goes, as the configuration has it: the
// URL without its UTM parameters, and the parameters added to it, which
// are those UTM parameters and the ad's own parameters of a click's URL,
// the UTM ones first and in their order.
//
// An account has UTM parameters in either place, and they do the same in
// both; the configuration has one place for them.
func click(clickURL string, own []string) (cleaned string, parameters string) {
	rest, fragment := clickURL, ""
	if i := strings.IndexByte(rest, '#'); i >= 0 {
		rest, fragment = rest[:i], rest[i:]
	}
	rest, query, _ := strings.Cut(rest, "?")
	var kept, utm, other []string
	for pair := range strings.SplitSeq(query, "&") {
		switch {
		case pair == "":
		case strings.HasPrefix(pair, "utm_"):
			utm = append(utm, pair)
		default:
			kept = append(kept, pair)
		}
	}
	for _, pair := range own {
		if strings.HasPrefix(pair, "utm_") {
			utm = append(utm, pair)
		} else {
			other = append(other, pair)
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
	return cleaned + fragment, strings.Join(append(utm, other...), "&")
}
