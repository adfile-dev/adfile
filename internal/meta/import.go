package meta

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"adfile.dev/adfile"
	"adfile.dev/adfile/iso"
)

// The fields that are read of each object.
var (
	campaignFields = []string{
		"id", "name", "status", "objective", "buying_type",
		"special_ad_categories", "bid_strategy", "daily_budget",
		"lifetime_budget", "spend_cap",
	}
	adSetFields = []string{
		"id", "name", "status", "campaign_id", "bid_strategy",
		"daily_budget", "lifetime_budget", "bid_amount", "billing_event",
		"optimization_goal", "destination_type", "start_time", "end_time",
		"targeting",
	}
	adFields = []string{
		"id", "name", "status", "adset_id", "creative",
	}
	creativeFields = []string{
		"id", "url_tags", "asset_feed_spec", "object_story_spec",
	}
)

// Import implements [adfile.Platform]. It reads the campaigns of the
// account, its ad sets and its ads, each list whole, and the creative of
// each ad. What is archived or deleted is not read: it runs nothing.
func (p *Platform) Import(ctx context.Context, req adfile.ImportRequest) (res adfile.ImportResult, err error) {
	account, err := p.reach(ctx, "import", req.Settings)
	if err != nil {
		return res, err
	}
	var (
		unit = offset(account.Currency)

		// campaigns and groups are where each is in the tree, by its id.
		campaigns = make(map[string]int)
		groups    = make(map[string][2]int)

		// targets is the countries each campaign's ad sets target.
		targets = make(map[string][]targeted)
	)
	fields := func(names []string) url.Values {
		return url.Values{
			"fields":      {strings.Join(names, ",")},
			"date_format": {"U"},
		}
	}
	for c, err := range list[campaign](ctx, p, "list campaigns", account.ID+"/campaigns", fields(campaignFields)) {
		if err != nil {
			return res, err
		}
		if gone(c.Status) {
			continue
		}
		block := adfile.Block{
			"account":   req.Account,
			"name":      c.Name,
			"objective": c.Objective,
		}
		if c.Status == "PAUSED" {
			block["paused"] = true
		}
		if c.BuyingType != "" {
			block["buying_type"] = c.BuyingType
		}
		if len(c.Categories) > 0 {
			block["special_ad_categories"] = anys(c.Categories)
		}
		if budget := budgetOf(c.DailyBudget, c.LifetimeBudget, unit); budget != "" {
			block["budget"] = budget
			// A strategy is of whichever has the budget.
			if c.BidStrategy != "" {
				block["bid_strategy"] = c.BidStrategy
			}
		}
		if c.SpendCap > 0 {
			block["spend_cap"] = decimal(int64(c.SpendCap), unit)
		}
		campaigns[c.ID] = len(res.Tree.Campaigns)
		res.Tree.Campaigns = append(res.Tree.Campaigns, adfile.TreeCampaign{
			ID:   c.ID,
			Name: c.Name,
			Campaign: adfile.Campaign{
				Platforms: map[string]adfile.Block{
					Name: block,
				},
			},
		})
	}
	for g, err := range list[adSet](ctx, p, "list ad sets", account.ID+"/adsets", fields(adSetFields)) {
		if err != nil {
			return res, err
		}
		at, has := campaigns[g.CampaignID]
		if !has || gone(g.Status) {
			continue
		}
		c := &res.Tree.Campaigns[at]
		block, countries, unread := readTargeting(g.Targeting)
		block["name"] = g.Name
		if g.Status == "PAUSED" {
			block["paused"] = true
		}
		if budget := budgetOf(g.DailyBudget, g.LifetimeBudget, unit); budget != "" {
			block["budget"] = budget
			if g.BidStrategy != "" {
				block["bid_strategy"] = g.BidStrategy
			}
		}
		if g.BidAmount > 0 {
			block["bid_amount"] = decimal(int64(g.BidAmount), unit)
		}
		if g.BillingEvent != "" {
			block["billing_event"] = g.BillingEvent
		}
		if g.OptimizationGoal != "" {
			block["optimization_goal"] = g.OptimizationGoal
		}
		if g.DestinationType != "" {
			block["destination_type"] = g.DestinationType
		}
		if g.StartTime > 0 {
			block["start_time"] = moment(int64(g.StartTime))
		}
		if g.EndTime > 0 {
			block["end_time"] = moment(int64(g.EndTime))
		}
		for _, name := range unread {
			res.Skipped = append(res.Skipped, fmt.Sprintf(
				"campaign %q, ad set %q: its targeting's %s, which is"+
					" kept as the account has it",
				c.Name, g.Name, name,
			))
		}
		slices.Sort(countries)
		targets[g.CampaignID] = append(targets[g.CampaignID], targeted{
			block:     block,
			countries: countries,
		})
		groups[g.ID] = [2]int{at, len(c.Groups)}
		c.Groups = append(c.Groups, adfile.TreeGroup{
			ID:   g.ID,
			Name: g.Name,
			Group: adfile.Group{
				Platforms: map[string]adfile.Block{
					Name: block,
				},
			},
		})
	}
	for i := range res.Tree.Campaigns {
		c := &res.Tree.Campaigns[i]
		c.Campaign.Geo = lift(targets[c.ID])
	}

	// shown is the creative of each ad, by its id, and hashes the images
	// that are to be assets, each once.
	shown := make(map[string]creative)
	for c, err := range list[creative](ctx, p, "list ad creatives", account.ID+"/adcreatives", fields(creativeFields)) {
		if err != nil {
			return res, err
		}
		shown[c.ID] = c
	}
	var hashes []string
	for a, err := range list[ad](ctx, p, "list ads", account.ID+"/ads", fields(adFields)) {
		if err != nil {
			return res, err
		}
		at, has := groups[a.AdSetID]
		if !has || gone(a.Status) {
			continue
		}
		var (
			c     = &res.Tree.Campaigns[at[0]]
			g     = &c.Groups[at[1]]
			place = fmt.Sprintf(
				"campaign %q, ad set %q: ad %q",
				c.Name, g.Name, a.Name,
			)
		)
		made := shown[a.Creative.ID]
		if what := unsupported(made); what != "" {
			res.Skipped = append(res.Skipped, place+", "+what)
			continue
		}
		link := made.Story.Link
		block := adfile.Block{
			"type":    "link_data",
			"name":    a.Name,
			"page_id": made.Story.PageID,
		}
		if a.Status == "PAUSED" {
			block["paused"] = true
		}
		if made.Story.InstagramID != "" {
			block["instagram_user_id"] = made.Story.InstagramID
		}
		if link.Message != "" {
			block["message"] = link.Message
		}
		if link.Name != "" {
			block["headline"] = link.Name
		}
		if link.Description != "" {
			block["description"] = link.Description
		}
		if link.CallToAction != nil && link.CallToAction.Type != "" {
			block["call_to_action"] = link.CallToAction.Type
		}
		if made.URLTags != "" {
			block["url_tags"] = made.URLTags
		}
		if hash := link.ImageHash; hash != "" {
			if ref, has := req.Assets[hash]; has {
				block["image"] = ref
			} else {
				block["image"] = hash
				if !slices.Contains(hashes, hash) {
					hashes = append(hashes, hash)
				}
			}
		}
		g.Ads = append(g.Ads, adfile.TreeAd{
			ID:   a.ID,
			Name: a.Name,
			Ad: adfile.Ad{
				URL: link.Link,
				Platforms: map[string]adfile.Block{
					Name: block,
				},
			},
		})
	}
	if len(hashes) == 0 {
		return res, nil
	}
	// The images of the account are listed whole, for those the ads
	// show: each has a name, and an address its content is at for a
	// while.
	images := url.Values{
		"fields": {"hash,name,url"},
	}
	for img, err := range list[image](ctx, p, "list ad images", account.ID+"/adimages", images) {
		if err != nil {
			return res, err
		}
		if !slices.Contains(hashes, img.Hash) {
			continue
		}
		asset := adfile.ImportedAsset{
			ID:   img.Hash,
			Name: strings.TrimSuffix(img.Name, path.Ext(img.Name)),
			Ext:  imageExt(img.Name),
		}
		if req.Download {
			asset.Data, err = download(ctx, img.URL)
			if err != nil {
				return res, err
			}
		}
		res.Assets = append(res.Assets, asset)
	}
	return res, nil
}

