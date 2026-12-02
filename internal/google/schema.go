package google

import "adfile.dev/adfile"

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
					Type:  adfile.TypeString,
					Value: kind,
				},
			},
			{
				Name:   "paused",
				Schema: boolSchema,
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
					Schema: textsSchema,
				},
				adfile.Field{
					Name:   "descriptions",
					Schema: textsSchema,
				},
				adfile.Field{
					Name:   "path1",
					Schema: stringSchema,
				},
				adfile.Field{
					Name:   "path2",
					Schema: stringSchema,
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
				Schema:   stringSchema,
			},
			{
				Name:     "match",
				Required: true,
				Schema:   matchSchema,
			},
			{
				Name:   "paused",
				Schema: boolSchema,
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
				Schema:   stringSchema,
			},
			{
				Name:   "url",
				Schema: stringSchema,
			},
			{
				Name:   "description1",
				Schema: stringSchema,
			},
			{
				Name:   "description2",
				Schema: stringSchema,
			},
			{
				Name:   "paused",
				Schema: boolSchema,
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
				Schema:   stringSchema,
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
				Schema:   stringSchema,
			},
			{
				Name:   "paused",
				Schema: boolSchema,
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
				Schema:   stringsSchema,
			},
			{
				Name:   "paused",
				Schema: boolSchema,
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
				Name:   "paused",
				Schema: boolSchema,
			},
			{
				Name:      "type",
				Required:  true,
				Immutable: true,
				Schema:    channelSchema,
			},
			{
				Name:   "budget",
				Schema: described(stringSchema, "The budget as an amount in the account's currency and its period: 100/day."),
			},
			{
				Name: "bidding",
				Schema: adfile.Schema{
					Type: adfile.TypeObject,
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
				Name: "networks",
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
				Name:   "negative_keywords",
				Schema: keywordsSchema,
			},
			{
				Name:   "sitelinks",
				Schema: sitelinksSchema,
			},
			{
				Name:   "callouts",
				Schema: calloutsSchema,
			},
			{
				Name:   "snippets",
				Schema: snippetsSchema,
			},
			{
				Name:     "images",
				ReadOnly: true,
				Schema:   imagesSchema,
			},
			{
				Name:   "tracking_template",
				Schema: trackingTemplateSchema,
			},
			{
				Name:   "url_suffix",
				Schema: urlSuffixSchema,
			},
			{
				Name:   "locations",
				Schema: described(locationsSchema, "Locations to target that are not whole countries; those are the campaign's geo."),
			},
			{
				Name:   "excluded_locations",
				Schema: locationsSchema,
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
				Name:   "paused",
				Schema: boolSchema,
			},
			{
				Name:   "cpc",
				Schema: described(decimalSchema, "The maximum cost per click, in the account's currency."),
			},
			{
				Name:   "keywords",
				Schema: keywordsSchema,
			},
			{
				Name:   "negative_keywords",
				Schema: keywordsSchema,
			},
			{
				Name:   "sitelinks",
				Schema: sitelinksSchema,
			},
			{
				Name:   "callouts",
				Schema: calloutsSchema,
			},
			{
				Name:   "snippets",
				Schema: snippetsSchema,
			},
			{
				Name:     "images",
				ReadOnly: true,
				Schema:   imagesSchema,
			},
			{
				Name:   "tracking_template",
				Schema: trackingTemplateSchema,
			},
			{
				Name:   "url_suffix",
				Schema: urlSuffixSchema,
			},
		},
	},
	Ad: adSchema,
}

// described returns s with a description.
func described(s adfile.Schema, description string) adfile.Schema {
	s.Description = description
	return s
}
