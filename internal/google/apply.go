package google

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"adfile.dev/adfile"
)

// applied is the fields of each kind of object that Apply sets on one that
// is there. Everything else of a change is left for a later version.
var applied = map[string][]string{
	adfile.KindCampaign: {
		"name", "paused", "budget",
		"bidding.target_cpa", "bidding.target_roas", "bidding.max_cpc",
		"networks", "eu_political_ads",
		"tracking_template", "url_suffix", "negative_keywords",
		"geo", "languages", "locations", "excluded_locations",
		"sitelinks", "callouts", "snippets",
	},
	adfile.KindGroup: {
		"name", "paused", "cpc", "tracking_template", "url_suffix",
		"keywords", "negative_keywords",
		"sitelinks", "callouts", "snippets",
	},
	adfile.KindAd: {
		"paused", "url", "headlines", "descriptions", "path1", "path2",
		"tracking_template", "url_suffix",
	},
}

// Narrow implements [adfile.Platform].
func (p *Platform) Narrow(c adfile.Change) (narrowed adfile.Change, ok bool, left []string) {
	fields := applied[c.Kind]
	if c.Shared() {
		fields = sharedApplied[c.Kind]
		if problems := sharedProblems(c); len(problems) > 0 && c.Action != adfile.ActionRemove {
			return c, false, problems
		}
	}
	switch c.Action {
	case adfile.ActionCreate:
		// A campaign that lacks something is not created, and the plan
		// says what it lacks before anything is asked.
		if c.Kind == adfile.KindCampaign {
			if problems := campaignProblems(c); len(problems) > 0 {
				return c, false, problems
			}
		}
		return c, true, nil
	case adfile.ActionRemove:
		return c, true, nil
	}
	narrowed = c
	narrowed.Fields = nil
	for _, f := range c.Fields {
		switch {
		case f.Immutable:
			left = append(left, f.Name+" (cannot be changed in place)")
		case slices.Contains(fields, f.Name):
			narrowed.Fields = append(narrowed.Fields, f)
		default:
			left = append(left, f.Name)
		}
	}
	return narrowed, len(narrowed.Fields) > 0, left
}

// The queries of an apply: the resource names of what is changed, and what
// of an object decides how a change to it is made.
const (
	campaignRefsQuery = `SELECT campaign.id, campaign.status,` +
		` campaign.resource_name, campaign.campaign_budget,` +
		` campaign.advertising_channel_type,` +
		` campaign.bidding_strategy_type, campaign.bidding_strategy,` +
		` campaign_budget.explicitly_shared` +
		` FROM campaign` +
		` WHERE campaign.status != 'REMOVED'`

	adGroupRefsQuery = `SELECT campaign.status, ad_group.id,` +
		` ad_group.status, ad_group.resource_name` +
		` FROM ad_group` +
		` WHERE ad_group.status != 'REMOVED'` +
		` AND campaign.status != 'REMOVED'`

	adRefsQuery = `SELECT campaign.status, ad_group.status,` +
		` ad_group_ad.status, ad_group_ad.resource_name,` +
		` ad_group_ad.ad.id, ad_group_ad.ad.resource_name` +
		` FROM ad_group_ad` +
		` WHERE ad_group_ad.status != 'REMOVED'` +
		` AND ad_group.status != 'REMOVED'` +
		` AND campaign.status != 'REMOVED'`

	keywordRefsQuery = `SELECT campaign.status, ad_group.id,` +
		` ad_group.status, ad_group_criterion.resource_name,` +
		` ad_group_criterion.status, ad_group_criterion.type,` +
		` ad_group_criterion.negative, ad_group_criterion.keyword.text,` +
		` ad_group_criterion.keyword.match_type` +
		` FROM ad_group_criterion` +
		` WHERE ad_group_criterion.type = 'KEYWORD'` +
		` AND ad_group_criterion.status != 'REMOVED'` +
		` AND ad_group.status != 'REMOVED'` +
		` AND campaign.status != 'REMOVED'`

	campaignKeywordRefsQuery = `SELECT campaign.id, campaign.status,` +
		` campaign_criterion.resource_name, campaign_criterion.type,` +
		` campaign_criterion.negative, campaign_criterion.keyword.text,` +
		` campaign_criterion.keyword.match_type` +
		` FROM campaign_criterion` +
		` WHERE campaign_criterion.type = 'KEYWORD'` +
		` AND campaign.status != 'REMOVED'`
)

