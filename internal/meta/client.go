package meta

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const (
	// DefaultEndpoint is where the Graph API is.
	DefaultEndpoint = "https://graph.facebook.com"

	// version is the version of the API the package speaks.
	version = "v27.0"

	// pageSize is how many objects of a list are asked for at once. The
	// API may give fewer.
	pageSize = "200"

	userAgent = "adfile"
)

// Platform is Meta's ads.
type Platform struct {
	// AccessToken is a token that has ads_management, as a system user of
	// a business has one.
	AccessToken string

	// Endpoint is where the API is, [DefaultEndpoint] unless set.
	Endpoint string
}

// The objects of the API, with what the package reads of each.
type (
	account struct {
		ID        string `json:"id"`
		AccountID string `json:"account_id"`
		Name      string `json:"name"`
		Currency  string `json:"currency"`
		Timezone  string `json:"timezone_name"`
	}

	campaign struct {
		ID         string   `json:"id"`
		Name       string   `json:"name"`
		Status     string   `json:"status"`
		Objective  string   `json:"objective"`
		BuyingType string   `json:"buying_type"`
		Categories []string `json:"special_ad_categories"`

		// The budgets and the cap are in the least unit of the account's
		// currency, and none is zero or not there.
		BidStrategy    string `json:"bid_strategy"`
		DailyBudget    number `json:"daily_budget"`
		LifetimeBudget number `json:"lifetime_budget"`
		SpendCap       number `json:"spend_cap"`
	}

	adSet struct {
		ID         string `json:"id"`
		Name       string `json:"name"`
		Status     string `json:"status"`
		CampaignID string `json:"campaign_id"`

		BidStrategy      string `json:"bid_strategy"`
		DailyBudget      number `json:"daily_budget"`
		LifetimeBudget   number `json:"lifetime_budget"`
		BidAmount        number `json:"bid_amount"`
		BillingEvent     string `json:"billing_event"`
		OptimizationGoal string `json:"optimization_goal"`
		DestinationType  string `json:"destination_type"`

		// StartTime and EndTime are in seconds of Unix time, as they are
		// asked for, and no end is zero.
		StartTime number `json:"start_time"`
		EndTime   number `json:"end_time"`

		Targeting map[string]any `json:"targeting"`
	}

	ad struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Status   string `json:"status"`
		AdSetID  string `json:"adset_id"`
		Creative struct {
			ID string `json:"id"`
		} `json:"creative"`
	}

	creative struct {
		ID        string          `json:"id"`
		URLTags   string          `json:"url_tags"`
		AssetFeed json.RawMessage `json:"asset_feed_spec"`
		Story     *struct {
			PageID      string          `json:"page_id"`
			InstagramID string          `json:"instagram_user_id"`
			Link        *linkData       `json:"link_data"`
			Photo       json.RawMessage `json:"photo_data"`
			Video       json.RawMessage `json:"video_data"`
			Text        json.RawMessage `json:"text_data"`
			Template    json.RawMessage `json:"template_data"`
		} `json:"object_story_spec"`
	}

	linkData struct {
		Link         string `json:"link"`
		Message      string `json:"message"`
		Name         string `json:"name"`
		Description  string `json:"description"`
		ImageHash    string `json:"image_hash"`
		CallToAction *struct {
			Type string `json:"type"`
		} `json:"call_to_action"`
		Attachments []json.RawMessage `json:"child_attachments"`
	}

	image struct {
		Hash string `json:"hash"`
		Name string `json:"name"`
		URL  string `json:"url"`
	}
)

// number is a whole number that the API writes as one or as a text of
// one.
type number int64

// UnmarshalJSON implements [json.Unmarshaler].
func (n *number) UnmarshalJSON(data []byte) error {
	s := strings.Trim(string(data), `"`)
	if s == "" || s == "null" {
		*n = 0
		return nil
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return fmt.Errorf(
			"%s is not a whole number",
			data,
		)
	}
	*n = number(v)
	return nil
}

// list yields the objects of a list, page after page. An error is the last
// element.
func list[T any](ctx context.Context, p *Platform, name, path string, query url.Values) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		var zero T
		query = cloneValues(query)
		if !query.Has("limit") {
			query.Set("limit", pageSize)
		}
		for {
			var page struct {
				Data   []T `json:"data"`
				Paging struct {
					Cursors struct {
						After string `json:"after"`
					} `json:"cursors"`
					Next string `json:"next"`
				} `json:"paging"`
			}
			if err := p.call(ctx, name, http.MethodGet, path, query, &page); err != nil {
				yield(zero, err)
				return
			}
			for _, v := range page.Data {
				if !yield(v, nil) {
					return
				}
			}
			// A list ends where it names no page after.
			if page.Paging.Next == "" || page.Paging.Cursors.After == "" {
				return
			}
			query.Set("after", page.Paging.Cursors.After)
		}
	}
}

