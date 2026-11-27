// Package money parses and formats Swedish kronor amounts stored in öre.
package money

import (
	"errors"
	"strconv"
	"strings"
	"unicode"
)

// ErrInvalid is returned for input that is not an amount.
var ErrInvalid = errors.New("invalid amount")

// maxOre caps amounts at one million kronor, far above any grocery bill.
const maxOre = 1_000_000_00

// Parse reads an amount in kronor written the way people type it, e.g.
// "1245", "1 245,50", "1245.5" or "1 245 kr", and returns it in öre. An empty
// string returns ok == false and no error, since the amount is optional.
func Parse(s string) (ore int64, ok bool, err error) {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(s, "sek"), "kr"))
	s = strings.TrimSuffix(s, ":-")
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == ' ' || r == ' ' {
			return -1
		}
		return r
	}, s)
	if s == "" {
		return 0, false, nil
	}

	whole, frac, hasFrac := strings.Cut(strings.ReplaceAll(s, ",", "."), ".")
	if whole == "" || strings.Contains(frac, ".") || (hasFrac && (frac == "" || len(frac) > 2)) {
		return 0, false, ErrInvalid
	}
	for _, part := range []string{whole, frac} {
		for _, r := range part {
			if r < '0' || r > '9' {
				return 0, false, ErrInvalid
			}
		}
	}

	kr, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || kr > maxOre/100 {
		return 0, false, ErrInvalid
	}
	var o int64
	if hasFrac {
		if len(frac) == 1 {
			frac += "0"
		}
		o, _ = strconv.ParseInt(frac, 10, 64)
	}
	total := kr*100 + o
	if total > maxOre {
		return 0, false, ErrInvalid
	}
	return total, true, nil
}

// Format formats öre as kronor with Swedish digit grouping, e.g. "1 245 kr"
// or "1 245,50 kr". Whole kronor are shown without decimals.
func Format(ore int64) string {
	return FormatNumber(ore) + " kr"
}

// FormatWhole formats öre rounded to whole kronor, e.g. "12 992 kr". Use it
// for sums and averages, where öre are noise.
func FormatWhole(ore int64) string {
	return group((ore+50)/100) + " kr"
}

// FormatNumber formats öre like Format but without the currency.
func FormatNumber(ore int64) string {
	sign := ""
	if ore < 0 {
		sign, ore = "-", -ore
	}
	s := sign + group(ore/100)
	if rest := ore % 100; rest != 0 {
		s += "," + strconv.FormatInt(rest/10, 10) + strconv.FormatInt(rest%10, 10)
	}
	return s
}

// Input formats öre for an input field, e.g. "1245,5" → "1245,50".
func Input(ore int64) string {
	s := strconv.FormatInt(ore/100, 10)
	if rest := ore % 100; rest != 0 {
		s += "," + strconv.FormatInt(rest/10, 10) + strconv.FormatInt(rest%10, 10)
	}
	return s
}

// group inserts a narrow no-break space between groups of thousands.
func group(n int64) string {
	digits := strconv.FormatInt(n, 10)
	var b strings.Builder
	for i, d := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteRune(' ')
		}
		b.WriteRune(d)
	}
	return b.String()
}
