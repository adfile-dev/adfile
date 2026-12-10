package meta

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"adfile.dev/adfile"
)

// edges is where an ad account has each kind of object.
var edges = map[string]string{
	adfile.KindCampaign: "campaigns",
	adfile.KindGroup:    "adsets",
	adfile.KindAd:       "ads",
}

// kept is the fields that an object the account has is not left without:
// the reference says of none of them how it is taken away.
var kept = []string{
	"budget", "bid_strategy", "bid_amount", "destination_type",
	"start_time", "advantage_audience",
}

// noSpendCap is the cap the API takes for none.
const noSpendCap = "922337203685478"

// noLanguages is what is said of a campaign's languages, which Meta
// targets as locales, by their numbers.
const noLanguages = "languages (Meta targets locales by their numbers:" +
	" write the ad set's locales)"

// Narrow implements [adfile.Platform].
func (p *Platform) Narrow(c adfile.Change) (narrowed adfile.Change, ok bool, left []string) {
	switch c.Action {
	case adfile.ActionCreate:
		if c.Kind == adfile.KindAd && c.URL == "" {
			return c, false, []string{
				"an ad is not created without a url",
			}
		}
		if len(c.Languages) > 0 {
			left = append(left, noLanguages)
		}
		return c, true, left
	case adfile.ActionRemove:
		return c, true, nil
	}
	narrowed = c
	narrowed.Fields = nil
	for _, f := range c.Fields {
		switch {
		case f.Immutable && f.To == nil:
			left = append(left, f.Name+" (the account has one, and it cannot be unset: write it)")
		case f.Immutable:
			left = append(left, f.Name+" (cannot be changed in place)")
		case f.Name == "languages":
			left = append(left, noLanguages)
		case f.To == nil && slices.Contains(kept, f.Name):
			left = append(left, f.Name+" (the account has one, and Meta does not say how it is unset: write it)")
		default:
			narrowed.Fields = append(narrowed.Fields, f)
		}
	}
	return narrowed, len(narrowed.Fields) > 0, left
}

// Apply implements [adfile.Platform]. A request to check is answered by
// what can be known without making anything, which is that the token
// reaches the account. The changes are made one at a time, in order,
// until one fails: the error of that one says how many were made before
// it, and the result has what they created.
func (p *Platform) Apply(ctx context.Context, req adfile.ApplyRequest) (res adfile.ApplyResult, err error) {
	account, err := p.reach(ctx, "apply", req.Settings)
	if err != nil {
		return res, err
	}
	if req.ValidateOnly {
		return res, nil
	}
	a := applier{
		platform: p,
		account:  account.ID,
		unit:     offset(account.Currency),
		assets:   req.Assets,
		hashes:   make(map[string]string),
		geo:      make(map[string][]any),
		res: adfile.ApplyResult{
			IDs:    make(map[string]string),
			Assets: make(map[string]string),
		},
	}
	for i, c := range req.Changes {
		if err := a.apply(ctx, c); err != nil {
			return a.res, fmt.Errorf(
				"%w (%s %s; %d of %d changes were made before it, and"+
					" the account keeps them)",
				err, c.Kind, c.Path, i, len(req.Changes),
			)
		}
		if c.Action == adfile.ActionRemove {
			a.res.Removed = append(a.res.Removed, c.Path)
		}
	}
	return a.res, nil
}

// applier makes the changes of an apply to an ad account.
type applier struct {
	platform *Platform
	account  string
	unit     int64
	assets   map[string]adfile.ApplyAsset

	// res is what the apply has created so far, and hashes the hash of
	// the image of each asset it was given or had, by the asset's
	// reference.
	res    adfile.ApplyResult
	hashes map[string]string

	// geo is the countries of the campaigns this apply made or gave
	// others, by their paths: what an ad set of one targets that has
	// none of its own.
	geo map[string][]any
}

