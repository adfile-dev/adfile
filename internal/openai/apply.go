package openai

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"adfile.dev/adfile"
)

// resources is where the API has each kind of object.
var resources = map[string]string{
	adfile.KindCampaign: "campaigns",
	adfile.KindGroup:    "ad_groups",
	adfile.KindAd:       "ads",
}

// Narrow implements [adfile.Platform].
func (p *Platform) Narrow(c adfile.Change) (narrowed adfile.Change, ok bool, left []string) {
	switch c.Action {
	case adfile.ActionCreate:
		// What lacks something is not created, and the plan says what it
		// lacks before anything is asked.
		if problems := createProblems(c); len(problems) > 0 {
			return c, false, problems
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
		case f.Name == "budget" && period(f.From) == "day" && period(f.To) == "lifetime":
			left = append(left, f.Name+" (a daily budget cannot be made one of a lifetime in place)")
		default:
			narrowed.Fields = append(narrowed.Fields, f)
		}
	}
	return narrowed, len(narrowed.Fields) > 0, left
}

// noLanguages is what is said of a campaign's languages, which OpenAI has
// no targeting by.
const noLanguages = "languages (OpenAI targets none)"

// createProblems is what an object to create lacks that the API makes none
// without.
func createProblems(c adfile.Change) (problems []string) {
	switch c.Kind {
	case adfile.KindCampaign:
		if text(c.Block["budget"]) == "" {
			problems = append(problems, "a campaign is not created without a budget")
		}
	case adfile.KindGroup:
		bid, _ := c.Block["bid"].(map[string]any)
		if text(bid["event"]) == "" {
			problems = append(problems, "an ad group is not created without bid.event: impression or click")
		}
	case adfile.KindAd:
		if c.URL == "" {
			problems = append(problems, "an ad is not created without a url")
		}
		// The spec does not call the image required, and the API makes
		// no card without one: "creative.file_id is required". An ad
		// that leaves its image to the platform has none here.
		if text(c.Block["image"]) == "" {
			problems = append(problems, "an ad is not created without an image")
		}
	}
	return problems
}

