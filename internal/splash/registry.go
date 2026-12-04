package splash

import (
	"math/rand/v2"
	"sort"
	"strings"
)

var registry = []Effect{
	DefaultCRT,
	DefaultDither,
	DefaultDrop,
	DefaultFire,
	DefaultLaser,
	DefaultMatrix,
	DefaultOutrun,
	DefaultPlasma,
	DefaultShatter,
	DefaultSlitScan,
	DefaultVHS,
	DefaultWarp,
}

func init() {
	sort.Slice(registry, func(i, j int) bool {
		return registry[i].Name() < registry[j].Name()
	})
}

// All returns a fresh slice of every built-in splash effect, sorted by
// Name.
func All() []Effect {
	out := make([]Effect, len(registry))
	copy(out, registry)
	return out
}

// Names returns the sorted names of every built-in splash effect.
func Names() []string {
	out := make([]string, len(registry))
	for i, e := range registry {
		out[i] = e.Name()
	}
	return out
}

// Lookup returns the built-in effect with the given name, matched
// case-insensitively with surrounding whitespace trimmed.
func Lookup(name string) (Effect, bool) {
	needle := strings.ToLower(strings.TrimSpace(name))
	for _, e := range registry {
		if e.Name() == needle {
			return e, true
		}
	}
	return nil, false
}

// Random returns one built-in splash effect chosen uniformly at random.
func Random() Effect {
	return registry[rand.IntN(len(registry))]
}