func (a *applier) apply(ctx context.Context, c adfile.Change) error {
	if _, has := edges[c.Kind]; !has {
		return fmt.Errorf(
			"meta ads: unexpected kind: %q",
			c.Kind,
		)
	}
	switch c.Action {
	case adfile.ActionCreate:
		return a.create(ctx, c)
	case adfile.ActionRemove:
		// What is under an object goes with it.
		if c.Implied {
			return nil
		}
		var res map[string]any
		return a.platform.call(ctx, "delete "+c.Kind, http.MethodDelete, url.PathEscape(c.ID), nil, &res)
	}
	var (
		data map[string]any
		err  error
	)
	switch c.Kind {
	case adfile.KindCampaign:
		data, err = a.campaign(ctx, c)
	case adfile.KindGroup:
		data, err = a.group(ctx, c)
	case adfile.KindAd:
		data, err = a.ad(ctx, c)
	}
	if err != nil || len(data) == 0 {
		return err
	}
	_, err = a.platform.post(ctx, "update "+c.Kind, url.PathEscape(c.ID), data)
	return err
}

// campaign is what a change of a campaign sends. Its countries are its ad
// sets', each of which is given them.
func (a *applier) campaign(ctx context.Context, c adfile.Change) (map[string]any, error) {
	data := make(map[string]any)
	for _, f := range c.Fields {
		switch f.Name {
		case "name":
			data["name"] = f.To
		case "paused":
			data["status"] = statusOf(f.To)
		case "budget":
			if err := a.budget(data, text(f.To)); err != nil {
				return nil, err
			}
		case "bid_strategy":
			data["bid_strategy"] = f.To
		case "spend_cap":
			cap, err := a.amount("spend_cap", f.To, noSpendCap)
			if err != nil {
				return nil, err
			}
			data["spend_cap"] = cap
		case "special_ad_categories":
			list, _ := f.To.([]any)
			data["special_ad_categories"] = append([]any{}, list...)
		case "geo":
			list, _ := f.To.([]any)
			a.geo[c.Path] = list
			sets, err := a.adSets(ctx, c.ID)
			if err != nil {
				return nil, err
			}
			for _, g := range sets {
				setTargeting(g.Targeting, "countries", list)
				_, err := a.platform.post(ctx, "update ad set", url.PathEscape(g.ID), map[string]any{
					"targeting": g.Targeting,
				})
				if err != nil {
					return nil, err
				}
			}
		default:
			return nil, unexpected(c, f)
		}
	}
	return data, nil
}

// group is what a change of an ad set sends. Its targeting is set whole,
// so it is read first and sent back with what is changed in it.
func (a *applier) group(ctx context.Context, c adfile.Change) (map[string]any, error) {
	var (
		data      = make(map[string]any)
		targeting map[string]any
	)
	for _, f := range c.Fields {
		switch f.Name {
		case "name":
			data["name"] = f.To
		case "paused":
			data["status"] = statusOf(f.To)
		case "budget":
			if err := a.budget(data, text(f.To)); err != nil {
				return nil, err
			}
		case "bid_amount":
			amount, err := a.amount("bid_amount", f.To, "")
			if err != nil {
				return nil, err
			}
			data["bid_amount"] = amount
		case "bid_strategy", "billing_event", "optimization_goal", "destination_type":
			data[f.Name] = f.To
		case "start_time", "end_time":
			// An ad set with no end has it as zero.
			if f.To == nil {
				data[f.Name] = "0"
				continue
			}
			at, err := seconds(f.Name, text(f.To))
			if err != nil {
				return nil, err
			}
			data[f.Name] = at
		default:
			if !slices.Contains(targetingFields, f.Name) {
				return nil, unexpected(c, f)
			}
			// An ad set with no countries of its own has its
			// campaign's. Where they differ among a campaign's ad sets
			// the account has none as the campaign's, so a campaign
			// that has any is changed in this plan, before its ad sets,
			// and gave them to every one of them: there is nothing left
			// to set.
			if f.Name == "countries" && f.To == nil {
				campaign, _, _ := strings.Cut(c.Path, "/")
				if len(a.geo[campaign]) > 0 {
					continue
				}
			}
			if targeting == nil {
				current, err := get[adSet](ctx, a.platform, "get ad set", url.PathEscape(c.ID), "targeting")
				if err != nil {
					return nil, err
				}
				targeting = current.Targeting
				if targeting == nil {
					targeting = make(map[string]any)
				}
			}
			setTargeting(targeting, f.Name, f.To)
		}
	}
	if targeting != nil {
		data["targeting"] = targeting
	}
	return data, nil
}