// unsupported says what a creative is that no ad of the configuration
// is, and nothing of one that shows a link with one image.
func unsupported(c creative) string {
	story := c.Story
	switch {
	case c.ID == "":
		return "whose creative is not among the account's"
	case len(c.AssetFeed) > 0 && string(c.AssetFeed) != "null":
		return "whose creative has several texts or images to choose among"
	case story == nil:
		return "which shows a post that is there already"
	case story.Video != nil:
		return "which shows a video"
	case story.Photo != nil:
		return "which shows a photo with no link"
	case story.Text != nil:
		return "which shows a text alone"
	case story.Template != nil:
		return "which shows the products of a catalog"
	case story.Link == nil:
		return "which shows no link"
	case len(story.Link.Attachments) > 0:
		return "which shows several links"
	}
	return ""
}

// targeted is the countries an ad set targets, in order, and the ad set's
// block, which keeps them where its campaign does not.
type targeted struct {
	block     adfile.Block
	countries []string
}

// lift returns the countries of a campaign: those every one of its ad
// sets targets alike. What the ad sets differ in it leaves on each of
// them, in its block.
func lift(groups []targeted) (geo []iso.Country) {
	if len(groups) == 0 {
		return nil
	}
	same := true
	for _, g := range groups {
		same = same && slices.Equal(g.countries, groups[0].countries)
	}
	// The API has a country as its two letters of ISO 3166-1; one that
	// is none of them stays the ad set's.
	if same {
		for _, code := range groups[0].countries {
			c, err := iso.ParseCountry(iso.Alpha2, code)
			if err != nil {
				same, geo = false, nil
				break
			}
			geo = append(geo, c)
		}
	}
	if !same {
		for _, g := range groups {
			if len(g.countries) > 0 {
				g.block["countries"] = anys(g.countries)
			}
		}
	}
	return geo
}

