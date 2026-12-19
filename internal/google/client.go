// Package google is Google Ads as a platform: the shape of its blocks and an
// import of an account's campaigns, over the Google Ads API's REST interface.
package google

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"iter"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultEndpoint is where the Google Ads API is served.
	DefaultEndpoint = "https://googleads.googleapis.com"

	// DefaultTokenEndpoint is where Google exchanges a refresh token for an
	// access token.
	DefaultTokenEndpoint = "https://oauth2.googleapis.com/token"

	// version is the version of the Google Ads API the package speaks.
	version = "v26"
)

// Platform is Google Ads, reached as the user a refresh token was issued to.
type Platform struct {
	// ClientID, ClientSecret and RefreshToken are the OAuth 2.0 credentials
	// of an application and of the user who authorized it.
	ClientID     string
	ClientSecret string
	RefreshToken string

	// Endpoint is an optional base URL of the API.
	//
	// Zero means [DefaultEndpoint].
	Endpoint string

	// TokenEndpoint is an optional URL to exchange the refresh token at.
	//
	// Zero means [DefaultTokenEndpoint].
	TokenEndpoint string

	// AuthEndpoint is an optional URL of the page a user signs in on.
	//
	// Zero means [DefaultAuthEndpoint].
	AuthEndpoint string

	mu      sync.Mutex
	token   string
	expires time.Time
}

// searchRequest describes a query to run in a customer's account.
type searchRequest struct {
	CustomerID string

	// LoginCustomerID is an optional manager account to make the request
	// through.
	LoginCustomerID string

	// Query is in the Google Ads Query Language.
	Query string
}

// search runs a query and yields its rows, page after page. An error is the
// last element.
func (c *Platform) search(ctx context.Context, req searchRequest) iter.Seq2[row, error] {
	return func(yield func(row, error) bool) {
		pageToken := ""
		for {
			page, err := c.searchPage(ctx, req, pageToken)
			if err != nil {
				yield(row{}, err)
				return
			}
			for _, r := range page.Results {
				if !yield(r, nil) {
					return
				}
			}
			pageToken = page.NextPageToken
			if pageToken == "" {
				return
			}
		}
	}
}

type searchPage struct {
	Results       []row  `json:"results"`
	NextPageToken string `json:"nextPageToken"`
}

func (c *Platform) searchPage(ctx context.Context, req searchRequest, pageToken string) (page searchPage, err error) {
	body, err := json.Marshal(struct {
		Query     string `json:"query"`
		PageToken string `json:"pageToken,omitempty"`
	}{
		Query:     req.Query,
		PageToken: pageToken,
	})
	if err != nil {
		return page, err
	}
	err = c.do(ctx, call{
		Name:            "search",
		Method:          http.MethodPost,
		Path:            "customers/" + url.PathEscape(req.CustomerID) + "/googleAds:search",
		LoginCustomerID: req.LoginCustomerID,
		Body:            body,
	}, &page)
	return page, err
}

// call describes a request to the API.
type call struct {
	// Name is what an error calls the request.
	Name string

	Method string

	// Path follows the endpoint and the version.
	Path string

	// LoginCustomerID is an optional manager account to make the request
	// through.
	LoginCustomerID string

	// Body is an optional JSON body.
	Body []byte
}

// do makes a request and decodes its answer into res.
func (c *Platform) do(ctx context.Context, req call, res any) error {
	token, err := c.accessToken(ctx)
	if err != nil {
		return err
	}
	endpoint := c.Endpoint
	if endpoint == "" {
		endpoint = DefaultEndpoint
	}
	u := endpoint + "/" + version + "/" + req.Path
	hreq, err := http.NewRequestWithContext(ctx, req.Method, u, bytes.NewReader(req.Body))
	if err != nil {
		return err
	}
	hreq.Header.Set("Content-Type", "application/json")
	hreq.Header.Set("Authorization", "Bearer "+token)
	if req.LoginCustomerID != "" {
		hreq.Header.Set("login-customer-id", req.LoginCustomerID)
	}
	resp, err := http.DefaultClient.Do(hreq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf(
			"google ads: %s: %s",
			req.Name, apiError(resp, data),
		)
	}
	if err := json.Unmarshal(data, res); err != nil {
		return fmt.Errorf(
			"google ads: %s: decode response: %w",
			req.Name, err,
		)
	}
	return nil
}

// accessToken returns an access token, exchanging the refresh token for one
// when there is none or it is about to expire.
func (c *Platform) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.token != "" && time.Until(c.expires) > time.Minute {
		return c.token, nil
	}
	t, err := c.requestToken(ctx, url.Values{
		"grant_type":    {"refresh_token"},
		"client_id":     {c.ClientID},
		"client_secret": {c.ClientSecret},
		"refresh_token": {c.RefreshToken},
	})
	if err != nil {
		return "", fmt.Errorf(
			"google ads: refresh access token: %w",
			err,
		)
	}
	c.token = t.AccessToken
	c.expires = expiry(t.ExpiresIn)
	return c.token, nil
}