// ad is what a change of an ad sends. A creative is never changed: an ad
// that is to show something else is given a new one, made of the one it
// has with what is changed in it.
func (a *applier) ad(ctx context.Context, c adfile.Change) (map[string]any, error) {
	var (
		data  = make(map[string]any)
		block adfile.Block
		link  string
	)
	for _, f := range c.Fields {
		switch f.Name {
		case "name":
			data["name"] = f.To
			continue
		case "paused":
			data["status"] = statusOf(f.To)
			continue
		}
		if block == nil {
			current, err := get[ad](ctx, a.platform, "get ad", url.PathEscape(c.ID), "creative")
			if err != nil {
				return nil, err
			}
			made, err := get[creative](ctx, a.platform, "get ad creative", url.PathEscape(current.Creative.ID), creativeFields...)
			if err != nil {
				return nil, err
			}
			if what := unsupported(made); what != "" {
				return nil, fmt.Errorf(
					"meta ads: the account has an ad %s: it is not"+
						" changed",
					what,
				)
			}
			block, link = shownBy(made)
		}
		switch f.Name {
		case "url":
			link = text(f.To)
		case "message", "headline", "description", "image", "call_to_action", "url_tags":
			if f.To == nil {
				delete(block, f.Name)
				continue
			}
			block[f.Name] = f.To
		default:
			return nil, unexpected(c, f)
		}
	}
	if block != nil {
		id, err := a.creative(ctx, name(c), block, link)
		if err != nil {
			return nil, err
		}
		data["creative"] = map[string]any{
			"creative_id": id,
		}
	}
	return data, nil
}

// shownBy is a creative as an ad's block has it, with where it leads. Its
// image is the hash the API knows it by.
func shownBy(c creative) (block adfile.Block, link string) {
	l := c.Story.Link
	block = adfile.Block{
		"page_id": c.Story.PageID,
	}
	set := func(name, v string) {
		if v != "" {
			block[name] = v
		}
	}
	set("instagram_user_id", c.Story.InstagramID)
	set("message", l.Message)
	set("headline", l.Name)
	set("description", l.Description)
	set("image", l.ImageHash)
	set("url_tags", c.URLTags)
	if l.CallToAction != nil {
		set("call_to_action", l.CallToAction.Type)
	}
	return block, l.Link
}

// creative makes a creative of what an ad's block says it shows, and
// returns its id.
func (a *applier) creative(ctx context.Context, name string, block adfile.Block, link string) (string, error) {
	shown := map[string]any{
		"link": link,
	}
	for field, as := range map[string]string{
		"message":     "message",
		"headline":    "name",
		"description": "description",
	} {
		if v := text(block[field]); v != "" {
			shown[as] = v
		}
	}
	if ref := text(block["image"]); ref != "" {
		hash, err := a.image(ctx, ref)
		if err != nil {
			return "", err
		}
		shown["image_hash"] = hash
	}
	if kind := text(block["call_to_action"]); kind != "" {
		shown["call_to_action"] = map[string]any{
			"type": kind,
			"value": map[string]any{
				"link": link,
			},
		}
	}
	story := map[string]any{
		"page_id":   text(block["page_id"]),
		"link_data": shown,
	}
	if id := text(block["instagram_user_id"]); id != "" {
		story["instagram_user_id"] = id
	}
	data := map[string]any{
		"name":              name,
		"object_story_spec": story,
	}
	if tags := text(block["url_tags"]); tags != "" {
		data["url_tags"] = tags
	}
	id, err := a.platform.post(ctx, "create ad creative", a.account+"/adcreatives", data)
	if err != nil {
		return "", err
	}
	if id == "" {
		return "", fmt.Errorf("meta ads: create ad creative: no id was returned")
	}
	return id, nil
}

