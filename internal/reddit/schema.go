package reddit

import (
	"strings"

	"adfile.dev/adfile"
)

// Name is the platform's name: the key of its blocks.
const Name = "reddit"

// Enumerated values are the API's own, in lowercase: an objective is
// "conversions" for CONVERSIONS. The schema lists them as the API's
// specification of [version] does, every one of them, so that whatever an
// account has is read; they are read from the specification again when the
// version changes.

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

// enums is a list of values that are each one of the API's.
func enums(description string, values ...string) adfile.Schema {
	return adfile.Schema{
		Type:        adfile.TypeList,
		Description: description,
		Elem:        new(enum("", values...)),
	}
}

// adOf is an ad whose post is of a type: what its type says it is, the
// fields a post of the type has, and around them what every ad has.
func adOf(kind, description string, fields ...adfile.Field) adfile.Schema {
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
					Description: "The type of post the ad shows.",
					Value:       kind,
				},
			},
			{
				Name:   "name",
				Schema: stringSchema("The ad's name in Reddit Ads."),
			},
			{
				Name:    "paused",
				Default: false,
				Schema:  boolSchema,
			},
			{
				Name:     "headline",
				Required: true,
				Schema:   stringSchema("The post's headline."),
			},
		},
	}
	s.Fields = append(s.Fields, fields...)
	s.Fields = append(s.Fields,
		adfile.Field{
			Name: "allow_comments",
			Schema: adfile.Schema{
				Type:        adfile.TypeBool,
				Description: "Whether people may comment on the post.",
			},
		},
		adfile.Field{
			Name: "url_parameters",
			Schema: stringSchema(
				"Parameters added to the URL of a click, as a query: where" +
					" the utm parameters go.",
			),
		},
	)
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

// none is the default of a list: an object that writes none has none.
var none = []any{}

