package openai

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"maps"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
)

const (
	// DefaultEndpoint is where the Advertiser API is.
	DefaultEndpoint = "https://api.ads.openai.com"

	// version is the version of the API the package speaks.
	version = "v1"

	// pageSize is how many objects of a list are asked for at once: the
	// most the API gives.
	pageSize = "500"

	userAgent = "adfile"
)

// Platform is OpenAI's ads. Its key is of one ad account, and no other is
// reached with it.
type Platform struct {
	// APIKey is the Advertiser API key of the ad account, made in the
	// settings of OpenAI's Ads Manager.
	APIKey string

	// Endpoint is where the API is, [DefaultEndpoint] unless set.
	Endpoint string
}

// The objects of the API, with what the package reads of each.
type (
	account struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		Status       string `json:"status"`
		Timezone     string `json:"timezone"`
		CurrencyCode string `json:"currency_code"`
	}

	campaign struct {
		ID          string  `json:"id"`
		Name        string  `json:"name"`
		Description *string `json:"description"`
		Status      string  `json:"status"`

		// Mode is set of a campaign that advertises a feed of products,
		// and BiddingType is what the campaign bids for.
		Mode        *string `json:"mode"`
		BiddingType string  `json:"bidding_type"`

		// StartTime and EndTime are in seconds of Unix time.
		StartTime *int64 `json:"start_time"`
		EndTime   *int64 `json:"end_time"`

		Budget struct {
			LifetimeMicros int64 `json:"lifetime_spend_limit_micros"`
			DailyMicros    int64 `json:"daily_spend_limit_micros"`
		} `json:"budget"`

		ConversionEvents []string `json:"conversion_event_setting_ids"`

		Targeting struct {
			Locations         locations `json:"locations"`
			ExcludedLocations locations `json:"excluded_locations"`
			Platforms         struct {
				Included []string `json:"included"`
			} `json:"platforms"`
		} `json:"targeting"`
	}

	// locations is places: countries by their two letters, and places by
	// their ids in the API's catalog, which has countries too: Ads Manager
	// writes a country as a place.
	locations struct {
		Countries []string `json:"countries"`
		Include   []struct {
			ID          string `json:"id"`
			Type        string `json:"type"`
			CountryCode string `json:"country_code"`
		} `json:"include"`
	}

	adGroup struct {
		ID           string   `json:"id"`
		Name         string   `json:"name"`
		Description  *string  `json:"description"`
		Status       string   `json:"status"`
		ContextHints []string `json:"context_hints"`

		Bidding struct {
			BillingEventType string `json:"billing_event_type"`
			Strategy         string `json:"strategy"`
			MaxBidMicros     int64  `json:"max_bid_micros"`

			// TargetStrategy and TargetMicros are how an ad group that
			// bids to a target is read: a request has the two as the
			// strategy and `target_micros`.
			TargetStrategy string `json:"target_strategy"`
			TargetMicros   int64  `json:"target_micros"`
		} `json:"bidding_config"`
	}

	ad struct {
		ID           string   `json:"id"`
		Name         string   `json:"name"`
		Status       string   `json:"status"`
		ReviewStatus string   `json:"review_status"`
		Creative     creative `json:"creative"`
	}

	creative struct {
		Type      string  `json:"type"`
		Title     string  `json:"title"`
		Body      string  `json:"body"`
		FileID    string  `json:"file_id"`
		ImageURL  *string `json:"image_url"`
		TargetURL *string `json:"target_url"`

		// Images is the images of an ad that has several.
		Images []json.RawMessage `json:"images"`
	}
)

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
				Data    []T    `json:"data"`
				LastID  string `json:"last_id"`
				HasMore bool   `json:"has_more"`
			}
			if err := p.call(ctx, name, http.MethodGet, path, query, nil, &page); err != nil {
				yield(zero, err)
				return
			}
			for _, v := range page.Data {
				if !yield(v, nil) {
					return
				}
			}
			if !page.HasMore || page.LastID == "" {
				return
			}
			query.Set("after", page.LastID)
		}
	}
}

// get reads an object.
func get[T any](ctx context.Context, p *Platform, name, path string) (v T, err error) {
	err = p.call(ctx, name, http.MethodGet, path, nil, nil, &v)
	return v, err
}

// post sends an object or a change of one, and returns it as the API then
// has it. The API changes an object by a POST too.
func post[T any](ctx context.Context, p *Platform, name, path string, body any) (v T, err error) {
	err = p.call(ctx, name, http.MethodPost, path, nil, body, &v)
	return v, err
}

