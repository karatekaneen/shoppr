// Package fuzzy matches short queries against names, e.g. "mjk" finds
// "Mjölk" and "hvtmjl" finds "Havremjölk". It is the server's twin of
// static/fuzzy.js and scores matches the same way: every query letter must
// appear in order, word starts and consecutive letters score higher, and
// case and diacritics are ignored.
package fuzzy

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"unicode"
)

const (
	scoreMatch       = 1
	bonusWordStart   = 8
	bonusFirstChar   = 4
	bonusConsecutive = 6
	penaltyGap       = 1
	penaltyLength    = 0.05
)

// Match is how well a query matched a target.
type Match struct {
	Score float64
	// Indices are the positions of the matched runes in the target.
	Indices []int
}

// folded maps letters with diacritics to their base letter.
var folded = map[rune]rune{}

func init() {
	for base, variants := range map[rune]string{
		'a': "àáâãäåāăą", 'c': "çćĉċč", 'd': "ďđ", 'e': "èéêëēĕėęě", 'g': "ĝğġģ",
		'h': "ĥħ", 'i': "ìíîïĩīĭįı", 'j': "ĵ", 'k': "ķ", 'l': "ĺļľŀł", 'n': "ñńņňŉ",
		'o': "òóôõöøōŏő", 'r': "ŕŗř", 's': "śŝşšß", 't': "ţťŧ", 'u': "ùúûüũūŭůűų",
		'w': "ŵ", 'y': "ýÿŷ", 'z': "źżž",
	} {
		for _, v := range variants {
			folded[v] = base
		}
	}
}

// fold lower-cases a rune and strips its diacritics.
func fold(r rune) rune {
	r = unicode.ToLower(r)
	if f, ok := folded[r]; ok {
		return f
	}
	return r
}

func isWordStart(text []rune, j int) bool {
	if j == 0 {
		return true
	}
	p := text[j-1]
	return !unicode.IsLetter(p) && !unicode.IsDigit(p)
}

// Score matches query against target. It reports false when some query
// letter cannot be found in order.
func Score(query, target string) (Match, bool) {
	var q []rune
	for _, r := range query {
		if !unicode.IsSpace(r) {
			q = append(q, fold(r))
		}
	}
	original := []rune(target)
	t := make([]rune, len(original))
	for i, r := range original {
		t[i] = fold(r)
	}
	m, n := len(q), len(t)
	if m == 0 || m > n {
		return Match{}, false
	}

	inf := math.Inf(-1)
	best := make([][]float64, m)
	from := make([][]int, m)
	for i := range best {
		best[i] = make([]float64, n)
		from[i] = make([]int, n)
		for j := range best[i] {
			best[i][j], from[i][j] = inf, -1
		}
	}
	for i := range m {
		for j := i; j < n; j++ {
			if t[j] != q[i] {
				continue
			}
			charScore := float64(scoreMatch)
			if isWordStart(t, j) {
				charScore += bonusWordStart
			}
			if j == 0 {
				charScore += bonusFirstChar
			}
			if i == 0 {
				best[i][j] = charScore - penaltyGap*float64(min(j, 3))*0.5
				continue
			}
			for k := i - 1; k < j; k++ {
				prev := best[i-1][k]
				if prev == inf {
					continue
				}
				gap := j - k - 1
				step := float64(bonusConsecutive)
				if gap > 0 {
					step = -penaltyGap * float64(min(gap, 3))
				}
				if s := prev + charScore + step; s > best[i][j] {
					best[i][j], from[i][j] = s, k
				}
			}
		}
	}

	end := -1
	for j := range n {
		if best[m-1][j] > inf && (end < 0 || best[m-1][j] > best[m-1][end]) {
			end = j
		}
	}
	if end < 0 {
		return Match{}, false
	}
	indices := make([]int, m)
	for i, j := m-1, end; i >= 0; i-- {
		indices[i] = j
		j = from[i][j]
	}
	return Match{Score: best[m-1][end] - penaltyLength*float64(n), Indices: indices}, true
}

// Result is a candidate that matched, with its match.
type Result[T any] struct {
	Item T
	Match
}

// Search returns up to limit candidates whose name matches query, best first.
// Candidates are expected in order of relevance, which breaks ties.
func Search[T any](query string, candidates []T, name func(T) string, limit int) []Result[T] {
	if strings.TrimSpace(query) == "" {
		return nil
	}
	type ranked struct {
		Result[T]
		order int
	}
	var found []ranked
	for i, c := range candidates {
		if m, ok := Score(query, name(c)); ok {
			found = append(found, ranked{Result[T]{c, m}, i})
		}
	}
	slices.SortStableFunc(found, func(a, b ranked) int {
		if c := cmp.Compare(b.Score, a.Score); c != 0 {
			return c
		}
		return cmp.Compare(a.order, b.order)
	})
	out := make([]Result[T], 0, min(limit, len(found)))
	for _, f := range found[:min(limit, len(found))] {
		out = append(out, f.Result)
	}
	return out
}

// Segment is a run of a name that did or did not match, for highlighting.
type Segment struct {
	Text string
	Hit  bool
}

// Segments splits name into runs of matched and unmatched runes.
func Segments(name string, indices []int) []Segment {
	hits := map[int]bool{}
	for _, i := range indices {
		hits[i] = true
	}
	var out []Segment
	for i, r := range []rune(name) {
		if n := len(out); n > 0 && out[n-1].Hit == hits[i] {
			out[n-1].Text += string(r)
			continue
		}
		out = append(out, Segment{string(r), hits[i]})
	}
	return out
}
