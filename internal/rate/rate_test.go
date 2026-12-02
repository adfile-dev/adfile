package rate

import (
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

// TestLimiter holds that a limit is a key's: what was done too much for
// one is refused, what is done for another is not, and after a while
// one more is allowed.
func TestLimiter(t *testing.T) {
	// A step asks once, some time after the first.
	type step struct {
		key   string
		after time.Duration
		exp   bool
	}
	for _, test := range []struct {
		name  string
		steps []step
	}{
		{
			name: "a burst, and no more",
			steps: []step{
				{
					key: "a",
					exp: true,
				},
				{
					key: "a",
					exp: true,
				},
				{
					key: "a",
				},
			},
		},
		{
			name: "another key",
			steps: []step{
				{
					key: "a",
					exp: true,
				},
				{
					key: "a",
					exp: true,
				},
				{
					key: "b",
					exp: true,
				},
				{
					key: "a",
				},
			},
		},
		{
			name: "one more after a while",
			steps: []step{
				{
					key: "a",
					exp: true,
				},
				{
					key: "a",
					exp: true,
				},
				{
					key:   "a",
					after: 9 * time.Second,
				},
				{
					key:   "a",
					after: 10 * time.Second,
					exp:   true,
				},
				{
					key:   "a",
					after: 11 * time.Second,
				},
			},
		},
		{
			name: "a key that has no limit",
			steps: []step{
				{
					key: "free",
					exp: true,
				},
				{
					key: "free",
					exp: true,
				},
				{
					key: "free",
					exp: true,
				},
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			began := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
			now := began
			l := &Limiter[string]{
				Limit: func(key string) Limit {
					if key == "free" {
						return Limit{}
					}
					return Limit{
						Burst: 2,
						Every: 10 * time.Second,
					}
				},
				Now: func() time.Time {
					return now
				},
			}
			var act, exp []bool
			for _, step := range test.steps {
				now = began.Add(step.after)
				act = append(act, l.Allow(step.key))
				exp = append(exp, step.exp)
			}
			if !cmp.Equal(exp, act) {
				t.Errorf(
					"allowed: %s",
					cmp.Diff(exp, act),
				)
			}
		})
	}
}

// TestLimiterMax holds that no more keys are kept than the limiter is
// told to keep: those that asked nothing of late are forgotten first,
// and all of them where none is.
func TestLimiterMax(t *testing.T) {
	began := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	now := began
	l := &Limiter[string]{
		Limit: func(string) Limit {
			return Limit{
				Burst: 1,
				Every: time.Hour,
			}
		},
		Max: 2,
		Now: func() time.Time {
			return now
		},
	}
	l.Allow("a")
	now = began.Add(idle)
	l.Allow("b")
	// There is no room for c, and a asked nothing of late.
	l.Allow("c")
	if act, exp := l.Allow("b"), false; act != exp {
		t.Errorf("b, which is kept: %t; want %t", act, exp)
	}
	if act, exp := len(l.entries), 2; act != exp {
		t.Errorf("keys: %d; want %d", act, exp)
	}
	// There is no room for d, and nothing to forget but all.
	l.Allow("d")
	if act, exp := len(l.entries), 1; act != exp {
		t.Errorf("keys: %d; want %d", act, exp)
	}
}

// TestParseLimit holds how a limit is written and read: a count per
// period, of which the count is what may be done at once.
func TestParseLimit(t *testing.T) {
	for _, test := range []struct {
		name string
		s    string

		exp Limit

		// expString is how the limit is written back, s where empty.
		expString string
		expErr    bool
	}{
		{
			name: "a minute",
			s:    "10/m",
			exp: Limit{
				Burst: 10,
				Every: 6 * time.Second,
			},
		},
		{
			name: "a second",
			s:    "1/s",
			exp: Limit{
				Burst: 1,
				Every: time.Second,
			},
		},
		{
			name: "an hour",
			s:    "10/h",
			exp: Limit{
				Burst: 10,
				Every: 6 * time.Minute,
			},
		},
		{
			name: "a period of several",
			s:    "30/5m",
			exp: Limit{
				Burst: 30,
				Every: 10 * time.Second,
			},
			expString: "30/5m0s",
		},
		{
			name: "a period that is one of another unit",
			s:    "60/60s",
			exp: Limit{
				Burst: 60,
				Every: time.Second,
			},
			expString: "60/m",
		},
		{
			name:   "no period",
			s:      "10",
			expErr: true,
		},
		{
			name:   "none at all",
			s:      "0/m",
			expErr: true,
		},
		{
			name:   "no count",
			s:      "many/m",
			expErr: true,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			act, err := ParseLimit(test.s)
			if (err != nil) != test.expErr {
				t.Fatalf("error: %v; want one: %t", err, test.expErr)
			}
			if act != test.exp {
				t.Errorf("limit: %+v; want %+v", act, test.exp)
			}
			if test.expErr {
				return
			}
			exp := test.expString
			if exp == "" {
				exp = test.s
			}
			if act := act.String(); act != exp {
				t.Errorf("string: %q; want %q", act, exp)
			}
			again, err := ParseLimit(exp)
			if err != nil || again != test.exp {
				t.Errorf("read back: %+v, %v; want %+v", again, err, test.exp)
			}
		})
	}
}

// TestLimitVar holds that a flag reads a limit and shows the one it had
// as its default.
func TestLimitVar(t *testing.T) {
	limit := Limit{
		Burst: 10,
		Every: 6 * time.Second,
	}
	v := LimitVar(&limit)
	if act, exp := v.String(), "10/m"; act != exp {
		t.Errorf("default: %q; want %q", act, exp)
	}
	if err := v.Set("1/s"); err != nil {
		t.Fatal(err)
	}
	exp := Limit{
		Burst: 1,
		Every: time.Second,
	}
	if limit != exp {
		t.Errorf("limit: %+v; want %+v", limit, exp)
	}
	if err := v.Set("often"); err == nil {
		t.Errorf("error: nil; want one of what is no limit")
	}
}
