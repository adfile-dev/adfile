package meta

import (
	"context"
	"fmt"
	"strings"

	"adfile.dev/adfile"
)

// accountFields is what is read of an ad account.
var accountFields = []string{
	"id", "account_id", "name", "currency", "timezone_name",
}

// Accounts implements [adfile.Platform]. It lists the ad accounts the
// token's user has: its adaccounts.
func (p *Platform) Accounts(ctx context.Context) (accounts []adfile.PlatformAccount, err error) {
	query := map[string][]string{
		"fields": {strings.Join(accountFields, ",")},
	}
	for a, err := range list[account](ctx, p, "list ad accounts", "me/adaccounts", query) {
		if err != nil {
			return nil, err
		}
		accounts = append(accounts, adfile.PlatformAccount{
			ID:   a.AccountID,
			Name: a.Name,
			Settings: adfile.Block{
				"ad_account_id": a.ID,
			},
		})
	}
	return accounts, nil
}

// reach reads the ad account the configuration names, whose id is where
// the API has what is in it: act_ and its number.
func (p *Platform) reach(ctx context.Context, what string, settings adfile.Block) (a account, err error) {
	id, _ := settings["ad_account_id"].(string)
	if !strings.HasPrefix(id, "act_") || strings.ContainsAny(id, "/?#") {
		return a, fmt.Errorf(
			"meta ads: %s: %q is no ad account's id: write it as"+
				" act_ and the account's number",
			what, id,
		)
	}
	return get[account](ctx, p, "get ad account", id, accountFields...)
}

// offset is how many of the least unit the API counts in make one of a
// currency: a hundred, or one of a currency that has no smaller.
func offset(currency string) int64 {
	switch currency {
	case "CLP", "COP", "CRC", "HUF", "ISK", "IDR", "JPY", "KRW", "PYG",
		"TWD", "VND":
		return 1
	}
	return 100
}
