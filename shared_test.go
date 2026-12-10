package adfile

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestDiffShared(t *testing.T) {
	schema := PlatformSchema{
		Campaign: Schema{
			Type: TypeObject,
		},
		Shared: []SharedSchema{
			{
				Section: "pools",
				Kind:    "pool",
				Schema: Schema{
					Type: TypeObject,
					Fields: []Field{
						{
							Name: "amount",
							Schema: Schema{
								Type: TypeString,
							},
						},
					},
				},
			},
		},
	}
	pool := func(id, name, amount string) TreeShared {
		return TreeShared{
			Section:  "pools",
			Kind:     "pool",
			Platform: "test",
			ID:       id,
			Name:     name,
			Block: Block{
				"amount": amount,
			},
		}
	}
	for _, test := range []struct {
		name    string
		desired []TreeShared
		live    []TreeShared
		ids     map[string]string

		// exp is the changes, each as its action, kind and name, and
		// the fields it sets.
		exp []string
	}{
		{
			name: "as the platform has it",
			desired: []TreeShared{
				pool("1", "eu", "10/day"),
			},
			live: []TreeShared{
				pool("1", "EU", "10/day"),
			},
			ids: map[string]string{
				"@pool/eu": "1",
			},
		},
		{
			name: "one the lock does not have is made, whatever is there",
			desired: []TreeShared{
				pool("", "eu", "10/day"),
			},
			live: []TreeShared{
				pool("1", "EU", "10/day"),
			},
			exp: []string{
				"create pool eu",
			},
		},
		{
			name: "one the platform no longer has is made again",
			desired: []TreeShared{
				pool("1", "eu", "10/day"),
			},
			ids: map[string]string{
				"@pool/eu": "1",
			},
			exp: []string{
				"create pool eu",
			},
		},
		{
			name: "a field with another value",
			desired: []TreeShared{
				pool("1", "eu", "20/day"),
			},
			live: []TreeShared{
				pool("1", "EU", "10/day"),
			},
			ids: map[string]string{
				"@pool/eu": "1",
			},
			exp: []string{
				"update pool eu amount",
			},
		},
		{
			name: "one the configuration dropped is removed, and no other",
			live: []TreeShared{
				pool("1", "EU", "10/day"),
				pool("2", "Another project's", "10/day"),
			},
			ids: map[string]string{
				"@pool/eu": "1",
				"eu":       "7",
			},
			exp: []string{
				"remove pool eu",
			},
		},
		{
			name: "one it has under another name is not removed",
			desired: []TreeShared{
				pool("1", "europe", "10/day"),
			},
			live: []TreeShared{
				pool("1", "EU", "10/day"),
			},
			ids: map[string]string{
				"@pool/eu":     "1",
				"@pool/europe": "1",
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			desired := Tree{
				Shared: test.desired,
			}
			live := Tree{
				Shared: test.live,
			}
			var act []string
			for _, c := range Diff(schema, "test", desired, live, test.ids) {
				action := map[Action]string{
					ActionCreate: "create",
					ActionUpdate: "update",
					ActionRemove: "remove",
				}[c.Action]
				line := action + " " + c.Kind + " " + c.Name()
				for _, f := range c.Fields {
					line += " " + f.Name
				}
				act = append(act, line)
			}
			if !cmp.Equal(test.exp, act) {
				t.Errorf(
					"changes: %s",
					cmp.Diff(test.exp, act),
				)
			}
		})
	}
}
