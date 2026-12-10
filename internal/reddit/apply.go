package reddit

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"adfile.dev/adfile"
	"adfile.dev/adfile/iso"
)

// applied is the fields of each kind of object that Apply sets on one the
// account has. An ad's other fields are its post's, and a post is not
// changed.
var applied = map[string][]string{
	adfile.KindCampaign: {
		"name", "paused", "budget", "spend_cap", "geo", "languages",
	},
	adfile.KindGroup: {
		"name", "paused", "budget", "bid.strategy", "bid.type",
		"bid.amount", "optimization_goal", "conversion_pixel_id",
		"start_time", "end_time",
	},
	adfile.KindAd: {
		"name", "paused", "url", "url_parameters",
	},
}

// targetingFields is the fields of an ad group's block that are of its
// targeting, each with its name there and whether its values are
// enumerated ones, which the API has in uppercase.
var targetingFields = map[string]struct {
	name string
	enum bool
}{
	"subreddits":            {name: "communities"},
	"interests":             {name: "interests"},
	"keywords":              {name: "keywords"},
	"audiences":             {name: "custom_audience_ids"},
	"excluded_subreddits":   {name: "excluded_communities"},
	"excluded_interests":    {name: "excluded_interests"},
	"excluded_keywords":     {name: "excluded_keywords"},
	"excluded_audiences":    {name: "excluded_custom_audience_ids"},
	"excluded_geolocations": {name: "excluded_geolocations"},
	"geolocations":          {name: "geolocations"},
	"languages":             {name: "languages", enum: true},
	"platforms":             {name: "platforms", enum: true},
	"placements":            {name: "locations", enum: true},
	"view_modes":            {name: "view_modes", enum: true},
	"carriers":              {name: "carriers", enum: true},
	"gender":                {name: "gender", enum: true},
	"expand_targeting":      {name: "expand_targeting"},
	"devices":               {name: "devices"},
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
		return c, true, nil
	case adfile.ActionRemove:
		return c, true, nil
	}
	narrowed = c
	narrowed.Fields = nil
	for _, f := range c.Fields {
		_, targeting := targetingFields[f.Name]
		switch {
		case f.Immutable:
			left = append(left, f.Name+" (cannot be changed in place)")
		case f.Name == "budget" && f.To != nil && period(f.From) != period(f.To):
			// A goal's value is set, and its type is as it was made.
			left = append(left, f.Name+" (its period cannot be changed in place)")
		case slices.Contains(applied[c.Kind], f.Name),
			c.Kind == adfile.KindGroup && targeting:

			narrowed.Fields = append(narrowed.Fields, f)
		case c.Kind == adfile.KindAd:
			left = append(left, f.Name+" (of the ad's post, which is not changed)")
		default:
			left = append(left, f.Name)
		}
	}
	return narrowed, len(narrowed.Fields) > 0, left
}

