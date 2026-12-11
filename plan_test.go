package adfile

import (
	"fmt"
	"maps"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestDiffFields(t *testing.T) {
	schema := PlatformSchema{
		Campaign: Schema{
			Type: TypeObject,
			Fields: []Field{
				{
					Name: "name",
					Schema: Schema{
						Type: TypeString,
					},
				},
				{
					Name:    "paused",
					Default: false,
					Schema: Schema{
						Type: TypeBool,
					},
				},
				{
					Name: "cap",
					Schema: Schema{
						Type: TypeDecimal,
					},
				},
				{
					Name:    "places",
					Default: []any{"all"},
					Schema: Schema{
						Type: TypeList,
						Elem: &Schema{
							Type: TypeString,
						},
					},
				},
				{
					Name: "bid",
					Schema: Schema{
						Type: TypeObject,
						Fields: []Field{
							{
								Name: "amount",
								Schema: Schema{
									Type: TypeDecimal,
								},
							},
							{
								Name: "limit",
								Schema: Schema{
									Type: TypeDecimal,
								},
							},
						},
					},
				},
				{
					Name:     "status",
					ReadOnly: true,
					Schema: Schema{
						Type: TypeString,
					},
				},
				{
					Name:     "review",
					Computed: true,
					Schema: Schema{
						Type: TypeString,
					},
				},
			},
		},
	}
	for _, test := range []struct {
		name    string
		desired Block
		live    Block

		// exp is the fields that change, each as its name and what it
		// has and is to have.
		exp []string
	}{
		{
			// A name that is not written is the object's own.
			name: "what neither has",
		},
		{
			name: "a field that is not written is not set, and what the platform has goes",
			live: Block{
				"cap": "5",
			},
			exp: []string{
				"cap: 5 → <nil>",
			},
		},
		{
			name: "a default that is not written is compared",
			live: Block{
				"paused": true,
				"places": []any{"feed"},
			},
			exp: []string{
				"paused: true → false",
				"places: [feed] → [all]",
			},
		},
		{
			name: "what the platform has as the default is no difference",
			live: Block{
				"paused": false,
				"places": []any{"all"},
			},
		},
		{
			name: "what the platform lacks is the default there too",
			desired: Block{
				"places": []any{"all"},
			},
		},
		{
			name: "a name that is another",
			live: Block{
				"name": "Launch",
			},
			exp: []string{
				"name: Launch → launch",
			},
		},
		{
			name: "an object both have is compared field by field",
			desired: Block{
				"bid": map[string]any{
					"amount": "2",
				},
			},
			live: Block{
				"bid": map[string]any{
					"amount": "2.0",
					"limit":  "9",
				},
			},
			exp: []string{
				"bid.limit: 9 → <nil>",
			},
		},
		{
			name: "an object that is not written goes whole",
			live: Block{
				"bid": map[string]any{
					"amount": "2",
				},
			},
			exp: []string{
				"bid: map[amount:2] → <nil>",
			},
		},
		{
			name: "what cannot be set and nobody wrote, and what is the platform's to say",
			live: Block{
				"status": "serving",
				"review": "approved",
			},
		},
		{
			name: "what is left to the platform is not compared",
			desired: Block{
				"cap":    Unmanaged{},
				"places": Unmanaged{},
			},
			live: Block{
				"cap":    "5",
				"places": []any{"feed"},
			},
		},
		{
			name: "nor is a field of an object, where the rest of it is",
			desired: Block{
				"bid": map[string]any{
					"amount": "3",
					"limit":  Unmanaged{},
				},
			},
			live: Block{
				"bid": map[string]any{
					"amount": "2",
					"limit":  "9",
				},
			},
			exp: []string{
				"bid.amount: 2 → 3",
			},
		},
		{
			name: "an object the platform has none of is set without what is left to it",
			desired: Block{
				"bid": map[string]any{
					"amount": "3",
					"limit":  Unmanaged{},
				},
			},
			exp: []string{
				"bid: <nil> → map[amount:3]",
			},
		},
		{
			name: "and is not set where all of it is left",
			desired: Block{
				"bid": map[string]any{
					"limit": Unmanaged{},
				},
			},
		},
		{
			name: "what cannot be set and is written is compared",
			desired: Block{
				"status": "paused",
			},
			live: Block{
				"status": "serving",
			},
			exp: []string{
				"status: serving → paused",
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			tree := func(block Block) Tree {
				return Tree{
					Campaigns: []TreeCampaign{
						{
							ID:   "1",
							Name: "launch",
							Campaign: Campaign{
								Platforms: map[string]Block{
									"test": block,
								},
							},
						},
					},
				}
			}
			ids := map[string]string{
				"launch": "1",
			}
			// An object a platform has, has a name there.
			live := Block{
				"name": "launch",
			}
			maps.Copy(live, test.live)
			var act []string
			for _, c := range Diff(schema, "test", tree(test.desired), tree(live), ids) {
				for _, f := range c.Fields {
					act = append(act, fmt.Sprintf(
						"%s: %v → %v",
						f.Name, f.From, f.To,
					))
				}
			}
			if !cmp.Equal(test.exp, act) {
				t.Errorf(
					"fields: %s",
					cmp.Diff(test.exp, act),
				)
			}
		})
	}
}

// TestWritableUnmanaged holds that a platform is given nothing of what
// is left to it: an object is made, and one is set whole, without the
// fields that are, those of the objects in it too.
func TestWritableUnmanaged(t *testing.T) {
	for _, test := range []struct {
		name   string
		change Change
		exp    Change
	}{
		{
			name: "an object to make",
			change: Change{
				Action: ActionCreate,
				Block: Block{
					"name":  "launch",
					"start": Unmanaged{},
					"bid": map[string]any{
						"amount": "3",
						"limit":  Unmanaged{},
					},
				},
			},
			exp: Change{
				Action: ActionCreate,
				Block: Block{
					"name": "launch",
					"bid": map[string]any{
						"amount": "3",
					},
				},
			},
		},
		{
			name: "an object that is set whole",
			change: Change{
				Action: ActionUpdate,
				Fields: []FieldChange{
					{
						Name: "bid",
						To: map[string]any{
							"amount": "3",
							"limit":  Unmanaged{},
						},
					},
				},
			},
			exp: Change{
				Action: ActionUpdate,
				Fields: []FieldChange{
					{
						Name: "bid",
						To: map[string]any{
							"amount": "3",
						},
					},
				},
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			act, ok := test.change.Writable()
			if !ok {
				t.Errorf("ok: %t; want %t", ok, true)
			}
			if !cmp.Equal(test.exp, act) {
				t.Errorf(
					"change: %s",
					cmp.Diff(test.exp, act),
				)
			}
		})
	}
}

func TestDiffCreate(t *testing.T) {
	schema := PlatformSchema{
		Campaign: Schema{
			Type: TypeObject,
			Fields: []Field{
				{
					Name:    "paused",
					Default: false,
					Schema: Schema{
						Type: TypeBool,
					},
				},
				{
					Name:    "places",
					Default: []any{"all"},
					Schema: Schema{
						Type: TypeList,
						Elem: &Schema{
							Type: TypeString,
						},
					},
				},
				{
					Name:    "words",
					Default: []any{},
					Schema: Schema{
						Type: TypeList,
						Elem: &Schema{
							Type: TypeString,
						},
					},
				},
			},
		},
	}
	desired := Tree{
		Campaigns: []TreeCampaign{
			{
				Name: "launch",
				Campaign: Campaign{
					Platforms: map[string]Block{
						"test": {},
					},
				},
			},
		},
	}
	// What is made is given each default that is a value, and none
	// that is the same as nothing.
	exp := []Block{
		{
			"places": []any{"all"},
		},
	}
	var act []Block
	for _, c := range Diff(schema, "test", desired, Tree{}, nil) {
		act = append(act, c.Block)
	}
	if !cmp.Equal(exp, act) {
		t.Errorf(
			"blocks: %s",
			cmp.Diff(exp, act),
		)
	}
}

func TestTreeSparse(t *testing.T) {
	schema := PlatformSchema{
		Campaign: Schema{
			Type: TypeObject,
			Fields: []Field{
				{
					Name:    "paused",
					Default: false,
					Schema: Schema{
						Type: TypeBool,
					},
				},
				{
					Name:    "places",
					Default: []any{"all"},
					Schema: Schema{
						Type: TypeList,
						Elem: &Schema{
							Type: TypeString,
						},
					},
				},
				{
					Name: "cap",
					Schema: Schema{
						Type: TypeDecimal,
					},
				},
			},
		},
	}
	campaign := func(block Block) Tree {
		return Tree{
			Campaigns: []TreeCampaign{
				{
					Campaign: Campaign{
						Platforms: map[string]Block{
							"test": block,
						},
					},
				},
			},
		}
	}
	act := campaign(Block{
		"paused": false,
		"places": []any{"all"},
		"cap":    "0",
	})
	act.Sparse("test", schema)
	exp := campaign(Block{
		"cap": "0",
	})
	if !cmp.Equal(exp, act) {
		t.Errorf(
			"tree: %s",
			cmp.Diff(exp, act),
		)
	}
}
