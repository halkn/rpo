// Package fuzzy ranks repositories against a query the way fzf does: its v2
// algorithm with the scoring and tiebreaks of `--scheme=path`, and its search
// syntax without `|`. The constants and the recurrence follow fzf's
// src/algo/algo.go, where the reasons for the values are written down.
package fuzzy

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	scoreMatch        = 16
	scoreGapStart     = -3
	scoreGapExtension = -1

	bonusBoundary    = scoreMatch / 2    // after a separator such as - or _
	bonusDelimiter   = bonusBoundary + 1 // after a slash
	bonusCamel       = bonusBoundary + scoreGapExtension
	bonusConsecutive = -(scoreGapStart + scoreGapExtension)

	// The first character typed says more about where the match starts than
	// the rest do.
	firstCharMultiplier = 2
)

// Rank returns the indexes of the <host>/<path> names that match query, best
// first and otherwise in the order given.
//
// The path is what is searched: every name shares one of a few hosts, so
// searching the host would let a short query match nearly everything. A term
// with a dot that begins the full name, such as github.com/halkn, narrows
// without affecting the rank.
func Rank(query string, rels []string) []int {
	terms := parse(query)
	var found []ranked
	for i, rel := range rels {
		if r, ok := rank(terms, rel); ok {
			r.index = i
			found = append(found, r)
		}
	}
	slices.SortStableFunc(found, func(a, b ranked) int {
		return cmp.Or(
			cmp.Compare(b.score, a.score),
			cmp.Compare(a.distance, b.distance),
			cmp.Compare(a.length, b.length),
		)
	})
	var out []int
	for _, r := range found {
		out = append(out, r.index)
	}
	return out
}

type ranked struct {
	index int
	score int
	// distance is from the last slash to the match, or the maximum for a match
	// that starts before it: the repository's name is what tells names apart.
	distance int
	length   int
}

func rank(terms []term, rel string) (ranked, bool) {
	_, path, _ := strings.Cut(rel, "/")
	text := newText(path)
	score, start := 0, -1
	for _, t := range terms {
		s, at, ok := t.match(text)
		host := t.namesHost(rel)
		if (ok || host) == t.inverse {
			return ranked{}, false
		}
		if ok && !host {
			score += s
			if start < 0 || at < start {
				start = at
			}
		}
	}
	// Terms that only narrow say nothing about which name is better.
	if start < 0 {
		return ranked{}, true
	}
	r := ranked{score: score, distance: math.MaxInt, length: len(text.runes)}
	// With no slash the name starts at 0, one past where the slash would be.
	slash := utf8.RuneCountInString(path[:strings.LastIndex(path, "/")+1]) - 1
	if start >= slash {
		r.distance = start - slash
	}
	return r, true
}

type term struct {
	text          []rune
	caseSensitive bool
	inverse       bool
	// exact wants the characters adjacent; word, prefix and suffix imply it.
	exact, word, prefix, suffix bool
}

// parse splits query on spaces. Every term has to match: foo is fuzzy, 'foo a
// substring, 'foo' whole words, ^foo and foo$ anchored, !foo excludes a
// substring and !'foo a fuzzy match. A term ignores case unless it has an
// upper case letter.
func parse(query string) []term {
	var terms []term
	for s := range strings.FieldsSeq(query) {
		t := term{caseSensitive: strings.ToLower(s) != s}
		if rest, ok := strings.CutPrefix(s, "!"); ok {
			s, t.inverse, t.exact = rest, true, true
		}
		if rest, ok := strings.CutSuffix(s, "$"); ok && rest != "" {
			s, t.suffix, t.exact = rest, true, true
		}
		if rest, ok := strings.CutPrefix(s, "'"); ok {
			if word, ok := strings.CutSuffix(rest, "'"); ok && word != "" {
				s, t.word, t.exact = word, true, true
			} else {
				s, t.exact = rest, !t.inverse || t.suffix
			}
		} else if rest, ok := strings.CutPrefix(s, "^"); ok {
			s, t.prefix, t.exact = rest, true, true
		}
		// An operator with nothing after it is a term still being typed.
		if s != "" {
			t.text = []rune(s)
			terms = append(terms, t)
		}
	}
	return terms
}

