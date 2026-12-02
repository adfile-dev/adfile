package reddit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"

	"adfile.dev/adfile"
	"adfile.dev/adfile/iso"
)

// Import implements [adfile.Platform]. It reads the campaigns of an ad
// account with their ad groups and ads, and for each ad the post it shows,
// whose fields are the ad's in the tree. What is archived or deleted is not
// read.
//
// Where the ad groups of a campaign target the same countries, those are
// the campaign's geo, and likewise its languages; where they differ, or a
// place is not a country, each ad group keeps its own.
func (p *Platform) Import(ctx context.Context, req adfile.ImportRequest) (res adfile.ImportResult, err error) {
	accountID, _ := req.Settings["ad_account_id"].(string)
	if accountID == "" {
		return res, errors.New("reddit ads: import: the account has no ad_account_id")
	}
	base := "ad_accounts/" + url.PathEscape(accountID)

	var (
		campaigns = make(map[string]int)
		targets   = make(map[string][]targeting)
	)
	for c, err := range list[campaign](ctx, p, "list campaigns", base+"/campaigns", nil) {
		if err != nil {
			return res, err
		}
		if gone(c.ConfiguredStatus) {
			continue
		}
		block := adfile.Block{
			"account": req.Account,
			"name":    c.Name,
		}
		if c.ConfiguredStatus == "PAUSED" {
			block["paused"] = true
		}
		if c.Objective != "" {
			block["objective"] = lower(c.Objective)
		}
		if b := budget(c.GoalValue, c.GoalType); b != "" {
			block["budget"] = b
		}
		if c.SpendCap > 0 {
			block["spend_cap"] = decimal(c.SpendCap)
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
	// where is the place of each ad group in the tree, by its id.
	type place struct {
		campaign int
		group    int
	}
	where := make(map[string]place)
	for g, err := range list[adGroup](ctx, p, "list ad groups", base+"/ad_groups", nil) {
		if err != nil {
			return res, err
		}
		i, has := campaigns[g.CampaignID]
		if !has || gone(g.ConfiguredStatus) {
			continue
		}
		block := adfile.Block{
			"name": g.Name,
		}
		if g.ConfiguredStatus == "PAUSED" {
			block["paused"] = true
		}
		if b := budget(g.GoalValue, g.GoalType); b != "" {
			block["budget"] = b
		}
		bid := make(map[string]any)
		if g.BidStrategy != "" {
			bid["strategy"] = lower(g.BidStrategy)
		}
		if g.BidType != "" {
			bid["type"] = lower(g.BidType)
		}
		if g.BidValue > 0 {
			bid["amount"] = decimal(g.BidValue)
		}
		if len(bid) > 0 {
			block["bid"] = bid
		}
		if g.OptimizationGoal != "" {
			block["optimization_goal"] = lower(g.OptimizationGoal)
		}
		if g.ConversionPixel != "" {
			block["conversion_pixel_id"] = g.ConversionPixel
		}
		t := g.Targeting
		for _, f := range []struct {
			name   string
			values []string
		}{
			{"subreddits", t.Communities},
			{"interests", t.Interests},
			{"keywords", t.Keywords},
			{"audiences", t.Audiences},
			{"excluded_subreddits", t.ExcludedCommunities},
			{"excluded_interests", t.ExcludedInterests},
			{"excluded_keywords", t.ExcludedKeywords},
			{"excluded_audiences", t.ExcludedAudiences},
			{"excluded_geolocations", t.ExcludedPlaces},
			{"platforms", lowers(t.Platforms)},
			{"placements", lowers(t.Placements)},
			{"view_modes", lowers(t.ViewModes)},
			{"carriers", lowers(t.Carriers)},
		} {
			// The API gives a list in another order each time it is
			// asked, and none of these has one.
			if len(f.values) > 0 {
				block[f.name] = anys(sorted(f.values))
			}
		}
		var devices []any
		for _, d := range t.Devices {
			device := map[string]any{
				"type": lower(d.Type),
			}
			if d.OS != "" {
				device["os"] = lower(d.OS)
			}
			if d.MinVersion != "" {
				device["min_version"] = d.MinVersion
			}
			if d.MaxVersion != "" {
				device["max_version"] = d.MaxVersion
			}
			if len(d.Models) > 0 {
				res.Skipped = append(res.Skipped, fmt.Sprintf(
					"campaign %q, ad group %q: the models of the devices it targets",
					res.Tree.Campaigns[i].Name, g.Name,
				))
			}
			devices = append(devices, device)
		}
		if len(devices) > 0 {
			block["devices"] = devices
		}
		if t.Gender != "" {
			block["gender"] = lower(t.Gender)
		}
		if t.ExpandTargeting != nil {
			block["expand_targeting"] = *t.ExpandTargeting
		}
		if g.StartTime != "" {
			block["start_time"] = g.StartTime
		}
		if g.EndTime != "" {
			block["end_time"] = g.EndTime
		}
		c := &res.Tree.Campaigns[i]
		where[g.ID] = place{
			campaign: i,
			group:    len(c.Groups),
		}
		targets[c.ID] = append(targets[c.ID], targeting{
			block:        block,
			geolocations: sorted(t.Geolocations),
			languages:    sorted(t.Languages),
		})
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
		c.Campaign.Geo, c.Campaign.Languages = lift(targets[c.ID])
	}

	var (
		posts = make(map[string]post)
		// images is where the image of each image post is served, by
		// the post's id.
		images = make(map[string]string)
	)
	for a, err := range list[ad](ctx, p, "list ads", base+"/ads", nil) {
		if err != nil {
			return res, err
		}
		at, has := where[a.AdGroupID]
		if !has || gone(a.ConfiguredStatus) {
			continue
		}
		var (
			c     = &res.Tree.Campaigns[at.campaign]
			g     = &c.Groups[at.group]
			place = fmt.Sprintf(
				"campaign %q, ad group %q: ad %q",
				c.Name, g.Name, a.Name,
			)
		)
		if a.PostID == "" {
			res.Skipped = append(res.Skipped, place+", which shows no post")
			continue
		}
		shown, read := posts[a.PostID]
		if !read {
			shown, err = get[post](ctx, p, "get post", "posts/"+url.PathEscape(a.PostID))
			if err != nil {
				return res, err
			}
			posts[a.PostID] = shown
		}
		block := adfile.Block{
			"type":     lower(shown.Type),
			"name":     a.Name,
			"headline": shown.Headline,
		}
		if a.ConfiguredStatus == "PAUSED" {
			block["paused"] = true
		}
		node := adfile.TreeAd{
			ID:   a.ID,
			Name: a.Name,
			Ad: adfile.Ad{
				URL: a.ClickURL,
			},
		}
		switch shown.Type {
		case "TEXT":
			if shown.Body != "" {
				block["body"] = shown.Body
			}
		case "IMAGE":
			if len(shown.Content) != 1 || shown.Content[0].MediaURL == "" {
				res.Skipped = append(res.Skipped, place+", whose post has no one image")
				continue
			}
			content := shown.Content[0]
			// A post names its image by where it is served, which is no
			// id to keep: the image is known as its post's, by the
			// post's id.
			if ref, has := req.Assets[a.PostID]; has {
				block["creative"] = ref
			} else {
				block["creative"] = a.PostID
				if _, seen := images[a.PostID]; !seen {
					images[a.PostID] = content.MediaURL
					res.Assets = append(res.Assets, adfile.ImportedAsset{
						ID:   a.PostID,
						Name: a.Name,
						Ext:  imageExt(content.MediaURL),
					})
				}
			}
			if content.CallToAction != "" {
				block["call_to_action"] = content.CallToAction
			}
			if content.DisplayURL != "" {
				block["display_url"] = content.DisplayURL
			}
			if node.Ad.URL == "" {
				node.Ad.URL = content.DestinationURL
			}
		default:
			res.Skipped = append(res.Skipped, fmt.Sprintf(
				"%s, whose post is of type %s",
				place, lower(shown.Type),
			))
			continue
		}
		if shown.AllowComments != nil {
			block["allow_comments"] = *shown.AllowComments
		}
		var parameters string
		node.Ad.URL, parameters = click(node.Ad.URL, a.parameters())
		if parameters != "" {
			block["url_parameters"] = parameters
		}
		if node.Name == "" {
			node.Name = shown.Headline
		}
		node.Ad.Platforms = map[string]adfile.Block{
			Name: block,
		}
		g.Ads = append(g.Ads, node)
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

// targeting is the places and the languages an ad group targets, each in
// order, and the ad group's block, which keeps them where its campaign
// does not.
type targeting struct {
	block        adfile.Block
	geolocations []string
	languages    []string
}

// lift returns the countries and the languages of a campaign: those every
// one of its ad groups targets alike. What the ad groups differ in, and
// places that are not countries, it leaves on each of them, in its block.
func lift(groups []targeting) (geo []iso.Country, languages []iso.Language) {
	if len(groups) == 0 {
		return nil, nil
	}
	var (
		first        = groups[0]
		sameGeo      = !slices.ContainsFunc(first.geolocations, notCountry)
		sameLanguage = !slices.ContainsFunc(first.languages, notLanguage)
	)
	for _, g := range groups[1:] {
		sameGeo = sameGeo && slices.Equal(g.geolocations, first.geolocations)
		sameLanguage = sameLanguage && slices.Equal(g.languages, first.languages)
	}
	// The API has a country as its two letters of ISO 3166-1, and a
	// language as its two of ISO 639-1, in capitals.
	if sameGeo {
		for _, place := range first.geolocations {
			c, _ := iso.ParseCountry(iso.Alpha2, place)
			geo = append(geo, c)
		}
	}
	if sameLanguage {
		for _, code := range first.languages {
			l, _ := iso.ParseLanguage(iso.Alpha2, code)
			languages = append(languages, l)
		}
	}
	for _, g := range groups {
		if !sameGeo && len(g.geolocations) > 0 {
			g.block["geolocations"] = anys(g.geolocations)
		}
		if !sameLanguage && len(g.languages) > 0 {
			list := make([]any, len(g.languages))
			for i, l := range g.languages {
				list[i] = lower(l)
			}
			g.block["languages"] = list
		}
	}
	return geo, languages
}

// notCountry reports whether a place the API names is anything but a
// country, which it names by its two letters.
func notCountry(place string) bool {
	c, err := iso.ParseCountry(iso.Alpha2, place)
	return err != nil || c.Format(iso.Alpha2) != place
}

// notLanguage reports whether a language the API names is none of ISO
// 639-1, which a campaign's languages are.
func notLanguage(code string) bool {
	_, err := iso.ParseLanguage(iso.Alpha2, code)
	return err != nil
}

// gone reports whether a status is of an object that is no longer run:
// archived, or deleted.
func gone(status string) bool {
	return status == "ARCHIVED" || status == "DELETED"
}

// budget is a goal as the configuration writes it: "40/day", or
// "500/lifetime". It is empty for a goal that is not set.
func budget(micros int64, goalType string) string {
	if micros <= 0 {
		return ""
	}
	switch goalType {
	case "DAILY_SPEND":
		return decimal(micros) + "/day"
	case "LIFETIME_SPEND":
		return decimal(micros) + "/lifetime"
	}
	return ""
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
		return ".jpg"
	}
	switch ext := strings.ToLower(path.Ext(u.Path)); ext {
	case ".png", ".gif", ".jpg":
		return ext
	}
	return ".jpg"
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
			"reddit ads: download %s: %s",
			u, resp.Status,
		)
	}
	return io.ReadAll(resp.Body)
}

func sorted(list []string) []string {
	return slices.Sorted(slices.Values(list))
}

// lowers is enumerated values of the API as the configuration writes them.
func lowers(list []string) []string {
	out := make([]string, len(list))
	for i, v := range list {
		out[i] = lower(v)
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
