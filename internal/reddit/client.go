// Package reddit is Reddit Ads as a platform: the shape of its blocks, an
// import of an ad account's campaigns and an apply of changes to what the
// account has, over the Reddit Ads API.
package reddit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultEndpoint is where the Reddit Ads API is served.
	DefaultEndpoint = "https://ads-api.reddit.com"

	// DefaultTokenEndpoint is where Reddit exchanges a refresh token for an
	// access token.
	DefaultTokenEndpoint = "https://www.reddit.com/api/v1/access_token"

	// version is the version of the Reddit Ads API the package speaks.
	version = "v3"

	// userAgent names the client to Reddit, which limits the requests of
	// one that does not say what it is.
	userAgent = "cli:adfile:v0 (adfile.dev/adfile)"

	// pageSize is how many objects a list is asked for at a time: the
	// most that every list of the API gives. Some give up to 1000, and
	// the profiles of an ad account 100.
	pageSize = "100"
)

// Platform is Reddit Ads, reached as the user a refresh token was issued to.
type Platform struct {
	// ClientID and ClientSecret are those of a developer application, as
	// Reddit's Developer Portal shows them, and RefreshToken that of the
	// user who authorized it.
	ClientID     string
	ClientSecret string
	RefreshToken string

	// RedirectURI is the redirect URL the developer application was
	// registered with, which a sign-in is sent back to.
	RedirectURI string

	// Endpoint is an optional base URL of the API.
	//
	// Zero means [DefaultEndpoint].
	Endpoint string

	// TokenEndpoint is an optional URL to exchange the refresh token at.
	//
	// Zero means [DefaultTokenEndpoint].
	TokenEndpoint string

	// AuthEndpoint is an optional URL of the page a user grants access on.
	//
	// Zero means [DefaultAuthEndpoint].
	AuthEndpoint string

	mu      sync.Mutex
	token   string
	expires time.Time

	// poll is how long a post that is being made is left before it is
	// asked after again. Zero means pollInterval.
	poll time.Duration

	// now is the time, for a test to set. Nil means time.Now.
	now func() time.Time
}

// clock is the time now.
func (p *Platform) clock() time.Time {
	if p.now != nil {
		return p.now()
	}
	return time.Now()
}

func (p *Platform) pollInterval() time.Duration {
	if p.poll > 0 {
		return p.poll
	}
	return pollInterval
}

// list yields the objects of a list, page after page. An error is the last
// element.
func list[T any](ctx context.Context, p *Platform, name, path string, query url.Values) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		var zero T
		query = cloneValues(query)
		query.Set("page.size", pageSize)
		next := p.endpoint() + "/api/" + version + "/" + path + "?" + query.Encode()
		for next != "" {
			var page struct {
				Data       []T `json:"data"`
				Pagination struct {
					NextURL string `json:"next_url"`
				} `json:"pagination"`
			}
			if err := p.do(ctx, name, http.MethodGet, next, nil, &page); err != nil {
				yield(zero, err)
				return
			}
			for _, v := range page.Data {
				if !yield(v, nil) {
					return
				}
			}
			// The next page is where the API says it is, and nowhere
			// worked out from the parameters of this one.
			next = page.Pagination.NextURL
		}
	}
}

// get reads an object.
func get[T any](ctx context.Context, p *Platform, name, path string) (v T, err error) {
	var body struct {
		Data T `json:"data"`
	}
	err = p.do(ctx, name, http.MethodGet, p.endpoint()+"/api/"+version+"/"+path, nil, &body)
	return body.Data, err
}

// create makes an object of data, and returns it as the API has it.
func create[T any](ctx context.Context, p *Platform, name, path string, data any) (v T, err error) {
	body := map[string]any{
		"data": data,
	}
	var res struct {
		Data T `json:"data"`
	}
	err = p.do(ctx, name, http.MethodPost, p.endpoint()+"/api/"+version+"/"+path, body, &res)
	return res.Data, err
}

// patch sets fields of an object: those of data, and no other.
func (p *Platform) patch(ctx context.Context, name, path string, data map[string]any) error {
	body := map[string]any{
		"data": data,
	}
	var res struct{}
	return p.do(ctx, name, http.MethodPatch, p.endpoint()+"/api/"+version+"/"+path, body, &res)
}

func (p *Platform) endpoint() string {
	if p.Endpoint != "" {
		return p.Endpoint
	}
	return DefaultEndpoint
}

// do makes a request, with body as its JSON where it has one, and decodes
// its answer into res. name is what an error calls the request.
func (p *Platform) do(ctx context.Context, name, method, u string, body, res any) error {
	token, err := p.accessToken(ctx)
	if err != nil {
		return err
	}
	var sent io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		sent = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, sent)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", userAgent)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	// What is made is answered as created, and anything else as fine.
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return fmt.Errorf(
			"reddit ads: %s: %s",
			name, apiError(resp, data),
		)
	}
	if err := json.Unmarshal(data, res); err != nil {
		return fmt.Errorf(
			"reddit ads: %s: decode response: %w",
			name, err,
		)
	}
	return nil
}

// accessToken returns an access token, exchanging the refresh token for one
// when there is none or it is about to expire.
func (p *Platform) accessToken(ctx context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.token != "" && time.Until(p.expires) > time.Minute {
		return p.token, nil
	}
	t, err := p.requestToken(ctx, url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {p.RefreshToken},
	})
	if err != nil {
		return "", fmt.Errorf(
			"reddit ads: refresh access token: %w",
			err,
		)
	}
	p.token = t.AccessToken
	p.expires = expiry(t.ExpiresIn)
	return p.token, nil
}

