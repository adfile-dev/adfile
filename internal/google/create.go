package google

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"adfile.dev/adfile"
)

// createdStatus is the status of an object that is created: paused, so that
// nothing starts to spend because it was written down, unless the
// configuration says in so many words that it is not paused.
func createdStatus(block adfile.Block) string {
	if paused, written := block["paused"].(bool); written && !paused {
		return "ENABLED"
	}
	return "PAUSED"
}

// The bidding strategies a campaign is created with, and for each the field
// of a campaign that holds it and the target it may be given: the block's
// name of the target, and the API's.
var strategies = map[string]struct {
	field  string
	target string
	path   string
}{
	"manual_cpc": {
		field: "manualCpc",
	},
	"target_spend": {
		field:  "targetSpend",
		target: "max_cpc",
		path:   "cpcBidCeilingMicros",
	},
	"maximize_conversions": {
		field:  "maximizeConversions",
		target: "target_cpa",
		path:   "targetCpaMicros",
	},
	"maximize_conversion_value": {
		field:  "maximizeConversionValue",
		target: "target_roas",
		path:   "targetRoas",
	},
}

// campaignProblems says what a campaign to create lacks, each in a few
// words: nothing is assumed of a campaign that is to spend money.
func campaignProblems(c adfile.Change) (problems []string) {
	if kind, _ := c.Block["type"].(string); kind != "search" {
		problems = append(problems, fmt.Sprintf("only search campaigns are created, not %q ones", kind))
	}
	amount, period, _ := strings.Cut(ownBudget(c.Block["budget"]), "/")
	switch _, err := parseMicros(amount); {
	case namesShared(c.Block["budget"]):
		// One that campaigns share, which has its own amount.
	case err != nil || period != "day":
		problems = append(problems, "it takes a budget, as 10/day")
	}
	bidding, _ := c.Block["bidding"].(map[string]any)
	strategy, _ := bidding["strategy"].(string)
	if _, has := strategies[strategy]; !has {
		problems = append(problems, "it takes a bidding strategy of manual_cpc, target_spend, maximize_conversions or maximize_conversion_value")
	}
	if list, _ := c.Block["networks"].([]any); len(list) == 0 {
		problems = append(problems, "it takes networks to be shown on, as [google_search]")
	}
	if _, said := c.Block["eu_political_ads"].(bool); !said {
		problems = append(problems, "it takes eu_political_ads, true or false: Google asks of every new campaign whether it has political advertising in the EU")
	}
	if len(c.Geo) == 0 {
		problems = append(problems, "it takes at least one country in geo")
	}
	return problems
}