// namesHost reports whether t begins the full name. Without a dot it is more
// likely to be the start of a repository's name.
func (t term) namesHost(rel string) bool {
	if !slices.Contains(t.text, '.') {
		return false
	}
	t.exact, t.prefix = true, true
	_, _, ok := t.match(newText(rel))
	return ok
}

// match returns the score of the best match and where it starts.
func (t term) match(x text) (score, start int, ok bool) {
	runes := x.runes
	if !t.caseSensitive {
		runes = x.lower
	}
	if !t.exact {
		return bestFuzzy(t.text, runes, x.bonus)
	}
	last := len(runes) - len(t.text)
	for at := range last + 1 {
		if t.prefix && at != 0 || t.suffix && at != last {
			continue
		}
		end := at + len(t.text)
		if !slices.Equal(runes[at:end], t.text) {
			continue
		}
		if t.word && (at > 0 && isWord(runes[at-1]) || end < len(runes) && isWord(runes[end])) {
			continue
		}
		c := begin(x.bonus, at)
		for j := at + 1; j < end; j++ {
			c = extend(c, x.bonus, j)
		}
		if c.score >= score {
			score, start, ok = c.score, at, true
		}
	}
	return score, start, ok
}

// cell is the best way to match the pattern so far within the text so far.
type cell struct {
	ok    bool
	score int
	start int
	// run is how many matched characters end here without a gap.
	run int
}

// bestFuzzy is Smith-Waterman with affine gaps, except that every pattern
// character has to appear. Of equal scores the last one wins, being closer to
// the repository's name.
func bestFuzzy(pattern, runes []rune, bonus []int) (score, start int, ok bool) {
	prev := make([]cell, len(runes))
	row := make([]cell, len(runes))
	for i, p := range pattern {
		var left cell
		inGap := false
		for j, r := range runes {
			var gap, hit cell
			if left.ok {
				gap = cell{ok: true, score: left.score + scoreGapStart, start: left.start}
				if inGap {
					gap.score = left.score + scoreGapExtension
				}
			}
			if r == p {
				switch {
				case i == 0:
					hit = begin(bonus, j)
				case j > 0 && prev[j-1].ok:
					hit = extend(prev[j-1], bonus, j)
				}
			}
			best := gap
			// Even a start that scores less than an earlier one takes over, as
			// in fzf: the tighter match is the likelier one.
			inGap = !hit.ok || i > 0 && hit.score < gap.score
			if !inGap {
				best = hit
			}
			best.score = max(best.score, 0)
			row[j], left = best, best
		}
		prev, row = row, prev
	}
	for _, c := range prev {
		if c.ok && c.score >= score {
			score, start, ok = c.score, c.start, true
		}
	}
	return score, start, ok
}

// begin matches the pattern's first character at j.
func begin(bonus []int, j int) cell {
	return cell{ok: true, score: scoreMatch + bonus[j]*firstCharMultiplier, start: j, run: 1}
}

// extend matches one more character at j after diag, which ends at j-1. A run
// keeps the bonus of its first character until a better boundary restarts it.
func extend(diag cell, bonus []int, j int) cell {
	hit := cell{ok: true, start: diag.start, run: diag.run + 1}
	b := bonus[j]
	if hit.run > 1 {
		if first := bonus[j-hit.run+1]; b >= bonusBoundary && b > first {
			hit.run = 1
		} else {
			b = max(b, first, bonusConsecutive)
		}
	}
	hit.score = diag.score + scoreMatch + b
	return hit
}

type text struct {
	runes []rune
	lower []rune
	// bonus is what matching at each position is worth on top of scoreMatch.
	bonus []int
}

func newText(s string) text {
	x := text{runes: []rune(s)}
	prev := '/'
	for _, r := range x.runes {
		x.lower = append(x.lower, unicode.ToLower(r))
		x.bonus = append(x.bonus, bonusFor(prev, r))
		prev = r
	}
	return x
}

func bonusFor(prev, r rune) int {
	switch {
	case prev == '/':
		return bonusDelimiter
	case !isWord(prev), !isWord(r):
		return bonusBoundary
	case unicode.IsLower(prev) && unicode.IsUpper(r), !unicode.IsNumber(prev) && unicode.IsNumber(r):
		return bonusCamel
	}
	return 0
}

func isWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }
