package adfile

import "time"

// Stats is what advertising did over a period, in the few numbers that
// mean the same on every platform. What follows from them, such as the
// cost of a click, is worked out of them and is no platform's own figure.
type Stats struct {
	// Impressions is how many times an ad was shown, and Clicks how many
	// times one was clicked.
	Impressions int64
	Clicks      int64

	// CostMicros is what was spent, in millionths of a unit of Currency,
	// which is the account's: its ISO 4217 code, as "EUR".
	CostMicros int64
	Currency   string

	// Conversions is how many times a click or a view led to what the
	// account counts as a conversion. It is a platform's own count, by its
	// own rules of what led to what, and a part of one where a platform
	// shares a conversion between ads.
	Conversions float64
}

// Add returns the stats with others added. They are to be of one currency.
func (s Stats) Add(o Stats) Stats {
	s.Impressions += o.Impressions
	s.Clicks += o.Clicks
	s.CostMicros += o.CostMicros
	s.Conversions += o.Conversions
	if s.Currency == "" {
		s.Currency = o.Currency
	}
	return s
}

// StatsRequest asks a platform for the stats of an account.
type StatsRequest struct {
	// Account is the account's name in the configuration.
	Account string

	// Settings is the account's block on the platform.
	Settings Block

	// Kind is what a row is the stats of: [KindCampaign], [KindGroup] or
	// [KindAd].
	Kind string

	// Since and Until are the moments the period starts at and ends
	// before, each at a whole hour of UTC. A platform reports of the
	// period as closely as it can, and says in its result where that is
	// not to the hour.
	Since time.Time
	Until time.Time
}

// StatsRow is the stats of one object over the period.
type StatsRow struct {
	// CampaignID, GroupID and AdID are the ids on the platform of the
	// object and of those above it: an ad group's row has no AdID, and a
	// campaign's no GroupID.
	CampaignID string
	GroupID    string
	AdID       string

	// CampaignName, GroupName and AdName are their names on the platform,
	// for an object the lock does not know. A platform leaves out what it
	// has no name of.
	CampaignName string
	GroupName    string
	AdName       string

	// Removed says that the object, or one above it, was removed on the
	// platform: what it did in the period is counted, and it does
	// nothing more.
	Removed bool

	Stats Stats
}

// StatsResult is the stats of an account.
type StatsResult struct {
	// Rows has a row for each object that has something to show for the
	// period. One that has nothing may be left out.
	Rows []StatsRow

	// Since and Until are the period the rows are of, where it is not the
	// one asked for: a platform that counts some objects by the day only
	// has the days the period touches, whole. Both are zero where the
	// period is as asked.
	Since time.Time
	Until time.Time
}
