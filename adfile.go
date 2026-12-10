// Package adfile is the domain of marketing as code: the configuration a
// person writes, the tree of objects it expands to on each platform, and the
// interface a platform implements.
package adfile

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"adfile.dev/adfile/iso"
)

// Block is a platform's part of an object, in the shape the platform's
// [PlatformSchema] gives it.
type Block = map[string]any

// Config is the configuration as written: named objects of each kind, linked
// by name.
type Config struct {
	// Name is the project's, which it is called by wherever several
	// are told apart, whatever its directory is called. It is
	// optional in a part of a configuration, and a project has one.
	//
	// Zero means none is written.
	Name string

	// Defaults is what every object has unless it says otherwise.
	Defaults Defaults

	Accounts  map[string]Account
	Assets    map[string]Asset
	Campaigns map[string]Campaign
	Groups    map[string]Group
	Ads       map[string]Ad

	// Shared is the objects that campaigns share, by the name of their
	// section, which a platform's schema declares
	// ([SharedSchema.Section]), and then by their own.
	Shared map[string]map[string]Shared
}

// Defaults is what every object of a configuration has unless it says
// otherwise.
type Defaults struct {
	// Geo and Languages are those of a campaign that writes none of its
	// own: a campaign's replace them whole, and a campaign's empty list
	// says that it has none, which leaves the platform's as they are.
	Geo       []iso.Country
	Languages []iso.Language

	// UTM is the UTM parameters every ad starts from.
	UTM UTM
}

// IsZero reports whether there are no defaults.
func (d Defaults) IsZero() bool {
	return len(d.Geo) == 0 && len(d.Languages) == 0 && len(d.UTM) == 0
}

// Account is where a platform's campaigns live. It holds no secret.
type Account struct {
	// Platforms is the account's block on each platform, by platform name.
	Platforms map[string]Block

	// MaxBudget is an optional limit of what the configuration's
	// campaigns in the account may be given to spend, one for a period
	// at most: an apply that would leave their budgets over it makes
	// nothing ([Account.OverBudget]).
	//
	// Zero means no limit.
	MaxBudget []Budget
}

// Campaign is a campaign on every platform it has a block for.
type Campaign struct {
	// Geo is the countries to target. A platform writes each as it has
	// them: [iso.Country.Format].
	Geo []iso.Country

	// Languages is the languages to target, which a platform writes
	// likewise.
	Languages []iso.Language

	// UTM is the campaign's UTM parameters, over the defaults.
	UTM UTM

	Groups []GroupUse

	// Platforms is the campaign's block on each platform, by platform name.
	Platforms map[string]Block
}

// GroupUse links a group into a campaign, with the ads it carries there.
type GroupUse struct {
	// Use is the group's name.
	Use string

	// With is what the group has otherwise in this campaign: for each
	// platform, the fields of the group's block to have another value.
	With map[string]Block

	// Ads is the names of the ads.
	Ads []string
}

// Group is a template of an ad group: every campaign that uses it gets its
// own.
type Group struct {
	// UTM is the group's UTM parameters, over its campaign's.
	UTM UTM

	// Platforms is the group's block on each platform, by platform name.
	Platforms map[string]Block
}

// Ad is a template of an ad: every group it is attached to gets its own.
type Ad struct {
	// URL is the landing page.
	URL string

	// UTM is the ad's UTM parameters, over its group's.
	UTM UTM

	// Platforms is the ad's block on each platform, by platform name.
	Platforms map[string]Block
}

