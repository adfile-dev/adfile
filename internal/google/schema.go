package google

import (
	"slices"

	"adfile.dev/adfile"
)

// Name is the platform's name: the key of its blocks.
const Name = "google"

// Enumerated values are the API's own, in lowercase: a campaign's type is
// "search" for SEARCH, a keyword's match "phrase" for PHRASE. The schema
// lists them as the reference of the API's version does, every one of them,
// so that whatever an account has is read; they change with [version], and
// are read from the reference again when it does.

// enum is a value that is one of the API's, given as the API names them.
func enum(description string, values ...string) adfile.Schema {
	s := adfile.Schema{
		Type:        adfile.TypeEnum,
		Description: description,
	}
	for _, v := range values {
		s.Variants = append(s.Variants, adfile.Schema{
			Type:  adfile.TypeString,
			Value: lower(v),
		})
	}
	return s
}

// ad is an ad of a type: what its type says it is, the fields an ad of the
// type has, and around them what every ad has.
func ad(kind, description string, fields ...adfile.Field) adfile.Schema {
	s := adfile.Schema{
		Type:        adfile.TypeObject,
		Description: description,
		Fields: []adfile.Field{
			{
				Name:      "type",
				Required:  true,
				Immutable: true,
				Schema: adfile.Schema{
					Type:        adfile.TypeString,
					Description: "The ad's type.",
					Value:       kind,
				},
			},
			{
				Name:    "paused",
				Default: false,
				Schema:  described(boolSchema, "Whether the ad is paused."),
			},
		},
	}
	s.Fields = append(s.Fields, fields...)
	s.Fields = append(s.Fields,
		adfile.Field{
			Name:   "tracking_template",
			Schema: trackingTemplateSchema,
		},
		adfile.Field{
			Name:   "url_suffix",
			Schema: urlSuffixSchema,
		},
	)
	return s
}

var (
	// channelSchema is AdvertisingChannelType.
	channelSchema = enum(
		"The advertising channel type. Only search campaigns are created.",
		"SEARCH", "DISPLAY", "SHOPPING", "HOTEL", "VIDEO", "MULTI_CHANNEL",
		"LOCAL", "SMART", "PERFORMANCE_MAX", "LOCAL_SERVICES", "TRAVEL",
		"DEMAND_GEN", "UNKNOWN", "UNSPECIFIED",
	)

	// strategySchema is BiddingStrategyType.
	strategySchema = enum(
		"The bidding strategy type. A campaign is created with manual_cpc,"+
			" target_spend (maximize clicks), maximize_conversions or"+
			" maximize_conversion_value.",
		"MANUAL_CPC", "TARGET_SPEND", "MAXIMIZE_CONVERSIONS",
		"MAXIMIZE_CONVERSION_VALUE", "TARGET_CPA", "TARGET_ROAS",
		"TARGET_IMPRESSION_SHARE", "ENHANCED_CPC", "MANUAL_CPM", "MANUAL_CPV",
		"MANUAL_CPA", "TARGET_CPC", "TARGET_CPM", "TARGET_CPV", "PERCENT_CPC",
		"COMMISSION", "FIXED_CPM", "FIXED_SHARE_OF_VOICE",
		"PAGE_ONE_PROMOTED", "TARGET_OUTRANK_SHARE", "INVALID", "UNKNOWN",
		"UNSPECIFIED",
	)

	// matchSchema is KeywordMatchType.
	matchSchema = enum(
		"The match type.",
		"EXACT", "PHRASE", "BROAD", "UNKNOWN", "UNSPECIFIED",
	)

	// networkSchema is the networks of a campaign's network settings,
	// which the API has as a field each.
	networkSchema = enum(
		"A network the ads are served on.",
		"GOOGLE_SEARCH", "SEARCH_PARTNERS", "DISPLAY", "PARTNER_SEARCH",
	)

	// adSchema is an ad: one of the types of ad that are read and created,
	// of the many of AdType, told apart by its type.
	adSchema = adfile.Schema{
		Type:        adfile.TypeEnum,
		Description: "An ad, which is what its type says it is.",
		Tag:         "type",
		Variants: []adfile.Schema{
			ad(
				"responsive_search_ad",
				"A text ad Google puts together of the headlines and the descriptions it is given.",
				adfile.Field{
					Name:   "headlines",
					Schema: described(textsSchema, "The headlines, which Google picks from when it shows the ad."),
				},
				adfile.Field{
					Name:   "descriptions",
					Schema: described(textsSchema, "The descriptions, which Google picks from when it shows the ad."),
				},
				adfile.Field{
					Name:   "path1",
					Schema: described(stringSchema, "The first part of the text added to the URL the ad shows."),
				},
				adfile.Field{
					Name:   "path2",
					Schema: described(stringSchema, "The second part of the text added to the URL the ad shows, which needs path1."),
				},
			),
		},
	}
)

