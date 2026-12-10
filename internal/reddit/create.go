package reddit

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"adfile.dev/adfile"
	"adfile.dev/adfile/iso"
)

// pollInterval is how long a post that is being made is left before it is
// asked after again, and pollTimeout how long it is asked after at all.
const (
	pollInterval = 2 * time.Second
	pollTimeout  = 2 * time.Minute
)

// createProblems says what an object to create lacks, each in a few words.
// None means that it is created.
func createProblems(c adfile.Change) (problems []string) {
	switch c.Kind {
	case adfile.KindCampaign:
		if text(c.Block["objective"]) == "" {
			problems = append(problems, "it takes an objective, as clicks")
		}
		// A campaign's own budget is Reddit's campaign budget
		// optimization, which takes more than a budget to set up.
		if c.Block["budget"] != nil {
			problems = append(problems, "a campaign with a budget of its own is not created: give each group its budget")
		}
	case adfile.KindGroup:
		bid, _ := c.Block["bid"].(map[string]any)
		if text(bid["strategy"]) == "" || text(bid["type"]) == "" {
			problems = append(problems, "it takes a bid with a strategy and a type, as {strategy: bidless, type: cpc}")
		}
	case adfile.KindAd:
		switch text(c.Block["type"]) {
		case "text":
			if text(c.Block["body"]) == "" {
				problems = append(problems, "a text ad takes a body")
			}
			// Reddit refuses both of an ad that shows a text post: "Free
			// form ads cannot have a click url."
			if c.URL != "" {
				problems = append(problems, "a text ad takes no url: on Reddit a click on one goes nowhere but to its post, so a link is written in the body")
			}
			if c.Block["url_parameters"] != nil {
				problems = append(problems, "a text ad takes no url_parameters, as it has no url")
			}
		case "image":
			if c.URL == "" {
				problems = append(problems, "an image ad takes a url")
			}
		}
	}
	return problems
}

// created is what the API answers a create with: the object, of which the
// id is kept.
type created struct {
	ID string `json:"id"`
}

// postJob is a job that makes a post.
type postJob struct {
	ID           string `json:"id"`
	Status       string `json:"status"`
	PostID       string `json:"post_id"`
	ErrorMessage string `json:"error_message"`
}

// profile is who a post is made as.
type profile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// check reports what would have a create fail that can be known without
// making anything: an image Reddit cannot fetch, a profile that is not
// settled. The API itself checks nothing without doing it.
func (a *applier) check(ctx context.Context, changes []adfile.Change) error {
	for _, c := range changes {
		if c.Action != adfile.ActionCreate || c.Kind != adfile.KindAd {
			continue
		}
		if _, err := a.profile(ctx); err != nil {
			return err
		}
		if text(c.Block["type"]) != "image" {
			continue
		}
		if _, err := a.imageURL(ctx, text(c.Block["creative"])); err != nil {
			return fmt.Errorf(
				"%w (ad %s)",
				err, c.Path,
			)
		}
	}
	return nil
}

// profile returns the profile posts are made as: the account's, as its
// settings say, or the only one it has.
func (a *applier) profile(ctx context.Context) (string, error) {
	if a.profileID != "" {
		return a.profileID, nil
	}
	if id := text(a.settings["profile_id"]); id != "" {
		a.profileID = id
		return id, nil
	}
	var (
		found []profile
		path  = "ad_accounts/" + url.PathEscape(a.account) + "/profiles"
	)
	for p, err := range list[profile](ctx, a.platform, "list profiles", path, nil) {
		if err != nil {
			return "", err
		}
		found = append(found, p)
	}
	switch len(found) {
	case 0:
		return "", errors.New("reddit ads: the account has no profile to make a post as")
	case 1:
		a.profileID = found[0].ID
		return a.profileID, nil
	}
	var names []string
	for _, p := range found {
		names = append(names, fmt.Sprintf("%s (%q)", p.ID, p.Name))
	}
	return "", fmt.Errorf(
		"reddit ads: the account has %d profiles to make a post as: write the"+
			" profile_id of one in the account's reddit block: %s",
		len(found), strings.Join(names, ", "),
	)
}

// imageURL returns where Reddit fetches an asset from: the address the
// configuration gives it, or where Reddit serves it itself, for a post
// that shows it already. The API takes an image from an address, and none
// that is sent to it.
func (a *applier) imageURL(ctx context.Context, ref string) (string, error) {
	if u, has := a.images[ref]; has {
		return u, nil
	}
	asset, has := a.assets[ref]
	if !has {
		return "", fmt.Errorf(
			"reddit ads: no asset %q",
			ref,
		)
	}
	u := asset.URL
	if u == "" && asset.ID != "" {
		shown, err := get[post](ctx, a.platform, "get post", "posts/"+url.PathEscape(asset.ID))
		if err != nil {
			return "", err
		}
		if len(shown.Content) > 0 {
			u = shown.Content[0].MediaURL
		}
	}
	if u == "" {
		return "", fmt.Errorf(
			"reddit ads: asset %q is one Reddit has not been given, and it"+
				" takes an image from an address and not as a file: write"+
				" the asset's url, where the same file is served",
			asset.Name,
		)
	}
	if a.images == nil {
		a.images = make(map[string]string)
	}
	a.images[ref] = u
	return u, nil
}