// image is the hash of the image of an asset: the one the account has, or
// the one the API gives the asset's content, which is uploaded once. A
// reference that is no asset's is a hash already, of an ad the account
// has.
func (a *applier) image(ctx context.Context, ref string) (string, error) {
	if hash, has := a.hashes[ref]; has {
		return hash, nil
	}
	asset, has := a.assets[ref]
	if !has {
		return ref, nil
	}
	hash := asset.ID
	if hash == "" {
		var err error
		hash, err = a.platform.upload(ctx, a.account, asset.Data)
		if err != nil {
			return "", err
		}
		a.res.Assets[hash] = ref
	}
	a.hashes[ref] = hash
	return hash, nil
}

// create makes an object, and keeps its id.
func (a *applier) create(ctx context.Context, c adfile.Change) error {
	data := map[string]any{
		"name":   name(c),
		"status": statusOf(c.Block["paused"]),
	}
	switch c.Kind {
	case adfile.KindCampaign:
		data["objective"] = text(c.Block["objective"])
		// The API makes no campaign that does not say its categories,
		// and takes none of them as a list of nothing.
		categories, _ := c.Block["special_ad_categories"].([]any)
		data["special_ad_categories"] = append([]any{}, categories...)
		for _, field := range []string{"buying_type", "bid_strategy"} {
			if v := text(c.Block[field]); v != "" {
				data[field] = v
			}
		}
		if budget := text(c.Block["budget"]); budget != "" {
			if err := a.budget(data, budget); err != nil {
				return err
			}
		}
		if c.Block["spend_cap"] != nil {
			cap, err := a.amount("spend_cap", c.Block["spend_cap"], "")
			if err != nil {
				return err
			}
			data["spend_cap"] = cap
		}
		countries := make([]any, len(c.Geo))
		for i, country := range c.Geo {
			countries[i] = country.String()
		}
		a.geo[c.Path] = countries
	case adfile.KindGroup:
		parent, err := a.parent(c)
		if err != nil {
			return err
		}
		data["campaign_id"] = parent
		for _, field := range []string{"bid_strategy", "billing_event", "optimization_goal", "destination_type"} {
			if v := text(c.Block[field]); v != "" {
				data[field] = v
			}
		}
		if budget := text(c.Block["budget"]); budget != "" {
			if err := a.budget(data, budget); err != nil {
				return err
			}
		}
		if c.Block["bid_amount"] != nil {
			amount, err := a.amount("bid_amount", c.Block["bid_amount"], "")
			if err != nil {
				return err
			}
			data["bid_amount"] = amount
		}
		for _, field := range []string{"start_time", "end_time"} {
			if at := text(c.Block[field]); at != "" {
				at, err := seconds(field, at)
				if err != nil {
					return err
				}
				data[field] = at
			}
		}
		targeting := make(map[string]any)
		for _, field := range targetingFields {
			if v, has := c.Block[field]; has && v != nil {
				setTargeting(targeting, field, v)
			}
		}
		// The countries an ad set does not have of its own are its
		// campaign's: those the campaign was made or changed with, or
		// those the ad sets it has target.
		if _, own := targeting["geo_locations"]; !own {
			campaign := c.Path[:strings.LastIndexByte(c.Path, '/')]
			countries, known := a.geo[campaign]
			if !known {
				sets, err := a.adSets(ctx, parent)
				if err != nil {
					return err
				}
				if len(sets) > 0 {
					places, _ := sets[0].Targeting["geo_locations"].(map[string]any)
					countries, _ = places["countries"].([]any)
				}
			}
			setTargeting(targeting, "countries", countries)
		}
		data["targeting"] = targeting
	case adfile.KindAd:
		parent, err := a.parent(c)
		if err != nil {
			return err
		}
		id, err := a.creative(ctx, name(c), c.Block, c.URL)
		if err != nil {
			return err
		}
		data["adset_id"] = parent
		data["creative"] = map[string]any{
			"creative_id": id,
		}
	}
	id, err := a.platform.post(ctx, "create "+c.Kind, a.account+"/"+edges[c.Kind], data)
	if err != nil {
		return err
	}
	if id == "" {
		return fmt.Errorf(
			"meta ads: create %s: no id was returned",
			c.Kind,
		)
	}
	a.res.IDs[c.Path] = id
	return nil
}