// Apply implements [adfile.Platform]. The API has no check without
// doing and no request that is made whole or not at all: a request to
// check is answered by what can be known without making anything, and the
// changes are made one at a time, in order, until one fails. The error of
// that one says how many were made before it, and the result has what
// they created.
func (p *Platform) Apply(ctx context.Context, req adfile.ApplyRequest) (res adfile.ApplyResult, err error) {
	accountID, _ := req.Settings["ad_account_id"].(string)
	if accountID == "" {
		return res, errors.New("reddit ads: apply: the account has no ad_account_id")
	}
	a := applier{
		platform: p,
		account:  accountID,
		settings: req.Settings,
		assets:   req.Assets,
		geo:      make(map[string]places),
		res: adfile.ApplyResult{
			IDs:    make(map[string]string),
			Assets: make(map[string]string),
		},
	}
	if req.ValidateOnly {
		return res, a.check(ctx, req.Changes)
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
	settings adfile.Block
	assets   map[string]adfile.ApplyAsset

	// res is what the apply has created so far.
	res adfile.ApplyResult

	// geo is the countries and languages of the campaigns this apply
	// made, by path, images where Reddit fetches each asset from, by
	// reference, and profileID who posts are made as, once known.
	geo       map[string]places
	images    map[string]string
	profileID string

	// groups is the ad groups of the account as the API has them, read
	// when a change first takes them.
	groups []rawAdGroup
	read   bool

	// ads is the ads of the account, by id, read likewise.
	ads map[string]ad
}

// rawAdGroup is an ad group with its targeting as the API has it, whole:
// a targeting is set whole, and what is not changed in it is sent back as
// it came.
type rawAdGroup struct {
	ID               string         `json:"id"`
	CampaignID       string         `json:"campaign_id"`
	ConfiguredStatus string         `json:"configured_status"`
	Targeting        map[string]any `json:"targeting"`
}

// adGroups returns the ad groups of the account.
func (a *applier) adGroups(ctx context.Context) ([]rawAdGroup, error) {
	if a.read {
		return a.groups, nil
	}
	path := "ad_accounts/" + url.PathEscape(a.account) + "/ad_groups"
	for g, err := range list[rawAdGroup](ctx, a.platform, "list ad groups", path, nil) {
		if err != nil {
			return nil, err
		}
		if g.Targeting == nil {
			g.Targeting = make(map[string]any)
		}
		a.groups = append(a.groups, g)
	}
	a.read = true
	return a.groups, nil
}

// ad returns an ad of the account, with where a click on it goes.
func (a *applier) ad(ctx context.Context, id string) (ad, error) {
	if a.ads == nil {
		a.ads = make(map[string]ad)
		path := "ad_accounts/" + url.PathEscape(a.account) + "/ads"
		for found, err := range list[ad](ctx, a.platform, "list ads", path, nil) {
			if err != nil {
				a.ads = nil
				return ad{}, err
			}
			a.ads[found.ID] = found
		}
	}
	found, has := a.ads[id]
	if !has {
		return ad{}, fmt.Errorf(
			"reddit ads: the account has no ad %q",
			id,
		)
	}
	return found, nil
}

// paused reports whether the ad or the ad group of a change is paused
// in the account, and whether that is known: it is not where the
// account could not be read or has no such object.
func (a *applier) paused(ctx context.Context, c adfile.Change) (paused, known bool) {
	switch c.Kind {
	case adfile.KindAd:
		found, err := a.ad(ctx, c.ID)
		if err != nil {
			return false, false
		}
		return found.ConfiguredStatus == "PAUSED", true
	case adfile.KindGroup:
		groups, err := a.adGroups(ctx)
		if err != nil {
			return false, false
		}
		for _, g := range groups {
			if g.ID == c.ID {
				return g.ConfiguredStatus == "PAUSED", true
			}
		}
	}
	return false, false
}

// apply makes a change.
func (a *applier) apply(ctx context.Context, c adfile.Change) error {
	var resource string
	switch c.Kind {
	case adfile.KindCampaign:
		resource = "campaigns/"
	case adfile.KindGroup:
		resource = "ad_groups/"
	case adfile.KindAd:
		resource = "ads/"
	}
	resource += url.PathEscape(c.ID)

	switch c.Action {
	case adfile.ActionRemove:
		// What goes with an object above it is no longer run when that
		// one is not.
		if c.Implied {
			return nil
		}
		status := "DELETED"
		// A campaign is archived, which is as far as Reddit lets one be
		// removed at once: "A campaign must be archived before it can
		// be deleted", it says of one that is not, and of one that was
		// archived the moment before. An archived campaign runs nothing
		// and is read as one that is not there, as a deleted one is.
		if c.Kind == adfile.KindCampaign {
			status = "ARCHIVED"
		}
		err := a.platform.patch(ctx, "remove "+c.Kind, resource, map[string]any{
			"configured_status": status,
		})
		if err == nil || status != "DELETED" {
			return err
		}
		// Reddit deletes neither what runs ("Cannot delete an ad that
		// is running") nor, of ads, what was changed lately ("Cannot
		// delete an ad that has been modified in the last 3 hours").
		// So what was refused is paused where it is not paused yet,
		// once, and asked for again: ad groups paused the moment
		// before were seen to be deleted. Where that is refused too,
		// it runs no more, the lock keeps it, and the same apply
		// removes it when Reddit lets it be.
		if paused, known := a.paused(ctx, c); !known || paused {
			return err
		}
		perr := a.platform.patch(ctx, "pause "+c.Kind, resource, map[string]any{
			"configured_status": "PAUSED",
		})
		if perr != nil {
			return errors.Join(err, perr)
		}
		err = a.platform.patch(ctx, "remove "+c.Kind, resource, map[string]any{
			"configured_status": status,
		})
		if err == nil {
			return nil
		}
		return fmt.Errorf(
			"%w; it is paused now, and the same apply removes it"+
				" when Reddit lets it be removed",
			err,
		)
	case adfile.ActionCreate:
		return a.create(ctx, c)
	}
	// A campaign's countries and languages are its ad groups', so one
	// with no ad group has nowhere to keep them: they are remembered for
	// the ad groups that are made of it after.
	if c.Kind == adfile.KindCampaign {
		var (
			set   places
			found bool
		)
		for _, f := range c.Fields {
			list, _ := f.To.([]any)
			switch f.Name {
			case "geo":
				for _, v := range list {
					country, err := iso.ParseCountry(iso.Alpha2, text(v))
					if err != nil {
						return fmt.Errorf(
							"reddit ads: geo: %w",
							err,
						)
					}
					set.geo = append(set.geo, country)
				}
				found = true
			case "languages":
				for _, v := range list {
					language, err := iso.ParseLanguage(iso.Alpha2, text(v))
					if err != nil {
						return fmt.Errorf(
							"reddit ads: languages: %w",
							err,
						)
					}
					set.languages = append(set.languages, language)
				}
				found = true
			}
		}
		if found {
			a.geo[c.Path] = set
		}
	}
	var (
		data = make(map[string]any)
		// targeting is what the change sets of an ad group's targeting,
		// by the names the API has.
		targeting = make(map[string]any)

		// link and query are where a click on an ad goes, where the
		// change sets them.
		link, query *string
	)
	for _, f := range c.Fields {
		switch f.Name {
		case "name":
			data["name"] = f.To
		case "paused":
			data["configured_status"] = "ACTIVE"
			if paused, _ := f.To.(bool); paused {
				data["configured_status"] = "PAUSED"
			}
		case "budget":
			// What is not set is null there, which the API takes for
			// each of these.
			if f.To == nil {
				data["goal_value"] = nil
				continue
			}
			amount, _, _ := strings.Cut(text(f.To), "/")
			micros, err := parseMicros(amount)
			if err != nil {
				return fmt.Errorf(
					"reddit ads: budget: %w",
					err,
				)
			}
			data["goal_value"] = micros
		case "spend_cap", "bid.amount":
			name := "spend_cap"
			if f.Name == "bid.amount" {
				name = "bid_value"
			}
			if f.To == nil {
				data[name] = nil
				continue
			}
			micros, err := parseMicros(text(f.To))
			if err != nil {
				return fmt.Errorf(
					"reddit ads: %s: %w",
					f.Name, err,
				)
			}
			data[name] = micros
		case "bid.strategy":
			data["bid_strategy"] = upper(f.To)
		case "bid.type":
			data["bid_type"] = upper(f.To)
		case "optimization_goal":
			data["optimization_goal"] = upper(f.To)
		case "start_time", "end_time", "conversion_pixel_id":
			data[f.Name] = f.To
		case "url":
			link = new(text(f.To))
		case "url_parameters":
			query = new(text(f.To))
		case "geo":
			// A campaign's countries and languages are its ad groups'.
			targeting["geolocations"] = f.To
		default:
			t, has := targetingFields[f.Name]
			if !has {
				return fmt.Errorf(
					"reddit ads: field %q is not one that is set",
					f.Name,
				)
			}
			// An ad group with no places or languages of its own has
			// its campaign's. Where they differ among a campaign's ad
			// groups the account has none as the campaign's, so a
			// campaign that has any is changed in this plan, before its
			// ad groups, and gave them to every one of them: there is
			// nothing left to set. A campaign that has none leaves the
			// ad group with none.
			if own := f.Name == "geolocations" || f.Name == "languages"; own && f.To == nil {
				campaign, _, _ := strings.Cut(c.Path, "/")
				set := a.geo[campaign]
				if f.Name == "geolocations" && len(set.geo) > 0 || f.Name == "languages" && len(set.languages) > 0 {
					continue
				}
				targeting[t.name] = []any{}
				continue
			}
			targeting[t.name] = targetingValue(f.Name, f.To)
		}
	}
	if len(targeting) > 0 {
		groups, err := a.adGroups(ctx)
		if err != nil {
			return err
		}
		for i := range groups {
			g := &groups[i]
			switch {
			case c.Kind == adfile.KindCampaign && g.CampaignID == c.ID && !gone(g.ConfiguredStatus):
				setTargeting(g.Targeting, targeting)
				err := a.platform.patch(ctx, "update ad group", "ad_groups/"+url.PathEscape(g.ID), map[string]any{
					"targeting": g.Targeting,
				})
				if err != nil {
					return err
				}
			case c.Kind == adfile.KindGroup && g.ID == c.ID:
				setTargeting(g.Targeting, targeting)
				data["targeting"] = g.Targeting
			}
		}
		if _, found := data["targeting"]; !found && c.Kind == adfile.KindGroup {
			return fmt.Errorf(
				"reddit ads: the account has no ad group %q",
				c.ID,
			)
		}
	}
	if link != nil || query != nil {
		// An account has UTM parameters in the URL or beside it, and
		// the configuration beside it. They are written in the URL,
		// as Reddit takes none beside it for some campaigns, and those
		// an ad has beside it are taken out, so that a parameter is in
		// one place afterwards.
		current, err := a.ad(ctx, c.ID)
		if err != nil {
			return err
		}
		cleaned, parameters := click(current.ClickURL, current.parameters())
		if link != nil {
			cleaned = *link
		}
		if query != nil {
			parameters = *query
		}
		if cleaned != "" {
			data["click_url"] = tagged(cleaned, parameters)
		}
		if len(current.Parameters) > 0 {
			data["click_url_query_parameters"] = []any{}
		}
	}
	if len(data) == 0 {
		return nil
	}
	return a.platform.patch(ctx, "update "+c.Kind, resource, data)
}

// targetingValue is the value of a field of an ad group's block that is of
// its targeting, as the API has it: enumerated values in capitals. The
// kinds of device are left for setTargeting.
func targetingValue(field string, v any) any {
	if t := targetingFields[field]; t.enum {
		return upper(v)
	}
	return v
}

// setTargeting sets fields of a targeting as the API has it. The kinds of
// device that are set keep what the targeting has of them that the
// configuration does not: the models.
func setTargeting(targeting, set map[string]any) {
	for name, v := range set {
		if name != "devices" {
			targeting[name] = v
			continue
		}
		var (
			had, _  = targeting["devices"].([]any)
			list, _ = v.([]any)
			devices = make([]any, 0, len(list))
		)
		for _, e := range list {
			// A kind of device is its type, unless it says more.
			d, _ := e.(map[string]any)
			if d == nil {
				d = map[string]any{
					"type": e,
				}
			}
			device := map[string]any{
				"type": upper(d["type"]),
			}
			if d["os"] != nil {
				device["os"] = upper(d["os"])
			}
			for _, name := range []string{"min_version", "max_version"} {
				if d[name] != nil {
					device[name] = d[name]
				}
			}
			for _, h := range had {
				old, _ := h.(map[string]any)
				if old["type"] == device["type"] && old["os"] == device["os"] && old["label_map"] != nil {
					device["label_map"] = old["label_map"]
				}
			}
			devices = append(devices, device)
		}
		targeting["devices"] = devices
	}
}

// period is what a budget is for: "day" of "40/day".
func period(budget any) string {
	_, p, _ := strings.Cut(text(budget), "/")
	return p
}

// text is a value that is a text, and empty for one that is not.
func text(v any) string {
	s, _ := v.(string)
	return s
}

// upper is an enumerated value, or a list of them, as the API has it.
func upper(v any) any {
	switch v := v.(type) {
	case string:
		return strings.ToUpper(v)
	case []any:
		list := make([]any, len(v))
		for i, e := range v {
			list[i] = upper(e)
		}
		return list
	}
	return v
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
