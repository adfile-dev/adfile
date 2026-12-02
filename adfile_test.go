package adfile

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestConfigValidate(t *testing.T) {
	for _, test := range []struct {
		name   string
		config Config
		expErr string
	}{
		{
			name:   "valid",
			config: testConfig(),
		},
		{
			name: "unknown platform",
			config: Config{
				Groups: map[string]Group{
					"devs": {
						Platforms: map[string]Block{
							"myspace": {},
						},
					},
				},
			},
			expErr: "groups.devs.myspace: unknown platform",
		},
		{
			name: "unknown field",
			config: Config{
				Groups: map[string]Group{
					"devs": {
						Platforms: map[string]Block{
							"test": {
								"keyword": "typo",
							},
						},
					},
				},
			},
			expErr: "groups.devs.test.keyword: unknown field",
		},
		{
			name: "required field",
			config: Config{
				Ads: map[string]Ad{
					"launch": {
						Platforms: map[string]Block{
							"test": {},
						},
					},
				},
			},
			expErr: "ads.launch.test.type: required",
		},
		{
			name: "wrong type in a list",
			config: Config{
				Groups: map[string]Group{
					"devs": {
						Platforms: map[string]Block{
							"test": {
								"keywords": []any{
									Block{
										"text": int64(42),
									},
								},
							},
						},
					},
				},
			},
			expErr: "groups.devs.test.keywords[0].text: int64 is not a string",
		},
		{
			name: "not a decimal",
			config: Config{
				Groups: map[string]Group{
					"devs": {
						Platforms: map[string]Block{
							"test": {
								"cpc": "1e3",
							},
						},
					},
				},
			},
			expErr: "groups.devs.test.cpc: string is not a decimal",
		},
		{
			name: "link to no group",
			config: Config{
				Campaigns: map[string]Campaign{
					"launch": {
						Groups: []GroupUse{
							{
								Use: "devs",
							},
						},
					},
				},
			},
			expErr: `campaigns.launch.groups[0].use: no group "devs"`,
		},
		{
			name: "ad without the campaign's platform",
			config: Config{
				Campaigns: map[string]Campaign{
					"launch": {
						Groups: []GroupUse{
							{
								Use: "devs",
								Ads: []string{
									"msg",
								},
							},
						},
						Platforms: map[string]Block{
							"test": {},
						},
					},
				},
				Groups: map[string]Group{
					"devs": {
						Platforms: map[string]Block{
							"test": {},
						},
					},
				},
				Ads: map[string]Ad{
					"msg": {},
				},
			},
			expErr: `campaigns.launch.groups[0].ads[0]: ad "msg" has no test block`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			schemas := map[string]PlatformSchema{
				"test": testSchema,
			}
			act := ""
			if err := test.config.Validate(schemas); err != nil {
				act = err.Error()
			}
			if act != test.expErr {
				t.Errorf("error: %q; want %q", act, test.expErr)
			}
		})
	}
}

