package adfile

import (
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// UTM is UTM parameters by their names without the prefix: "source" is
// utm_source. A value may have variables, filled for each ad where the
// configuration is expanded: ${platform}, ${campaign}, ${group} and ${ad}.
// Whatever else is in braces is left as it is, for the platform to fill
// when an ad is clicked: Google's {keyword}.
//
// Parameters are inherited: the defaults, then the campaign's, the group's
// and the ad's, each over the one before. An empty value takes a parameter
// out.
type UTM map[string]string

// utmNames is the parameters there are, in the order they are written in a
// URL.
var utmNames = []string{"source", "medium", "campaign", "term", "content", "id"}

// UTMNames returns the names of the parameters there are, in the order
// they are written in a URL.
func UTMNames() []string {
	return slices.Clone(utmNames)
}

// utmVariables is the variables a value may have.
var utmVariables = []string{"platform", "campaign", "group", "ad"}

var utmVariable = regexp.MustCompile(`\$\{([^}]*)\}`)

// Names returns the names of the parameters there are values of, in the
// order they are written in a URL.
func (u UTM) Names() (names []string) {
	for _, name := range utmNames {
		if _, has := u[name]; has {
			names = append(names, name)
		}
	}
	return names
}

// Query returns the parameters as the query of a URL: "utm_source=google"
// and so on, in the order of [UTM.Names]. A parameter with an empty value
// is left out. Braces are kept as written, as they delimit what a platform
// fills when an ad is clicked.
func (u UTM) Query() string {
	braces := strings.NewReplacer(
		"%7B", "{",
		"%7D", "}",
	)
	var parts []string
	for _, name := range u.Names() {
		if u[name] == "" {
			continue
		}
		parts = append(parts, "utm_"+name+"="+braces.Replace(url.QueryEscape(u[name])))
	}
	return strings.Join(parts, "&")
}

// ParseUTM returns the parameters a query is of: what [UTM.Query] of them
// gives back, to the letter. ok is false for a query that is anything
// else: one with a parameter that is not a UTM one, or written in another
// order or another way, or with a value that has a variable's notation.
func ParseUTM(query string) (u UTM, ok bool) {
	if query == "" {
		return nil, false
	}
	u = make(UTM)
	for pair := range strings.SplitSeq(query, "&") {
		name, value, _ := strings.Cut(pair, "=")
		name, isUTM := strings.CutPrefix(name, "utm_")
		value, err := url.QueryUnescape(value)
		if !isUTM || err != nil || strings.Contains(value, "${") {
			return nil, false
		}
		u[name] = value
	}
	if u.validate() != nil || u.Query() != query {
		return nil, false
	}
	return u, true
}

// Untag returns an ad without the UTM parameters a platform keeps in a
// field of its block, as a query, and the parameters: the reverse of what
// a [Platform.Tag] that writes them there does. An ad whose field is not
// there, or holds anything but what Tag would write, is returned as it is,
// with no parameters.
func Untag(ad Ad, platform, field string) (Ad, UTM) {
	query, _ := ad.Platforms[platform][field].(string)
	utm, ok := ParseUTM(query)
	if !ok {
		return ad, nil
	}
	block := maps.Clone(ad.Platforms[platform])
	delete(block, field)
	ad.Platforms = map[string]Block{
		platform: block,
	}
	return ad, utm
}

// AddTo returns a URL with the parameters added to its query: what a
// platform without a field for them does in its Tag.
func (u UTM) AddTo(rawURL string) string {
	query := u.Query()
	if query == "" {
		return rawURL
	}
	fragment := ""
	if i := strings.IndexByte(rawURL, '#'); i >= 0 {
		rawURL, fragment = rawURL[:i], rawURL[i:]
	}
	sep := "?"
	if strings.Contains(rawURL, "?") {
		sep = "&"
	}
	return rawURL + sep + query + fragment
}

// validate reports a parameter or a variable there is not.
func (u UTM) validate() error {
	for _, name := range slices.Sorted(maps.Keys(u)) {
		if !slices.Contains(utmNames, name) {
			return fmt.Errorf(
				"utm.%s: unknown parameter; there are %s",
				name, strings.Join(utmNames, ", "),
			)
		}
		for _, m := range utmVariable.FindAllStringSubmatch(u[name], -1) {
			if !slices.Contains(utmVariables, m[1]) {
				return fmt.Errorf(
					"utm.%s: unknown variable %s; there are ${%s}",
					name, m[0], strings.Join(utmVariables, "}, ${"),
				)
			}
		}
	}
	return nil
}

// utmScope is the values of the variables for an ad.
type utmScope struct {
	platform string
	campaign string
	group    string
	ad       string
}

// resolve returns the parameters of the levels, the later over the earlier,
// with the variables filled. A parameter a level took out is there with an
// empty value. It is nil when no level has a parameter.
func (s utmScope) resolve(levels ...UTM) UTM {
	var utm UTM
	vars := strings.NewReplacer(
		"${platform}", s.platform,
		"${campaign}", s.campaign,
		"${group}", s.group,
		"${ad}", s.ad,
	)
	for _, level := range levels {
		for name, value := range level {
			if utm == nil {
				utm = make(UTM)
			}
			utm[name] = vars.Replace(value)
		}
	}
	return utm
}

// merged is a block with the fields of another over its own. An object in
// both is merged field by field; any other value of over replaces the
// block's, and one that is null leaves the field not set.
func merged(block, over Block) Block {
	if len(over) == 0 {
		return block
	}
	ret := maps.Clone(block)
	if ret == nil {
		ret = make(Block)
	}
	for name, v := range over {
		// What is laid over as null is not set.
		if v == nil {
			delete(ret, name)
			continue
		}
		a, isObject := ret[name].(map[string]any)
		b, overIsObject := v.(map[string]any)
		if isObject && overIsObject {
			v = merged(a, b)
		}
		ret[name] = v
	}
	return ret
}
