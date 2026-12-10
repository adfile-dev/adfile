package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"adfile.dev/adfile"
	"adfile.dev/adfile/internal/format"
	"adfile.dev/adfile/internal/human"
	"github.com/gobwas/cli"
)

type statsCommand struct {
	config *config

	by    string
	since string
	until string
	utc   bool

	platforms []string

	output output[statsOutput]
}

// statsOutput is a row of stats as it is printed: an object of a platform,
// by its names in the configuration, and what it did over the period.
type statsOutput struct {
	Platform string `json:"platform"`
	Account  string `json:"account"`
	Campaign string `json:"campaign"`
	Group    string `json:"group,omitempty"`
	Ad       string `json:"ad,omitempty"`

	// Managed says that the object is one of the configuration's: the
	// lock has it. One that is not, as an ad made by hand in a campaign
	// of the configuration's, is named as the platform names it.
	Managed bool `json:"managed"`

	Impressions int64 `json:"impressions"`
	Clicks      int64 `json:"clicks"`

	// CTR is the clicks for a hundred impressions.
	CTR decimal `json:"ctr,omitzero"`

	// Cost is what was spent, in Currency; CPC what a click cost, and CPM
	// a thousand impressions.
	Cost decimal `json:"cost"`
	CPC  decimal `json:"cpc,omitzero"`
	CPM  decimal `json:"cpm,omitzero"`

	// Conversions is the platform's count of them, and CPA what one cost.
	Conversions decimal `json:"conversions"`
	CPA         decimal `json:"cpa,omitzero"`

	Currency string `json:"currency,omitempty"`
}

// decimal is a number that is printed with two digits after the point,
// and with no more than it has in JSON.
type decimal float64

// String implements [fmt.Stringer].
func (d decimal) String() string {
	return strconv.FormatFloat(float64(d), 'f', 2, 64)
}

// MarshalJSON implements [json.Marshaler].
func (d decimal) MarshalJSON() ([]byte, error) {
	return strconv.AppendFloat(nil, math.Round(float64(d)*100)/100, 'f', -1, 64), nil
}

// statsColumns is what a table shows of each kind of object.
var statsColumns = map[string]*format.Columns[statsOutput]{
	adfile.KindCampaign: must(format.ColumnsFor[statsOutput](
		"platform", "campaign",
		"impressions", "clicks", "ctr", "cost", "cpc", "conversions", "currency",
	)),
	adfile.KindGroup: must(format.ColumnsFor[statsOutput](
		"platform", "campaign", "group",
		"impressions", "clicks", "ctr", "cost", "cpc", "conversions", "currency",
	)),
	adfile.KindAd: must(format.ColumnsFor[statsOutput](
		"platform", "campaign", "group", "ad",
		"impressions", "clicks", "ctr", "cost", "cpc", "conversions", "currency",
	)),
}

func newStatsCommand(config *config) *statsCommand {
	return &statsCommand{
		config: config,
		output: makeOutput("table", statsColumns[adfile.KindCampaign]),
	}
}

func (c *statsCommand) Summary() string {
	return "Show what the campaigns did: impressions, clicks, cost"
}

func (c *statsCommand) Synopsis() string {
	return "[<options>]"
}

func (c *statsCommand) Description() string {
	return description("cmd_stats.txt")
}

func (c *statsCommand) DefineFlags(fs *flag.FlagSet) {
	fs.StringVar(&c.by,
		"by", adfile.KindCampaign,
		"what a row is of: campaign, group or ad",
	)
	fs.StringVar(&c.since,
		"since", "",
		"`time` the period starts at: 2d, 2026-11-01, '2026-11-01 15:00',"+
			" yesterday; 30 days before --until unless given",
	)
	fs.StringVar(&c.until,
		"until", "",
		"`time` the period ends before, written as --since; now unless given",
	)
	fs.BoolVar(&c.utc,
		"utc", false,
		"read --since and --until as times of UTC, and print the period so",
	)
	definePlatformFlag(&c.platforms, fs)
	c.output.defineFlags(fs)
}

