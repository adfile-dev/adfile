package meta

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"time"

	"adfile.dev/adfile"
)

// statsLevels is what the API calls each kind of object in a report.
var statsLevels = map[string]string{
	adfile.KindCampaign: "campaign",
	adfile.KindGroup:    "adset",
	adfile.KindAd:       "ad",
}

// insight is a row of a report: the object it is of and those above it,
// and the numbers, each written as a text. What was spent is in the
// account's currency.
type insight struct {
	CampaignID   string `json:"campaign_id"`
	CampaignName string `json:"campaign_name"`
	AdSetID      string `json:"adset_id"`
	AdSetName    string `json:"adset_name"`
	AdID         string `json:"ad_id"`
	AdName       string `json:"ad_name"`

	Impressions string `json:"impressions"`
	Clicks      string `json:"clicks"`
	Spend       string `json:"spend"`
}

// Stats implements [adfile.Platform]. A report is of days of the
// account's time zone: the ones the period has a part of, whole, which
// the result says where they are not the period. Conversions are not
// counted: the API has what people did as actions of many kinds, and
// says of none that it is the conversion.
func (p *Platform) Stats(ctx context.Context, req adfile.StatsRequest) (res adfile.StatsResult, err error) {
	level, has := statsLevels[req.Kind]
	if !has {
		return res, fmt.Errorf(
			"meta ads: stats: unexpected kind: %q",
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
			"meta ads: stats: the account's time zone: %w",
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
		"since": from.Format(time.DateOnly),
		"until": to.AddDate(0, 0, -1).Format(time.DateOnly),
	})
	if err != nil {
		return res, err
	}
	fields := "campaign_id,campaign_name,impressions,clicks,spend"
	if req.Kind != adfile.KindCampaign {
		fields += ",adset_id,adset_name"
	}
	if req.Kind == adfile.KindAd {
		fields += ",ad_id,ad_name"
	}
	query := url.Values{
		"level":      {level},
		"time_range": {string(period)},
		"fields":     {fields},
	}
	for r, err := range list[insight](ctx, p, "insights", account.ID+"/insights", query) {
		if err != nil {
			return res, err
		}
		impressions, _ := strconv.ParseInt(r.Impressions, 10, 64)
		clicks, _ := strconv.ParseInt(r.Clicks, 10, 64)
		spend, _ := strconv.ParseFloat(r.Spend, 64)
		row := adfile.StatsRow{
			CampaignID:   r.CampaignID,
			CampaignName: r.CampaignName,
			Stats: adfile.Stats{
				Impressions: impressions,
				Clicks:      clicks,
				CostMicros:  int64(math.Round(spend * 1e6)),
				Currency:    account.Currency,
			},
		}
		if req.Kind != adfile.KindCampaign {
			row.GroupID = r.AdSetID
			row.GroupName = r.AdSetName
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