// status is how an object is made: as the configuration says, where a
// paused that is not written is false.
func status(block adfile.Block) string {
	if paused, _ := block["paused"].(bool); paused {
		return "PAUSED"
	}
	return "ACTIVE"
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
		"reddit ads: %s is not on Reddit to make %s in",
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

// create makes an object, and keeps its id.
func (a *applier) create(ctx context.Context, c adfile.Change) error {
	var (
		id  string
		err error
	)
	switch c.Kind {
	case adfile.KindCampaign:
		id, err = a.createCampaign(ctx, c)
	case adfile.KindGroup:
		id, err = a.createGroup(ctx, c)
	case adfile.KindAd:
		id, err = a.createAd(ctx, c)
	}
	if err != nil {
		return err
	}
	a.res.IDs[c.Path] = id
	return nil
}

func (a *applier) createCampaign(ctx context.Context, c adfile.Change) (string, error) {
	data := map[string]any{
		"name":              name(c),
		"configured_status": status(c.Block),
		"objective":         upper(c.Block["objective"]),
		// Each ad group has its budget, as the API's guide to setting up
		// a campaign makes one that is not optimized as a whole.
		"is_campaign_budget_optimization": false,
	}
	if cap := text(c.Block["spend_cap"]); cap != "" {
		micros, err := parseMicros(cap)
		if err != nil {
			return "", fmt.Errorf(
				"reddit ads: spend_cap: %w",
				err,
			)
		}
		data["spend_cap"] = micros
	}
	made, err := create[created](ctx, a.platform, "create campaign", "ad_accounts/"+url.PathEscape(a.account)+"/campaigns", data)
	if err != nil {
		return "", err
	}
	// Its countries and languages are those of the ad groups made in it.
	a.geo[c.Path] = places{
		geo:       c.Geo,
		languages: c.Languages,
	}
	return made.ID, nil
}

// places is the countries and the languages of a campaign made by this
// apply.
type places struct {
	geo       []iso.Country
	languages []iso.Language
}

func (a *applier) createGroup(ctx context.Context, c adfile.Change) (string, error) {
	campaignID, err := a.parent(c)
	if err != nil {
		return "", err
	}
	bid, _ := c.Block["bid"].(map[string]any)
	data := map[string]any{
		"campaign_id":       campaignID,
		"name":              name(c),
		"configured_status": status(c.Block),
		"bid_strategy":      upper(bid["strategy"]),
		"bid_type":          upper(bid["type"]),
	}
	// The API's reference has a pixel as required of a new ad group; an
	// account that uses none has ad groups without one all the same, so
	// it is sent where the configuration has it, and Reddit says if it
	// wants one.
	if pixel := text(c.Block["conversion_pixel_id"]); pixel != "" {
		data["conversion_pixel_id"] = pixel
	}
	if amount := text(bid["amount"]); amount != "" {
		micros, err := parseMicros(amount)
		if err != nil {
			return "", fmt.Errorf(
				"reddit ads: bid.amount: %w",
				err,
			)
		}
		data["bid_value"] = micros
	}
	if b := text(c.Block["budget"]); b != "" {
		amount, _, _ := strings.Cut(b, "/")
		micros, err := parseMicros(amount)
		if err != nil {
			return "", fmt.Errorf(
				"reddit ads: budget: %w",
				err,
			)
		}
		data["goal_value"] = micros
		data["goal_type"] = "DAILY_SPEND"
		if period(b) == "lifetime" {
			data["goal_type"] = "LIFETIME_SPEND"
		}
	}
	if goal := c.Block["optimization_goal"]; goal != nil {
		data["optimization_goal"] = upper(goal)
	}
	for _, f := range []string{"start_time", "end_time"} {
		if v := c.Block[f]; v != nil {
			data[f] = v
		}
	}
	// Reddit makes no ad group without a time it starts at, "start_time:
	// Input should be a valid datetime". One that has none written
	// starts now, as one made by hand does, and runs when it is not
	// paused.
	if _, written := data["start_time"]; !written {
		data["start_time"] = a.platform.clock().UTC().Format(time.RFC3339)
	}
	set := make(map[string]any)
	for field, t := range targetingFields {
		if v, has := c.Block[field]; has {
			set[t.name] = targetingValue(field, v)
		}
	}
	// The countries and languages a group does not have of its own are
	// its campaign's: those the campaign was made with, or those the ad
	// groups it has target.
	campaignPath := c.Path[:strings.LastIndexByte(c.Path, '/')]
	if made, has := a.geo[campaignPath]; has {
		if _, own := set["geolocations"]; !own && len(made.geo) > 0 {
			list := make([]any, len(made.geo))
			for i, country := range made.geo {
				list[i] = country.Format(iso.Alpha2)
			}
			set["geolocations"] = list
		}
		if _, own := set["languages"]; !own && len(made.languages) > 0 {
			list := make([]any, len(made.languages))
			for i, l := range made.languages {
				list[i] = strings.ToUpper(l.Format(iso.Alpha2))
			}
			set["languages"] = list
		}
	} else {
		groups, err := a.adGroups(ctx)
		if err != nil {
			return "", err
		}
		for _, g := range groups {
			if g.CampaignID != campaignID || gone(g.ConfiguredStatus) {
				continue
			}
			for _, field := range []string{"geolocations", "languages"} {
				if _, own := set[field]; !own && g.Targeting[field] != nil {
					set[field] = g.Targeting[field]
				}
			}
			break
		}
	}
	targeting := make(map[string]any)
	setTargeting(targeting, set)
	data["targeting"] = targeting

	made, err := create[created](ctx, a.platform, "create ad group", "ad_accounts/"+url.PathEscape(a.account)+"/ad_groups", data)
	return made.ID, err
}

// createAd makes the post an ad shows, and then the ad. A post that is
// made and whose ad is not is left on Reddit, and the error says which.
func (a *applier) createAd(ctx context.Context, c adfile.Change) (string, error) {
	groupID, err := a.parent(c)
	if err != nil {
		return "", err
	}
	profileID, err := a.profile(ctx)
	if err != nil {
		return "", err
	}
	creative := map[string]any{
		"headline": c.Block["headline"],
	}
	var ref string
	switch kind := text(c.Block["type"]); kind {
	case "text":
		creative["type"] = "TEXT"
		creative["body"] = c.Block["body"]
		creative["text_format"] = "PLAIN_TEXT"
	case "image":
		ref = text(c.Block["creative"])
		image, err := a.imageURL(ctx, ref)
		if err != nil {
			return "", err
		}
		destination := map[string]any{
			"type": "URL",
			"url":  c.URL,
		}
		for field, name := range map[string]string{
			"call_to_action": "call_to_action",
			"display_url":    "display_url",
		} {
			if v := c.Block[field]; v != nil {
				destination[name] = v
			}
		}
		creative["type"] = "IMAGE"
		creative["destination"] = destination
		creative["image"] = map[string]any{
			"media": map[string]any{
				"type": "URL",
				"url":  image,
			},
		}
	default:
		return "", fmt.Errorf(
			"reddit ads: an ad of type %q is not one that is made",
			kind,
		)
	}
	shown := map[string]any{
		"creative": creative,
	}
	if allow, said := c.Block["allow_comments"].(bool); said {
		shown["allow_comments"] = allow
	}
	job, err := create[postJob](ctx, a.platform, "create post", "profiles/"+url.PathEscape(profileID)+"/structured_posts/jobs", shown)
	if err != nil {
		return "", err
	}
	postID, err := a.await(ctx, job)
	if err != nil {
		return "", err
	}
	// The post has the image from here on, whatever becomes of the ad.
	if ref != "" {
		a.res.Assets[postID] = ref
	}
	data := map[string]any{
		"ad_group_id":       groupID,
		"name":              name(c),
		"configured_status": status(c.Block),
		"post_id":           postID,
	}
	// An ad that shows a text post has no URL a click goes to, and Reddit
	// refuses one of it, and parameters with it. The parameters of
	// another go in its URL: Reddit takes none beside it for some
	// campaigns, "URL Parameters cannot be added to this campaign".
	if ref != "" {
		data["click_url"] = tagged(c.URL, text(c.Block["url_parameters"]))
	}
	made, err := create[created](ctx, a.platform, "create ad", "ad_accounts/"+url.PathEscape(a.account)+"/ads", data)
	if err != nil {
		return "", fmt.Errorf(
			"%w; its post %s was made, and is left on Reddit",
			err, postID,
		)
	}
	return made.ID, nil
}

// await waits for a job to have made its post, and returns the post's id.
func (a *applier) await(ctx context.Context, job postJob) (string, error) {
	deadline := time.Now().Add(pollTimeout)
	for {
		switch job.Status {
		case "SUCCESS":
			if job.PostID == "" {
				return "", fmt.Errorf(
					"reddit ads: create post: job %s is done and has no post",
					job.ID,
				)
			}
			return job.PostID, nil
		case "CLIENT_ERROR", "SERVER_ERROR":
			return "", fmt.Errorf(
				"reddit ads: create post: %s",
				job.ErrorMessage,
			)
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf(
				"reddit ads: create post: job %s is not done after %s",
				job.ID, pollTimeout,
			)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(a.platform.pollInterval()):
		}
		var err error
		job, err = get[postJob](ctx, a.platform, "get post job", "structured_posts/jobs/"+url.PathEscape(job.ID))
		if err != nil {
			return "", err
		}
	}
}