func (c *statsCommand) Run(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return cli.Exitf(2, "it takes no arguments")
	}
	cfg := c.config
	columns, has := statsColumns[c.by]
	if !has {
		return cli.Exitf(2,
			"--by: %q is not a kind of object: there are campaign, group and ad",
			c.by,
		)
	}
	if !c.output.columnsGiven {
		c.output.columns = columns
	}
	zone := cfg.location()
	if c.utc {
		zone = time.UTC
	}
	since, until, err := c.period(cfg.clock(), zone)
	if err != nil {
		return err
	}
	enc, err := c.output.encoderTo(cfg.stdout)
	if err != nil {
		return err
	}
	_, schemas := cfg.platforms()
	platforms, err := cfg.pick(c.platforms)
	if err != nil {
		return err
	}
	p, err := readProject(c.config.file, schemas)
	if err != nil {
		return err
	}
	cfg.noteUnused(p, c.platforms)
	// The accounts to ask, each of its platform. The credentials are made
	// ready first, one platform after another, as that may ask a person.
	type asked struct {
		platform string
		account  string

		res adfile.StatsResult
		err error
	}
	var accounts []*asked
	for _, name := range slices.Sorted(maps.Keys(platforms)) {
		for _, account := range slices.Sorted(maps.Keys(p.config.Accounts)) {
			if _, has := p.config.Accounts[account].Platforms[name]; has {
				accounts = append(accounts, &asked{
					platform: name,
					account:  account,
				})
			}
		}
	}
	for _, a := range accounts {
		if err := cfg.ready(ctx, a.platform); err != nil {
			return err
		}
	}
	// Every account is asked at once: none waits for another.
	var wg sync.WaitGroup
	for _, a := range accounts {
		wg.Go(func() {
			a.res, a.err = platforms[a.platform].Stats(ctx, adfile.StatsRequest{
				Account:  a.account,
				Settings: p.config.Accounts[a.account].Platforms[a.platform],
				Kind:     c.by,
				Since:    since,
				Until:    until,
			})
		})
	}
	wg.Wait()

	var (
		rows []statsOutput
		errs []error
	)
	for _, a := range accounts {
		if a.err != nil {
			errs = append(errs, fmt.Errorf(
				"account %q: %w",
				a.account, a.err,
			))
			continue
		}
		rows = append(rows, statsRows(&p, a.platform, a.account, c.by, a.res)...)
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	slices.SortFunc(rows, func(a, b statsOutput) int {
		return cmp.Or(
			strings.Compare(a.Platform, b.Platform),
			strings.Compare(a.Account, b.Account),
			strings.Compare(a.Campaign, b.Campaign),
			strings.Compare(a.Group, b.Group),
			strings.Compare(a.Ad, b.Ad),
		)
	})
	fmt.Fprintf(cfg.stderr,
		"Stats of %s to %s, by %s.\n",
		since.In(zone).Format(statsTime), until.In(zone).Format(statsTime+" MST"), c.by,
	)
	for _, a := range accounts {
		if a.res.Since.IsZero() {
			continue
		}
		// The platform's own period is said as the platform has it, in
		// the time zone it gave it in.
		fmt.Fprintf(cfg.stderr,
			"Account %q has these by the day alone: its rows are of %s to %s.\n",
			a.account,
			a.res.Since.Format(statsTime), a.res.Until.Format(statsTime+" MST"),
		)
	}
	for _, row := range rows {
		if err := enc.Encode(row); err != nil {
			return err
		}
	}
	return enc.Flush()
}

// statsTime is how a moment of a period is printed.
const statsTime = "2006-01-02 15:04"

// statsPeriod is how long the period is where --since says nothing.
const statsPeriod = 30 * 24 * time.Hour

// period is the moments the flags ask for: the period starts at since and
// ends before until. Times with no zone of their own are of the zone. Both
// are at a whole hour of UTC: now is the end of the hour it is, and any
// other time the start of its hour.
func (c *statsCommand) period(now time.Time, zone *time.Location) (since, until time.Time, err error) {
	if end := now.Truncate(time.Hour); !end.Equal(now) {
		now = end.Add(time.Hour)
	}
	until = now
	if c.until != "" {
		if until, err = moment(c.until, now, zone); err != nil {
			return since, until, cli.Exitf(2,
				"--until: %v",
				err,
			)
		}
	}
	since = until.Add(-statsPeriod)
	if c.since != "" {
		if since, err = moment(c.since, now, zone); err != nil {
			return since, until, cli.Exitf(2,
				"--since: %v",
				err,
			)
		}
	}
	if !since.Before(until) {
		return since, until, cli.Exitf(2,
			"--since %s is not before --until %s",
			since.In(zone).Format(statsTime), until.In(zone).Format(statsTime),
		)
	}
	return since, until, nil
}

// momentLayouts is how a day, and a time of one, is written.
var momentLayouts = []string{
	time.DateOnly,
	"2006-01-02 15:04",
	"2006-01-02T15:04",
	time.DateTime,
	"2006-01-02T15:04:05",
}