// Platform is an advertising platform.
type Platform interface {
	// Schema returns the shape of the platform's blocks.
	Schema() PlatformSchema

	// Tag returns an ad with its UTM parameters where the platform takes
	// them: in a field of the ad's block it has for parameters of the
	// landing page's URL, or in the URL itself. The parameters have their
	// variables filled; one with an empty value is one the configuration
	// took out. A platform adds none of its own.
	//
	// It is called only for an ad that has parameters, and returns a copy:
	// the ad's block is the configuration's.
	Tag(ad Ad, utm UTM) Ad

	// Untag is the reverse of Tag: it returns an ad without the UTM
	// parameters where the platform has them, and the parameters, so that
	// an ad read from an account is written as configuration with a utm
	// of its own. An ad whose parameters are not what Tag would write of
	// them is returned as it is, with none: Tag of what Untag returns is
	// the ad it was given.
	Untag(ad Ad) (Ad, UTM)

	// Accounts lists the accounts the platform's credentials reach.
	Accounts(ctx context.Context) ([]PlatformAccount, error)

	// Import reads the campaigns of an account.
	Import(ctx context.Context, req ImportRequest) (ImportResult, error)

	// Narrow returns the part of a change that Apply makes, and says in a
	// few words each what of the change it does not: fields it does not
	// set, or that it does not create or remove such an object. With ok
	// false it makes nothing of the change.
	Narrow(c Change) (narrowed Change, ok bool, left []string)

	// Apply makes changes to an account, all of them or none. The changes
	// are ones Narrow returned, in the order of the plan, in which an
	// object comes before what is under it.
	Apply(ctx context.Context, req ApplyRequest) (ApplyResult, error)

	// Stats reads what the campaigns, the ad groups or the ads of an
	// account did over a period. It changes nothing.
	Stats(ctx context.Context, req StatsRequest) (StatsResult, error)
}

// ApplyResult is the outcome of an apply.
type ApplyResult struct {
	// IDs is the id on the platform of every object that was created, by
	// its [Path]: what the lock is to keep. It is empty where the changes
	// were only checked.
	//
	// A platform that makes its changes one at a time returns, with an
	// error, what it made before the one that failed.
	IDs map[string]string

	// Assets is the reference of every asset the platform was given, by
	// the id it has there. A platform that keeps a copy of an asset for
	// each object that shows it has an id for each.
	Assets map[string]string

	// Removed is the [Path] of every object that was paused or removed,
	// of a platform that makes its changes one at a time, so that with an
	// error it is known which were: the lock is to forget them. Without
	// an error every change was made, and it need not be set.
	Removed []string
}

// ApplyRequest describes changes to make to an account.
type ApplyRequest struct {
	// Account is the account's name in the configuration.
	Account string

	// Settings is the account's block on the platform.
	Settings Block

	Changes []Change

	// Assets is the assets of the configuration, by the references the
	// changes name them by.
	Assets map[string]ApplyAsset

	// Shared is the id on the platform of each object campaigns share
	// that the lock has, by its section and its name in the
	// configuration, which the changes name it by.
	Shared map[string]map[string]string

	// ValidateOnly is an optional request to have the platform check the
	// changes and make none.
	ValidateOnly bool
}

// PlatformAccount is an account on a platform that its credentials reach.
type PlatformAccount struct {
	// ID is the account's id as the platform shows it to a person.
	ID string

	// Name is the account's name on the platform.
	Name string

	// Via is an optional name of the account this one is reached through.
	Via string

	// Settings is the account's block on the platform, as an [Account] has
	// it. It is nil with a Problem.
	Settings Block

	// Problem is an optional reason why the account cannot be read.
	Problem string
}

// ImportRequest describes an account to read the campaigns of.
type ImportRequest struct {
	// Account is the account's name in the configuration.
	Account string

	// Settings is the account's block on the platform.
	Settings Block

	// Assets is the reference of each asset the configuration is known to
	// have on the platform, by the asset's id there: how the tree names an
	// asset the account uses. An asset that is not among them the tree
	// names by its id.
	Assets map[string]string

	// Download is an optional request for the content of the assets that
	// are not among Assets, to make files of.
	Download bool
}

// ImportResult is the outcome of an import.
type ImportResult struct {
	Tree Tree

	// Assets is the assets the tree names by their ids.
	Assets []ImportedAsset

	// Skipped says, one object per line, what the account has that the
	// import left out.
	Skipped []string
}

