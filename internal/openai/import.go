package openai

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

// Import implements [adfile.Platform]. It reads the campaigns of the
// account the key is of, the ad groups of each and the ads of each of
// those: the API lists an ad group by its campaign and an ad by its ad
// group. What is archived is not read: it is there for good and runs
// nothing.
func (p *Platform) Import(ctx context.Context, req adfile.ImportRequest) (res adfile.ImportResult, err error) {
	if _, err := p.reach(ctx, "import", req.Settings); err != nil {
		return res, err
	}
	// images is where the image of each asset is served, by the id of
	// its file.
	images := make(map[string]string)
	for c, err := range list[campaign](ctx, p, "list campaigns", "campaigns", nil) {
		if err != nil {
			return res, err
		}
		if gone(c.Status) {
			continue
		}
		if c.Mode != nil && *c.Mode != "" {
			res.Skipped = append(res.Skipped, fmt.Sprintf(
				"campaign %q, which is of the mode %s",
				c.Name, *c.Mode,
			))
			continue
		}
		node := adfile.TreeCampaign{
			ID:   c.ID,
			Name: c.Name,
		}
		block := adfile.Block{
			"account": req.Account,
			"name":    c.Name,
		}
		if c.Description != nil && *c.Description != "" {
			block["description"] = *c.Description
		}
		if c.Status == "paused" {
			block["paused"] = true
		}
		if c.BiddingType != "" {
			block["objective"] = c.BiddingType
		}
		switch {
		case c.Budget.DailyMicros > 0:
			block["budget"] = decimal(c.Budget.DailyMicros) + "/day"
		case c.Budget.LifetimeMicros > 0:
			block["budget"] = decimal(c.Budget.LifetimeMicros) + "/lifetime"
		}
		if c.StartTime != nil {
			block["start_time"] = moment(*c.StartTime)
		}
		if c.EndTime != nil {
			block["end_time"] = moment(*c.EndTime)
		}
		if len(c.Targeting.Platforms.Included) > 0 {
			block["platforms"] = anys(c.Targeting.Platforms.Included)
		}
		// The countries are the campaign's geo, and one that is no
		// country of ISO's is said and left.
		for _, code := range c.Targeting.Locations.countries() {
			country, err := iso.ParseCountry(iso.Alpha2, code)
			if err != nil {
				res.Skipped = append(res.Skipped, fmt.Sprintf(
					"campaign %q: the country %q, which is none that is known",
					c.Name, code,
				))
				continue
			}
			node.Campaign.Geo = append(node.Campaign.Geo, country)
		}
		if ids := c.Targeting.Locations.ids(); len(ids) > 0 {
			block["locations"] = anys(ids)
		}
		if codes := c.Targeting.ExcludedLocations.countries(); len(codes) > 0 {
			block["excluded_countries"] = anys(codes)
		}
		if ids := c.Targeting.ExcludedLocations.ids(); len(ids) > 0 {
			block["excluded_locations"] = anys(ids)
		}
		if len(c.ConversionEvents) > 0 {
			block["conversion_events"] = anys(c.ConversionEvents)
		}
		node.Campaign.Platforms = map[string]adfile.Block{
			Name: block,
		}
		groups := list[adGroup](ctx, p, "list ad groups", "ad_groups", url.Values{
			"campaign_id": {c.ID},
		})
		for g, err := range groups {
			if err != nil {
				return res, err
			}
			if gone(g.Status) {
				continue
			}
			group, skipped, err := p.importGroup(ctx, req, c, g, images, &res)
			if err != nil {
				return res, err
			}
			res.Skipped = append(res.Skipped, skipped...)
			node.Groups = append(node.Groups, group)
		}
		res.Tree.Campaigns = append(res.Tree.Campaigns, node)
	}
	if req.Download {
		for i := range res.Assets {
			res.Assets[i].Data, err = download(ctx, images[res.Assets[i].ID])
			if err != nil {
				return res, err
			}
		}
	}
	return res, nil
}