var (
	boolSchema = adfile.Schema{
		Type:        adfile.TypeBool,
		Description: "Whether it is paused.",
	}

	// objectiveSchema is a campaign's objective.
	objectiveSchema = enum(
		"What the campaign is for.",
		"APP_INSTALLS", "BRAND_AWARENESS", "CATALOG_SALES", "CLICKS",
		"CONVERSIONS", "IMPRESSIONS", "LEAD_GENERATION", "SALES",
		"VIDEO_VIEWABLE_IMPRESSIONS",
	)

	// budgetSchema is a goal: its value and its type.
	budgetSchema = adfile.Schema{
		Type: adfile.TypeString,
		Description: "The budget, in the account's currency: 40/day, or" +
			" 500/lifetime.",
	}

	// bidSchema is how an ad group bids.
	bidSchema = adfile.Schema{
		Type:        adfile.TypeObject,
		Description: "How the ad group bids.",
		Fields: []adfile.Field{
			{
				Name: "strategy",
				Schema: enum(
					"The bid strategy.",
					"BIDLESS", "MANUAL_BIDDING", "MAXIMIZE_VOLUME",
					"TARGET_CPX",
				),
			},
			{
				Name: "type",
				Schema: enum(
					"What a bid pays for.",
					"CPC", "CPM", "CPV", "CPV6", "CPV15",
				),
			},
			{
				Name: "amount",
				Schema: adfile.Schema{
					Type:        adfile.TypeDecimal,
					Description: "The bid, in the account's currency.",
				},
			},
		},
	}

	// languagesSchema is the languages of the API's targeting.
	languagesSchema = adfile.Schema{
		Type: adfile.TypeList,
		Description: "Languages to target, where the ad groups of a" +
			" campaign differ in them; else they are the campaign's.",
		Elem: new(enum(
			"A language code.",
			"AR", "CS", "DA", "DE", "EL", "EN", "ES", "FI", "FR", "HU",
			"IT", "JA", "KO", "NL", "NO", "PL", "PT", "RO", "SV", "VI",
			"ZH",
		)),
	}

	// devicesSchema is the kinds of device an ad group targets. A kind is
	// its type, unless it says more.
	devicesSchema = adfile.Schema{
		Type:        adfile.TypeList,
		Description: "Kinds of device to target.",
		Elem: &adfile.Schema{
			Type:  adfile.TypeObject,
			Short: "type",
			Fields: []adfile.Field{
				{
					Name:     "type",
					Required: true,
					Schema: enum(
						"The type of device.",
						"DESKTOP", "MOBILE",
					),
				},
				{
					Name: "os",
					Schema: enum(
						"The operating system.",
						"ANDROID", "IOS",
					),
				},
				{
					Name:   "min_version",
					Schema: stringSchema("The lowest major version of the system."),
				},
				{
					Name:   "max_version",
					Schema: stringSchema("The highest major version of the system."),
				},
			},
		},
	}

	// carriersSchema is the mobile carriers of the API's targeting.
	carriersSchema = enums(
		"Mobile carriers to target.",
		"ATT_WIRELESS_US", "SPRINT_US", "TMOBILE_US", "VERIZON_US", "EE_UK",
		"VODAFONE_UK", "O2_UK", "THREE_UK", "SKY_MOBILE_UK", "BT_MOBILE_UK",
		"TALKTALK_UK", "VIRGIN_MEDIA_UK", "ROGERS_WIRELESS_CA",
		"BELL_MOBILITY_CA", "VIRGIN_MOBILE_CA", "BELL_MTS_CA",
		"TELUS_MOBILITY_CA", "SHAW_MOBILE_CA", "HI3G_ACCESS_AB_SE",
		"BOUYGUES_TELECOM", "FREE_MOBILE_SAS", "TELE2_SWEDEN", "SWISSCOM",
		"SOUTHERN_PHONE_COMPANY", "EXETEL", "TDC_DANMARK",
		"ODIDO_NETHERLANDS", "TELENOR_SVERIGE", "ICE_NORWAY", "OPTUS",
		"HI3G_ACCESS_AB_DK", "BELONG", "ORANGE_BELGIUM", "O2_DEUTSCHLAND",
		"BREDBAND2_AB", "SFR", "TELIA_NORGE_AS", "TELIA_FINLAND", "ELISA",
		"VODAFONE_AUSTRALIA", "ELISA_MOBILE", "TELENOR_AS", "PROXIMUS",
		"DNA_OYJ", "TELENOR_SVERIGE_AB", "EWETEL", "SPINTEL",
		"AUSSIE_BROADBAND", "ZIGGO", "VODAFONE_GERMANY", "IINET_LIMITED",
		"WILHELMTEL", "SUPERLOOP", "TELIA_SE", "TELSTRA_INTERNET", "ORANGE",
		"TELIA_DK", "TMOBILE_NETHERLANDS", "WIRELINE", "TPG_INTERNET",
		"SALT_MOBILE", "VOO", "TELIA_NORGE", "TELENOR_NORGE", "TELIA_MOBILE",
		"TELENET", "DEUTSCHE_TELEKOM_AG", "SUNRISE", "KPN", "BOOST_MOBILE",
		"COMCAST", "US_CELLULAR",
	)

	// callToActionSchema is the button of a post. Its values are texts,
	// and are kept as the API has them.
	callToActionSchema = func() adfile.Schema {
		s := adfile.Schema{
			Type:        adfile.TypeEnum,
			Description: "The text of the post's button.",
		}
		for _, v := range []string{
			"Apply Now", "Contact Us", "Download", "Get a Quote",
			"Get Showtimes", "Install", "Learn More", "Order Now",
			"Play Now", "Pre-order Now", "See Menu", "Shop Now", "Sign Up",
			"View More", "Watch Now", "Book Now", "Buy Tickets",
			"Get Directions", "Listen Now", "Read More", "Subscribe",
			"Visit Store", "Donate Now", "Remind Me",
		} {
			s.Variants = append(s.Variants, adfile.Schema{
				Type:  adfile.TypeString,
				Value: v,
			})
		}
		return s
	}()

	// adSchema is an ad as the kind of post it shows.
	adSchema = adfile.Schema{
		Type:        adfile.TypeEnum,
		Description: "An ad, and the post it shows.",
		Tag:         "type",
		Variants: []adfile.Schema{
			adOf("text", "An ad that shows a text post.",
				adfile.Field{
					Name:   "body",
					Schema: stringSchema("The post's text."),
				},
			),
			adOf("image", "An ad that shows an image post.",
				adfile.Field{
					Name:     "creative",
					Required: true,
					Schema: adfile.Schema{
						Type:        adfile.TypeAsset,
						Description: "The image.",
					},
				},
				adfile.Field{
					Name:   "call_to_action",
					Schema: callToActionSchema,
				},
				adfile.Field{
					Name: "display_url",
					Schema: stringSchema(
						"Shown in place of the URL, on the same domain.",
					),
				},
			),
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
					Schema:   stringSchema("The ad account's id: a2_..."),
				},
				{
					Name: "profile_id",
					Schema: stringSchema(
						"The profile that posts are made as: t2_... Without" +
							" it they are made as the account's profile, where" +
							" it has one.",
					),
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
					Schema: stringSchema("The campaign's name in Reddit Ads."),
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
					Schema:    objectiveSchema,
				},
				{
					Name:   "budget",
					Budget: true,
					Schema: budgetSchema,
				},
				{
					Name: "spend_cap",
					Schema: adfile.Schema{
						Type:        adfile.TypeDecimal,
						Description: "The most the campaign spends in its life.",
					},
				},
			},
		},
		Group: adfile.Schema{
			Type: adfile.TypeObject,
			Fields: []adfile.Field{
				{
					Name:   "name",
					Schema: stringSchema("The ad group's name in Reddit Ads."),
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
					Name:   "bid",
					Schema: bidSchema,
				},
				{
					Name: "optimization_goal",
					Schema: stringSchema(
						"What delivery is optimized for, as the API names" +
							" it, in lowercase.",
					),
				},
				{
					Name: "conversion_pixel_id",
					Schema: stringSchema(
						"The pixel that measures the ad group, where it has" +
							" one.",
					),
				},
				{
					Name:    "subreddits",
					Default: none,
					Schema:  stringsSchema("Communities to target."),
				},
				{
					Name:    "interests",
					Default: none,
					Schema:  stringsSchema("Interests to target."),
				},
				{
					Name:    "keywords",
					Default: none,
					Schema:  stringsSchema("Keywords to target."),
				},
				{
					Name:    "excluded_subreddits",
					Default: none,
					Schema:  stringsSchema("Communities not to show in."),
				},
				{
					Name:    "excluded_keywords",
					Default: none,
					Schema:  stringsSchema("Keywords not to show for."),
				},
				{
					Name:    "audiences",
					Default: none,
					Schema:  stringsSchema("Custom audiences to target, by their ids."),
				},
				{
					Name:    "excluded_interests",
					Default: none,
					Schema:  stringsSchema("Interests not to show for."),
				},
				{
					Name:    "excluded_audiences",
					Default: none,
					Schema:  stringsSchema("Custom audiences not to show to, by their ids."),
				},
				{
					Name:    "excluded_geolocations",
					Default: none,
					Schema: stringsSchema(
						"Places not to show in, as the API names them.",
					),
				},
				{
					Name:    "devices",
					Default: none,
					Schema:  devicesSchema,
				},
				{
					Name:    "platforms",
					Default: []any{"all"},
					Schema: enums(
						"Where Reddit is used: its apps and sites.",
						"ALL", "DESKTOP", "DESKTOP_LEGACY", "MOBILE_NATIVE",
						"MOBILE_WEB", "MOBILE_WEB_3X", "SHREDTOP",
					),
				},
				{
					Name:    "placements",
					Default: []any{"comments_page", "feed"},
					Schema: enums(
						"Where on a page an ad is shown.",
						"FEED", "COMMENTS_PAGE",
					),
				},
				{
					Name:    "view_modes",
					Default: []any{"all"},
					Schema: enums(
						"The views of a feed to show in.",
						"ALL", "CARD", "CLASSIC", "COMPACT", "IMMERSIVE",
					),
				},
				{
					Name:    "carriers",
					Default: none,
					Schema:  carriersSchema,
				},
				{
					Name: "gender",
					Schema: enum(
						"The gender to target.",
						"FEMALE", "MALE",
					),
				},
				{
					Name: "expand_targeting",
					Schema: adfile.Schema{
						Type: adfile.TypeBool,
						Description: "Whether Reddit may show the ads to" +
							" people beyond the targeting.",
					},
				},
				{
					Name: "start_time",
					Schema: stringSchema(
						"When the ad group starts to run, as the API has it.",
					),
				},
				{
					Name: "end_time",
					Schema: stringSchema(
						"When the ad group stops, as the API has it.",
					),
				},
				{
					Name: "geolocations",
					Schema: stringsSchema(
						"Places to target, as the API names them, where" +
							" they are not countries or the ad groups of a" +
							" campaign differ in them; else they are the" +
							" campaign's geo.",
					),
				},
				{
					Name:   "languages",
					Schema: languagesSchema,
				},
			},
		},
		Ad: adSchema,
	}
}

// lower is an enumerated value of the API as the configuration writes it.
func lower(s string) string {
	return strings.ToLower(s)
}
