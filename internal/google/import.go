package google

import (
	"context"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"adfile.dev/adfile"
	"adfile.dev/adfile/iso"
)

var _ adfile.Platform = (*Platform)(nil)

// Schema implements [adfile.Platform].
func (p *Platform) Schema() adfile.PlatformSchema {
	return schema
}

// The queries of an import. Removed objects are left out, and so is
// everything under one; rows come in the order the objects were created.
// Every field a query filters on is selected too: the API refuses some
// queries that filter on a field of another resource without selecting it.
const (
	campaignsQuery = `SELECT campaign.id, campaign.name, campaign.status,` +
		` campaign.advertising_channel_type, campaign.bidding_strategy_type,` +
		` campaign.bidding_strategy,` +
		` campaign.maximize_conversions.target_cpa_micros,` +
		` campaign.maximize_conversion_value.target_roas,` +
		` campaign.target_cpa.target_cpa_micros,` +
		` campaign.target_roas.target_roas,` +
		` campaign.target_spend.cpc_bid_ceiling_micros,` +
		` campaign.network_settings.target_google_search,` +
		` campaign.network_settings.target_search_network,` +
		` campaign.network_settings.target_content_network,` +
		` campaign.network_settings.target_partner_search_network,` +
		` campaign.tracking_url_template, campaign.final_url_suffix,` +
		` campaign.contains_eu_political_advertising,` +
		` campaign_budget.id, campaign_budget.amount_micros,` +
		` campaign_budget.period, campaign_budget.explicitly_shared` +
		` FROM campaign` +
		` WHERE campaign.status != 'REMOVED'` +
		` ORDER BY campaign.id`

	// sharedBudgetsQuery reads the budgets made to be shared, whether a
	// campaign has one or not yet.
	sharedBudgetsQuery = `SELECT campaign_budget.id, campaign_budget.name,` +
		` campaign_budget.amount_micros, campaign_budget.period` +
		` FROM campaign_budget` +
		` WHERE campaign_budget.explicitly_shared = TRUE` +
		` AND campaign_budget.status != 'REMOVED'` +
		` ORDER BY campaign_budget.id`

	// The lists of negative keywords that campaigns share: of the types
	// of a shared set, that one alone.
	sharedSetsQuery = `SELECT shared_set.id, shared_set.name` +
		` FROM shared_set` +
		` WHERE shared_set.type = 'NEGATIVE_KEYWORDS'` +
		` AND shared_set.status != 'REMOVED'` +
		` ORDER BY shared_set.id`

	sharedCriteriaQuery = `SELECT shared_set.id,` +
		` shared_criterion.keyword.text,` +
		` shared_criterion.keyword.match_type` +
		` FROM shared_criterion` +
		` WHERE shared_criterion.type = 'KEYWORD'` +
		` AND shared_set.type = 'NEGATIVE_KEYWORDS'` +
		` AND shared_set.status != 'REMOVED'` +
		` ORDER BY shared_criterion.criterion_id`

	campaignSharedSetsQuery = `SELECT campaign.id, shared_set.id` +
		` FROM campaign_shared_set` +
		` WHERE campaign_shared_set.status != 'REMOVED'` +
		` AND shared_set.type = 'NEGATIVE_KEYWORDS'` +
		` AND campaign.status != 'REMOVED'` +
		` ORDER BY shared_set.id`

	campaignCriteriaQuery = `SELECT campaign.id, campaign.status,` +
		` campaign_criterion.type,` +
		` campaign_criterion.negative,` +
		` campaign_criterion.location.geo_target_constant,` +
		` campaign_criterion.language.language_constant,` +
		` campaign_criterion.keyword.text,` +
		` campaign_criterion.keyword.match_type` +
		` FROM campaign_criterion` +
		` WHERE campaign_criterion.type IN ('LOCATION', 'LANGUAGE', 'KEYWORD')` +
		` AND campaign.status != 'REMOVED'` +
		` ORDER BY campaign_criterion.criterion_id`

	adGroupsQuery = `SELECT campaign.id, campaign.status,` +
		` ad_group.id, ad_group.name,` +
		` ad_group.status, ad_group.cpc_bid_micros,` +
		` ad_group.tracking_url_template, ad_group.final_url_suffix` +
		` FROM ad_group` +
		` WHERE ad_group.status != 'REMOVED'` +
		` AND campaign.status != 'REMOVED'` +
		` ORDER BY ad_group.id`

	keywordsQuery = `SELECT campaign.status, ad_group.id, ad_group.status,` +
		` ad_group_criterion.status,` +
		` ad_group_criterion.negative, ad_group_criterion.keyword.text,` +
		` ad_group_criterion.keyword.match_type` +
		` FROM ad_group_criterion` +
		` WHERE ad_group_criterion.type = 'KEYWORD'` +
		` AND ad_group_criterion.status != 'REMOVED'` +
		` AND ad_group.status != 'REMOVED'` +
		` AND campaign.status != 'REMOVED'` +
		` ORDER BY ad_group_criterion.criterion_id`

	adsQuery = `SELECT campaign.status, ad_group.id, ad_group.status,` +
		` ad_group_ad.status, ad_group_ad.ad.id,` +
		` ad_group_ad.ad.type, ad_group_ad.ad.final_urls,` +
		` ad_group_ad.ad.tracking_url_template,` +
		` ad_group_ad.ad.final_url_suffix,` +
		` ad_group_ad.ad.responsive_search_ad.headlines,` +
		` ad_group_ad.ad.responsive_search_ad.descriptions,` +
		` ad_group_ad.ad.responsive_search_ad.path1,` +
		` ad_group_ad.ad.responsive_search_ad.path2` +
		` FROM ad_group_ad` +
		` WHERE ad_group_ad.status != 'REMOVED'` +
		` AND ad_group.status != 'REMOVED'` +
		` AND campaign.status != 'REMOVED'` +
		` ORDER BY ad_group_ad.ad.id`

	// The sitelinks, callouts and structured snippets of campaigns and of ad
	// groups, and those of the account, which are only counted.
	campaignAssetsQuery = `SELECT campaign.id, campaign.status,` +
		` campaign_asset.status, campaign_asset.field_type,` +
		assetFields +
		` FROM campaign_asset` +
		` WHERE campaign_asset.field_type IN (` + assetTypes + `)` +
		` AND campaign_asset.status != 'REMOVED'` +
		` AND campaign.status != 'REMOVED'` +
		` ORDER BY asset.id`

	adGroupAssetsQuery = `SELECT campaign.status, ad_group.id,` +
		` ad_group.status, ad_group_asset.status, ad_group_asset.field_type,` +
		assetFields +
		` FROM ad_group_asset` +
		` WHERE ad_group_asset.field_type IN (` + assetTypes + `)` +
		` AND ad_group_asset.status != 'REMOVED'` +
		` AND ad_group.status != 'REMOVED'` +
		` AND campaign.status != 'REMOVED'` +
		` ORDER BY asset.id`

	accountAssetsQuery = `SELECT asset.id, customer_asset.status,` +
		` customer_asset.field_type` +
		` FROM customer_asset` +
		` WHERE customer_asset.field_type IN (` + assetTypes + `)` +
		` AND customer_asset.status != 'REMOVED'`

	assetTypes = `'SITELINK', 'CALLOUT', 'STRUCTURED_SNIPPET', 'AD_IMAGE'`

	assetFields = ` asset.id, asset.name, asset.final_urls,` +
		` asset.image_asset.mime_type, asset.image_asset.full_size.url,` +
		` asset.sitelink_asset.link_text,` +
		` asset.sitelink_asset.description1,` +
		` asset.sitelink_asset.description2,` +
		` asset.callout_asset.callout_text,` +
		` asset.structured_snippet_asset.header,` +
		` asset.structured_snippet_asset.values`

	// accountQuery reads the tracking the account sets for every campaign.
	accountQuery = `SELECT customer.tracking_url_template,` +
		` customer.final_url_suffix` +
		` FROM customer`

	languagesQuery = `SELECT language_constant.id, language_constant.code` +
		` FROM language_constant`

	// locationsQuery takes the ids to look up.
	locationsQuery = `SELECT geo_target_constant.id,` +
		` geo_target_constant.country_code,` +
		` geo_target_constant.canonical_name,` +
		` geo_target_constant.target_type` +
		` FROM geo_target_constant` +
		` WHERE geo_target_constant.id IN (%s)`
)

