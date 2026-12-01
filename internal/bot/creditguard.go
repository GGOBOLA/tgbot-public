package bot

import (
	"sync"
	"time"
)

// creditGuard remembers one credit tap for a short window so a double tap on
// the same button cannot credit twice.
//
// It is deliberately in memory: the window only has to cover the seconds
// between two taps, and the ledger's own ref already makes a *redelivered*
// callback idempotent across restarts. What it must never do is block a second
// deliberate credit — the old ref keyed on message and amount did exactly that,
// silently, for a different customer.
type creditGuard struct {
	mu   sync.Mutex
	ttl  time.Duration
	seen map[string]time.Time
}

func newCreditGuard() *creditGuard {
	return &creditGuard{ttl: 30 * time.Second, seen: make(map[string]time.Time)}
}

// claim records the key and reports whether this is the first tap inside the
// window. Expired entries are pruned on the way through, so the map cannot grow
// without bound.
func (g *creditGuard) claim(key string) bool { return g.claimFor(key, g.ttl) }

// claimFor is claim with the window chosen by the caller. The window belongs to
// the gesture it guards, not to the map: two presses of one button are a double
// tap, two deliberate credits minutes apart are not, and one entry must not be
// held to a window another caller chose.
func (g *creditGuard) claimFor(key string, window time.Duration) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	if window <= 0 || window > g.ttl {
		window = g.ttl
	}
	for k, at := range g.seen {
		if now.Sub(at) > g.ttl {
			delete(g.seen, k)
		}
	}
	if at, ok := g.seen[key]; ok && now.Sub(at) < window {
		return false
	}
	g.seen[key] = now
	return true
}