// gone reports whether a status is of an object that is no longer run and
// cannot be again.
func gone(status string) bool {
	return status == "DELETED" || status == "ARCHIVED"
}

// budgetOf is a budget as the configuration writes it, of the two the API
// has, and nothing of an object that has neither.
func budgetOf(daily, lifetime number, unit int64) string {
	switch {
	case daily > 0:
		return decimal(int64(daily), unit) + "/day"
	case lifetime > 0:
		return decimal(int64(lifetime), unit) + "/lifetime"
	}
	return ""
}

// moment is a time of the API, in seconds of Unix time, as the
// configuration writes it.
func moment(seconds int64) string {
	return time.Unix(seconds, 0).UTC().Format(time.RFC3339)
}

// decimal is an amount of the least unit of a currency in the currency,
// exactly: 250 of a hundred to one is "2.5".
func decimal(amount, unit int64) string {
	if unit == 1 {
		return fmt.Sprint(amount)
	}
	s := fmt.Sprintf(
		"%d.%02d",
		amount/unit, amount%unit,
	)
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}

// imageExt is the extension of a file of an image by its name, with its
// dot.
func imageExt(name string) string {
	switch ext := strings.ToLower(path.Ext(name)); ext {
	case ".png", ".gif", ".jpg", ".jpeg", ".webp":
		return ext
	}
	return ".png"
}

// download returns what is at a URL: the content of an image.
func download(ctx context.Context, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf(
			"meta ads: download an image: %s",
			resp.Status,
		)
	}
	return io.ReadAll(resp.Body)
}
