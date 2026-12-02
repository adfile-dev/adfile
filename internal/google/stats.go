package google

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"adfile.dev/adfile"
)

// statsMetrics is what a report selects of every row: the numbers, and the
// currency the cost is in, which is the account's.
const statsMetrics = ` customer.currency_code,` +
	` metrics.impressions, metrics.clicks, metrics.cost_micros,` +
	` metrics.conversions`

// timeZoneQuery asks for the time zone of an account, in which it has its
// days.
const timeZoneQuery = `SELECT customer.time_zone FROM customer LIMIT 1`

// statsReport is the report of a kind of object: what it selects of the
// object, and the resource it is of.
type statsReport struct {
	fields   string
	resource string

	// byHour says that the resource has its numbers by the hour. Google
	// has those of an ad by the day only.
	byHour bool
}

// statsReports is the report of each kind of object. A row is an object's
// numbers over the period, as the date is asked for and not selected; an
// object that was removed since has its row all the same.
var statsReports = map[string]statsReport{
	adfile.KindCampaign: {
		fields:   `campaign.id, campaign.name,`,
		resource: "campaign",
		byHour:   true,
	},
	adfile.KindGroup: {
		fields: `campaign.id, campaign.name,` +
			` ad_group.id, ad_group.name,`,
		resource: "ad_group",
		byHour:   true,
	},
	adfile.KindAd: {
		fields: `campaign.id, campaign.name,` +
			` ad_group.id, ad_group.name,` +
			` ad_group_ad.ad.id, ad_group_ad.ad.name,`,
		resource: "ad_group_ad",
	},
}

// Stats implements [adfile.Platform]. Google has an account's numbers
// by the days of the account's time zone, and those of a campaign and an
// ad group by the hours of a day too. So the days that are whole within
// the period are asked for as days, and the one it starts in and the one
// it ends in by the hour, of which the hours within are added. An ad has
// no hours: its period is the days the one asked for touches, whole, and
// the result says so.
func (p *Platform) Stats(ctx context.Context, req adfile.StatsRequest) (res adfile.StatsResult, err error) {
	var (
		customerID, _      = req.Settings["customer_id"].(string)
		loginCustomerID, _ = req.Settings["login_customer_id"].(string)
	)
	report, has := statsReports[req.Kind]
	if !has {
		return res, fmt.Errorf(
			"google ads: stats: unexpected kind: %q",
			req.Kind,
		)
	}
	search := func(query string) func(func(row, error) bool) {
		return p.search(ctx, searchRequest{
			CustomerID:      customerID,
			LoginCustomerID: loginCustomerID,
			Query:           query,
		})
	}
	var loc *time.Location
	for r, err := range search(timeZoneQuery) {
		if err != nil {
			return res, err
		}
		if loc, err = time.LoadLocation(r.Customer.TimeZone); err != nil {
			return res, fmt.Errorf(
				"google ads: stats: the account's time zone: %w",
				err,
			)
		}
	}
	if loc == nil {
		return res, errors.New("google ads: stats: the account has no time zone")
	}
	var (
		since = req.Since.In(loc)
		until = req.Until.In(loc)

		// from is the first day asked for whole, and to the day after the
		// last; parts is the days of which some hours are asked for.
		from  = startOfDay(since)
		to    = startOfDay(until)
		parts []time.Time
	)
	switch {
	case !report.byHour:
		if !until.Equal(to) {
			to = to.AddDate(0, 0, 1)
		}
		if !since.Equal(from) || !until.Equal(to) {
			res.Since, res.Until = from, to
		}
	default:
		if !since.Equal(from) {
			parts = append(parts, from)
			from = from.AddDate(0, 0, 1)
		}
		if !until.Equal(to) && (len(parts) == 0 || !parts[0].Equal(to)) {
			parts = append(parts, to)
		}
	}
	// Each query's rows, the whole days' first: all are asked at once.
	var (
		wg   sync.WaitGroup
		rows = make([][]row, len(parts)+1)
		errs = make([]error, len(parts)+1)
	)
	read := func(i int, query string, within func(row) bool) {
		wg.Go(func() {
			for r, err := range search(query) {
				if err != nil {
					errs[i] = err
					return
				}
				if within(r) {
					rows[i] = append(rows[i], r)
				}
			}
		})
	}
	if from.Before(to) {
		query := fmt.Sprintf(
			"SELECT %s%s FROM %s WHERE segments.date BETWEEN '%s' AND '%s'",
			report.fields, statsMetrics, report.resource,
			from.Format(time.DateOnly), to.AddDate(0, 0, -1).Format(time.DateOnly),
		)
		read(0, query, func(row) bool {
			return true
		})
	}
	for i, day := range parts {
		// An hour is filtered here and not by the query, which would
		// have to say where it starts and ends in two ways.
		query := fmt.Sprintf(
			"SELECT %s%s, segments.hour FROM %s WHERE segments.date = '%s'",
			report.fields, statsMetrics, report.resource,
			day.Format(time.DateOnly),
		)
		read(i+1, query, func(r row) bool {
			hour := time.Date(
				day.Year(), day.Month(), day.Day(),
				r.Segments.Hour, 0, 0, 0, loc,
			)
			return !hour.Before(req.Since) && hour.Before(req.Until)
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return res, err
	}
	// An object has a row in each query it did something in: they are
	// added, in the order the objects are first met.
	index := make(map[[3]string]int)
	for _, rows := range rows {
		for _, r := range rows {
			row := adfile.StatsRow{
				CampaignID:   r.Campaign.ID.String(),
				CampaignName: r.Campaign.Name,
				Stats: adfile.Stats{
					Impressions: int64(r.Metrics.Impressions),
					Clicks:      int64(r.Metrics.Clicks),
					CostMicros:  int64(r.Metrics.CostMicros),
					Currency:    r.Customer.CurrencyCode,
					Conversions: r.Metrics.Conversions,
				},
			}
			if req.Kind != adfile.KindCampaign {
				row.GroupID = r.AdGroup.ID.String()
				row.GroupName = r.AdGroup.Name
			}
			if req.Kind == adfile.KindAd {
				row.AdID = r.AdGroupAd.Ad.ID.String()
				row.AdName = r.AdGroupAd.Ad.Name
			}
			key := [3]string{row.CampaignID, row.GroupID, row.AdID}
			if i, has := index[key]; has {
				res.Rows[i].Stats = res.Rows[i].Stats.Add(row.Stats)
				continue
			}
			index[key] = len(res.Rows)
			res.Rows = append(res.Rows, row)
		}
	}
	return res, nil
}

// startOfDay is the moment the day of a time starts at, where the time is.
func startOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}