var (
	stringSchema  = adfile.Schema{Type: adfile.TypeString}
	boolSchema    = adfile.Schema{Type: adfile.TypeBool}
	intSchema     = adfile.Schema{Type: adfile.TypeInt}
	decimalSchema = adfile.Schema{Type: adfile.TypeDecimal}
	stringsSchema = adfile.Schema{
		Type: adfile.TypeList,
		Elem: &stringSchema,
	}
)

// none is the default of a list: an object that writes none has none.
var none = []any{}

var locationsSchema = adfile.Schema{
	Type: adfile.TypeList,
	Elem: &adfile.Schema{
		Type: adfile.TypeObject,
		Fields: []adfile.Field{
			{
				Name:     "id",
				Required: true,
				Schema:   described(intSchema, "The geo target constant's id."),
			},
			{
				Name:     "name",
				Computed: true,
				Schema:   described(stringSchema, "The location's canonical name, for the reader."),
			},
		},
	},
}

var keywordsSchema = adfile.Schema{
	Type: adfile.TypeList,
	Elem: &adfile.Schema{
		Type: adfile.TypeObject,
		Fields: []adfile.Field{
			{
				Name:     "text",
				Required: true,
				Schema:   described(stringSchema, "The keyword's text: at most 80 characters and 10 words."),
			},
			{
				Name:     "match",
				Required: true,
				Schema:   matchSchema,
			},
			{
				Name:   "paused",
				Schema: described(boolSchema, "Whether the keyword is paused."),
			},
		},
	},
}

// The sections of what campaigns share, and what one of each is called.
const (
	sectionBudgets          = "budgets"
	kindBudget              = "budget"
	sectionNegativeKeywords = "negative_keywords"
	kindNegativeKeywordList = "negative_keyword_list"
)

// ownBudget returns the amount and period of a budget that is a
// campaign's own, as 100/day, and nothing of one it shares.
func ownBudget(v any) string {
	obj, _ := v.(map[string]any)
	amount, _ := obj["amount"].(string)
	return amount
}

// namesShared reports whether a value of a campaign names what campaigns
// share: a budget that is one, or a list of keywords that has such a
// list among its own.
func namesShared(v any) bool {
	switch v := v.(type) {
	case map[string]any:
		_, shared := v["shared"]
		return shared
	case []any:
		return slices.ContainsFunc(v, namesShared)
	}
	return false
}

// budgetSchema is a campaign's budget: its own, an amount, or one it
// shares with other campaigns, by its name under budgets.
var budgetSchema = adfile.Schema{
	Type: adfile.TypeEnum,
	Description: "The campaign's budget: its own, as 100/day, which is" +
		" short for {amount: 100/day}, or one it shares with other" +
		" campaigns, as {shared: search-us}.",
	Variants: []adfile.Schema{
		{
			Type:  adfile.TypeObject,
			Short: "amount",
			Fields: []adfile.Field{
				{
					Name:     "amount",
					Required: true,
					Budget:   true,
					Schema:   described(stringSchema, "The average daily amount in the account's currency, and its period: 100/day."),
				},
			},
		},
		{
			Type: adfile.TypeObject,
			Fields: []adfile.Field{
				{
					Name:     "shared",
					Required: true,
					Schema: adfile.Schema{
						Type:        adfile.TypeRef,
						Ref:         sectionBudgets,
						Description: "The name, under budgets, of a budget of the same account.",
					},
				},
			},
		},
	},
}

