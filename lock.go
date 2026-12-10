package adfile

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Lock remembers which object on a platform each object of the configuration
// is: the object's id there, by platform and by the object's [Path]. It is
// the only way an object of the configuration is found on a platform; names
// are never matched, since an ad has none and a name may be changed.
//
// It holds no settings: those are read from the platform. An object in it is
// one the configuration manages, and an object of a platform that is not in
// it is never changed or removed.
type Lock map[string]map[string]string

// Path is where an object is in the configuration: a campaign's name, then
// the name of a group it uses, then the name of an ad attached to it there.
func Path(names ...string) string {
	return strings.Join(names, "/")
}

// Rename gives the objects of a kind that have one name in the
// configuration another: every path that has the name where a campaign's, a
// group's or an ad's goes has the other there instead, on every platform,
// and so do the paths of what is under it. The objects on the platforms are
// the same; only what the configuration calls them has changed.
//
// It returns how many paths were renamed, and changes none if a path would
// become one the lock has already.
func (l Lock) Rename(kind, from, to string) (n int, err error) {
	at := map[string]int{
		KindCampaign: 0,
		KindGroup:    1,
		KindAd:       2,
	}[kind]
	renamed := make(map[string]map[string]string)
	for platform, ids := range l {
		for path := range ids {
			// What is not of the tree, as an asset, has no such name.
			names := strings.Split(path, "/")
			if strings.HasPrefix(path, "@") || at >= len(names) || names[at] != from {
				continue
			}
			names[at] = to
			target := Path(names...)
			if _, taken := ids[target]; taken {
				return 0, fmt.Errorf(
					"%s is in the lock already",
					target,
				)
			}
			if renamed[platform] == nil {
				renamed[platform] = make(map[string]string)
			}
			renamed[platform][path] = target
			n++
		}
	}
	for platform, paths := range renamed {
		for path, target := range paths {
			l[platform][target] = l[platform][path]
			delete(l[platform], path)
		}
	}
	return n, nil
}

// orDefault is a list an object writes, or the default where it writes
// none. A list written empty is the object's saying that it has none, the
// default's neither: it is not one to compare.
func orDefault[T any](list, def []T) []T {
	switch {
	case list == nil:
		return def
	case len(list) == 0:
		return nil
	}
	return list
}

// ExpandRequest describes the part of a configuration to expand.
type ExpandRequest struct {
	// Platform is the platform's name, and Account the name of an account
	// of it: the campaigns expanded are those the account holds there.
	Platform string
	Account  string

	// IDs is the platform's part of the lock.
	IDs map[string]string

	// Tag is the platform's [Platform.Tag].
	Tag func(ad Ad, utm UTM) Ad

	// Schema is the platform's, which says where its blocks name assets,
	// and Assets the reference of each asset of the configuration, by its
	// name: the tree names an asset by its reference, so that an asset
	// whose file has changed is another one.
	Schema PlatformSchema
	Assets map[string]string
}

// Expand turns the campaigns of the configuration that an account of a
// platform holds into the tree they are there: each use of a group is an ad
// group of its own, each ad attached to it an ad. Objects are named as in
// the configuration and have the ids the lock's paths give them.
//
// An ad group has what its link says it has otherwise in the campaign. An
// ad that has UTM parameters is as the platform's Tag returns it, given the
// parameters with their variables filled.
//
// The configuration is one its Validate accepts.
func Expand(c Config, req ExpandRequest) (t Tree) {
	var (
		platform = req.Platform
		account  = req.Account
		ids      = req.IDs
	)
	for _, name := range slices.Sorted(maps.Keys(c.Campaigns)) {
		campaign := c.Campaigns[name]
		block, has := campaign.Platforms[platform]
		if !has || block["account"] != account {
			continue
		}
		tc := TreeCampaign{
			ID:   ids[Path(name)],
			Name: name,
			Campaign: Campaign{
				Geo:       orDefault(campaign.Geo, c.Defaults.Geo),
				Languages: orDefault(campaign.Languages, c.Defaults.Languages),
				Platforms: map[string]Block{
					platform: block,
				},
			},
		}
		for _, use := range campaign.Groups {
			group := c.Groups[use.Use]
			tg := TreeGroup{
				ID:   ids[Path(name, use.Use)],
				Name: use.Use,
				Group: Group{
					Platforms: map[string]Block{
						platform: merged(group.Platforms[platform], use.With[platform]),
					},
				},
			}
			for _, adName := range use.Ads {
				ad := c.Ads[adName]
				expanded := Ad{
					URL: ad.URL,
					Platforms: map[string]Block{
						platform: ad.Platforms[platform],
					},
				}
				scope := utmScope{
					platform: platform,
					campaign: name,
					group:    use.Use,
					ad:       adName,
				}
				utm := scope.resolve(c.Defaults.UTM, campaign.UTM, group.UTM, ad.UTM)
				if utm != nil {
					expanded = req.Tag(expanded, utm)
				}
				tg.Ads = append(tg.Ads, TreeAd{
					ID:   ids[Path(name, use.Use, adName)],
					Name: adName,
					Ad:   expanded,
				})
			}
			tc.Groups = append(tc.Groups, tg)
		}
		t.Campaigns = append(t.Campaigns, tc)
	}
	t.Shared = expandShared(c, req)
	if len(req.Assets) > 0 {
		t.MapAssets(platform, req.Schema, func(name string) string {
			if ref, has := req.Assets[name]; has {
				return ref
			}
			return name
		})
	}
	return t
}