// get reads an object, the fields of it that are named.
func get[T any](ctx context.Context, p *Platform, name, path string, fields ...string) (v T, err error) {
	query := url.Values{
		"fields":      {strings.Join(fields, ",")},
		"date_format": {"U"},
	}
	err = p.call(ctx, name, http.MethodGet, path, query, &v)
	return v, err
}

// post sends an object or a change of one: the API takes a form, in which
// a list or an object is written as JSON, and changes an object by a POST
// too. It returns the id the API answers with, which is that of what was
// made.
func (p *Platform) post(ctx context.Context, name, path string, data map[string]any) (id string, err error) {
	form := make(url.Values, len(data))
	for field, v := range data {
		switch v := v.(type) {
		case string:
			form.Set(field, v)
		default:
			encoded, err := json.Marshal(v)
			if err != nil {
				return "", err
			}
			form.Set(field, string(encoded))
		}
	}
	var res struct {
		ID string `json:"id"`
	}
	err = p.call(ctx, name, http.MethodPost, path, form, &res)
	return res.ID, err
}

// upload gives the account an image, and returns the hash the API knows
// it by.
func (p *Platform) upload(ctx context.Context, account string, data []byte) (hash string, err error) {
	form := url.Values{
		"bytes": {base64.StdEncoding.EncodeToString(data)},
	}
	// The answer is the images that were given, by a name, under a key.
	var res map[string]map[string]image
	err = p.call(ctx, "upload image", http.MethodPost, account+"/adimages", form, &res)
	if err != nil {
		return "", err
	}
	for _, images := range res {
		for _, img := range images {
			if img.Hash != "" {
				return img.Hash, nil
			}
		}
	}
	return "", errors.New("meta ads: upload image: no hash was returned")
}

// call makes a request and decodes its answer into res. params is the
// query of a GET or a DELETE and the form of a POST; the token goes with
// them, as the API takes it. name is what an error calls the request.
func (p *Platform) call(ctx context.Context, name, method, path string, params url.Values, res any) error {
	if p.AccessToken == "" {
		return errors.New("meta ads: no access token: run `ad connect meta`")
	}
	endpoint := p.Endpoint
	if endpoint == "" {
		endpoint = DefaultEndpoint
	}
	params = cloneValues(params)
	params.Set("access_token", p.AccessToken)
	var (
		u    = endpoint + "/" + version + "/" + path
		body io.Reader
	)
	if method == http.MethodPost {
		body = strings.NewReader(params.Encode())
	} else {
		u += "?" + params.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		// The error of a request names its URL, which has the token.
		if failed, is := errors.AsType[*url.Error](err); is {
			err = failed.Err
		}
		return fmt.Errorf(
			"meta ads: %s: %w",
			name, err,
		)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf(
			"meta ads: %s: %s",
			name, apiError(resp, data),
		)
	}
	if err := json.Unmarshal(data, res); err != nil {
		return fmt.Errorf(
			"meta ads: %s: decode response: %w",
			name, err,
		)
	}
	return nil
}

// apiError is what the API says of a request it refused: what it wrote
// for a person where it did, and its message otherwise.
func apiError(resp *http.Response, data []byte) string {
	var body struct {
		Error struct {
			Message   string `json:"message"`
			Code      int    `json:"code"`
			Subcode   int    `json:"error_subcode"`
			UserTitle string `json:"error_user_title"`
			UserMsg   string `json:"error_user_msg"`
		} `json:"error"`
	}
	if err := json.Unmarshal(data, &body); err != nil || body.Error.Message == "" {
		return resp.Status
	}
	e := body.Error
	said := e.Message
	if e.UserMsg != "" {
		said = strings.TrimSpace(e.UserTitle + ": " + e.UserMsg)
		said = strings.TrimPrefix(said, ": ")
	}
	if e.Subcode != 0 {
		return fmt.Sprintf(
			"%s (code %d, subcode %d)",
			said, e.Code, e.Subcode,
		)
	}
	return fmt.Sprintf(
		"%s (code %d)",
		said, e.Code,
	)
}

func cloneValues(v url.Values) url.Values {
	out := make(url.Values, len(v)+2)
	maps.Copy(out, v)
	return out
}