// create makes the object of a path in the configuration and returns it
// as the API then has it. The request has an Idempotency-Key, without
// which an ad group that bids by itself is not made. The key is of the
// path and of what is sent, so it is the same when the same object is
// made again, as after an answer that was lost, and the API then gives
// the object it made and makes no second one; an object that says
// anything else, or is under another parent, has another key.
func create[T any](ctx context.Context, p *Platform, name, path, object string, body any) (v T, err error) {
	data, err := json.Marshal(body)
	if err != nil {
		return v, err
	}
	err = p.do(ctx, doRequest{
		Name:           name,
		Method:         http.MethodPost,
		Path:           path,
		ContentType:    "application/json",
		Body:           bytes.NewReader(data),
		IdempotencyKey: idempotencyKey(object, data),
	}, &v)
	return v, err
}

// idempotencyKey returns the key an object of a path is made with, given
// the request's body: a digest of the two.
func idempotencyKey(object string, body []byte) string {
	h := sha256.New()
	io.WriteString(h, object)
	h.Write([]byte{'\n'})
	h.Write(body)
	return hex.EncodeToString(h.Sum(nil))
}

// upload gives the API an image, and returns the id of the file it keeps.
func (p *Platform) upload(ctx context.Context, filename string, data []byte) (id string, err error) {
	var (
		body bytes.Buffer
		form = multipart.NewWriter(&body)
	)
	// The file says what kind of image it is: the API takes none that
	// does not, and names the kinds it takes.
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", multipart.FileContentDisposition("file", filename))
	header.Set("Content-Type", http.DetectContentType(data))
	part, err := form.CreatePart(header)
	if err != nil {
		return "", err
	}
	if _, err := part.Write(data); err != nil {
		return "", err
	}
	if err := form.Close(); err != nil {
		return "", err
	}
	var res struct {
		FileID string `json:"file_id"`
	}
	err = p.do(ctx, doRequest{
		Name:        "upload",
		Method:      http.MethodPost,
		Path:        "upload",
		ContentType: form.FormDataContentType(),
		Body:        &body,
	}, &res)
	if err != nil {
		return "", err
	}
	if res.FileID == "" {
		return "", errors.New("openai ads: upload: no file id was returned")
	}
	return res.FileID, nil
}

// call makes a request, with body as its JSON where it has one, and decodes
// its answer into res. name is what an error calls the request.
func (p *Platform) call(ctx context.Context, name, method, path string, query url.Values, body, res any) error {
	req := doRequest{
		Name:   name,
		Method: method,
		Path:   path,
		Query:  query,
	}
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		req.ContentType = "application/json"
		req.Body = bytes.NewReader(data)
	}
	return p.do(ctx, req, res)
}

// doRequest is a request to the API.
type doRequest struct {
	// Name is what an error calls the request.
	Name string

	Method string
	Path   string
	Query  url.Values

	// ContentType is what Body is. Both are optional.
	//
	// Zero means the request has no body.
	ContentType string
	Body        io.Reader

	// IdempotencyKey is optional, and is sent as the Idempotency-Key of
	// a request that creates.
	//
	// Zero means none is sent.
	IdempotencyKey string
}

func (p *Platform) do(ctx context.Context, r doRequest, res any) error {
	name, method, path, query := r.Name, r.Method, r.Path, r.Query
	contentType, body := r.ContentType, r.Body
	if p.APIKey == "" {
		return errors.New("openai ads: no api key: run `ad connect openai`")
	}
	endpoint := p.Endpoint
	if endpoint == "" {
		endpoint = DefaultEndpoint
	}
	u := endpoint + "/" + version + "/" + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Authorization", "Bearer "+p.APIKey)
	req.Header.Set("User-Agent", userAgent)
	if r.IdempotencyKey != "" {
		req.Header.Set("Idempotency-Key", r.IdempotencyKey)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf(
			"openai ads: %s: %s",
			name, apiError(resp, data),
		)
	}
	if err := json.Unmarshal(data, res); err != nil {
		return fmt.Errorf(
			"openai ads: %s: decode response: %w",
			name, err,
		)
	}
	return nil
}

// apiError is what the API says of a request it refused: its message,
// where the answer has one in a shape that is known, and the answer
// otherwise. The specification describes no shape for an error.
func apiError(resp *http.Response, data []byte) string {
	var body struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	if err := json.Unmarshal(data, &body); err == nil {
		var nested struct {
			Message string `json:"message"`
		}
		var plain string
		switch {
		case json.Unmarshal(body.Error, &nested) == nil && nested.Message != "":
			return nested.Message
		case json.Unmarshal(body.Error, &plain) == nil && plain != "":
			return plain
		case body.Message != "":
			return body.Message
		}
	}
	if text := strings.TrimSpace(string(data)); text != "" && len(text) < 500 {
		return resp.Status + ": " + text
	}
	return resp.Status
}

func cloneValues(v url.Values) url.Values {
	out := make(url.Values, len(v)+2)
	maps.Copy(out, v)
	return out
}