func TestFold(t *testing.T) {
	var (
		brand = Group{
			Platforms: map[string]Block{
				"test": {
					"cpc": "2.5",
				},
			},
		}
		brandCheap = Group{
			Platforms: map[string]Block{
				"test": {
					"cpc": "1",
				},
			},
		}
		launch = Ad{
			URL: "https://example.com/launch",
		}
		pricing = Ad{
			URL: "https://example.com/pricing",
		}
	)
	for _, test := range []struct {
		name string
		tree Tree
		exp  Config
	}{
		{
			name: "the same group and ad in two campaigns become one",
			tree: Tree{
				Campaigns: []TreeCampaign{
					{
						Name: "Launch | US",
						Groups: []TreeGroup{
							{
								Name:  "Brand",
								Group: brand,
								Ads: []TreeAd{
									{Name: "Ship Faster", Ad: launch},
								},
							},
						},
					},
					{
						Name: "Retarget",
						Groups: []TreeGroup{
							{
								Name:  "Brand",
								Group: brand,
								Ads: []TreeAd{
									{Name: "Ship Faster", Ad: launch},
									{Name: "Ship Faster", Ad: pricing},
								},
							},
						},
					},
				},
			},
			exp: Config{
				Campaigns: map[string]Campaign{
					"launch-us": {
						Groups: []GroupUse{
							{
								Use: "brand",
								Ads: []string{"ship-faster"},
							},
						},
					},
					"retarget": {
						Groups: []GroupUse{
							{
								Use: "brand",
								Ads: []string{"ship-faster", "ship-faster-2"},
							},
						},
					},
				},
				Groups: map[string]Group{
					"brand": brand,
				},
				Ads: map[string]Ad{
					"ship-faster":   launch,
					"ship-faster-2": pricing,
				},
			},
		},
		{
			name: "different groups of one name take their campaign's",
			tree: Tree{
				Campaigns: []TreeCampaign{
					{
						Name: "Launch",
						Groups: []TreeGroup{
							{Name: "Brand", Group: brand},
						},
					},
					{
						Name: "Launch",
						Groups: []TreeGroup{
							{Name: "Brand", Group: brandCheap},
						},
					},
				},
			},
			exp: Config{
				Campaigns: map[string]Campaign{
					"launch": {
						Groups: []GroupUse{
							{Use: "launch-brand"},
						},
					},
					"launch-2": {
						Groups: []GroupUse{
							{Use: "launch-2-brand"},
						},
					},
				},
				Groups: map[string]Group{
					"launch-brand":   brand,
					"launch-2-brand": brandCheap,
				},
				Ads: map[string]Ad{},
			},
		},
		{
			name: "the same ad twice in one group stays two",
			tree: Tree{
				Campaigns: []TreeCampaign{
					{
						Name: "!!!",
						Groups: []TreeGroup{
							{
								Name:  "Brand",
								Group: brand,
								Ads: []TreeAd{
									{Name: "Ship Faster", Ad: launch},
									{Name: "Ship Faster", Ad: launch},
								},
							},
						},
					},
				},
			},
			exp: Config{
				Campaigns: map[string]Campaign{
					"unnamed": {
						Groups: []GroupUse{
							{
								Use: "brand",
								Ads: []string{"ship-faster", "ship-faster-2"},
							},
						},
					},
				},
				Groups: map[string]Group{
					"brand": brand,
				},
				Ads: map[string]Ad{
					"ship-faster":   launch,
					"ship-faster-2": launch,
				},
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			act, _ := Fold(test.tree)
			if !cmp.Equal(test.exp, act) {
				t.Errorf(
					"config: %s",
					cmp.Diff(test.exp, act),
				)
			}
		})
	}
}

var testSchema = PlatformSchema{
	Campaign: Schema{
		Type: TypeObject,
	},
	Group: Schema{
		Type: TypeObject,
		Fields: []Field{
			{
				Name: "cpc",
				Schema: Schema{
					Type: TypeDecimal,
				},
			},
			{
				Name: "keywords",
				Schema: Schema{
					Type: TypeList,
					Elem: &Schema{
						Type: TypeObject,
						Fields: []Field{
							{
								Name: "text",
								Schema: Schema{
									Type: TypeString,
								},
							},
						},
					},
				},
			},
		},
	},
	Ad: Schema{
		Type: TypeObject,
		Fields: []Field{
			{
				Name:     "type",
				Required: true,
				Schema: Schema{
					Type: TypeString,
				},
			},
		},
	},
}

// testConfig is a configuration that testSchema accepts.
func testConfig() Config {
	return Config{
		Campaigns: map[string]Campaign{
			"launch": {
				Groups: []GroupUse{
					{
						Use: "devs",
						Ads: []string{
							"msg",
						},
					},
				},
				Platforms: map[string]Block{
					"test": {},
				},
			},
		},
		Groups: map[string]Group{
			"devs": {
				Platforms: map[string]Block{
					"test": {
						"cpc": "2.50",
						"keywords": []any{
							Block{
								"text": "ci cd tool",
							},
						},
					},
				},
			},
		},
		Ads: map[string]Ad{
			"msg": {
				Platforms: map[string]Block{
					"test": {
						"type": "post",
					},
				},
			},
		},
	}
}
