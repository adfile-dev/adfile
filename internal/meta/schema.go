// Package meta is the platform of Meta's ads, which are shown on Facebook,
// Instagram, Messenger and the Audience Network: it speaks the Marketing
// API as its reference describes it,
// https://developers.facebook.com/docs/marketing-api/reference.
package meta

import "adfile.dev/adfile"

// Name is the platform's name: the key of its blocks.
const Name = "meta"

// Enumerated values are the API's own, as it writes them. The schema lists
// them as the reference of [version] does, every one of them, so that
// whatever an account has is read; they are read from the reference again
// when the version changes. A value the reference lists in part, as the
// kind of a button, is a text, and Meta says which it takes.

// enum is a value that is one of the API's.
func enum(description string, values ...string) adfile.Schema {
	s := adfile.Schema{
		Type:        adfile.TypeEnum,
		Description: description,
	}
	for _, v := range values {
		s.Variants = append(s.Variants, adfile.Schema{
			Type:  adfile.TypeString,
			Value: v,
		})
	}
	return s
}

// stringSchema is a text.
func stringSchema(description string) adfile.Schema {
	return adfile.Schema{
		Type:        adfile.TypeString,
		Description: description,
	}
}

// stringsSchema is a list of texts.
func stringsSchema(description string) adfile.Schema {
	return adfile.Schema{
		Type:        adfile.TypeList,
		Description: description,
		Elem: &adfile.Schema{
			Type: adfile.TypeString,
		},
	}
}

// intSchema is a whole number.
func intSchema(description string) adfile.Schema {
	return adfile.Schema{
		Type:        adfile.TypeInt,
		Description: description,
	}
}

// none is the default of a list: an object that writes none has none.
var none = []any{}

var (
	boolSchema = adfile.Schema{
		Type:        adfile.TypeBool,
		Description: "Whether it is paused.",
	}

	budgetSchema = stringSchema(
		"The most that is spent, in the account's currency: 50/day, or" +
			" 500/lifetime. It is the campaign's, shared by its ad sets," +
			" or each ad set's, and not both.",
	)

	bidStrategySchema = enum(
		"How bids are set: the lowest cost, the lowest cost with a bid"+
			" cap, a cost cap, or the lowest cost with a least return on"+
			" ad spend. It is of whichever has the budget.",
		"LOWEST_COST_WITHOUT_CAP", "LOWEST_COST_WITH_BID_CAP", "COST_CAP",
		"LOWEST_COST_WITH_MIN_ROAS",
	)

	// adSchema is an ad: the kind of creative its type says.
	adSchema = adfile.Schema{
		Type:        adfile.TypeEnum,
		Description: "An ad.",
		Tag:         "type",
		Variants: []adfile.Schema{
			{
				Type:        adfile.TypeObject,
				Description: "An ad that shows a link with one image.",
				Fields: []adfile.Field{
					{
						Name:      "type",
						Required:  true,
						Immutable: true,
						Schema: adfile.Schema{
							Type: adfile.TypeString,
							Description: "The ad's type: the part of its" +
								" creative's object_story_spec it is" +
								" made of.",
							Value: "link_data",
						},
					},
					{
						Name:   "name",
						Schema: stringSchema("The ad's name in Ads Manager, which is not shown."),
					},
					{
						Name:    "paused",
						Default: false,
						Schema:  boolSchema,
					},
					{
						Name:      "page_id",
						Required:  true,
						Immutable: true,
						Schema:    stringSchema("The Facebook Page the ad is published as, by its id."),
					},
					{
						Name:      "instagram_user_id",
						Immutable: true,
						Schema:    stringSchema("The Instagram account the ad is published as there, by its id."),
					},
					{
						Name:   "message",
						Schema: stringSchema("The ad's text, above the image: 90 characters are recommended."),
					},
					{
						Name:   "headline",
						Schema: stringSchema("The link's name, under the image: 25 characters are recommended."),
					},
					{
						Name:   "description",
						Schema: stringSchema("The link's description, under its name."),
					},
					{
						Name: "image",
						Schema: adfile.Schema{
							Type:        adfile.TypeAsset,
							Description: "The image.",
						},
					},
					{
						Name: "call_to_action",
						Schema: stringSchema(
							"The kind of the ad's button, as LEARN_MORE," +
								" SIGN_UP or SHOP_NOW: one of the API's" +
								" call_to_action_type.",
						),
					},
					{
						Name: "url_tags",
						Schema: stringSchema(
							"Parameters added to the URL of a click, as a" +
								" query: where the utm parameters go.",
						),
					},
				},
			},
		},
	}
)