// operation is an operation of a mutate request, as the JSON it is sent as.
type operation = map[string]any

// keywordRef is a keyword an object has, and the name to change it by.
type keywordRef struct {
	resource string
	text     string
	match    string
	negative bool
	paused   bool
}

// Apply implements [adfile.Platform]. It reads the names the API knows
// the changed objects by, then sends every change in one request, which the
// API carries out whole or not at all.
func (p *Platform) Apply(ctx context.Context, req adfile.ApplyRequest) (res adfile.ApplyResult, err error) {
	var (
		customerID, _      = req.Settings["customer_id"].(string)
		loginCustomerID, _ = req.Settings["login_customer_id"].(string)
	)
	search := func(query string) func(func(row, error) bool) {
		return p.search(ctx, searchRequest{
			CustomerID:      customerID,
			LoginCustomerID: loginCustomerID,
			Query:           query,
		})
	}
	// Each kind of name is read only when a change needs it.
	var (
		campaigns        map[string]row
		groups           map[string]row
		ads              map[string]row
		keywords         map[string][]keywordRef
		campaignKeywords map[string][]keywordRef
	)
	read := func(dst *map[string]row, query string, id func(row) integer) error {
		if *dst != nil {
			return nil
		}
		*dst = make(map[string]row)
		for r, err := range search(query) {
			if err != nil {
				return err
			}
			(*dst)[id(r).String()] = r
		}
		return nil
	}
	l := &lookups{
		search:     search,
		customerID: customerID,
		shared:     req.Shared,
		made:       make(map[string]string),
	}
	var (
		ops []operation

		// created is the objects the request creates: where in ops each
		// is created, and the name it has within the request, by which
		// what is under it refers to it.
		created   []creation
		temporary = make(map[string]string)
	)
	for _, c := range req.Changes {
		var (
			more []operation
			err  error
		)
		if c.Shared() {
			more, err = l.sharedOperations(c)
			if err != nil {
				return res, err
			}
			if c.Action == adfile.ActionCreate {
				created = append(created, creation{
					index: len(ops),
					kind:  c.Kind,
					path:  c.Path,
				})
			}
			ops = append(ops, more...)
			continue
		}
		if c.Action == adfile.ActionRemove {
			// The operation and the name of what it is on.
			var kind, resource string
			switch c.Kind {
			case adfile.KindCampaign:
				err = read(&campaigns, campaignRefsQuery, func(r row) integer {
					return r.Campaign.ID
				})
				kind, resource = "campaignOperation", campaigns[c.ID].Campaign.ResourceName
			case adfile.KindGroup:
				err = read(&groups, adGroupRefsQuery, func(r row) integer {
					return r.AdGroup.ID
				})
				kind, resource = "adGroupOperation", groups[c.ID].AdGroup.ResourceName
			case adfile.KindAd:
				// An ad is paused or removed where it is, in its ad group.
				err = read(&ads, adRefsQuery, func(r row) integer {
					return r.AdGroupAd.Ad.ID
				})
				kind, resource = "adGroupAdOperation", ads[c.ID].AdGroupAd.ResourceName
			}
			if err != nil {
				return res, err
			}
			if resource == "" {
				return res, fmt.Errorf(
					"google ads: %s %q is not in the account anymore",
					c.Kind, c.Path,
				)
			}
			ops = append(ops, operation{
				kind: operation{
					"remove": resource,
				},
			})
			continue
		}
		if c.Action == adfile.ActionCreate {
			var (
				resource string
				// at is where among the operations the one that creates
				// the object is.
				at int
			)
			switch c.Kind {
			case adfile.KindCampaign:
				// After its budget, where it has one of its own.
				more, resource, err = l.createCampaign(c)
				at = slices.IndexFunc(more, func(op operation) bool {
					_, is := op["campaignOperation"]
					return is
				})
			case adfile.KindGroup:
				// The campaign is there, or made earlier in the request,
				// as a search campaign.
				campaign, channel := temporary[parentPath(c.Path)], "SEARCH"
				if c.CampaignID != "" {
					err = read(&campaigns, campaignRefsQuery, func(r row) integer {
						return r.Campaign.ID
					})
					ref := campaigns[c.CampaignID].Campaign
					campaign, channel = ref.ResourceName, ref.AdvertisingChannelType
				}
				if err == nil {
					more, resource, err = l.createGroup(c, campaign, channel)
				}
			case adfile.KindAd:
				// The ad group is there, or made earlier in the request.
				group := temporary[parentPath(c.Path)]
				if c.ParentID != "" {
					err = read(&groups, adGroupRefsQuery, func(r row) integer {
						return r.AdGroup.ID
					})
					group = groups[c.ParentID].AdGroup.ResourceName
				}
				if err == nil {
					more, err = createAd(c, group)
				}
			}
			if err != nil {
				return res, err
			}
			created = append(created, creation{
				index: len(ops) + at,
				kind:  c.Kind,
				path:  c.Path,
			})
			temporary[c.Path] = resource
			ops = append(ops, more...)
			continue
		}
		switch c.Kind {
		case adfile.KindCampaign:
			err = read(&campaigns, campaignRefsQuery, func(r row) integer {
				return r.Campaign.ID
			})
			if err == nil && hasField(c, "negative_keywords") && campaignKeywords == nil {
				campaignKeywords = make(map[string][]keywordRef)
				for r, err := range search(campaignKeywordRefsQuery) {
					if err != nil {
						return res, err
					}
					k := r.CampaignCriterion
					id := r.Campaign.ID.String()
					campaignKeywords[id] = append(campaignKeywords[id], keywordRef{
						resource: k.ResourceName,
						text:     k.Keyword.Text,
						match:    lower(k.Keyword.MatchType),
						negative: k.Negative,
					})
				}
			}
			if err == nil {
				more, err = campaignOperations(c, campaigns, campaignKeywords[c.ID], l)
			}
		case adfile.KindGroup:
			err = read(&groups, adGroupRefsQuery, func(r row) integer {
				return r.AdGroup.ID
			})
			if err == nil && (hasField(c, "keywords") || hasField(c, "negative_keywords")) && keywords == nil {
				keywords = make(map[string][]keywordRef)
				for r, err := range search(keywordRefsQuery) {
					if err != nil {
						return res, err
					}
					k := r.AdGroupCriterion
					id := r.AdGroup.ID.String()
					keywords[id] = append(keywords[id], keywordRef{
						resource: k.ResourceName,
						text:     k.Keyword.Text,
						match:    lower(k.Keyword.MatchType),
						negative: k.Negative,
						paused:   k.Status == "PAUSED",
					})
				}
			}
			if err == nil {
				more, err = groupOperations(c, groups, keywords[c.ID], l)
			}
		case adfile.KindAd:
			err = read(&ads, adRefsQuery, func(r row) integer {
				return r.AdGroupAd.Ad.ID
			})
			if err == nil {
				more, err = adOperations(c, ads)
			}
		}
		if err != nil {
			return res, err
		}
		ops = append(ops, more...)
	}
	if len(ops) == 0 {
		return res, nil
	}
	body, err := json.Marshal(struct {
		MutateOperations []operation `json:"mutateOperations"`
		ValidateOnly     bool        `json:"validateOnly,omitempty"`
	}{
		MutateOperations: ops,
		ValidateOnly:     req.ValidateOnly,
	})
	if err != nil {
		return res, err
	}
	// The answer has, for each operation in order, the name of what it
	// made or changed, under a key that says which kind of thing that is.
	var answer struct {
		Responses []map[string]struct {
			ResourceName string `json:"resourceName"`
		} `json:"mutateOperationResponses"`
	}
	err = p.do(ctx, call{
		Name:            "mutate",
		Method:          http.MethodPost,
		Path:            "customers/" + url.PathEscape(customerID) + "/googleAds:mutate",
		LoginCustomerID: loginCustomerID,
		Body:            body,
	}, &answer)
	if err != nil || req.ValidateOnly {
		return res, err
	}
	res.IDs = make(map[string]string)
	for _, c := range created {
		var resource string
		if c.index < len(answer.Responses) {
			for _, r := range answer.Responses[c.index] {
				resource = r.ResourceName
			}
		}
		id := createdID(resource)
		if id == "" {
			return res, fmt.Errorf(
				"google ads: %s %q was created, but the answer does not say with which id: import the account again to find it",
				c.kind, c.path,
			)
		}
		res.IDs[c.path] = id
	}
	return res, nil
}