// expiry returns when a token that lasts so many seconds from now is no
// longer good, by the clock on the wall: the monotonic one stops while a
// machine sleeps, and a token does not last longer for that.
func expiry(seconds int) time.Time {
	return time.Now().Add(time.Duration(seconds) * time.Second).Round(0)
}

// apiError is the text of a refused request: the API's message and those of
// the errors under it, or the status and the body when the body is not the
// API's.
func apiError(resp *http.Response, data []byte) string {
	type failure struct {
		Message string `json:"message"`
		Details []struct {
			Errors []struct {
				Message string `json:"message"`
			} `json:"errors"`
			RequestID string `json:"requestId"`
		} `json:"details"`
	}
	// The failure comes under an "error" member or as the body itself.
	var body struct {
		Error *failure `json:"error"`
		failure
	}
	_ = json.Unmarshal(data, &body)
	f := body.failure
	if body.Error != nil {
		f = *body.Error
	}
	if f.Message == "" {
		return fmt.Sprintf(
			"%s: %s",
			resp.Status, bytes.TrimSpace(data),
		)
	}
	var sb strings.Builder
	sb.WriteString(f.Message)
	for _, d := range f.Details {
		for _, e := range d.Errors {
			sb.WriteString(": ")
			sb.WriteString(e.Message)
		}
		if d.RequestID != "" {
			fmt.Fprintf(&sb, " (request %s)", d.RequestID)
		}
	}
	return sb.String()
}

