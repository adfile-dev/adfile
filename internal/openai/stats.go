package openai

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"time"

	"adfile.dev/adfile"
)

// statsLevels is what the API calls each kind of object in a report.
var statsLevels = map[string]string{
	adfile.KindCampaign: "campaign",
	adfile.KindGroup:    "ad_group",
	adfile.KindAd:       "ad",
}

// statsPageSize is how many rows of a report are asked for at once: the
// most the API gives.
const statsPageSize = "2000"

// insight is a row of a report: the object it is of and those above it,
// and the numbers. What was spent is in units of the account's currency.
type insight struct {
	ID string `json:"id"`

	CampaignID   string `json:"campaign_id"`
	CampaignName string `json:"campaign_name"`
	AdGroupID    string `json:"ad_group_id"`
	AdGroupName  string `json:"ad_group_name"`
	AdID         string `json:"ad_id"`
	AdName       string `json:"ad_name"`

	Impressions int64   `json:"impressions"`
	Clicks      int64   `json:"clicks"`
	Spend       float64 `json:"spend"`
	Conversions int64   `json:"conversions"`
}

// Stats implements [adfile.Platform]. The API counts conversions by
// whole days of the account's time zone alone, so a report is of days: the
// ones the period has a part of, whole, which the result says where they
// are not the period. An object that was shown to nobody has its row too,
// as the API is asked for it.
func (p *Platform) Stats(ctx context.Context, req adfile.StatsRequest) (res adfile.StatsResult, err error) {
	level, has := statsLevels[req.Kind]
	if !has {
		return res, fmt.Errorf(
			"openai ads: stats: unexpected kind: %q",
			req.Kind,
		)
	}
	account, err := p.reach(ctx, "stats", req.Settings)
	if err != nil {
		return res, err
	}
	loc, err := time.LoadLocation(account.Timezone)
	if err != nil {
		return res, fmt.Errorf(
			"openai ads: stats: the account's time zone: %w",
			err,
		)
	}
	var (
		since = req.Since.In(loc)
		until = req.Until.In(loc)

		// from is the first day asked for, and to the day after the
		// last.
		from = startOfDay(since)
		to   = startOfDay(until)
	)
	if !until.Equal(to) {
		to = to.AddDate(0, 0, 1)
	}
	if !since.Equal(from) || !until.Equal(to) {
		res.Since, res.Until = from, to
	}
	period, err := json.Marshal(map[string]string{
		"type":     "date_range",
		"since":    from.Format(time.DateOnly),
		"until":    to.AddDate(0, 0, -1).Format(time.DateOnly),
		"timezone": account.Timezone,
	})
	if err != nil {
		return res, err
	}
	query := url.Values{
		"aggregation_level": {level},
		"time_granularity":  {"none"},
		"time_ranges[]":     {string(period)},
		"includes[]":        {"zero_impression_items"},
		"limit":             {statsPageSize},
		"fields[]": {
			"campaign.id", "campaign.name",
			level + ".impressions", level + ".clicks", level + ".spend",
			"conversions",
		},
	}
	if req.Kind != adfile.KindCampaign {
		query.Add("fields[]", "ad_group.id")
		query.Add("fields[]", "ad_group.name")
	}
	if req.Kind == adfile.KindAd {
		query.Add("fields[]", "ad.id")
		query.Add("fields[]", "ad.name")
	}
	for r, err := range list[insight](ctx, p, "insights", "ad_account/insights", query) {
		if err != nil {
			return res, err
		}
		row := adfile.StatsRow{
			CampaignID:   r.CampaignID,
			CampaignName: r.CampaignName,
			Stats: adfile.Stats{
				Impressions: r.Impressions,
				Clicks:      r.Clicks,
				CostMicros:  int64(math.Round(r.Spend * 1e6)),
				Currency:    account.CurrencyCode,
				Conversions: float64(r.Conversions),
			},
		}
		if req.Kind != adfile.KindCampaign {
			row.GroupID = r.AdGroupID
			row.GroupName = r.AdGroupName
		}
		if req.Kind == adfile.KindAd {
			row.AdID = r.AdID
			row.AdName = r.AdName
		}
		res.Rows = append(res.Rows, row)
	}
	return res, nil
}

// startOfDay is the moment the day of a time starts at, where the time is.
func startOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}