// Schema implements [adfile.Platform].
func (p *Platform) Schema() adfile.PlatformSchema {
	return adfile.PlatformSchema{
		Account: adfile.Schema{
			Type: adfile.TypeObject,
			Fields: []adfile.Field{
				{
					Name:     "ad_account_id",
					Required: true,
					Schema:   stringSchema("The ad account's id: act_..."),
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
					Schema:    stringSchema("The account the campaign is in."),
				},
				{
					Name:   "name",
					Schema: stringSchema("The campaign's name in Ads Manager."),
				},
				{
					Name:    "paused",
					Default: false,
					Schema:  boolSchema,
				},
				{
					Name:      "objective",
					Required:  true,
					Immutable: true,
					Schema: enum(
						"What the campaign is for. The OUTCOME_ ones are"+
							" the current; the rest are deprecated.",
						"APP_INSTALLS", "BRAND_AWARENESS", "CONVERSIONS",
						"EVENT_RESPONSES", "LEAD_GENERATION", "LINK_CLICKS",
						"LOCAL_AWARENESS", "MESSAGES", "OFFER_CLAIMS",
						"OUTCOME_APP_PROMOTION", "OUTCOME_AWARENESS",
						"OUTCOME_ENGAGEMENT", "OUTCOME_LEADS",
						"OUTCOME_SALES", "OUTCOME_TRAFFIC", "PAGE_LIKES",
						"POST_ENGAGEMENT", "PRODUCT_CATALOG_SALES", "REACH",
						"STORE_VISITS", "VIDEO_VIEWS",
					),
				},
				{
					Name:      "buying_type",
					Default:   "AUCTION",
					Immutable: true,
					Schema: enum(
						"How the campaign buys: at auction, or reserved."+
							" Every ad set of it buys the same way.",
						"AUCTION", "RESERVED",
					),
				},
				{
					Name:    "special_ad_categories",
					Default: none,
					Schema: adfile.Schema{
						Type: adfile.TypeList,
						Description: "The special categories the campaign's" +
							" ads are of, which Meta restricts.",
						Elem: new(enum("",
							"NONE", "EMPLOYMENT", "HOUSING", "CREDIT",
							"ISSUES_ELECTIONS_POLITICS",
							"ONLINE_GAMBLING_AND_GAMING",
							"FINANCIAL_PRODUCTS_SERVICES",
						)),
					},
				},
				{
					Name:   "budget",
					Budget: true,
					Schema: budgetSchema,
				},
				{
					Name:   "bid_strategy",
					Schema: bidStrategySchema,
				},
				{
					Name: "spend_cap",
					Schema: stringSchema(
						"The most the campaign spends in all, in the" +
							" account's currency: 100 US dollars at least.",
					),
				},
			},
		},
		Group: adfile.Schema{
			Type: adfile.TypeObject,
			Fields: []adfile.Field{
				{
					Name:   "name",
					Schema: stringSchema("The ad set's name in Ads Manager: 400 characters at most."),
				},
				{
					Name:    "paused",
					Default: false,
					Schema:  boolSchema,
				},
				{
					Name:   "budget",
					Budget: true,
					Schema: budgetSchema,
				},
				{
					Name:   "bid_strategy",
					Schema: bidStrategySchema,
				},
				{
					Name: "bid_amount",
					Schema: stringSchema(
						"The bid cap or the cost to aim at, in the" +
							" account's currency, with a bid strategy that" +
							" takes one.",
					),
				},
				{
					Name:     "billing_event",
					Required: true,
					Schema: enum(
						"What is paid for.",
						"APP_INSTALLS", "CLICKS", "IMPRESSIONS",
						"LINK_CLICKS", "NONE", "OFFER_CLAIMS", "PAGE_LIKES",
						"POST_ENGAGEMENT", "THRUPLAY", "PURCHASE",
						"LISTING_INTERACTION",
					),
				},
				{
					Name:     "optimization_goal",
					Required: true,
					Schema: enum(
						"What the ad set's delivery is optimized for.",
						"NONE", "APP_INSTALLS", "AD_RECALL_LIFT",
						"ENGAGED_USERS", "EVENT_RESPONSES", "IMPRESSIONS",
						"LEAD_GENERATION", "QUALITY_LEAD", "LINK_CLICKS",
						"OFFSITE_CONVERSIONS", "PAGE_LIKES",
						"POST_ENGAGEMENT", "QUALITY_CALL", "REACH",
						"LANDING_PAGE_VIEWS", "VISIT_INSTAGRAM_PROFILE",
						"ENGAGED_PAGE_VIEWS", "VALUE", "THRUPLAY",
						"DERIVED_EVENTS",
						"APP_INSTALLS_AND_OFFSITE_CONVERSIONS",
						"CONVERSATIONS", "IN_APP_VALUE",
						"MESSAGING_PURCHASE_CONVERSION",
						"MESSAGING_DEEP_CONVERSATION_AND_FOLLOW",
						"SUBSCRIBERS", "REMINDERS_SET",
						"MEANINGFUL_CALL_ATTEMPT", "PROFILE_VISIT",
						"PROFILE_AND_PAGE_ENGAGEMENT",
						"ADVERTISER_SILOED_VALUE", "AUTOMATIC_OBJECTIVE",
						"MESSAGING_APPOINTMENT_CONVERSION",
					),
				},
				{
					Name: "destination_type",
					Schema: stringSchema(
						"Where the ads lead, as WEBSITE, APP, MESSENGER" +
							" or INSTAGRAM_DIRECT.",
					),
				},
				{
					Name: "start_time",
					Schema: stringSchema(
						"When the ad set starts to run: 2027-01-01T00:00:00Z.",
					),
				},
				{
					Name: "end_time",
					Schema: stringSchema(
						"When the ad set stops, which one with a budget" +
							" of a lifetime has to say.",
					),
				},
				{
					Name:    "countries",
					Default: none,
					Schema: stringsSchema(
						"Countries to target, by their two letters, where" +
							" the ad sets of a campaign differ; what" +
							" they share is the campaign's geo.",
					),
				},
				{
					Name:    "excluded_countries",
					Default: none,
					Schema:  stringsSchema("Countries not to show in, by their two letters."),
				},
				{
					Name:    "locales",
					Default: none,
					Schema: adfile.Schema{
						Type: adfile.TypeList,
						Description: "Languages to target, each a locale" +
							" by its number in Meta's targeting search:" +
							" 6 is English (US). 50 at most.",
						Elem: &adfile.Schema{
							Type: adfile.TypeInt,
						},
					},
				},
				{
					Name:    "age_min",
					Default: int64(18),
					Schema:  intSchema("The least age to target: 13 at least."),
				},
				{
					Name:    "age_max",
					Default: int64(65),
					Schema: intSchema(
						"The most age to target: 65 at most, which is" +
							" that and over.",
					),
				},
				{
					Name:    "genders",
					Default: none,
					Schema: adfile.Schema{
						Type:        adfile.TypeList,
						Description: "Genders to target; all without it.",
						Elem:        new(enum("", "male", "female")),
					},
				},
				{
					Name:    "publisher_platforms",
					Default: none,
					Schema: stringsSchema(
						"Where the ads are shown: facebook, instagram," +
							" threads, messenger, audience_network; all" +
							" without it.",
					),
				},
				{
					Name:    "facebook_positions",
					Default: none,
					Schema: stringsSchema(
						"Where on Facebook, as feed, story, marketplace," +
							" facebook_reels; all without it.",
					),
				},
				{
					Name:    "instagram_positions",
					Default: none,
					Schema: stringsSchema(
						"Where on Instagram, as stream, story, explore," +
							" reels; all without it.",
					),
				},
				{
					Name:    "audience_network_positions",
					Default: none,
					Schema: stringsSchema(
						"Where on the Audience Network: classic," +
							" rewarded_video; all without it.",
					),
				},
				{
					Name:    "messenger_positions",
					Default: none,
					Schema: stringsSchema(
						"Where on Messenger: sponsored_messages, story.",
					),
				},
				{
					Name:    "device_platforms",
					Default: none,
					Schema: stringsSchema(
						"Devices to show on: mobile, desktop; all without" +
							" it.",
					),
				},
				{
					Name:    "custom_audiences",
					Default: none,
					Schema:  stringsSchema("Custom audiences to target, by their ids: 500 at most."),
				},
				{
					Name:    "excluded_custom_audiences",
					Default: none,
					Schema:  stringsSchema("Custom audiences not to show to, by their ids: 500 at most."),
				},
				{
					Name: "advantage_audience",
					Schema: adfile.Schema{
						Type: adfile.TypeBool,
						Description: "Whether Meta may show the ads beyond" +
							" the audience that is targeted (Advantage+" +
							" audience). With it the most age is 65.",
					},
				},
			},
		},
		Ad: adSchema,
	}
}