// creation is an object a request creates: the operation that creates it,
// by its place in the request, and the object's kind and path.
type creation struct {
	index int
	kind  string
	path  string
}

// createdID is the id in the name the API gives what it created: the last
// number of "customers/1/adGroups/23", and of "customers/1/adGroupAds/23~45"
// the ad's, 45.
func createdID(resource string) string {
	i := strings.LastIndexAny(resource, "/~")
	if i < 0 {
		return ""
	}
	return resource[i+1:]
}

// parentPath is the path of what an object is under.
func parentPath(path string) string {
	i := strings.LastIndexByte(path, '/')
	if i < 0 {
		return ""
	}
	return path[:i]
}

func hasField(c adfile.Change, name string) bool {
	return slices.ContainsFunc(c.Fields, func(f adfile.FieldChange) bool {
		return f.Name == name
	})
}

// update is an update of a resource in the making: the fields to set and
// the mask that names them.
type update struct {
	fields operation
	mask   []string
}

// set sets a field: path is its path in the API's own names, as a mask has
// them, "network_settings.target_search_network", and the body takes them
// in camel case.
func (u *update) set(path string, v any) {
	if u.fields == nil {
		u.fields = make(operation)
	}
	u.mask = append(u.mask, path)
	obj := u.fields
	names := strings.Split(path, ".")
	for _, name := range names[:len(names)-1] {
		next, _ := obj[camel(name)].(operation)
		if next == nil {
			next = make(operation)
			obj[camel(name)] = next
		}
		obj = next
	}
	obj[camel(names[len(names)-1])] = v
}

