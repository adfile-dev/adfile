// Package openai is the platform of OpenAI's ads, which are shown in
// ChatGPT: it speaks the Advertiser API as its OpenAPI specification
// describes it, https://developers.openai.com/ads/openapi.json.
package openai

import "adfile.dev/adfile"

// Name is the platform's name: the key of its blocks.
const Name = "openai"

// Enumerated values are the API's own, as it writes them. The schema lists
// them as the API's specification of [version] does, every one of them, so
// that whatever an account has is read; they are read from the
// specification again when the version changes.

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

// none is the default of a list: an object that writes none has none.
var none = []any{}

var (
	boolSchema = adfile.Schema{
		Type:        adfile.TypeBool,
		Description: "Whether it is paused.",
	}

	// bidSchema is how an ad group bids.
	bidSchema = adfile.Schema{
		Type:        adfile.TypeObject,
		Description: "How the ad group bids.",
		Fields: []adfile.Field{
			{
				Name: "event",
				Schema: enum(
					"What is paid for: an impression, in a campaign whose"+
						" objective is impressions, or a click, in any"+
						" other.",
					"impression", "click",
				),
			},
			{
				Name: "strategy",
				Schema: enum(
					"How the bid is set: to a target, which the amount"+
						" is, of a click's cost (target_cpc, where the"+
						" campaign's objective is clicks) or a"+
						" conversion's (target_cpa, where it is"+
						" conversions); by OpenAI, with no amount"+
						" (maximize_clicks, maximize_conversions); or"+
						" fixed, at the amount (fixed_bid), which is the"+
						" one way an impression is bid for. OpenAI"+
						" deprecates the fixed bid of a click on January"+
						" 1, 2027, and may make a target of one before:"+
						" write a target. automated_bid is read and not"+
						" written.",
					"fixed_bid", "automated_bid", "maximize_clicks",
					"maximize_conversions", "target_cpc", "target_cpa",
				),
			},
			{
				Name: "amount",
				Schema: stringSchema(
					"The most that is bid for an event, or the target of" +
						" a strategy that has one, in the account's" +
						" currency: 0.06 for an impression is 60 for a" +
						" thousand.",
				),
			},
		},
	}

	// adSchema is an ad: the kind of creative its type says.
	adSchema = adfile.Schema{
		Type:        adfile.TypeEnum,
		Description: "An ad.",
		Tag:         "type",
		Variants: []adfile.Schema{
			{
				Type:        adfile.TypeObject,
				Description: "A card shown in a conversation.",
				Fields: []adfile.Field{
					{
						Name:      "type",
						Required:  true,
						Immutable: true,
						Schema: adfile.Schema{
							Type:        adfile.TypeString,
							Description: "The ad's type.",
							Value:       "chat_card",
						},
					},
					{
						Name:   "name",
						Schema: stringSchema("The ad's name in OpenAI's Ads Manager, which is not shown."),
					},
					{
						Name:    "paused",
						Default: false,
						Schema:  boolSchema,
					},
					{
						Name:     "title",
						Required: true,
						Schema:   stringSchema("The card's title: 3 to 50 characters."),
					},
					{
						Name:     "body",
						Required: true,
						Schema:   stringSchema("The card's text: 100 characters at most."),
					},
					{
						Name:     "image",
						Required: true,
						Schema: adfile.Schema{
							Type:        adfile.TypeAsset,
							Description: "The card's image: 640 by 640 pixels at least.",
						},
					},
					{
						Name: "url_parameters",
						Schema: stringSchema(
							"Parameters added to the URL of a click, as a" +
								" query: where the utm parameters go.",
						),
					},
					{
						Name:     "review_status",
						Computed: true,
						Schema: enum(
							"What OpenAI's review of the ad came to.",
							"in_review", "rejected", "approved",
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
					Schema:   stringSchema("The ad account's id: adacct_..."),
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
					Schema: stringSchema("The campaign's name in OpenAI's Ads Manager."),
				},
				{
					Name:   "description",
					Schema: stringSchema("A note on the campaign, which is not shown."),
				},
				{
					Name:    "paused",
					Default: false,
					Schema:  boolSchema,
				},
				{
					Name:      "objective",
					Immutable: true,
					Schema: enum(
						"What the campaign bids for.",
						"impressions", "clicks", "conversions",
					),
				},
				{
					Name:     "budget",
					Required: true,
					Budget:   true,
					Schema: stringSchema(
						"The most the campaign spends, in the account's" +
							" currency: 50/day, or 500/lifetime.",
					),
				},
				{
					Name: "start_time",
					Schema: stringSchema(
						"When the campaign starts to run: 2027-01-01T00:00:00Z.",
					),
				},
				{
					Name:   "end_time",
					Schema: stringSchema("When the campaign stops."),
				},
				{
					Name:    "platforms",
					Default: none,
					Schema: adfile.Schema{
						Type:        adfile.TypeList,
						Description: "Where in ChatGPT the campaign is shown; everywhere without it.",
						Elem: new(enum("",
							"ios_app", "android_app", "web", "desktop_web",
							"ios_web", "android_web",
						)),
					},
				},
				{
					Name:    "locations",
					Default: none,
					Schema: stringsSchema(
						"Places to target that are not countries, by their" +
							" ids in OpenAI's catalog of them; countries" +
							" are the campaign's geo.",
					),
				},
				{
					Name:    "excluded_countries",
					Default: none,
					Schema:  stringsSchema("Countries not to show in, by their two letters."),
				},
				{
					Name:    "excluded_locations",
					Default: none,
					Schema:  stringsSchema("Places not to show in, by their ids."),
				},
				{
					Name:      "conversion_events",
					Immutable: true,
					Schema: stringsSchema(
						"The conversion event settings a campaign whose" +
							" objective is conversions bids for, by their" +
							" ids.",
					),
				},
			},
		},
		Group: adfile.Schema{
			Type: adfile.TypeObject,
			Fields: []adfile.Field{
				{
					Name:   "name",
					Schema: stringSchema("The ad group's name in OpenAI's Ads Manager."),
				},
				{
					Name:   "description",
					Schema: stringSchema("A note on the ad group, which is not shown."),
				},
				{
					Name:    "paused",
					Default: false,
					Schema:  boolSchema,
				},
				{
					Name:     "bid",
					Required: true,
					Schema:   bidSchema,
				},
				{
					Name:    "context_hints",
					Default: none,
					Schema: stringsSchema(
						"What a conversation is about where the ads are of" +
							" use: descriptions or keywords.",
					),
				},
			},
		},
		Ad: adSchema,
	}
}