// moment reads a time as a person writes it: how long ago it was, a day,
// a day and a time, or a word for one. What has no time zone written is of
// the zone. It returns the start of the hour of UTC the time is in.
func moment(s string, now time.Time, zone *time.Location) (t time.Time, err error) {
	today := func() time.Time {
		t := now.In(zone)
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, zone)
	}
	switch s {
	case "now":
		return now.Truncate(time.Hour), nil
	case "today":
		return today().Truncate(time.Hour), nil
	case "yesterday":
		return today().AddDate(0, 0, -1).Truncate(time.Hour), nil
	}
	for _, layout := range momentLayouts {
		if t, err := time.ParseInLocation(layout, s, zone); err == nil {
			return t.Truncate(time.Hour), nil
		}
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.Truncate(time.Hour), nil
	}
	// A time ago may have the minus that says so.
	if ago, err := human.ParseDuration(strings.TrimPrefix(s, "-")); err == nil {
		return now.Add(-ago).Truncate(time.Hour), nil
	}
	return t, fmt.Errorf(
		"%q is not a time: write how long ago, as 2d or 36h, a day, as"+
			" 2026-11-01, a day and a time, as '2026-11-01 15:00', or now,"+
			" today or yesterday",
		s,
	)
}

// statsRows is the rows of an account as they are printed: each under the
// names the configuration has for its objects, which the lock knows by
// their ids, and a row of nothing for each object of the configuration
// that the platform had nothing to say of.
func statsRows(p *project, platform, account, kind string, res adfile.StatsResult) (rows []statsOutput) {
	// The names of the objects the lock has, by their depth in a path and
	// their id: a campaign's path is its name, a group's has two.
	depth := map[string]int{
		adfile.KindCampaign: 1,
		adfile.KindGroup:    2,
		adfile.KindAd:       3,
	}[kind]
	var names [4]map[string]string
	for i := range names {
		names[i] = make(map[string]string)
	}
	for path, id := range p.lock[platform] {
		if strings.HasPrefix(path, "@") {
			continue
		}
		if n := strings.Count(path, "/") + 1; n < len(names) {
			names[n][id] = last(path)
		}
	}
	// name is an object's name in the configuration, or on the platform,
	// or its id there where the platform names none.
	name := func(depth int, id, onPlatform string) (string, bool) {
		if name, has := names[depth][id]; has {
			return name, true
		}
		return cmp.Or(onPlatform, id), false
	}
	seen := make(map[string]bool)
	for _, r := range res.Rows {
		// A campaign the lock does not have is not the project's, as
		// an account may hold the campaigns of several.
		if _, has := names[1][r.CampaignID]; !has {
			continue
		}
		row := statsOutput{
			Platform: platform,
			Account:  account,
		}
		row.Campaign, row.Managed = name(1, r.CampaignID, r.CampaignName)
		seen[r.CampaignID] = true
		if depth >= 2 {
			row.Group, row.Managed = name(2, r.GroupID, r.GroupName)
			seen[r.GroupID] = true
		}
		if depth >= 3 {
			row.Ad, row.Managed = name(3, r.AdID, r.AdName)
			seen[r.AdID] = true
		}
		rows = append(rows, withStats(row, r.Stats))
	}
	// What the configuration has in this account and no row of.
	for _, path := range slices.Sorted(maps.Keys(p.lock[platform])) {
		parts := strings.Split(path, "/")
		if strings.HasPrefix(path, "@") || len(parts) != depth || seen[p.lock[platform][path]] {
			continue
		}
		if a, _ := p.config.Campaigns[parts[0]].Platforms[platform]["account"].(string); a != account {
			continue
		}
		row := statsOutput{
			Platform: platform,
			Account:  account,
			Campaign: parts[0],
			Managed:  true,
		}
		if depth >= 2 {
			row.Group = parts[1]
		}
		if depth >= 3 {
			row.Ad = parts[2]
		}
		rows = append(rows, row)
	}
	return rows
}

// withStats is a row with its numbers, and those worked out of them: none
// where there is nothing to divide by.
func withStats(row statsOutput, s adfile.Stats) statsOutput {
	cost := float64(s.CostMicros) / 1e6
	row.Impressions = s.Impressions
	row.Clicks = s.Clicks
	row.Cost = decimal(cost)
	row.Conversions = decimal(s.Conversions)
	row.Currency = s.Currency
	if s.Impressions > 0 {
		row.CTR = decimal(float64(s.Clicks) / float64(s.Impressions) * 100)
		row.CPM = decimal(cost / float64(s.Impressions) * 1000)
	}
	if s.Clicks > 0 {
		row.CPC = decimal(cost / float64(s.Clicks))
	}
	if s.Conversions > 0 {
		row.CPA = decimal(cost / s.Conversions)
	}
	return row
}