// ImportedAsset is an asset of an account that the configuration does not
// have yet.
type ImportedAsset struct {
	// ID is the asset's id on the platform, by which the tree names it.
	ID string

	// Name is the asset's name on the platform, where it has one.
	Name string

	// Ext is the extension of a file of the asset's content, with its dot.
	Ext string

	// Data is the asset's content, where it was asked for.
	Data []byte
}

// ApplyAsset is an asset as an apply is given it.
type ApplyAsset struct {
	// ID is the asset's id on the platform, empty for one the platform
	// does not have, which is uploaded when a change names it.
	ID string

	// Name is the asset's name in the configuration.
	Name string

	// URL is an optional address the asset's content is served at, for a
	// platform that fetches an asset and takes no content.
	URL string

	// Data is the asset's content.
	Data []byte
}

// ConfigError is an error in a part of a configuration, which says which
// part: a configuration may be written in several files, and whoever read
// them knows which file a part is in.
type ConfigError struct {
	// Section is the part's section: "campaigns", "groups", "defaults".
	Section string

	// Name is the object's name in the section, empty for the defaults.
	Name string

	// Err is the error, whole: it names the part itself.
	Err error
}

func (e *ConfigError) Error() string {
	return e.Err.Error()
}

func (e *ConfigError) Unwrap() error {
	return e.Err
}

// Rename gives a campaign, a group or an ad another name, in every place
// the configuration names it. The new name is one no object of the kind
// has.
func (c *Config) Rename(kind, from, to string) {
	switch kind {
	case KindCampaign:
		c.Campaigns[to] = c.Campaigns[from]
		delete(c.Campaigns, from)
	case KindGroup:
		c.Groups[to] = c.Groups[from]
		delete(c.Groups, from)
		for _, campaign := range c.Campaigns {
			for i := range campaign.Groups {
				if campaign.Groups[i].Use == from {
					campaign.Groups[i].Use = to
				}
			}
		}
	case KindAd:
		c.Ads[to] = c.Ads[from]
		delete(c.Ads, from)
		for _, campaign := range c.Campaigns {
			for _, use := range campaign.Groups {
				for i := range use.Ads {
					if use.Ads[i] == from {
						use.Ads[i] = to
					}
				}
			}
		}
	}
}

