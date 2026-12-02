package reddit

import (
	"context"
	"net/url"
	"strings"

	"adfile.dev/adfile"
)

// Accounts implements [adfile.Platform]. It lists the ad accounts of the
// businesses the user is a member of. A business whose ad accounts cannot
// be read is listed with the reason.
func (p *Platform) Accounts(ctx context.Context) (accounts []adfile.PlatformAccount, err error) {
	for b, err := range list[business](ctx, p, "list businesses", "me/businesses", nil) {
		if err != nil {
			return nil, err
		}
		path := "businesses/" + url.PathEscape(b.ID) + "/ad_accounts"
		for a, err := range list[adAccount](ctx, p, "list ad accounts", path, nil) {
			if err != nil {
				if ctx.Err() != nil {
					return nil, err
				}
				accounts = append(accounts, adfile.PlatformAccount{
					ID:      b.ID,
					Name:    b.Name,
					Problem: strings.TrimPrefix(err.Error(), "reddit ads: list ad accounts: "),
				})
				break
			}
			accounts = append(accounts, adfile.PlatformAccount{
				ID:   a.ID,
				Name: a.Name,
				Via:  b.Name,
				Settings: adfile.Block{
					"ad_account_id": a.ID,
				},
			})
		}
	}
	return accounts, nil
}