// row is a row of a search: the resources the query selected from, each with
// the fields it selected.
type row struct {
	// Metrics is what a row of a report did over the report's period.
	Metrics struct {
		Impressions integer `json:"impressions"`
		Clicks      integer `json:"clicks"`
		CostMicros  integer `json:"costMicros"`
		Conversions float64 `json:"conversions"`
	} `json:"metrics"`

	// Segments is what a row of a report is a part of: an hour of a day,
	// from 0 to 23, in the account's time zone.
	Segments struct {
		Hour int `json:"hour"`
	} `json:"segments"`

	Customer struct {
		CurrencyCode string `json:"currencyCode"`

		// TimeZone is the account's, by its name in the tz database.
		TimeZone            string  `json:"timeZone"`
		ID                  integer `json:"id"`
		DescriptiveName     string  `json:"descriptiveName"`
		Manager             bool    `json:"manager"`
		TrackingURLTemplate string  `json:"trackingUrlTemplate"`
		FinalURLSuffix      string  `json:"finalUrlSuffix"`
	} `json:"customer"`

	CustomerClient struct {
		ID              integer `json:"id"`
		DescriptiveName string  `json:"descriptiveName"`
	} `json:"customerClient"`

	Campaign struct {
		ResourceName string `json:"resourceName"`

		// CampaignBudget is the resource name of the campaign's budget.
		CampaignBudget string `json:"campaignBudget"`

		ID                     integer `json:"id"`
		Name                   string  `json:"name"`
		Status                 string  `json:"status"`
		AdvertisingChannelType string  `json:"advertisingChannelType"`
		BiddingStrategyType    string  `json:"biddingStrategyType"`
		TrackingURLTemplate    string  `json:"trackingUrlTemplate"`
		FinalURLSuffix         string  `json:"finalUrlSuffix"`

		// ContainsEUPoliticalAdvertising is the campaign's declaration of
		// whether it has political advertising in the EU.
		ContainsEUPoliticalAdvertising string `json:"containsEuPoliticalAdvertising"`

		// BiddingStrategy is the resource name of a portfolio strategy the
		// campaign shares with others.
		BiddingStrategy string `json:"biddingStrategy"`

		NetworkSettings struct {
			TargetGoogleSearch         bool `json:"targetGoogleSearch"`
			TargetSearchNetwork        bool `json:"targetSearchNetwork"`
			TargetContentNetwork       bool `json:"targetContentNetwork"`
			TargetPartnerSearchNetwork bool `json:"targetPartnerSearchNetwork"`
		} `json:"networkSettings"`

		MaximizeConversions struct {
			TargetCPAMicros integer `json:"targetCpaMicros"`
		} `json:"maximizeConversions"`
		MaximizeConversionValue struct {
			TargetROAS float64 `json:"targetRoas"`
		} `json:"maximizeConversionValue"`
		TargetCPA struct {
			TargetCPAMicros integer `json:"targetCpaMicros"`
		} `json:"targetCpa"`
		TargetROAS struct {
			TargetROAS float64 `json:"targetRoas"`
		} `json:"targetRoas"`
		TargetSpend struct {
			CPCBidCeilingMicros integer `json:"cpcBidCeilingMicros"`
		} `json:"targetSpend"`
	} `json:"campaign"`

	// SharedSet is a list that campaigns share, and SharedCriterion a
	// member of one.
	SharedSet struct {
		ID   integer `json:"id"`
		Name string  `json:"name"`
	} `json:"sharedSet"`

	SharedCriterion struct {
		ResourceName string `json:"resourceName"`

		Keyword struct {
			Text      string `json:"text"`
			MatchType string `json:"matchType"`
		} `json:"keyword"`
	} `json:"sharedCriterion"`

	CampaignBudget struct {
		ID   integer `json:"id"`
		Name string  `json:"name"`

		AmountMicros integer `json:"amountMicros"`
		Period       string  `json:"period"`

		// ExplicitlyShared says that other campaigns may spend the budget
		// too.
		ExplicitlyShared bool `json:"explicitlyShared"`
	} `json:"campaignBudget"`

	CampaignCriterion struct {
		ResourceName string `json:"resourceName"`

		Type     string `json:"type"`
		Negative bool   `json:"negative"`
		Location struct {
			GeoTargetConstant string `json:"geoTargetConstant"`
		} `json:"location"`
		Language struct {
			LanguageConstant string `json:"languageConstant"`
		} `json:"language"`
		Keyword struct {
			Text      string `json:"text"`
			MatchType string `json:"matchType"`
		} `json:"keyword"`
	} `json:"campaignCriterion"`

	// CampaignAsset, AdGroupAsset and CustomerAsset link an Asset to a
	// campaign, an ad group or the account.
	CampaignAsset assetLink `json:"campaignAsset"`
	AdGroupAsset  assetLink `json:"adGroupAsset"`
	CustomerAsset assetLink `json:"customerAsset"`

	Asset struct {
		ID         integer `json:"id"`
		Name       string  `json:"name"`
		ImageAsset struct {
			MimeType string `json:"mimeType"`
			FullSize struct {
				URL string `json:"url"`
			} `json:"fullSize"`
		} `json:"imageAsset"`

		FinalURLs     []string `json:"finalUrls"`
		SitelinkAsset struct {
			LinkText     string `json:"linkText"`
			Description1 string `json:"description1"`
			Description2 string `json:"description2"`
		} `json:"sitelinkAsset"`
		CalloutAsset struct {
			CalloutText string `json:"calloutText"`
		} `json:"calloutAsset"`
		StructuredSnippetAsset struct {
			Header string   `json:"header"`
			Values []string `json:"values"`
		} `json:"structuredSnippetAsset"`
	} `json:"asset"`

	AdGroup struct {
		ResourceName string `json:"resourceName"`

		ID                  integer `json:"id"`
		Name                string  `json:"name"`
		Status              string  `json:"status"`
		CPCBidMicros        integer `json:"cpcBidMicros"`
		TrackingURLTemplate string  `json:"trackingUrlTemplate"`
		FinalURLSuffix      string  `json:"finalUrlSuffix"`
	} `json:"adGroup"`

	AdGroupCriterion struct {
		ResourceName string `json:"resourceName"`

		Status   string `json:"status"`
		Negative bool   `json:"negative"`
		Keyword  struct {
			Text      string `json:"text"`
			MatchType string `json:"matchType"`
		} `json:"keyword"`
	} `json:"adGroupCriterion"`

	AdGroupAd struct {
		ResourceName string `json:"resourceName"`

		Status string `json:"status"`
		Ad     struct {
			ResourceName string `json:"resourceName"`

			ID                  integer  `json:"id"`
			Name                string   `json:"name"`
			Type                string   `json:"type"`
			FinalURLs           []string `json:"finalUrls"`
			TrackingURLTemplate string   `json:"trackingUrlTemplate"`
			FinalURLSuffix      string   `json:"finalUrlSuffix"`
			ResponsiveSearchAd  struct {
				Headlines    []textAsset `json:"headlines"`
				Descriptions []textAsset `json:"descriptions"`
				Path1        string      `json:"path1"`
				Path2        string      `json:"path2"`
			} `json:"responsiveSearchAd"`
		} `json:"ad"`
	} `json:"adGroupAd"`

	GeoTargetConstant struct {
		ID            integer `json:"id"`
		CountryCode   string  `json:"countryCode"`
		CanonicalName string  `json:"canonicalName"`
		TargetType    string  `json:"targetType"`
	} `json:"geoTargetConstant"`

	LanguageConstant struct {
		ID   integer `json:"id"`
		Code string  `json:"code"`
	} `json:"languageConstant"`
}

// assetLink is the link of an asset to what it is shown with, and what it
// is shown as there.
type assetLink struct {
	ResourceName string `json:"resourceName"`

	Status    string `json:"status"`
	FieldType string `json:"fieldType"`
}

// textAsset is a headline or a description of a responsive search ad.
type textAsset struct {
	Text        string `json:"text"`
	PinnedField string `json:"pinnedField"`
}

// integer is a 64-bit integer of the API, which JSON carries as a string or
// as a number.
type integer int64

// String returns the integer in decimal: the form of an id.
func (i integer) String() string {
	return strconv.FormatInt(int64(i), 10)
}

// UnmarshalJSON implements [json.Unmarshaler].
func (i *integer) UnmarshalJSON(p []byte) error {
	s := string(bytes.Trim(p, `"`))
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return err
	}
	*i = integer(n)
	return nil
}