// Validate reports the first error in the configuration: a block of a
// platform schemas does not have, a block that departs from its schema, a
// link to a name that does not exist, or a group or an ad without a block
// for a platform of the campaign that uses it. An error in a part of the
// configuration is a [ConfigError].
func (c *Config) Validate(schemas map[string]PlatformSchema) error {
	if err := c.Defaults.UTM.validate(); err != nil {
		return &ConfigError{
			Section: "defaults",
			Err: fmt.Errorf(
				"defaults.%w",
				err,
			),
		}
	}
	for _, name := range slices.Sorted(maps.Keys(c.Assets)) {
		// An at sign sets a name apart from what follows it in a
		// reference.
		if strings.Contains(name, "@") {
			return &ConfigError{
				Section: "assets",
				Name:    name,
				Err: fmt.Errorf(
					"assets.%s: a name cannot have an @",
					name,
				),
			}
		}
		if c.Assets[name].File == "" {
			return &ConfigError{
				Section: "assets",
				Name:    name,
				Err: fmt.Errorf(
					"assets.%s.file: required",
					name,
				),
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(c.Accounts)) {
		err := c.validateBlocks(
			schemas, c.Accounts[name].Platforms,
			func(s *PlatformSchema) *Schema { return &s.Account },
		)
		if err != nil {
			return &ConfigError{
				Section: "accounts",
				Name:    name,
				Err: fmt.Errorf(
					"accounts.%s.%w",
					name, err,
				),
			}
		}
	}
	if err := c.validateShared(schemas); err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(c.Groups)) {
		err := c.validateBlocks(
			schemas, c.Groups[name].Platforms,
			func(s *PlatformSchema) *Schema { return &s.Group },
		)
		if err == nil {
			err = c.Groups[name].UTM.validate()
		}
		if err != nil {
			return &ConfigError{
				Section: "groups",
				Name:    name,
				Err: fmt.Errorf(
					"groups.%s.%w",
					name, err,
				),
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(c.Ads)) {
		err := c.validateBlocks(
			schemas, c.Ads[name].Platforms,
			func(s *PlatformSchema) *Schema { return &s.Ad },
		)
		if err == nil {
			err = c.Ads[name].UTM.validate()
		}
		if err != nil {
			return &ConfigError{
				Section: "ads",
				Name:    name,
				Err: fmt.Errorf(
					"ads.%s.%w",
					name, err,
				),
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(c.Campaigns)) {
		campaign := c.Campaigns[name]
		err := c.validateBlocks(
			schemas, campaign.Platforms,
			func(s *PlatformSchema) *Schema { return &s.Campaign },
		)
		if err == nil {
			err = campaign.UTM.validate()
		}
		if err == nil {
			err = c.validateLinks(campaign, schemas)
		}
		if err != nil {
			return &ConfigError{
				Section: "campaigns",
				Name:    name,
				Err: fmt.Errorf(
					"campaigns.%s.%w",
					name, err,
				),
			}
		}
	}
	return nil
}

// validateLinks checks that the groups and ads a campaign links exist and
// have a block for each of its platforms, and that what a link overrides is
// of the group's block on a platform of the campaign.
func (c *Config) validateLinks(campaign Campaign, schemas map[string]PlatformSchema) error {
	platforms := slices.Sorted(maps.Keys(campaign.Platforms))
	for i, use := range campaign.Groups {
		group, has := c.Groups[use.Use]
		if !has {
			return fmt.Errorf(
				"groups[%d].use: no group %q",
				i, use.Use,
			)
		}
		for _, p := range slices.Sorted(maps.Keys(use.With)) {
			s, known := schemas[p]
			if _, has := campaign.Platforms[p]; !has || !known {
				return fmt.Errorf(
					"groups[%d].with.%s: the campaign has no %s block",
					i, p, p,
				)
			}
			// What is checked is the group as the link makes it: what it
			// overrides is not whole, and need not say again which of
			// several things the group is.
			block := merged(group.Platforms[p], use.With[p])
			if err := s.Group.validate(p, block); err != nil {
				return fmt.Errorf(
					"groups[%d].with.%w",
					i, err,
				)
			}
		}
		for _, p := range platforms {
			if _, has := group.Platforms[p]; !has {
				return fmt.Errorf(
					"groups[%d].use: group %q has no %s block",
					i, use.Use, p,
				)
			}
		}
		for j, name := range use.Ads {
			ad, has := c.Ads[name]
			if !has {
				return fmt.Errorf(
					"groups[%d].ads[%d]: no ad %q",
					i, j, name,
				)
			}
			for _, p := range platforms {
				if _, has := ad.Platforms[p]; !has {
					return fmt.Errorf(
						"groups[%d].ads[%d]: ad %q has no %s block",
						i, j, name, p,
					)
				}
			}
		}
	}
	return nil
}

func (c *Config) validateBlocks(
	schemas map[string]PlatformSchema,
	blocks map[string]Block,
	kind func(*PlatformSchema) *Schema,
) error {
	for _, platform := range slices.Sorted(maps.Keys(blocks)) {
		s, has := schemas[platform]
		if !has {
			return fmt.Errorf(
				"%s: unknown platform",
				platform,
			)
		}
		if kind(&s) == nil {
			return fmt.Errorf(
				"%s: the platform has no such objects",
				platform,
			)
		}
		if err := kind(&s).validate(platform, blocks[platform]); err != nil {
			return err
		}
		if err := c.validateRefs(platform, &s, kind(&s), blocks[platform]); err != nil {
			return err
		}
		// Every asset a block names is one the configuration has.
		var missing []string
		MapAssets(kind(&s), blocks[platform], func(name string) string {
			if _, has := c.Assets[name]; !has {
				missing = append(missing, name)
			}
			return name
		})
		if len(missing) > 0 {
			return fmt.Errorf(
				"%s: no asset %q",
				platform, missing[0],
			)
		}
	}
	return nil
}
