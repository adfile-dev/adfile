package tunnel

import (
	"crypto/ed25519"
	"errors"
	"strings"
	"testing"
)

// TestEndpointID holds that an endpoint's id is of its key and its
// name, word by word and in order, and of nothing else.
func TestEndpointID(t *testing.T) {
	key := make(ed25519.PublicKey, ed25519.PublicKeySize)
	other := make(ed25519.PublicKey, ed25519.PublicKeySize)
	other[0] = 1

	for _, test := range []struct {
		name string

		// a and b are two endpoints, each a key and a name; other is
		// that b is of the other key.
		a     []string
		b     []string
		other bool

		// expSame is that the two have one id, and expErr what the
		// first is refused with.
		expSame bool
		expErr  error
	}{
		{
			name:    "the same name",
			a:       []string{"adfile"},
			b:       []string{"adfile"},
			expSame: true,
		},
		{
			name:    "no name, and a name of no words",
			a:       nil,
			b:       []string{},
			expSame: true,
		},
		{
			name:  "the same name of another key",
			a:     []string{"adfile"},
			b:     []string{"adfile"},
			other: true,
		},
		{
			name: "no name and a name",
			a:    nil,
			b:    []string{"adfile"},
		},
		{
			name: "words that read as one where they are joined",
			a:    []string{"ab", "c"},
			b:    []string{"a", "bc"},
		},
		{
			name: "one word and two",
			a:    []string{"abc"},
			b:    []string{"ab", "c"},
		},
		{
			name: "the words in another order",
			a:    []string{"one", "two"},
			b:    []string{"two", "one"},
		},
		{
			name:   "a word of nothing",
			a:      []string{"one", ""},
			expErr: ErrEndpointName,
		},
		{
			name:   "a word too long",
			a:      []string{strings.Repeat("a", 129)},
			expErr: ErrEndpointName,
		},
		{
			name:   "too many words",
			a:      []string{"1", "2", "3", "4", "5", "6", "7", "8", "9"},
			expErr: ErrEndpointName,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			a, err := EndpointID(key, test.a)
			if !errors.Is(err, test.expErr) {
				t.Fatalf("error: %v; want %v", err, test.expErr)
			}
			if err != nil {
				return
			}
			if act, exp := len(a), 26; act != exp {
				t.Errorf("id: %q, of %d characters; want %d", a, act, exp)
			}
			raw, ok := DecodeEndpointID(a)
			if !ok || EncodeEndpointID(raw) != a {
				t.Errorf("id: %q; want it read back as it is written", a)
			}
			bkey := key
			if test.other {
				bkey = other
			}
			b, err := EndpointID(bkey, test.b)
			if err != nil {
				t.Fatal(err)
			}
			if act := a == b; act != test.expSame {
				t.Errorf("ids: %q and %q; want the same: %t", a, b, test.expSame)
			}
		})
	}
}