// adSets reads the ad sets of a campaign that run or may, with the
// targeting of each.
func (a *applier) adSets(ctx context.Context, campaign string) (sets []adSet, err error) {
	query := url.Values{
		"fields": {"id,status,campaign_id,targeting"},
	}
	for g, err := range list[adSet](ctx, a.platform, "list ad sets", a.account+"/adsets", query) {
		if err != nil {
			return nil, err
		}
		if g.CampaignID != campaign || gone(g.Status) {
			continue
		}
		if g.Targeting == nil {
			g.Targeting = make(map[string]any)
		}
		sets = append(sets, g)
	}
	return sets, nil
}

// budget sets in what is sent a budget of the configuration: its amount,
// under the name of its period, and nothing of the other, which the
// object has not.
func (a *applier) budget(data map[string]any, budget string) error {
	amount, period, _ := strings.Cut(budget, "/")
	least, err := parseAmount(amount, a.unit)
	if err != nil {
		return fmt.Errorf(
			"meta ads: budget: %w",
			err,
		)
	}
	switch period {
	case "day":
		data["daily_budget"] = fmt.Sprint(least)
	case "lifetime":
		data["lifetime_budget"] = fmt.Sprint(least)
	default:
		return fmt.Errorf(
			"meta ads: budget: %q is not of a period: write it as"+
				" 50/day or 500/lifetime",
			budget,
		)
	}
	return nil
}

// amount is an amount of the configuration as the API takes it, in the
// least unit of the account's currency, and unset where it is not set.
func (a *applier) amount(field string, v any, unset string) (string, error) {
	if v == nil {
		return unset, nil
	}
	least, err := parseAmount(text(v), a.unit)
	if err != nil {
		return "", fmt.Errorf(
			"meta ads: %s: %w",
			field, err,
		)
	}
	return fmt.Sprint(least), nil
}

// parent is the id of what an object to create is under: as the change has
// it, or as this apply made it.
func (a *applier) parent(c adfile.Change) (string, error) {
	if c.ParentID != "" {
		return c.ParentID, nil
	}
	path := c.Path[:strings.LastIndexByte(c.Path, '/')]
	if id, has := a.res.IDs[path]; has {
		return id, nil
	}
	return "", fmt.Errorf(
		"meta ads: %s is not there to make %s in",
		path, c.Path,
	)
}

// name is the name an object is made with: its block's, or the one it has
// in the configuration.
func name(c adfile.Change) string {
	if n := text(c.Block["name"]); n != "" {
		return n
	}
	return c.Path[strings.LastIndexByte(c.Path, '/')+1:]
}

// unexpected is the error of a field that Narrow let through and nothing
// sets.
func unexpected(c adfile.Change, f adfile.FieldChange) error {
	return fmt.Errorf(
		"meta ads: %s of a %s is not one that is set",
		f.Name, c.Kind,
	)
}

// statusOf is the status of an object that is paused or is not.
func statusOf(paused any) string {
	if paused, _ := paused.(bool); paused {
		return "PAUSED"
	}
	return "ACTIVE"
}

// seconds is a time of the configuration as the API has it, in seconds of
// Unix time.
func seconds(field, at string) (string, error) {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return "", fmt.Errorf(
			"meta ads: %s: %q is not a time: write it as"+
				" 2027-01-01T00:00:00Z",
			field, at,
		)
	}
	return fmt.Sprint(t.Unix()), nil
}

// parseAmount is an amount of a currency in its least unit, exactly:
// "2.5" of a hundred to one is 250.
func parseAmount(amount string, unit int64) (int64, error) {
	digits := 2
	if unit == 1 {
		digits = 0
	}
	units, fraction, _ := strings.Cut(amount, ".")
	if units == "" && fraction == "" || len(fraction) > digits {
		return 0, fmt.Errorf(
			"%q is not an amount of the account's currency",
			amount,
		)
	}
	var least int64
	for _, r := range units + fraction + strings.Repeat("0", digits-len(fraction)) {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf(
				"%q is not an amount",
				amount,
			)
		}
		least = least*10 + int64(r-'0')
	}
	return least, nil
}