// importGroup reads an ad group and its ads. It adds to res the assets its
// ads show, and to images where each is served.
func (p *Platform) importGroup(ctx context.Context, req adfile.ImportRequest, c campaign, g adGroup, images map[string]string, res *adfile.ImportResult) (node adfile.TreeGroup, skipped []string, err error) {
	node = adfile.TreeGroup{
		ID:   g.ID,
		Name: g.Name,
	}
	block := adfile.Block{
		"name": g.Name,
	}
	if g.Description != nil && *g.Description != "" {
		block["description"] = *g.Description
	}
	if g.Status == "paused" {
		block["paused"] = true
	}
	bid := make(map[string]any)
	if g.Bidding.BillingEventType != "" {
		bid["event"] = g.Bidding.BillingEventType
	}
	if g.Bidding.Strategy != "" {
		bid["strategy"] = g.Bidding.Strategy
	}
	if g.Bidding.MaxBidMicros > 0 {
		bid["amount"] = decimal(g.Bidding.MaxBidMicros)
	}
	if len(bid) > 0 {
		block["bid"] = bid
	}
	if len(g.ContextHints) > 0 {
		block["context_hints"] = anys(g.ContextHints)
	}
	node.Group.Platforms = map[string]adfile.Block{
		Name: block,
	}
	ads := list[ad](ctx, p, "list ads", "ads", url.Values{
		"ad_group_id": {g.ID},
	})
	for a, err := range ads {
		if err != nil {
			return node, nil, err
		}
		if gone(a.Status) {
			continue
		}
		place := fmt.Sprintf(
			"campaign %q, ad group %q: ad %q",
			c.Name, g.Name, a.Name,
		)
		switch {
		case a.Creative.Type != "chat_card":
			skipped = append(skipped, fmt.Sprintf(
				"%s, which is of type %s",
				place, a.Creative.Type,
			))
			continue
		case len(a.Creative.Images) > 0:
			skipped = append(skipped, place+", which has several images")
			continue
		}
		block := adfile.Block{
			"type":  a.Creative.Type,
			"name":  a.Name,
			"title": a.Creative.Title,
			"body":  a.Creative.Body,
		}
		if a.Status == "paused" {
			block["paused"] = true
		}
		if a.ReviewStatus != "" {
			block["review_status"] = a.ReviewStatus
		}
		if id := a.Creative.FileID; id != "" {
			if ref, has := req.Assets[id]; has {
				block["image"] = ref
			} else {
				block["image"] = id
				if _, seen := images[id]; !seen {
					// A list may have an ad without where its image
					// is served, which the ad read alone has.
					served := a.Creative.ImageURL
					if served == nil || *served == "" {
						whole, err := get[ad](ctx, p, "get ad", "ads/"+url.PathEscape(a.ID))
						if err != nil {
							return node, nil, err
						}
						served = whole.Creative.ImageURL
					}
					if served == nil || *served == "" {
						// The ad has an image that cannot be had here:
						// it is left to the platform.
						skipped = append(skipped, place+": its image, which is served nowhere")
						block["image"] = adfile.Unmanaged{}
					} else {
						images[id] = *served
						res.Assets = append(res.Assets, adfile.ImportedAsset{
							ID:   id,
							Name: a.Name,
							Ext:  imageExt(*served),
						})
					}
				}
			}
		}
		leaf := adfile.TreeAd{
			ID:   a.ID,
			Name: a.Name,
		}
		if a.Creative.TargetURL != nil {
			var parameters string
			leaf.Ad.URL, parameters = untagged(*a.Creative.TargetURL)
			if parameters != "" {
				block["url_parameters"] = parameters
			}
		}
		if leaf.Name == "" {
			leaf.Name = a.Creative.Title
		}
		leaf.Ad.Platforms = map[string]adfile.Block{
			Name: block,
		}
		node.Ads = append(node.Ads, leaf)
	}
	return node, skipped, nil
}

// countries is the codes of the countries, those written as places among
// them, each once.
func (l locations) countries() []string {
	codes := slices.Clone(l.Countries)
	for _, place := range l.Include {
		if !isCountry(place.Type) || place.CountryCode == "" {
			continue
		}
		if code := strings.ToUpper(place.CountryCode); !slices.Contains(codes, code) {
			codes = append(codes, code)
		}
	}
	return codes
}

// ids is the ids of the places that are not countries.
func (l locations) ids() []string {
	var ids []string
	for _, place := range l.Include {
		if isCountry(place.Type) && place.CountryCode != "" {
			continue
		}
		ids = append(ids, place.ID)
	}
	return ids
}

// isCountry reports whether a place of the type is a whole country.
func isCountry(placeType string) bool {
	return strings.EqualFold(placeType, "country")
}

// gone reports whether a status is of an object that is no longer run and
// cannot be again.
func gone(status string) bool {
	return status == "archived"
}

// moment is a time of the API, in seconds of Unix time, as the
// configuration writes it.
func moment(seconds int64) string {
	return time.Unix(seconds, 0).UTC().Format(time.RFC3339)
}

// decimal is an amount of micros in units, exactly: 2500000 is "2.5".
func decimal(micros int64) string {
	s := fmt.Sprintf(
		"%d.%06d",
		micros/1e6, micros%1e6,
	)
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}

// imageExt is the extension of a file of the image at a URL, with its dot.
func imageExt(media string) string {
	u, err := url.Parse(media)
	if err != nil {
		return ".png"
	}
	switch ext := strings.ToLower(path.Ext(u.Path)); ext {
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
			"openai ads: download %s: %s",
			u, resp.Status,
		)
	}
	return io.ReadAll(resp.Body)
}

func anys(list []string) []any {
	out := make([]any, len(list))
	for i, v := range list {
		out[i] = v
	}
	return out
}