// campaignNegativesSchema is what a campaign's ads are not shown for:
// keywords of its own, and lists of them it shares with other campaigns,
// each by its name under negative_keywords.
var campaignNegativesSchema = adfile.Schema{
	Type: adfile.TypeList,
	Description: "Keywords the campaign's ads are not shown for: its own," +
		" as {text: free, match: broad}, and lists it shares with other" +
		" campaigns, as {shared: competitors}.",
	Elem: &adfile.Schema{
		Type: adfile.TypeEnum,
		Variants: []adfile.Schema{
			*keywordsSchema.Elem,
			{
				Type: adfile.TypeObject,
				Fields: []adfile.Field{
					{
						Name:     "shared",
						Required: true,
						Schema: adfile.Schema{
							Type:        adfile.TypeRef,
							Ref:         sectionNegativeKeywords,
							Description: "The name, under negative_keywords, of a list of the same account.",
						},
					},
				},
			},
		},
	},
}

// sharedSchemas is what campaigns of an account share.
var sharedSchemas = []adfile.SharedSchema{
	{
		Section: sectionBudgets,
		Kind:    kindBudget,
		Schema: adfile.Schema{
			Type: adfile.TypeObject,
			Fields: []adfile.Field{
				{
					Name:      "account",
					Required:  true,
					Immutable: true,
					Schema:    described(stringSchema, "The name of the account the budget is in."),
				},
				{
					Name:     "name",
					Required: true,
					Schema:   described(stringSchema, "The budget's name in Google Ads, which a shared budget must have."),
				},
				{
					Name:     "amount",
					Required: true,
					Budget:   true,
					Schema:   described(stringSchema, "The average daily amount the campaigns spend together, in the account's currency, and its period: 200/day."),
				},
			},
		},
	},
	{
		Section: sectionNegativeKeywords,
		Kind:    kindNegativeKeywordList,
		Schema: adfile.Schema{
			Type: adfile.TypeObject,
			Fields: []adfile.Field{
				{
					Name:      "account",
					Required:  true,
					Immutable: true,
					Schema:    described(stringSchema, "The name of the account the list is in."),
				},
				{
					Name:     "name",
					Required: true,
					Schema:   described(stringSchema, "The list's name in Google Ads: 1 to 255 bytes, and no other list's."),
				},
				{
					Name: "keywords",
					Schema: adfile.Schema{
						Type:        adfile.TypeList,
						Description: "The keywords the campaigns' ads are not shown for.",
						Elem: &adfile.Schema{
							Type: adfile.TypeObject,
							Fields: []adfile.Field{
								{
									Name:     "text",
									Required: true,
									Schema:   described(stringSchema, "The keyword's text: at most 80 characters and 10 words."),
								},
								{
									Name:     "match",
									Required: true,
									Schema:   matchSchema,
								},
							},
						},
					},
				},
			},
		},
	},
}

// imagesSchema is the images shown beside the ads of a campaign or an ad
// group, each an asset of the configuration. The field is read-only: the
// API, asked to link an image, answers that the field type is not supported
// to be added directly through asset links, and its reference has the link
// as not mutable.
var imagesSchema = adfile.Schema{
	Type:        adfile.TypeList,
	Description: "Images shown beside an ad.",
	Elem: &adfile.Schema{
		Type: adfile.TypeAsset,
	},
}