// expiry returns when a token that lasts so many seconds from now is no
// longer good, by the clock on the wall: the monotonic one stops while a
// machine sleeps, and a token does not last longer for that.
func expiry(seconds int) time.Time {
	return time.Now().Add(time.Duration(seconds) * time.Second).Round(0)
}

// token is the answer of the token endpoint.
type token struct {
	AccessToken  string `json:"access_token"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`

	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

// requestToken posts a grant to the token endpoint, as the application: its
// id and its secret are the user and the password of the request.
func (p *Platform) requestToken(ctx context.Context, form url.Values) (t token, err error) {
	endpoint := p.TokenEndpoint
	if endpoint == "" {
		endpoint = DefaultTokenEndpoint
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return t, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", userAgent)
	req.SetBasicAuth(p.ClientID, p.ClientSecret)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return t, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return t, err
	}
	// A body that does not decode leaves the fields zero, and the status
	// speaks for it.
	_ = json.Unmarshal(data, &t)
	if resp.StatusCode != http.StatusOK || t.AccessToken == "" {
		return t, errors.New(
			strings.TrimSpace(resp.Status + " " + t.Error + " " + t.ErrorDescription),
		)
	}
	return t, nil
}

// apiError is the text of a refused request: the API's message and what it
// says of each field, or the status and the body when the body is not the
// API's.
func apiError(resp *http.Response, data []byte) string {
	var body struct {
		Error struct {
			Message string `json:"message"`
			Fields  []struct {
				Field   string `json:"field"`
				Message string `json:"message"`
			} `json:"fields"`
		} `json:"error"`
	}
	_ = json.Unmarshal(data, &body)
	if body.Error.Message == "" {
		return fmt.Sprintf(
			"%s: %s",
			resp.Status, bytes.TrimSpace(data),
		)
	}
	var sb strings.Builder
	sb.WriteString(body.Error.Message)
	for _, f := range body.Error.Fields {
		fmt.Fprintf(&sb, ": %s: %s", f.Field, f.Message)
	}
	return sb.String()
}

func cloneValues(v url.Values) url.Values {
	c := make(url.Values, len(v)+1)
	for name, values := range v {
		c[name] = append([]string(nil), values...)
	}
	return c
}

// The objects of the API, with the fields that are read.
type (
	business struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}

	adAccount struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}

	campaign struct {
		ID               string `json:"id"`
		Name             string `json:"name"`
		ConfiguredStatus string `json:"configured_status"`
		Objective        string `json:"objective"`
		GoalType         string `json:"goal_type"`
		GoalValue        int64  `json:"goal_value"`
		SpendCap         int64  `json:"spend_cap"`
	}

	adGroup struct {
		ID               string `json:"id"`
		CampaignID       string `json:"campaign_id"`
		Name             string `json:"name"`
		ConfiguredStatus string `json:"configured_status"`
		GoalType         string `json:"goal_type"`
		GoalValue        int64  `json:"goal_value"`
		BidStrategy      string `json:"bid_strategy"`
		BidType          string `json:"bid_type"`
		BidValue         int64  `json:"bid_value"`
		OptimizationGoal string `json:"optimization_goal"`
		ConversionPixel  string `json:"conversion_pixel_id"`
		StartTime        string `json:"start_time"`
		EndTime          string `json:"end_time"`
		Targeting        struct {
			Communities         []string `json:"communities"`
			Interests           []string `json:"interests"`
			Keywords            []string `json:"keywords"`
			Audiences           []string `json:"custom_audience_ids"`
			ExcludedCommunities []string `json:"excluded_communities"`
			ExcludedInterests   []string `json:"excluded_interests"`
			ExcludedKeywords    []string `json:"excluded_keywords"`
			ExcludedAudiences   []string `json:"excluded_custom_audience_ids"`
			ExcludedPlaces      []string `json:"excluded_geolocations"`
			Geolocations        []string `json:"geolocations"`
			Languages           []string `json:"languages"`
			Devices             []device `json:"devices"`
			Platforms           []string `json:"platforms"`
			Placements          []string `json:"locations"`
			ViewModes           []string `json:"view_modes"`
			Carriers            []string `json:"carriers"`
			Gender              string   `json:"gender"`
			ExpandTargeting     *bool    `json:"expand_targeting"`
		} `json:"targeting"`
	}

	// device is a kind of device an ad group targets.
	device struct {
		Type       string           `json:"type"`
		OS         string           `json:"os"`
		MinVersion string           `json:"min_version"`
		MaxVersion string           `json:"max_version"`
		Models     map[string][]any `json:"label_map"`
	}

	ad struct {
		ID               string `json:"id"`
		AdGroupID        string `json:"ad_group_id"`
		Name             string `json:"name"`
		ConfiguredStatus string `json:"configured_status"`
		ClickURL         string `json:"click_url"`
		PostID           string `json:"post_id"`
		Parameters       []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"click_url_query_parameters"`
	}

	post struct {
		ID            string `json:"id"`
		Type          string `json:"type"`
		Headline      string `json:"headline"`
		Body          string `json:"body"`
		AllowComments *bool  `json:"allow_comments"`
		Content       []struct {
			CallToAction   string `json:"call_to_action"`
			DestinationURL string `json:"destination_url"`
			DisplayURL     string `json:"display_url"`
			MediaURL       string `json:"media_url"`
		} `json:"content"`
	}
)

// parameters is the ad's own parameters of a click's URL, each as
// "name=value".
func (a ad) parameters() (pairs []string) {
	for _, q := range a.Parameters {
		pairs = append(pairs, q.Name+"="+q.Value)
	}
	return pairs
}
