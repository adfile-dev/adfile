package openai

import (
	"context"
	"fmt"

	"adfile.dev/adfile"
)

// Accounts implements [adfile.Platform]. A key is of one ad account,
// which is the only one listed.
func (p *Platform) Accounts(ctx context.Context) (accounts []adfile.PlatformAccount, err error) {
	a, err := get[account](ctx, p, "get ad account", "ad_account")
	if err != nil {
		return nil, err
	}
	return []adfile.PlatformAccount{
		{
			ID:   a.ID,
			Name: a.Name,
			Settings: adfile.Block{
				"ad_account_id": a.ID,
			},
		},
	}, nil
}

// reach reads the ad account the key is of, and holds that it is the one
// the configuration names: a key reaches one account, and what is asked of
// another would be done to that one.
func (p *Platform) reach(ctx context.Context, what string, settings adfile.Block) (a account, err error) {
	a, err = get[account](ctx, p, "get ad account", "ad_account")
	if err != nil {
		return a, err
	}
	if id, _ := settings["ad_account_id"].(string); id != a.ID {
		return a, fmt.Errorf(
			"openai ads: %s: the api key is of ad account %q, and the"+
				" configuration has %q",
			what, a.ID, id,
		)
	}
	return a, nil
}