var sitelinksSchema = adfile.Schema{
	Type:        adfile.TypeList,
	Description: "Links to other pages, shown under an ad.",
	Elem: &adfile.Schema{
		Type: adfile.TypeObject,
		Fields: []adfile.Field{
			{
				Name:     "text",
				Required: true,
				Schema:   described(stringSchema, "The link's text: 1 to 25 characters."),
			},
			{
				Name:   "url",
				Schema: described(stringSchema, "The page the link leads to."),
			},
			{
				Name:   "description1",
				Schema: described(stringSchema, "The first line under the link: 1 to 35 characters, and description2 is then written too."),
			},
			{
				Name:   "description2",
				Schema: described(stringSchema, "The second line under the link: 1 to 35 characters, and description1 is then written too."),
			},
			{
				Name:   "paused",
				Schema: described(boolSchema, "Whether the sitelink is paused."),
			},
		},
	},
}

// textsSchema is the headlines or the descriptions of a responsive search
// ad: each its text, or an object with the text to pin it.
var textsSchema = adfile.Schema{
	Type: adfile.TypeList,
	Elem: &adfile.Schema{
		Type:  adfile.TypeObject,
		Short: "text",
		Fields: []adfile.Field{
			{
				Name:     "text",
				Required: true,
				Schema:   described(stringSchema, "The text."),
			},
			{
				Name:   "pin",
				Schema: described(intSchema, "The position the text is always shown in: 1 to 3 for a headline, 1 or 2 for a description."),
			},
		},
	},
}

var calloutsSchema = adfile.Schema{
	Type:        adfile.TypeList,
	Description: "Short phrases shown under an ad.",
	Elem: &adfile.Schema{
		Type:  adfile.TypeObject,
		Short: "text",
		Fields: []adfile.Field{
			{
				Name:     "text",
				Required: true,
				Schema:   described(stringSchema, "The callout's text: 1 to 25 characters."),
			},
			{
				Name:   "paused",
				Schema: described(boolSchema, "Whether the callout is paused."),
			},
		},
	},
}

var snippetsSchema = adfile.Schema{
	Type:        adfile.TypeList,
	Description: "Structured snippets: a header and the values listed under it.",
	Elem: &adfile.Schema{
		Type: adfile.TypeObject,
		Fields: []adfile.Field{
			{
				Name:     "header",
				Required: true,
				Schema:   described(stringSchema, "One of the headers Google offers: Brands, Services, Types and so on."),
			},
			{
				Name:     "values",
				Required: true,
				Schema:   described(stringsSchema, "The values listed under the header: 3 to 10 of them, each 1 to 25 characters."),
			},
			{
				Name:   "paused",
				Schema: described(boolSchema, "Whether the snippet is paused."),
			},
		},
	},
}

var (
	trackingTemplateSchema = described(stringSchema, "The URL a click goes through for tracking, with {lpurl} for the landing page.")
	urlSuffixSchema        = described(stringSchema, "Parameters added to the landing page's URL: utm_source=google&utm_term={keyword}.")
)