// Apply implements [adfile.Platform]. The API has no check without
// doing and no request that is made whole or not at all: a request to
// check is answered by what can be known without making anything, which
// is that the key is of the account, and the changes are made one at a
// time, in order, until one fails. The error of that one says how many
// were made before it, and the result has what they created.
func (p *Platform) Apply(ctx context.Context, req adfile.ApplyRequest) (res adfile.ApplyResult, err error) {
	if _, err := p.reach(ctx, "apply", req.Settings); err != nil {
		return res, err
	}
	a := applier{
		platform: p,
		assets:   req.Assets,
		files:    make(map[string]string),
		res: adfile.ApplyResult{
			IDs:    make(map[string]string),
			Assets: make(map[string]string),
		},
	}
	if req.ValidateOnly {
		return res, nil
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

// applier makes the changes of an apply to the ad account.
type applier struct {
	platform *Platform
	assets   map[string]adfile.ApplyAsset

	// res is what the apply has created so far, and files the id of the
	// file of each asset it was given or had, by the asset's reference.
	res   adfile.ApplyResult
	files map[string]string
}

func (a *applier) apply(ctx context.Context, c adfile.Change) error {
	resource, has := resources[c.Kind]
	if !has {
		return fmt.Errorf(
			"openai ads: unexpected kind: %q",
			c.Kind,
		)
	}
	switch c.Action {
	case adfile.ActionCreate:
		return a.create(ctx, c)
	case adfile.ActionRemove:
		// What goes with an object above it is no longer run when that
		// one is not.
		if c.Implied {
			return nil
		}
		at := resource + "/" + url.PathEscape(c.ID)
		// To archive is as far as the API removes: an archived object
		// runs nothing, is not brought back, and is read as one that is
		// not there.
		_, err := post[map[string]any](ctx, a.platform, "archive "+c.Kind, at+"/archive", nil)
		return err
	}
	var (
		data map[string]any
		err  error
		at   = resource + "/" + url.PathEscape(c.ID)
	)
	switch c.Kind {
	case adfile.KindCampaign:
		data, err = a.campaign(ctx, at, c)
	case adfile.KindGroup:
		data, err = a.group(ctx, at, c)
	case adfile.KindAd:
		data, err = a.ad(ctx, at, c)
	}
	if err != nil {
		return err
	}
	_, err = post[map[string]any](ctx, a.platform, "update "+c.Kind, at, data)
	return err
}

// campaign is what a change of a campaign sends. A campaign's targeting is
// set whole, so it is read first and sent back with what is changed in it.
func (a *applier) campaign(ctx context.Context, at string, c adfile.Change) (map[string]any, error) {
	var (
		data      = make(map[string]any)
		targeting map[string]any
	)
	for _, f := range c.Fields {
		switch f.Name {
		case "name":
			data["name"] = f.To
		case "description":
			data["description"] = f.To
		case "paused":
			data["status"] = statusOf(f.To)
		case "budget":
			budget, err := budgetOf(text(f.To))
			if err != nil {
				return nil, err
			}
			data["budget"] = budget
		case "start_time", "end_time":
			// One that is not set is null there, which the API takes.
			if f.To == nil {
				data[f.Name] = nil
				continue
			}
			seconds, err := seconds(f.Name, text(f.To))
			if err != nil {
				return nil, err
			}
			data[f.Name] = seconds
		case "geo", "locations", "excluded_countries", "excluded_locations", "platforms":
			if targeting == nil {
				whole, err := get[map[string]any](ctx, a.platform, "get campaign", at)
				if err != nil {
					return nil, err
				}
				targeting, _ = whole["targeting"].(map[string]any)
				if targeting == nil {
					targeting = make(map[string]any)
				}
				// What the API has as nothing is left out, and so kept
				// as it is: an empty object of platforms is refused.
				for name, v := range targeting {
					if obj, is := v.(map[string]any); v == nil || is && len(obj) == 0 {
						delete(targeting, name)
					}
				}
			}
			setTargeting(targeting, f.Name, f.To)
		default:
			return nil, unexpected(c, f)
		}
	}
	if targeting != nil {
		data["targeting"] = targeting
	}
	return data, nil
}

// setTargeting sets in a campaign's targeting what a field of its block
// says.
func setTargeting(targeting map[string]any, field string, v any) {
	list, _ := v.([]any)
	within := func(name string) map[string]any {
		obj, _ := targeting[name].(map[string]any)
		if obj == nil {
			obj = make(map[string]any)
			targeting[name] = obj
		}
		return obj
	}
	// A country may be among the places, as Ads Manager writes one. The
	// countries that are set take those out, as they are the same list,
	// and the places that are set keep them.
	countries := func(name string) {
		obj := within(name)
		obj["countries"] = uppers(list)
		if kept := placesOf(obj, false); len(kept) > 0 || obj["include"] != nil {
			obj["include"] = kept
		}
	}
	places := func(name string) {
		obj := within(name)
		out := placesOf(obj, true)
		for _, id := range list {
			out = append(out, map[string]any{
				"id": id,
			})
		}
		obj["include"] = out
	}
	switch field {
	case "geo":
		countries("locations")
	case "locations":
		places("locations")
	case "excluded_countries":
		countries("excluded_locations")
	case "excluded_locations":
		places("excluded_locations")
	case "platforms":
		// No platforms is every platform, which the API has as none
		// said: an empty list is refused.
		if len(list) == 0 {
			targeting["platforms"] = nil
			return
		}
		targeting["platforms"] = map[string]any{
			"included": list,
		}
	}
}

// bid returns how an ad group bids, as the configuration has it: the
// strategy and the amount in millionths. The API has a target apart, as
// `target_strategy` and `target_micros`, and any other as `strategy` and
// `max_bid_micros`; here a target is a strategy as any, and its amount
// the amount.
func (g adGroup) bid() (strategy string, amount int64) {
	if g.Bidding.TargetStrategy != "" {
		return g.Bidding.TargetStrategy, g.Bidding.TargetMicros
	}
	return g.Bidding.Strategy, g.Bidding.MaxBidMicros
}

// isTarget reports whether a strategy bids to a target.
func isTarget(strategy string) bool {
	return strings.HasPrefix(strategy, "target_")
}

// amountField returns the field a request has the amount of a strategy
// in.
func amountField(strategy string) string {
	if isTarget(strategy) {
		return "target_micros"
	}
	return "max_bid_micros"
}

// group is what a change of an ad group sends. How it bids is set whole,
// with what it is paid by, so the ad group is read first where a change is
// of its bid.
func (a *applier) group(ctx context.Context, at string, c adfile.Change) (map[string]any, error) {
	var (
		data = make(map[string]any)

		// event, strategy and amount are how the ad group is to bid,
		// where the change says: as it bids, with what is changed.
		bids            bool
		event, strategy string
		amount          int64
		strategyChanged bool
		amountWithdrawn bool
	)
	readCurrentGroup := func() error {
		if bids {
			return nil
		}
		current, err := get[adGroup](ctx, a.platform, "get ad group", at)
		if err != nil {
			return err
		}
		bids = true
		event = current.Bidding.BillingEventType
		strategy, amount = current.bid()
		return nil
	}
	for _, f := range c.Fields {
		switch f.Name {
		case "name":
			data["name"] = f.To
		case "description":
			data["description"] = f.To
		case "paused":
			data["status"] = statusOf(f.To)
		case "context_hints":
			data["context_hints"] = f.To
		case "bid.event":
			if err := readCurrentGroup(); err != nil {
				return nil, err
			}
			event = text(f.To)
		case "bid.strategy":
			if err := readCurrentGroup(); err != nil {
				return nil, err
			}
			strategy, strategyChanged = text(f.To), true
		case "bid.amount":
			if err := readCurrentGroup(); err != nil {
				return nil, err
			}
			if text(f.To) == "" {
				amount, amountWithdrawn = 0, true
				continue
			}
			var err error
			amount, err = parseMicros(text(f.To))
			if err != nil {
				return nil, fmt.Errorf(
					"openai ads: bid.amount: %w",
					err,
				)
			}
		default:
			return nil, unexpected(c, f)
		}
	}
	if bids {
		// A strategy is sent where it is changed, and an amount alone
		// where it is not: so the API has an amount changed. A target
		// is sent with its strategy always, as the API has it.
		bidding := map[string]any{
			"billing_event_type": event,
		}
		if strategyChanged || isTarget(strategy) {
			bidding["strategy"] = strategy
		}
		if amount > 0 && !amountWithdrawn && !strings.HasPrefix(strategy, "maximize_") {
			bidding[amountField(strategy)] = amount
		}
		data["bidding_config"] = bidding
	}
	return data, nil
}

// ad is what a change of an ad sends. An ad's creative is set whole, so
// the ad is read first where a change is of it.
func (a *applier) ad(ctx context.Context, at string, c adfile.Change) (map[string]any, error) {
	var (
		data = make(map[string]any)

		// shown is the creative as it is to be, and target and
		// parameters where a click goes, apart.
		shown              map[string]any
		target, parameters string
	)
	read := func() error {
		if shown != nil {
			return nil
		}
		current, err := get[ad](ctx, a.platform, "get ad", at)
		if err != nil {
			return err
		}
		shown = map[string]any{
			"type":  current.Creative.Type,
			"title": current.Creative.Title,
			"body":  current.Creative.Body,
		}
		if current.Creative.FileID != "" {
			shown["file_id"] = current.Creative.FileID
		}
		if current.Creative.TargetURL != nil {
			target, parameters = untagged(*current.Creative.TargetURL)
		}
		return nil
	}
	for _, f := range c.Fields {
		switch f.Name {
		case "name":
			data["name"] = f.To
			continue
		case "paused":
			data["status"] = statusOf(f.To)
			continue
		}
		if err := read(); err != nil {
			return nil, err
		}
		switch f.Name {
		case "title", "body":
			shown[f.Name] = f.To
		case "url":
			target = text(f.To)
		case "url_parameters":
			parameters = text(f.To)
		case "image":
			if text(f.To) == "" {
				delete(shown, "file_id")
				continue
			}
			id, err := a.file(ctx, text(f.To))
			if err != nil {
				return nil, err
			}
			shown["file_id"] = id
		default:
			return nil, unexpected(c, f)
		}
	}
	if shown != nil {
		shown["target_url"] = tagged(target, parameters)
		data["creative"] = shown
	}
	return data, nil
}

// file is the id of the file of an asset: the one the API has, or the one
// it gives the asset's content, which is uploaded once.
func (a *applier) file(ctx context.Context, ref string) (string, error) {
	if id, has := a.files[ref]; has {
		return id, nil
	}
	asset, has := a.assets[ref]
	if !has {
		return "", fmt.Errorf(
			"openai ads: no asset %q",
			ref,
		)
	}
	id := asset.ID
	if id == "" {
		var err error
		id, err = a.platform.upload(ctx, asset.Name+fileExt(asset.Data), asset.Data)
		if err != nil {
			return "", err
		}
		a.res.Assets[id] = ref
	}
	a.files[ref] = id
	return id, nil
}

// create makes an object, and keeps its id.
func (a *applier) create(ctx context.Context, c adfile.Change) error {
	data := map[string]any{
		"name":   name(c),
		"status": statusOf(c.Block["paused"]),
	}
	if description := text(c.Block["description"]); description != "" {
		data["description"] = description
	}
	switch c.Kind {
	case adfile.KindCampaign:
		budget, err := budgetOf(text(c.Block["budget"]))
		if err != nil {
			return err
		}
		data["budget"] = budget
		if objective := text(c.Block["objective"]); objective != "" {
			data["bidding_type"] = objective
		}
		for _, name := range []string{"start_time", "end_time"} {
			if at := text(c.Block[name]); at != "" {
				seconds, err := seconds(name, at)
				if err != nil {
					return err
				}
				data[name] = seconds
			}
		}
		targeting := make(map[string]any)
		if len(c.Geo) > 0 {
			countries := make([]any, len(c.Geo))
			for i, country := range c.Geo {
				countries[i] = country.String()
			}
			setTargeting(targeting, "geo", countries)
		}
		for _, name := range []string{"locations", "excluded_countries", "excluded_locations", "platforms"} {
			if list, _ := c.Block[name].([]any); len(list) > 0 {
				setTargeting(targeting, name, list)
			}
		}
		if len(targeting) > 0 {
			data["targeting"] = targeting
		}
		if events, _ := c.Block["conversion_events"].([]any); len(events) > 0 {
			data["conversion_event_setting_ids"] = events
		}
	case adfile.KindGroup:
		parent, err := a.parent(c)
		if err != nil {
			return err
		}
		data["campaign_id"] = parent
		if hints, _ := c.Block["context_hints"].([]any); len(hints) > 0 {
			data["context_hints"] = hints
		}
		bid, _ := c.Block["bid"].(map[string]any)
		bidding := map[string]any{
			"billing_event_type": text(bid["event"]),
		}
		strategy := text(bid["strategy"])
		if strategy != "" {
			bidding["strategy"] = strategy
		}
		if amount := text(bid["amount"]); amount != "" {
			micros, err := parseMicros(amount)
			if err != nil {
				return fmt.Errorf(
					"openai ads: bid.amount: %w",
					err,
				)
			}
			bidding[amountField(strategy)] = micros
		}
		data["bidding_config"] = bidding
	case adfile.KindAd:
		parent, err := a.parent(c)
		if err != nil {
			return err
		}
		data["ad_group_id"] = parent
		shown := map[string]any{
			"type":       "chat_card",
			"title":      c.Block["title"],
			"body":       c.Block["body"],
			"target_url": tagged(c.URL, text(c.Block["url_parameters"])),
		}
		if ref := text(c.Block["image"]); ref != "" {
			id, err := a.file(ctx, ref)
			if err != nil {
				return err
			}
			shown["file_id"] = id
		}
		data["creative"] = shown
	}
	made, err := create[struct {
		ID string `json:"id"`
	}](ctx, a.platform, "create "+c.Kind, resources[c.Kind], c.Path, data)
	if err != nil {
		return err
	}
	if made.ID == "" {
		return fmt.Errorf(
			"openai ads: create %s: no id was returned",
			c.Kind,
		)
	}
	a.res.IDs[c.Path] = made.ID
	return nil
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
		"openai ads: %s is not there to make %s in",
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
		"openai ads: %s of a %s is not one that is set",
		f.Name, c.Kind,
	)
}

// statusOf is the status of an object that is paused or is not.
func statusOf(paused any) string {
	if paused, _ := paused.(bool); paused {
		return "paused"
	}
	return "active"
}

// budgetOf is a budget as the API has it: its amount in micros, under the
// name of its period.
func budgetOf(budget string) (map[string]any, error) {
	amount, _, _ := strings.Cut(budget, "/")
	micros, err := parseMicros(amount)
	if err != nil {
		return nil, fmt.Errorf(
			"openai ads: budget: %w",
			err,
		)
	}
	switch period(budget) {
	case "day":
		return map[string]any{
			"daily_spend_limit_micros": micros,
		}, nil
	case "lifetime":
		return map[string]any{
			"lifetime_spend_limit_micros": micros,
		}, nil
	}
	return nil, fmt.Errorf(
		"openai ads: budget: %q is not of a period: write it as 50/day or"+
			" 500/lifetime",
		budget,
	)
}

// period is what a budget is of: "day" of 50/day.
func period(budget any) string {
	_, p, _ := strings.Cut(text(budget), "/")
	return p
}

// seconds is a time of the configuration as the API has it, in seconds of
// Unix time.
func seconds(field, at string) (int64, error) {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return 0, fmt.Errorf(
			"openai ads: %s: %q is not a time: write it as"+
				" 2027-01-01T00:00:00Z",
			field, at,
		)
	}
	return t.Unix(), nil
}