// createCampaign is the operations that create a campaign with its budget,
// its locations and languages, its keywords to exclude and its assets, and
// the name the campaign has within the request, for the ad groups created
// in it. The operation that creates the campaign is the second, after the
// one that creates its budget.
func (l *lookups) createCampaign(c adfile.Change) (ops []operation, resource string, err error) {
	if problems := campaignProblems(c); len(problems) > 0 {
		return nil, "", fmt.Errorf(
			"google ads: campaign %q: %s",
			c.Path, strings.Join(problems, "; "),
		)
	}
	l.temporary--
	budget := fmt.Sprintf("customers/%s/campaignBudgets/%d", l.customerID, l.temporary)
	l.temporary--
	resource = fmt.Sprintf("customers/%s/campaigns/%d", l.customerID, l.temporary)

	name, _ := c.Block["name"].(string)
	if name == "" {
		name = c.Path
	}
	if shared, _ := c.Block["budget"].(map[string]any); namesShared(c.Block["budget"]) {
		// A budget that campaigns share, which is there or made earlier
		// in the request.
		ref, _ := shared["shared"].(string)
		budget, err = l.sharedResource(sectionBudgets, ref)
		if err != nil {
			return nil, "", err
		}
	} else {
		amount, _, _ := strings.Cut(ownBudget(c.Block["budget"]), "/")
		micros, err := parseMicros(amount)
		if err != nil {
			return nil, "", err
		}
		// A budget of the campaign's own, which no other campaign spends.
		ops = append(ops, operation{
			"campaignBudgetOperation": operation{
				"create": operation{
					"resourceName":     budget,
					"name":             name + " budget",
					"amountMicros":     micros,
					"deliveryMethod":   "STANDARD",
					"explicitlyShared": false,
				},
			},
		})
	}
	bidding, _ := c.Block["bidding"].(map[string]any)
	strategy := strategies[bidding["strategy"].(string)]
	settings := operation{}
	if v, has := bidding[strategy.target]; has {
		if strategy.target == "target_roas" {
			s, _ := v.(string)
			roas, err := strconv.ParseFloat(s, 64)
			if err != nil {
				return nil, "", fmt.Errorf(
					"google ads: campaign %q: bidding.target_roas: %w",
					c.Path, err,
				)
			}
			settings[strategy.path] = roas
		} else {
			micros, err := parseMicros(v)
			if err != nil {
				return nil, "", fmt.Errorf(
					"google ads: campaign %q: bidding.%s: %w",
					c.Path, strategy.target, err,
				)
			}
			settings[strategy.path] = micros
		}
	}
	networks, _ := c.Block["networks"].([]any)
	political := "DOES_NOT_CONTAIN_EU_POLITICAL_ADVERTISING"
	if c.Block["eu_political_ads"].(bool) {
		political = "CONTAINS_EU_POLITICAL_ADVERTISING"
	}
	create := operation{
		"resourceName":           resource,
		"name":                   name,
		"status":                 createdStatus(c.Block),
		"advertisingChannelType": "SEARCH",
		"campaignBudget":         budget,
		strategy.field:           settings,
		"networkSettings": operation{
			"targetGoogleSearch":         slices.Contains(networks, any("google_search")),
			"targetSearchNetwork":        slices.Contains(networks, any("search_partners")),
			"targetContentNetwork":       slices.Contains(networks, any("display")),
			"targetPartnerSearchNetwork": slices.Contains(networks, any("partner_search")),
		},
		"containsEuPoliticalAdvertising": political,
	}
	if v, has := c.Block["tracking_template"]; has {
		create["trackingUrlTemplate"] = v
	}
	if v, has := c.Block["url_suffix"]; has {
		create["finalUrlSuffix"] = v
	}
	ops = append(ops, operation{
		"campaignOperation": operation{
			"create": create,
		},
	})
	// Where and to whom it is shown: the campaign's own lists, and those
	// of its block.
	targets := []adfile.FieldChange{
		{Name: "geo", To: anyList(c.Geo)},
		{Name: "languages", To: anyList(c.Languages)},
		{Name: "locations", To: c.Block["locations"]},
		{Name: "excluded_locations", To: c.Block["excluded_locations"]},
	}
	for _, f := range targets {
		if list, _ := f.To.([]any); len(list) == 0 {
			continue
		}
		more, err := l.targetOperations(c, f, resource)
		if err != nil {
			return nil, "", err
		}
		ops = append(ops, more...)
	}
	ops = append(ops, keywordOperations(keywordChange{
		kind:     "campaignCriterionOperation",
		parent:   "campaign",
		resource: resource,
		negative: true,
		desired:  ownKeywords(c.Block["negative_keywords"]),
	})...)
	links, err := l.linkOperations(resource, "", nil, c.Block["negative_keywords"])
	if err != nil {
		return nil, "", err
	}
	ops = append(ops, links...)
	for _, field := range assetFieldNames {
		more, err := l.assetOperations(assetChange{
			kind:     "campaignAssetOperation",
			parent:   "campaign",
			resource: resource,
			field:    field,
			desired:  c.Block[field],
			created:  true,
		})
		if err != nil {
			return nil, "", err
		}
		ops = append(ops, more...)
	}
	return ops, resource, nil
}

// anyList is a list of strings as a block holds a list.
func anyList[T ~string](list []T) []any {
	ret := make([]any, len(list))
	for i, s := range list {
		ret[i] = string(s)
	}
	return ret
}