// clear leaves a field with no value: one that the mask names and the
// update does not have is cleared.
func (u *update) clear(path string) {
	if u.fields == nil {
		u.fields = make(operation)
	}
	u.mask = append(u.mask, path)
}

// setOrClear sets a field, or clears it where the configuration has it
// not set.
func (u *update) setOrClear(path string, v any) {
	if v == nil {
		u.clear(path)
		return
	}
	u.set(path, v)
}

// op is the update as an operation of a kind, on a resource, or nil when
// nothing was set.
func (u *update) op(kind, resource string) []operation {
	if len(u.mask) == 0 {
		return nil
	}
	u.fields["resourceName"] = resource
	return []operation{
		{
			kind: operation{
				"update":     u.fields,
				"updateMask": strings.Join(u.mask, ","),
			},
		},
	}
}

// camel is a name of the API in camel case: target_cpa_micros is
// targetCpaMicros.
func camel(name string) string {
	parts := strings.Split(name, "_")
	for i, p := range parts[1:] {
		parts[i+1] = strings.ToUpper(p[:1]) + p[1:]
	}
	return strings.Join(parts, "")
}

func campaignOperations(c adfile.Change, campaigns map[string]row, keywords []keywordRef, l *lookups) (ops []operation, err error) {
	ref, has := campaigns[c.ID]
	if !has {
		return nil, fmt.Errorf(
			"google ads: campaign %q is not in the account anymore",
			c.Path,
		)
	}
	// A target is a field of the strategy the campaign bids by.
	target := func(field string, strategies map[string]string) (string, error) {
		if ref.Campaign.BiddingStrategy != "" {
			return "", fmt.Errorf(
				"google ads: campaign %q: %s is set on the portfolio strategy the campaign shares, in Google Ads",
				c.Path, field,
			)
		}
		path, has := strategies[ref.Campaign.BiddingStrategyType]
		if !has {
			return "", fmt.Errorf(
				"google ads: campaign %q: %s is not a setting of the %s strategy",
				c.Path, field, lower(ref.Campaign.BiddingStrategyType),
			)
		}
		return path, nil
	}
	var (
		u update

		// before is what is made for the campaign to be given.
		before []operation
	)
	for _, f := range c.Fields {
		switch {
		case isTargetField(f.Name):
			more, err := l.targetOperations(c, f, ref.Campaign.ResourceName)
			if err != nil {
				return nil, err
			}
			ops = append(ops, more...)
			continue
		case isAssetField(f.Name):
			more, err := l.assetOperations(assetChange{
				kind:     "campaignAssetOperation",
				parent:   "campaign",
				resource: ref.Campaign.ResourceName,
				id:       c.ID,
				field:    f.Name,
				desired:  f.To,
			})
			if err != nil {
				return nil, err
			}
			ops = append(ops, more...)
			continue
		}
		switch f.Name {
		case "name":
			u.set("name", f.To)
		case "paused":
			u.set("status", status(f.To))
		case "tracking_template":
			u.set("tracking_url_template", f.To)
		case "url_suffix":
			u.set("final_url_suffix", f.To)
		case "networks":
			// Each network is on or off: one that is not listed is off.
			list, _ := f.To.([]any)
			for _, n := range []struct {
				name string
				path string
			}{
				{"google_search", "network_settings.target_google_search"},
				{"search_partners", "network_settings.target_search_network"},
				{"display", "network_settings.target_content_network"},
				{"partner_search", "network_settings.target_partner_search_network"},
			} {
				u.set(n.path, slices.Contains(list, any(n.name)))
			}
		case "eu_political_ads":
			// An answer that is not set is cleared, and whether one
			// that was given can be is Google's to say.
			switch said, _ := f.To.(bool); {
			case f.To == nil:
				u.clear("contains_eu_political_advertising")
			case said:
				u.set("contains_eu_political_advertising", "CONTAINS_EU_POLITICAL_ADVERTISING")
			default:
				u.set("contains_eu_political_advertising", "DOES_NOT_CONTAIN_EU_POLITICAL_ADVERTISING")
			}
		case "bidding.target_cpa":
			path, err := target(f.Name, map[string]string{
				"MAXIMIZE_CONVERSIONS": "maximize_conversions.target_cpa_micros",
				"TARGET_CPA":           "target_cpa.target_cpa_micros",
			})
			if err != nil {
				return nil, err
			}
			if f.To == nil {
				u.clear(path)
				continue
			}
			micros, err := parseMicros(f.To)
			if err != nil {
				return nil, fmt.Errorf(
					"google ads: campaign %q: %s: %w",
					c.Path, f.Name, err,
				)
			}
			u.set(path, micros)
		case "bidding.target_roas":
			path, err := target(f.Name, map[string]string{
				"MAXIMIZE_CONVERSION_VALUE": "maximize_conversion_value.target_roas",
				"TARGET_ROAS":               "target_roas.target_roas",
			})
			if err != nil {
				return nil, err
			}
			if f.To == nil {
				u.clear(path)
				continue
			}
			s, _ := f.To.(string)
			roas, err := strconv.ParseFloat(s, 64)
			if err != nil {
				return nil, fmt.Errorf(
					"google ads: campaign %q: %s: %w",
					c.Path, f.Name, err,
				)
			}
			u.set(path, roas)
		case "bidding.max_cpc":
			path, err := target(f.Name, map[string]string{
				"TARGET_SPEND": "target_spend.cpc_bid_ceiling_micros",
			})
			if err != nil {
				return nil, err
			}
			if f.To == nil {
				u.clear(path)
				continue
			}
			micros, err := parseMicros(f.To)
			if err != nil {
				return nil, fmt.Errorf(
					"google ads: campaign %q: %s: %w",
					c.Path, f.Name, err,
				)
			}
			u.set(path, micros)
		case "budget":
			// One that campaigns share is the campaign's by its name.
			if obj, _ := f.To.(map[string]any); namesShared(f.To) {
				name, _ := obj["shared"].(string)
				budget, err := l.sharedResource(sectionBudgets, name)
				if err != nil {
					return nil, err
				}
				u.set("campaign_budget", budget)
				continue
			}
			s := ownBudget(f.To)
			amount, period, _ := strings.Cut(s, "/")
			if period != "day" {
				return nil, fmt.Errorf(
					"google ads: campaign %q: budget %q: want an amount a day, as 100/day",
					c.Path, s,
				)
			}
			micros, err := parseMicros(amount)
			if err != nil {
				return nil, fmt.Errorf(
					"google ads: campaign %q: budget: %w",
					c.Path, err,
				)
			}
			// A campaign that leaves a budget it shares takes one of
			// its own, made before the campaign is given it: a shared
			// budget never becomes one campaign's.
			if ref.CampaignBudget.ExplicitlyShared {
				l.temporary--
				budget := fmt.Sprintf("customers/%s/campaignBudgets/%d", l.customerID, l.temporary)
				name := ref.Campaign.Name
				before = append(before, operation{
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
				u.set("campaign_budget", budget)
				continue
			}
			var b update
			b.set("amount_micros", micros)
			ops = append(ops, b.op("campaignBudgetOperation", ref.Campaign.CampaignBudget)...)
		case "negative_keywords":
			ops = append(ops, keywordOperations(keywordChange{
				kind:     "campaignCriterionOperation",
				parent:   "campaign",
				resource: ref.Campaign.ResourceName,
				negative: true,
				desired:  ownKeywords(f.To),
				live:     keywords,
			})...)
			more, err := l.linkOperations(ref.Campaign.ResourceName, c.ID, f.From, f.To)
			if err != nil {
				return nil, err
			}
			ops = append(ops, more...)
		}
	}
	ops = append(u.op("campaignOperation", ref.Campaign.ResourceName), ops...)
	return append(before, ops...), nil
}

func groupOperations(c adfile.Change, groups map[string]row, keywords []keywordRef, l *lookups) (ops []operation, err error) {
	ref, has := groups[c.ID]
	if !has {
		return nil, fmt.Errorf(
			"google ads: ad group %q is not in the account anymore",
			c.Path,
		)
	}
	var u update
	for _, f := range c.Fields {
		if isAssetField(f.Name) {
			more, err := l.assetOperations(assetChange{
				kind:     "adGroupAssetOperation",
				parent:   "adGroup",
				resource: ref.AdGroup.ResourceName,
				id:       c.ID,
				field:    f.Name,
				desired:  f.To,
			})
			if err != nil {
				return nil, err
			}
			ops = append(ops, more...)
			continue
		}
		switch f.Name {
		case "name":
			u.set("name", f.To)
		case "paused":
			u.set("status", status(f.To))
		case "tracking_template":
			u.set("tracking_url_template", f.To)
		case "url_suffix":
			u.set("final_url_suffix", f.To)
		case "cpc":
			if f.To == nil {
				u.clear("cpc_bid_micros")
				continue
			}
			micros, err := parseMicros(f.To)
			if err != nil {
				return nil, fmt.Errorf(
					"google ads: ad group %q: cpc: %w",
					c.Path, err,
				)
			}
			u.set("cpc_bid_micros", micros)
		case "keywords", "negative_keywords":
			ops = append(ops, keywordOperations(keywordChange{
				kind:     "adGroupCriterionOperation",
				parent:   "adGroup",
				resource: ref.AdGroup.ResourceName,
				negative: f.Name == "negative_keywords",
				desired:  f.To,
				live:     keywords,
			})...)
		}
	}
	return append(u.op("adGroupOperation", ref.AdGroup.ResourceName), ops...), nil
}

func adOperations(c adfile.Change, ads map[string]row) (ops []operation, err error) {
	ref, has := ads[c.ID]
	if !has {
		return nil, fmt.Errorf(
			"google ads: ad %q is not in the account anymore",
			c.Path,
		)
	}
	// The status is of the ad in its ad group; the rest is the ad's own.
	var link, ad update
	for _, f := range c.Fields {
		switch f.Name {
		case "paused":
			link.set("status", status(f.To))
		case "url":
			ad.set("final_urls", []any{f.To})
		case "tracking_template":
			ad.setOrClear("tracking_url_template", f.To)
		case "url_suffix":
			ad.setOrClear("final_url_suffix", f.To)
		case "path1", "path2":
			ad.setOrClear("responsive_search_ad."+f.Name, f.To)
		case "headlines", "descriptions":
			ad.set("responsive_search_ad."+f.Name, textAssets(f.Name, f.To))
		}
	}
	ops = append(ops, link.op("adGroupAdOperation", ref.AdGroupAd.ResourceName)...)
	ops = append(ops, ad.op("adOperation", ref.AdGroupAd.Ad.ResourceName)...)
	return ops, nil
}

// textAssets is headlines or descriptions as the API takes them, a pin as
// the position's name there: HEADLINE_1.
func textAssets(field string, v any) []any {
	list, _ := v.([]any)
	assets := make([]any, len(list))
	for i, e := range list {
		text, _ := e.(map[string]any)
		asset := operation{
			"text": text["text"],
		}
		if pin, has := text["pin"].(int64); has {
			asset["pinnedField"] = fmt.Sprintf(
				"%s_%d",
				strings.ToUpper(strings.TrimSuffix(field, "s")), pin,
			)
		}
		assets[i] = asset
	}
	return assets
}

// keywordChange describes the keywords a campaign or an ad group is to
// have, of those to match or of those to exclude, and the ones it has.
type keywordChange struct {
	// kind is the operation's, and parent the field of a criterion that
	// names what it is of, whose name is resource.
	kind     string
	parent   string
	resource string

	// negative says which keywords these are: those to exclude.
	negative bool

	// desired is the field's value in the configuration.
	desired any

	// live is the keywords of both sorts the object has.
	live []keywordRef
}

// keywordOperations makes the keywords of an object those the configuration
// lists: it removes the ones that are not listed, adds the ones that are
// not there and pauses or resumes the rest. A keyword is its text and match
// type, which the API does not let change, so another text is another
// keyword.
func keywordOperations(c keywordChange) (ops []operation) {
	list, _ := c.desired.([]any)
	kept := make([]bool, len(list))
	for _, l := range c.live {
		if l.negative != c.negative {
			continue
		}
		i := slices.IndexFunc(list, func(e any) bool {
			k, _ := e.(map[string]any)
			return k["text"] == l.text && k["match"] == l.match
		})
		if i < 0 {
			ops = append(ops, operation{
				c.kind: operation{
					"remove": l.resource,
				},
			})
			continue
		}
		kept[i] = true
		k, _ := list[i].(map[string]any)
		if paused, _ := k["paused"].(bool); paused != l.paused && !c.negative {
			var u update
			u.set("status", status(paused))
			ops = append(ops, u.op(c.kind, l.resource)...)
		}
	}
	for i, e := range list {
		if kept[i] {
			continue
		}
		k, _ := e.(map[string]any)
		match, _ := k["match"].(string)
		create := operation{
			c.parent: c.resource,
			"keyword": operation{
				"text":      k["text"],
				"matchType": strings.ToUpper(match),
			},
		}
		if c.negative {
			create["negative"] = true
		} else {
			create["status"] = status(k["paused"])
		}
		ops = append(ops, operation{
			c.kind: operation{
				"create": create,
			},
		})
	}
	return ops
}

// status is the API's status of an object that is paused or is not.
func status(paused any) string {
	if p, _ := paused.(bool); p {
		return "PAUSED"
	}
	return "ENABLED"
}

// parseMicros is a decimal amount in micros, exactly: "2.5" is 2500000.
func parseMicros(v any) (int64, error) {
	s, _ := v.(string)
	whole, frac, _ := strings.Cut(s, ".")
	if len(frac) > 6 {
		return 0, fmt.Errorf(
			"%q has more than six decimal places",
			s,
		)
	}
	frac += strings.Repeat("0", 6-len(frac))
	n, err := strconv.ParseInt(whole+frac, 10, 64)
	if err != nil {
		return 0, fmt.Errorf(
			"%q is not an amount",
			s,
		)
	}
	return n, nil
}