var schema = adfile.PlatformSchema{
	Account: adfile.Schema{
		Type: adfile.TypeObject,
		Fields: []adfile.Field{
			{
				Name:     "customer_id",
				Required: true,
				Schema:   described(stringSchema, "The account's customer id, without hyphens."),
			},
			{
				Name:   "login_customer_id",
				Schema: described(stringSchema, "The manager account to reach the account through, without hyphens."),
			},
		},
	},
	Campaign: adfile.Schema{
		Type: adfile.TypeObject,
		Fields: []adfile.Field{
			{
				Name:      "account",
				Required:  true,
				Immutable: true,
				Schema:    described(stringSchema, "The name of the account the campaign is in."),
			},
			{
				Name:   "name",
				Schema: described(stringSchema, "The campaign's name in Google Ads."),
			},
			{
				Name:    "paused",
				Default: false,
				Schema:  described(boolSchema, "Whether the campaign is paused."),
			},
			{
				Name:      "type",
				Required:  true,
				Immutable: true,
				Schema:    channelSchema,
			},
			{
				Name:     "budget",
				Required: true,
				Budget:   true,
				Schema:   budgetSchema,
			},
			{
				Name:     "bidding",
				Required: true,
				Schema: adfile.Schema{
					Type:        adfile.TypeObject,
					Description: "How the campaign bids.",
					Fields: []adfile.Field{
						{
							Name:     "strategy",
							Required: true,
							Schema:   strategySchema,
						},
						{
							Name:   "target_cpa",
							Schema: described(decimalSchema, "The cost per conversion to aim for, in the account's currency."),
						},
						{
							Name:   "target_roas",
							Schema: described(decimalSchema, "The return on ad spend to aim for: 3.5 is 350%."),
						},
						{
							Name:   "max_cpc",
							Schema: described(decimalSchema, "The most a click may cost under maximize clicks, in the account's currency."),
						},
					},
				},
			},
			{
				Name:    "networks",
				Default: none,
				Schema: adfile.Schema{
					Type:        adfile.TypeList,
					Description: "Where the ads are served.",
					Elem:        &networkSchema,
				},
			},
			{
				Name:   "eu_political_ads",
				Schema: described(boolSchema, "Whether the campaign has political advertising in the EU, which Google asks of every new campaign."),
			},
			{
				Name:    "negative_keywords",
				Default: none,
				Schema:  campaignNegativesSchema,
			},
			{
				Name:    "sitelinks",
				Default: none,
				Schema:  sitelinksSchema,
			},
			{
				Name:    "callouts",
				Default: none,
				Schema:  calloutsSchema,
			},
			{
				Name:    "snippets",
				Default: none,
				Schema:  snippetsSchema,
			},
			{
				Name:     "images",
				ReadOnly: true,
				Schema:   imagesSchema,
			},
			{
				Name:    "tracking_template",
				Default: "",
				Schema:  trackingTemplateSchema,
			},
			{
				Name:    "url_suffix",
				Default: "",
				Schema:  urlSuffixSchema,
			},
			{
				Name:    "locations",
				Default: none,
				Schema:  described(locationsSchema, "Locations to target that are not whole countries; those are the campaign's geo."),
			},
			{
				Name:    "excluded_locations",
				Default: none,
				Schema:  described(locationsSchema, "Locations the campaign's ads are not shown in."),
			},
		},
	},
	Group: adfile.Schema{
		Type: adfile.TypeObject,
		Fields: []adfile.Field{
			{
				Name:   "name",
				Schema: described(stringSchema, "The ad group's name in Google Ads."),
			},
			{
				Name:    "paused",
				Default: false,
				Schema:  described(boolSchema, "Whether the ad group is paused."),
			},
			{
				Name:   "cpc",
				Schema: described(decimalSchema, "The maximum cost per click, in the account's currency."),
			},
			{
				Name:    "keywords",
				Default: none,
				Schema:  described(keywordsSchema, "Keywords the ad group's ads are shown for."),
			},
			{
				Name:    "negative_keywords",
				Default: none,
				Schema:  described(keywordsSchema, "Keywords the ad group's ads are not shown for."),
			},
			{
				Name:    "sitelinks",
				Default: none,
				Schema:  sitelinksSchema,
			},
			{
				Name:    "callouts",
				Default: none,
				Schema:  calloutsSchema,
			},
			{
				Name:    "snippets",
				Default: none,
				Schema:  snippetsSchema,
			},
			{
				Name:     "images",
				ReadOnly: true,
				Schema:   imagesSchema,
			},
			{
				Name:    "tracking_template",
				Default: "",
				Schema:  trackingTemplateSchema,
			},
			{
				Name:    "url_suffix",
				Default: "",
				Schema:  urlSuffixSchema,
			},
		},
	},
	Ad:     adSchema,
	Shared: sharedSchemas,
}

// described returns s with a description.
func described(s adfile.Schema, description string) adfile.Schema {
	s.Description = description
	return s
}
