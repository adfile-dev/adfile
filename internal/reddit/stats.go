package reddit

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"

	"adfile.dev/adfile"
)

// statsFields is the numbers a report is asked for: what was shown,
// clicked and spent, the currency that is in, and the conversions the
// account has for its key ones.
var statsFields = []string{
	"IMPRESSIONS",
	"CLICKS",
	"SPEND",
	"CURRENCY",
	"KEY_CONVERSION_TOTAL_COUNT",
}

// statsBreakdowns is what a report's rows are of, for each kind of object:
// the object, and those above it.
var statsBreakdowns = map[string][]string{
	adfile.KindCampaign: {"CAMPAIGN_ID"},
	adfile.KindGroup:    {"CAMPAIGN_ID", "AD_GROUP_ID"},
	adfile.KindAd:       {"CAMPAIGN_ID", "AD_GROUP_ID", "AD_ID"},
}

// metric is a row of a report: the ids it was asked to be of, and the
// numbers. What was spent is in millionths.
type metric struct {
	CampaignID  string `json:"campaign_id"`
	AdGroupID   string `json:"ad_group_id"`
	AdID        string `json:"ad_id"`
	Impressions int64  `json:"impressions"`
	Clicks      int64  `json:"clicks"`
	Spend       int64  `json:"spend"`
	Currency    string `json:"currency"`
	Conversions int64  `json:"key_conversion_total_count"`
}

// named is an object of which a report wants the name alone.
type named struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Stats implements [adfile.Platform]. Reddit has a report by the hours
// of UTC, so the period is the one asked for. A row
// names its objects by their ids alone, so their names are read beside
// it, at once.
//
// The rows are what the report has, and no more. A report by ad group
// was seen to have no row of an ad group that was deleted, though the
// campaign's row counts what it did, and the docs say nothing of it: so
// the rows of a campaign's ad groups or ads may add up to less than the
// campaign's own, which is the whole of it.
func (p *Platform) Stats(ctx context.Context, req adfile.StatsRequest) (res adfile.StatsResult, err error) {
	accountID, _ := req.Settings["ad_account_id"].(string)
	if accountID == "" {
		return res, errors.New("reddit ads: stats: the account has no ad_account_id")
	}
	breakdowns, has := statsBreakdowns[req.Kind]
	if !has {
		return res, fmt.Errorf(
			"reddit ads: stats: unexpected kind: %q",
			req.Kind,
		)
	}
	base := "ad_accounts/" + url.PathEscape(accountID)

	var (
		wg   sync.WaitGroup
		errs = make([]error, 4)

		metrics []metric
		names   = make([]map[string]string, 3)
	)
	wg.Go(func() {
		metrics, errs[0] = p.report(ctx, reportRequest{
			Base:       base,
			Breakdowns: breakdowns,
			Since:      req.Since,
			Until:      req.Until,
		})
	})
	for i, of := range []string{"campaigns", "ad_groups", "ads"} {
		if i >= len(breakdowns) {
			break
		}
		wg.Go(func() {
			names[i] = make(map[string]string)
			for o, err := range list[named](ctx, p, "list "+of, base+"/"+of, nil) {
				if err != nil {
					errs[i+1] = err
					return
				}
				names[i][o.ID] = o.Name
			}
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return res, err
	}
	for _, m := range metrics {
		row := adfile.StatsRow{
			CampaignID:   m.CampaignID,
			CampaignName: names[0][m.CampaignID],
			Stats: adfile.Stats{
				Impressions: m.Impressions,
				Clicks:      m.Clicks,
				CostMicros:  m.Spend,
				Currency:    m.Currency,
				Conversions: float64(m.Conversions),
			},
		}
		if req.Kind != adfile.KindCampaign {
			row.GroupID = m.AdGroupID
			row.GroupName = names[1][m.AdGroupID]
		}
		if req.Kind == adfile.KindAd {
			row.AdID = m.AdID
			row.AdName = names[2][m.AdID]
		}
		res.Rows = append(res.Rows, row)
	}
	return res, nil
}

// reportRequest is a report to read: of the account at Base, the
// numbers from Since up to Until, by the breakdowns.
type reportRequest struct {
	Base       string
	Breakdowns []string
	Since      time.Time
	Until      time.Time
}

// report reads a report of an account, page after page.
func (p *Platform) report(ctx context.Context, req reportRequest) (metrics []metric, err error) {
	// A report is of whole hours of UTC, from one up to another.
	hour := func(t time.Time) string {
		return t.UTC().Truncate(time.Hour).Format("2006-01-02T15:04:05Z")
	}
	body := map[string]any{
		"data": map[string]any{
			"starts_at":  hour(req.Since),
			"ends_at":    hour(req.Until),
			"fields":     statsFields,
			"breakdowns": req.Breakdowns,
		},
	}
	next := p.endpoint() + "/api/" + version + "/" + req.Base + "/reports?page.size=" + reportPageSize
	for next != "" {
		var page struct {
			Data struct {
				Metrics []metric `json:"metrics"`
			} `json:"data"`
			Pagination struct {
				NextURL string `json:"next_url"`
			} `json:"pagination"`
		}
		if err := p.do(ctx, "report", http.MethodPost, next, body, &page); err != nil {
			return nil, err
		}
		metrics = append(metrics, page.Data.Metrics...)
		// The next page is where the API says it is, asked for as this
		// one was.
		next = page.Pagination.NextURL
	}
	return metrics, nil
}

// reportPageSize is how many rows of a report are asked for at once: the
// most the API gives.
const reportPageSize = "1000"
