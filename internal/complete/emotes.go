package complete

import (
	"regexp"
	"strings"
)

// emoteTrigger is upstream's dank-meme regex
// (strategies/dank_meme_strategy.tsx), ported with two changes. RE2
// has no lookbehind, so the leading non-capturing `(?:^|\s)` stands in
// for upstream's `(?<= |^)`. And upstream needs four characters ("ng"
// or "tf" plus two) before it fires, so "nga" showed nothing and gave
// no hint the list existed; here three will do, but only when some
// shortcode starts with them (emotePrefix3), which keeps ordinary words
// like "ngl" and "tfw" typeable without a list opening under them.
// The whole match, not a capture group, is the term: the group only
// carries the byte offset where it starts, which is what a leading
// "\s" would otherwise shift.
var emoteTrigger = regexp.MustCompile(`(?i)(?:^|\s)(ng[a-z*][0-9a-z*]*|tf[0-9a-z*]+)$`)

// emotePrefix3 is the lowercase three-character prefixes of
// emoteCodes: a three-character token opens the list only if it is one.
var emotePrefix3 = func() map[string]bool {
	m := map[string]bool{}
	for _, code := range emoteCodes {
		if len(code) >= 3 {
			m[strings.ToLower(code[:3])] = true
		}
	}
	return m
}()

// Emotes completes NG emote ("dank meme") shortcodes from emoteCodes,
// the embedded list internal/complete/gen writes from the upstream
// checkout. Unlike Mentions and Commands it has no fields: the list is
// static between builds, so there is nothing to read fresh per query.
type Emotes struct{}

// Name identifies the emote source for Engine's sticky dismiss.
func (Emotes) Name() string { return "emote" }

// Match reports the span of an open ng…/tf… token, per emoteTrigger.
// term is the whole token (wildcards included); Candidates strips them
// before ranking.
func (Emotes) Match(line string, cursor int) (start int, term string, ok bool) {
	if cursor < 0 {
		cursor = 0
	} else if cursor > len(line) {
		cursor = len(line)
	}
	head := line[:cursor]
	loc := emoteTrigger.FindStringSubmatchIndex(head)
	if loc == nil {
		return 0, "", false
	}
	term = head[loc[2]:loc[3]]
	if len(term) == 3 && !emotePrefix3[strings.ToLower(term)] {
		return 0, "", false
	}
	return loc[2], term, true
}

// Candidates ranks emoteCodes against term with a "*" in term treated
// as a gap of any length: the shared three-tier Rank already lets its
// subsequence tier match a gap, and upstream's fuzzysort (which this
// engine replaces per ADR 0006) has no wildcard semantics of its own
// either, so stripping the "*" before ranking reproduces the same
// result without inventing one. A code with no match at any tier is
// dropped, and Engine never opens a list with none left.
func (Emotes) Candidates(term string) []Candidate {
	term = strings.ReplaceAll(term, "*", "")
	ranked := Rank(term, emoteCodes, identity)
	// Truncate before building rows, not after: see Emoji.Candidates
	// for why building a Candidate per match first would waste work
	// Engine.Complete's own MaxCandidates cap throws away anyway.
	if len(ranked) > MaxCandidates {
		ranked = ranked[:MaxCandidates]
	}
	out := make([]Candidate, len(ranked))
	for i, code := range ranked {
		out[i] = Candidate{Insert: code + " ", Label: code}
	}
	return out
}

// identity is Rank's key function for a list that is already the
// string to compare, needed because Rank is generic over the item type
// and emoteCodes is []string rather than a struct with a name field.
func identity(s string) string { return s }