// text is a value that is a text, and empty for one that is not.
func text(v any) string {
	s, _ := v.(string)
	return s
}

// placesOf is the places a targeting has that are countries, or those
// that are not, as the API gave them.
func placesOf(obj map[string]any, country bool) []any {
	out := []any{}
	have, _ := obj["include"].([]any)
	for _, v := range have {
		place, _ := v.(map[string]any)
		placeType, _ := place["type"].(string)
		code, _ := place["country_code"].(string)
		if (isCountry(placeType) && code != "") == country {
			out = append(out, v)
		}
	}
	return out
}

// uppers is codes of countries as the API has them.
func uppers(list []any) []any {
	out := make([]any, len(list))
	for i, v := range list {
		out[i] = strings.ToUpper(text(v))
	}
	return out
}

// fileExt is the extension of a file of an image, by its content.
func fileExt(data []byte) string {
	switch http.DetectContentType(data) {
	case "image/jpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	}
	return ".png"
}

// parseMicros is an amount in micros, exactly: "2.5" is 2500000.
func parseMicros(amount string) (int64, error) {
	units, fraction, _ := strings.Cut(amount, ".")
	if units == "" && fraction == "" || len(fraction) > 6 {
		return 0, fmt.Errorf(
			"%q is not an amount",
			amount,
		)
	}
	var micros int64
	for _, r := range units + fraction + strings.Repeat("0", 6-len(fraction)) {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf(
				"%q is not an amount",
				amount,
			)
		}
		micros = micros*10 + int64(r-'0')
	}
	return micros, nil
}