// Import implements [adfile.Platform]. It reads every campaign of the
// account that is not removed, with its location and language targets, its
// ad groups, their keywords and their responsive search ads. Ads of another
// type are skipped.
func (p *Platform) Import(ctx context.Context, req adfile.ImportRequest) (res adfile.ImportResult, err error) {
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

	type campaign struct {
		node   adfile.TreeCampaign
		block  adfile.Block
		groups []integer

		// manual says that the campaign bids what its ad groups say; any
		// other strategy sets the bids itself and ignores theirs.
		manual bool
	}
	type group struct {
		campaign integer
		node     adfile.TreeGroup
		block    adfile.Block
	}
	var (
		campaigns   = make(map[integer]*campaign)
		campaignIDs []integer
		groups      = make(map[integer]*group)
	)
	for r, err := range search(campaignsQuery) {
		if err != nil {
			return res, err
		}
		block := adfile.Block{
			"account": req.Account,
			"name":    r.Campaign.Name,
			"type":    lower(r.Campaign.AdvertisingChannelType),
		}
		if r.Campaign.Status == "PAUSED" {
			block["paused"] = true
		}
		// A budget made to be shared is an object of its own, which the
		// campaign names; any other is the campaign's, and its amount.
		switch {
		case r.CampaignBudget.ExplicitlyShared:
			block["budget"] = adfile.Block{
				"shared": r.CampaignBudget.ID.String(),
			}
		case r.CampaignBudget.AmountMicros != 0:
			block["budget"] = adfile.Block{
				"amount": budget(r.CampaignBudget.AmountMicros, r.CampaignBudget.Period),
			}
		}
		if r.Campaign.BiddingStrategyType != "" {
			block["bidding"] = bidding(r)
		}
		if r.Campaign.BiddingStrategy != "" {
			res.Skipped = append(res.Skipped, fmt.Sprintf(
				"campaign %q: the settings of its portfolio bidding strategy",
				r.Campaign.Name,
			))
		}
		if list := networks(r); list != nil {
			block["networks"] = list
		}
		// A campaign made before Google asked has no answer, and gets
		// none here.
		switch r.Campaign.ContainsEUPoliticalAdvertising {
		case "CONTAINS_EU_POLITICAL_ADVERTISING":
			block["eu_political_ads"] = true
		case "DOES_NOT_CONTAIN_EU_POLITICAL_ADVERTISING":
			block["eu_political_ads"] = false
		}
		tracking(block, r.Campaign.TrackingURLTemplate, r.Campaign.FinalURLSuffix)
		strategy := r.Campaign.BiddingStrategyType
		campaigns[r.Campaign.ID] = &campaign{
			node: adfile.TreeCampaign{
				ID:   r.Campaign.ID.String(),
				Name: r.Campaign.Name,
			},
			block:  block,
			manual: strategy == "MANUAL_CPC" || strategy == "ENHANCED_CPC",
		}
		campaignIDs = append(campaignIDs, r.Campaign.ID)
	}

	// Location and language targets name constants, looked up afterwards.
	type target struct {
		campaign integer
		constant integer
		negative bool
	}
	var locations, languages []target
	for r, err := range search(campaignCriteriaQuery) {
		if err != nil {
			return res, err
		}
		c := r.CampaignCriterion
		switch c.Type {
		case "LOCATION":
			id, err := constantID(c.Location.GeoTargetConstant)
			if err != nil {
				return res, err
			}
			locations = append(locations, target{
				campaign: r.Campaign.ID,
				constant: id,
				negative: c.Negative,
			})
		case "LANGUAGE":
			id, err := constantID(c.Language.LanguageConstant)
			if err != nil {
				return res, err
			}
			languages = append(languages, target{
				campaign: r.Campaign.ID,
				constant: id,
			})
		case "KEYWORD":
			// A keyword on a campaign is always one to exclude.
			campaign, has := campaigns[r.Campaign.ID]
			if !has || !c.Negative {
				continue
			}
			list, _ := campaign.block["negative_keywords"].([]any)
			campaign.block["negative_keywords"] = append(list, adfile.Block{
				"text":  c.Keyword.Text,
				"match": lower(c.Keyword.MatchType),
			})
		}
	}
	// An image the configuration has is named by its reference there; one
	// it does not have, by its id, and is returned to make a file of.
	var (
		images   = make(map[string]string)
		imageIDs []string
	)
	image := func(r row) string {
		id := r.Asset.ID.String()
		if ref, has := req.Assets[id]; has {
			return ref
		}
		if _, seen := images[id]; !seen {
			images[id] = r.Asset.ImageAsset.FullSize.URL
			imageIDs = append(imageIDs, id)
			res.Assets = append(res.Assets, adfile.ImportedAsset{
				ID:   id,
				Name: r.Asset.Name,
				Ext:  imageExt(r.Asset.ImageAsset.MimeType),
			})
		}
		return id
	}
	// An image is named and no more, so that one is paused is said here.
	pausedImage := func(link assetLink, where string) {
		if link.FieldType == "AD_IMAGE" && link.Status == "PAUSED" {
			res.Skipped = append(res.Skipped, where+": that an image of it is paused")
		}
	}
	for r, err := range search(campaignAssetsQuery) {
		if err != nil {
			return res, err
		}
		c, has := campaigns[r.Campaign.ID]
		if !has {
			continue
		}
		addAsset(c.block, r, r.CampaignAsset, image)
		pausedImage(r.CampaignAsset, fmt.Sprintf("campaign %q", c.node.Name))
	}

	// What the account sets for every campaign has no place in the
	// configuration yet, so it is said to be there.
	accountAssets := make(map[string]int)
	for r, err := range search(accountAssetsQuery) {
		if err != nil {
			return res, err
		}
		accountAssets[assetField(r.CustomerAsset.FieldType)]++
	}
	for _, field := range slices.Sorted(maps.Keys(accountAssets)) {
		res.Skipped = append(res.Skipped, fmt.Sprintf(
			"%d %s set on the account, not on a campaign or an ad group",
			accountAssets[field], field,
		))
	}
	for r, err := range search(accountQuery) {
		if err != nil {
			return res, err
		}
		if r.Customer.TrackingURLTemplate != "" {
			res.Skipped = append(res.Skipped, "the tracking template of the account")
		}
		if r.Customer.FinalURLSuffix != "" {
			res.Skipped = append(res.Skipped, "the url suffix of the account")
		}
	}
	if len(languages) > 0 {
		codes := make(map[integer]string)
		for r, err := range search(languagesQuery) {
			if err != nil {
				return res, err
			}
			codes[r.LanguageConstant.ID] = r.LanguageConstant.Code
		}
		for _, t := range languages {
			c, has := campaigns[t.campaign]
			if !has {
				continue
			}
			code, has := codes[t.constant]
			if !has {
				return res, fmt.Errorf(
					"google ads: campaign %q targets unknown language constant %d",
					c.node.Name, t.constant,
				)
			}
			l, ok := languageOf(code)
			if !ok {
				res.Skipped = append(res.Skipped, fmt.Sprintf(
					"campaign %q: the language %q, which is no one language of ISO 639-1",
					c.node.Name, code,
				))
				continue
			}
			c.node.Campaign.Languages = append(c.node.Campaign.Languages, l)
		}
	}
	if len(locations) > 0 {
		var ids []string
		for _, t := range locations {
			id := strconv.FormatInt(int64(t.constant), 10)
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
		type constant struct {
			country bool
			code    string
			name    string
		}
		constants := make(map[integer]constant)
		for r, err := range search(fmt.Sprintf(locationsQuery, strings.Join(ids, ", "))) {
			if err != nil {
				return res, err
			}
			g := r.GeoTargetConstant
			constants[g.ID] = constant{
				country: g.TargetType == "Country",
				code:    g.CountryCode,
				name:    g.CanonicalName,
			}
		}
		for _, t := range locations {
			c, has := campaigns[t.campaign]
			if !has {
				continue
			}
			g := constants[t.constant]
			// A country the standard does not have is a location as any
			// other, by its id.
			country, err := iso.ParseCountry(iso.Alpha2, g.code)
			if g.country && !t.negative && err == nil {
				c.node.Campaign.Geo = append(c.node.Campaign.Geo, country)
				continue
			}
			location := adfile.Block{
				"id": int64(t.constant),
			}
			if g.name != "" {
				location["name"] = g.name
			}
			field := "locations"
			if t.negative {
				field = "excluded_locations"
			}
			list, _ := c.block[field].([]any)
			c.block[field] = append(list, location)
		}
	}

	for r, err := range search(adGroupsQuery) {
		if err != nil {
			return res, err
		}
		c, has := campaigns[r.Campaign.ID]
		if !has {
			continue
		}
		block := adfile.Block{
			"name": r.AdGroup.Name,
		}
		if r.AdGroup.Status == "PAUSED" {
			block["paused"] = true
		}
		// Under automated bidding the ad group's bid is a placeholder the
		// campaign ignores, and is left out.
		if c.manual && r.AdGroup.CPCBidMicros != 0 {
			block["cpc"] = decimal(r.AdGroup.CPCBidMicros)
		}
		tracking(block, r.AdGroup.TrackingURLTemplate, r.AdGroup.FinalURLSuffix)
		groups[r.AdGroup.ID] = &group{
			campaign: r.Campaign.ID,
			node: adfile.TreeGroup{
				ID:   r.AdGroup.ID.String(),
				Name: r.AdGroup.Name,
			},
			block: block,
		}
		c.groups = append(c.groups, r.AdGroup.ID)
	}

	for r, err := range search(keywordsQuery) {
		if err != nil {
			return res, err
		}
		g, has := groups[r.AdGroup.ID]
		if !has {
			continue
		}
		k := r.AdGroupCriterion
		keyword := adfile.Block{
			"text":  k.Keyword.Text,
			"match": lower(k.Keyword.MatchType),
		}
		if k.Status == "PAUSED" {
			keyword["paused"] = true
		}
		field := "keywords"
		if k.Negative {
			field = "negative_keywords"
		}
		list, _ := g.block[field].([]any)
		g.block[field] = append(list, keyword)
	}

	for r, err := range search(adGroupAssetsQuery) {
		if err != nil {
			return res, err
		}
		g, has := groups[r.AdGroup.ID]
		if !has {
			continue
		}
		addAsset(g.block, r, r.AdGroupAsset, image)
		pausedImage(r.AdGroupAsset, fmt.Sprintf(
			"campaign %q, ad group %q",
			campaigns[g.campaign].node.Name, g.node.Name,
		))
	}
	if req.Download {
		for i := range res.Assets {
			res.Assets[i].Data, err = download(ctx, images[res.Assets[i].ID])
			if err != nil {
				return res, err
			}
		}
	}

	for r, err := range search(adsQuery) {
		if err != nil {
			return res, err
		}
		g, has := groups[r.AdGroup.ID]
		if !has {
			continue
		}
		ad := r.AdGroupAd.Ad
		if ad.Type != "RESPONSIVE_SEARCH_AD" {
			res.Skipped = append(res.Skipped, fmt.Sprintf(
				"campaign %q, ad group %q: ad %d of type %s",
				campaigns[g.campaign].node.Name, g.node.Name, ad.ID, lower(ad.Type),
			))
			continue
		}
		block := adfile.Block{
			"type": lower(ad.Type),
		}
		if r.AdGroupAd.Status == "PAUSED" {
			block["paused"] = true
		}
		rsa := ad.ResponsiveSearchAd
		if list := texts(rsa.Headlines); list != nil {
			block["headlines"] = list
		}
		if list := texts(rsa.Descriptions); list != nil {
			block["descriptions"] = list
		}
		if rsa.Path1 != "" {
			block["path1"] = rsa.Path1
		}
		if rsa.Path2 != "" {
			block["path2"] = rsa.Path2
		}
		tracking(block, ad.TrackingURLTemplate, ad.FinalURLSuffix)
		node := adfile.TreeAd{
			ID:   ad.ID.String(),
			Name: "ad",
			Ad: adfile.Ad{
				Platforms: map[string]adfile.Block{
					Name: block,
				},
			},
		}
		if len(rsa.Headlines) > 0 {
			node.Name = rsa.Headlines[0].Text
		}
		if len(ad.FinalURLs) > 0 {
			node.Ad.URL = ad.FinalURLs[0]
		}
		if len(ad.FinalURLs) > 1 {
			res.Skipped = append(res.Skipped, fmt.Sprintf(
				"campaign %q, ad group %q: ad %d: final urls after the first",
				campaigns[g.campaign].node.Name, g.node.Name, ad.ID,
			))
		}
		g.node.Ads = append(g.node.Ads, node)
	}

	// What campaigns share: the budgets made to be shared, and the lists
	// of negative keywords with the campaigns each is of. A campaign's
	// block names one by its id.
	for r, err := range search(sharedBudgetsQuery) {
		if err != nil {
			return res, err
		}
		b := r.CampaignBudget
		res.Tree.Shared = append(res.Tree.Shared, adfile.TreeShared{
			Section:  sectionBudgets,
			Kind:     kindBudget,
			Platform: Name,
			ID:       b.ID.String(),
			Name:     b.Name,
			Block: adfile.Block{
				"account": req.Account,
				"name":    b.Name,
				"amount":  budget(b.AmountMicros, b.Period),
			},
		})
	}
	lists := make(map[integer]adfile.Block)
	for r, err := range search(sharedSetsQuery) {
		if err != nil {
			return res, err
		}
		block := adfile.Block{
			"account": req.Account,
			"name":    r.SharedSet.Name,
		}
		lists[r.SharedSet.ID] = block
		res.Tree.Shared = append(res.Tree.Shared, adfile.TreeShared{
			Section:  sectionNegativeKeywords,
			Kind:     kindNegativeKeywordList,
			Platform: Name,
			ID:       r.SharedSet.ID.String(),
			Name:     r.SharedSet.Name,
			Block:    block,
		})
	}
	for r, err := range search(sharedCriteriaQuery) {
		if err != nil {
			return res, err
		}
		block, has := lists[r.SharedSet.ID]
		if !has {
			continue
		}
		keywords, _ := block["keywords"].([]any)
		block["keywords"] = append(keywords, adfile.Block{
			"text":  r.SharedCriterion.Keyword.Text,
			"match": lower(r.SharedCriterion.Keyword.MatchType),
		})
	}
	for r, err := range search(campaignSharedSetsQuery) {
		if err != nil {
			return res, err
		}
		campaign, has := campaigns[r.Campaign.ID]
		if _, list := lists[r.SharedSet.ID]; !has || !list {
			continue
		}
		negatives, _ := campaign.block["negative_keywords"].([]any)
		campaign.block["negative_keywords"] = append(negatives, adfile.Block{
			"shared": r.SharedSet.ID.String(),
		})
	}

	for _, id := range campaignIDs {
		c := campaigns[id]
		c.node.Campaign.Platforms = map[string]adfile.Block{
			Name: c.block,
		}
		for _, id := range c.groups {
			g := groups[id]
			g.node.Group.Platforms = map[string]adfile.Block{
				Name: g.block,
			}
			c.node.Groups = append(c.node.Groups, g.node)
		}
		res.Tree.Campaigns = append(res.Tree.Campaigns, c.node)
	}
	return res, nil
}

// bidding is a campaign's bidding block: the strategy and the targets it is
// given, whichever of the API's strategy messages holds them.
func bidding(r row) adfile.Block {
	c := r.Campaign
	block := adfile.Block{
		"strategy": lower(c.BiddingStrategyType),
	}
	if cpa := max(c.MaximizeConversions.TargetCPAMicros, c.TargetCPA.TargetCPAMicros); cpa != 0 {
		block["target_cpa"] = decimal(cpa)
	}
	if roas := max(c.MaximizeConversionValue.TargetROAS, c.TargetROAS.TargetROAS); roas != 0 {
		block["target_roas"] = strconv.FormatFloat(roas, 'f', -1, 64)
	}
	if ceiling := c.TargetSpend.CPCBidCeilingMicros; ceiling != 0 {
		block["max_cpc"] = decimal(ceiling)
	}
	return block
}

// networks is where a campaign's ads are served, nil when the API says
// nothing of it.
func networks(r row) (list []any) {
	n := r.Campaign.NetworkSettings
	if n.TargetGoogleSearch {
		list = append(list, "google_search")
	}
	if n.TargetSearchNetwork {
		list = append(list, "search_partners")
	}
	if n.TargetContentNetwork {
		list = append(list, "display")
	}
	if n.TargetPartnerSearchNetwork {
		list = append(list, "partner_search")
	}
	return list
}

// texts is the headlines or the descriptions of a responsive search ad,
// each with the position it is pinned to, if any: the number that ends the
// API's HEADLINE_1 or DESCRIPTION_2.
func texts(assets []textAsset) (list []any) {
	for _, a := range assets {
		text := adfile.Block{
			"text": a.Text,
		}
		_, position, pinned := strings.Cut(a.PinnedField, "_")
		if n, err := strconv.ParseInt(position, 10, 64); pinned && err == nil {
			text["pin"] = n
		}
		list = append(list, text)
	}
	return list
}

// tracking adds to a block the tracking its object sets, where it sets any.
func tracking(block adfile.Block, template, suffix string) {
	if template != "" {
		block["tracking_template"] = template
	}
	if suffix != "" {
		block["url_suffix"] = suffix
	}
}

// assetField is the field of a block that holds the assets of a type.
func assetField(fieldType string) string {
	switch fieldType {
	case "SITELINK":
		return "sitelinks"
	case "CALLOUT":
		return "callouts"
	case "STRUCTURED_SNIPPET":
		return "snippets"
	case "AD_IMAGE":
		return "images"
	}
	return lower(fieldType)
}

// addAsset adds the asset of a row to the block of the campaign or the ad
// group it is linked to. An image is added as what image names it by.
func addAsset(block adfile.Block, r row, link assetLink, image func(row) string) {
	field := assetField(link.FieldType)
	list, _ := block[field].([]any)
	if link.FieldType == "AD_IMAGE" {
		block[field] = append(list, image(r))
		return
	}
	asset, ok := assetBlock(r, link.FieldType)
	if !ok {
		return
	}
	if link.Status == "PAUSED" {
		asset["paused"] = true
	}
	block[field] = append(list, asset)
}

// imageExt is the extension of a file of an image of a MIME type, as the
// API names the types.
func imageExt(mimeType string) string {
	switch mimeType {
	case "IMAGE_PNG":
		return ".png"
	case "IMAGE_GIF":
		return ".gif"
	}
	return ".jpg"
}

// download returns what is at a URL: the content of an image the API names
// by where it is served.
func download(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf(
			"google ads: download %s: %s",
			url, resp.Status,
		)
	}
	return io.ReadAll(resp.Body)
}

// constantID is the id at the end of a constant's resource name, such as
// "geoTargetConstants/2840".
func constantID(resource string) (integer, error) {
	_, id, _ := strings.Cut(resource, "/")
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return 0, fmt.Errorf(
			"google ads: unexpected resource name: %q",
			resource,
		)
	}
	return integer(n), nil
}

// budget is a budget as the configuration writes it: "100/day".
func budget(micros integer, period string) string {
	unit := lower(period)
	if period == "DAILY" {
		unit = "day"
	}
	return decimal(micros) + "/" + unit
}

// decimal is an amount of micros in units, exactly: 2500000 is "2.5".
func decimal(micros integer) string {
	sign := ""
	if micros < 0 {
		sign = "-"
		micros = -micros
	}
	s := fmt.Sprintf(
		"%s%d.%06d",
		sign, micros/1e6, micros%1e6,
	)
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}

// lower is an enumerated value of the API as the configuration writes it.
func lower(s string) string {
	return strings.ToLower(s)
}