// createGroup is the operations that create an ad group in a campaign, with
// its keywords and assets, and the name the ad group has within the
// request, for the ads created in it. The campaign is named by its resource
// name, there or within the request, and channel is its type. The operation
// that creates the ad group is the first.
func (l *lookups) createGroup(c adfile.Change, campaign, channel string) (ops []operation, resource string, err error) {
	if campaign == "" {
		return nil, "", fmt.Errorf(
			"google ads: ad group %q: its campaign is not in the account anymore",
			c.Path,
		)
	}
	// An ad group has a type, which follows from its campaign's; only a
	// search campaign's is known here.
	if channel != "SEARCH" {
		return nil, "", fmt.Errorf(
			"google ads: ad group %q: ad groups are created in search campaigns only, and this one is a %s campaign",
			c.Path, lower(channel),
		)
	}
	l.temporary--
	resource = fmt.Sprintf("customers/%s/adGroups/%d", l.customerID, l.temporary)

	// The ad group is named as its block says, or after its name in the
	// configuration.
	name, _ := c.Block["name"].(string)
	if name == "" {
		name = c.Path[strings.LastIndexByte(c.Path, '/')+1:]
	}
	create := operation{
		"resourceName": resource,
		"campaign":     campaign,
		"name":         name,
		"type":         "SEARCH_STANDARD",
		"status":       createdStatus(c.Block),
	}
	if cpc, has := c.Block["cpc"]; has {
		micros, err := parseMicros(cpc)
		if err != nil {
			return nil, "", fmt.Errorf(
				"google ads: ad group %q: cpc: %w",
				c.Path, err,
			)
		}
		create["cpcBidMicros"] = micros
	}
	if v, has := c.Block["tracking_template"]; has {
		create["trackingUrlTemplate"] = v
	}
	if v, has := c.Block["url_suffix"]; has {
		create["finalUrlSuffix"] = v
	}
	ops = append(ops, operation{
		"adGroupOperation": operation{
			"create": create,
		},
	})
	for _, field := range []string{"keywords", "negative_keywords"} {
		ops = append(ops, keywordOperations(keywordChange{
			kind:     "adGroupCriterionOperation",
			parent:   "adGroup",
			resource: resource,
			negative: field == "negative_keywords",
			desired:  c.Block[field],
		})...)
	}
	for _, field := range assetFieldNames {
		more, err := l.assetOperations(assetChange{
			kind:     "adGroupAssetOperation",
			parent:   "adGroup",
			resource: resource,
			field:    field,
			desired:  c.Block[field],
			created:  true,
		})
		if err != nil {
			return nil, "", err
		}
		ops = append(ops, more...)
	}
	return ops, resource, nil
}

// createAd is the operation that creates an ad in an ad group, which is
// there or is made earlier in the request.
func createAd(c adfile.Change, group string) ([]operation, error) {
	if group == "" {
		return nil, fmt.Errorf(
			"google ads: ad %q: its ad group is not in the account anymore",
			c.Path,
		)
	}
	if kind, _ := c.Block["type"].(string); kind != "responsive_search_ad" {
		return nil, fmt.Errorf(
			"google ads: ad %q: ads of type %q are not created yet, only responsive_search_ad",
			c.Path, kind,
		)
	}
	if c.URL == "" {
		return nil, fmt.Errorf(
			"google ads: ad %q: an ad takes a url to land on",
			c.Path,
		)
	}
	rsa := operation{}
	for _, field := range []string{"headlines", "descriptions"} {
		if v, has := c.Block[field]; has {
			rsa[field] = textAssets(field, v)
		}
	}
	for _, field := range []string{"path1", "path2"} {
		if v, has := c.Block[field]; has {
			rsa[field] = v
		}
	}
	ad := operation{
		"finalUrls":          []any{c.URL},
		"responsiveSearchAd": rsa,
	}
	if v, has := c.Block["tracking_template"]; has {
		ad["trackingUrlTemplate"] = v
	}
	if v, has := c.Block["url_suffix"]; has {
		ad["finalUrlSuffix"] = v
	}
	return []operation{
		{
			"adGroupAdOperation": operation{
				"create": operation{
					"adGroup": group,
					"status":  createdStatus(c.Block),
					"ad":      ad,
				},
			},
		},
	}, nil
}
