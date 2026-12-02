// Package rate limits how often a thing is done, by whatever it is done
// for: a [Limit] is written as a count per period, and a [Limiter]
// counts in memory against one.
package rate

import (
	"flag"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	xrate "golang.org/x/time/rate"

	"adfile.dev/adfile/internal/flagvars"
	"adfile.dev/adfile/internal/human"
)

// Limit is how often a thing may be done.
type Limit struct {
	// Burst is how many may be done at once, and Every how long it
	// takes for one more to be allowed after that.
	Burst int
	Every time.Duration
}

// ParseLimit reads a limit written as a count per period, 10/m, 1/s or
// 30/5m: that many at once, and one more allowed each period divided by
// the count. The period is as [human.ParseRate] reads it.
func ParseLimit(s string) (Limit, error) {
	every, err := human.ParseRate(s)
	if err != nil {
		return Limit{}, err
	}
	// The count is a positive integer, or the rate was not read.
	count, _, _ := strings.Cut(s, "/")
	burst, err := strconv.Atoi(count)
	if err != nil {
		return Limit{}, fmt.Errorf(
			"limit %q: %w",
			s, err,
		)
	}
	return Limit{
		Burst: burst,
		Every: every,
	}, nil
}

// String returns a limit as [ParseLimit] reads it.
func (l Limit) String() string {
	period := l.Every * time.Duration(l.Burst)
	for _, p := range []struct {
		name string
		d    time.Duration
	}{
		{"s", time.Second},
		{"m", time.Minute},
		{"h", time.Hour},
	} {
		if period == p.d {
			return fmt.Sprintf("%d/%s", l.Burst, p.name)
		}
	}
	return fmt.Sprintf("%d/%s", l.Burst, period)
}

// LimitVar returns a flag's value that reads a limit as [ParseLimit]
// does into p, whose value before is the flag's default.
func LimitVar(p *Limit) flag.Value {
	return flagvars.ConvFuncVar(p, ParseLimit)
}

const (
	// defaultMax is the most keys a [Limiter] counts for unless told
	// another number, and idle how long one that asked nothing is kept
	// once there are that many.
	defaultMax = 100000
	idle       = 10 * time.Minute
)

// Limiter counts, in memory, what is done for each key against the
// key's limit.
type Limiter[T comparable] struct {
	// Limit returns the limit of a key.
	//
	// A zero limit means the key is not limited.
	Limit func(key T) Limit

	// Max is the most keys counted for at a time. It is optional.
	//
	// Zero means 100,000.
	Max int

	// Now is the clock. It is optional.
	//
	// Zero means the machine's.
	Now func() time.Time

	mu      sync.Mutex
	entries map[T]*entry
}

type entry struct {
	limiter *xrate.Limiter
	seen    time.Time
}

// Allow reports whether one more thing may be done for a key now, and
// counts it where it may.
func (l *Limiter[T]) Allow(key T) bool {
	limit := l.Limit(key)
	if limit == (Limit{}) {
		return true
	}
	now := time.Now()
	if l.Now != nil {
		now = l.Now()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.entries[key]
	if e == nil {
		if l.entries == nil {
			l.entries = make(map[T]*entry)
		}
		l.prune(now)
		e = &entry{
			limiter: xrate.NewLimiter(xrate.Every(limit.Every), limit.Burst),
		}
		l.entries[key] = e
	}
	e.seen = now
	return e.limiter.AllowN(now, 1)
}

// prune makes room for a key where there is none: it forgets the keys
// that asked nothing of late, and all of them where that leaves too
// many, so that what is asked for more keys than can be kept is limited
// for none before it is limited wrongly. It is called with the lock
// held.
func (l *Limiter[T]) prune(now time.Time) {
	max := l.Max
	if max == 0 {
		max = defaultMax
	}
	if len(l.entries) < max {
		return
	}
	for key, e := range l.entries {
		if now.Sub(e.seen) >= idle {
			delete(l.entries, key)
		}
	}
	if len(l.entries) >= max {
		clear(l.entries)
	}
}
