package money_test

import (
	"testing"

	"github.com/matryer/is"

	"github.com/karatekaneen/shoppr/internal/money"
)

func TestParse(t *testing.T) {
	for in, want := range map[string]int64{
		"1245":        124500,
		"1 245":       124500,
		"1 245":       124500,
		"1245,5":      124550,
		"1245.50":     124550,
		"1 245,05 kr": 124505,
		"89 kr":       8900,
		"89kr":        8900,
		"89:-":        8900,
		"0":           0,
		"1000000":     100000000,
	} {
		t.Run(in, func(t *testing.T) {
			is := is.New(t)
			got, ok, err := money.Parse(in)
			is.NoErr(err)
			is.True(ok)
			is.Equal(got, want)
		})
	}
}

func TestParseEmpty(t *testing.T) {
	is := is.New(t)
	_, ok, err := money.Parse("  ")
	is.NoErr(err)
	is.True(!ok)
}

func TestParseInvalid(t *testing.T) {
	for _, in := range []string{"abc", "-5", "12,345", "1.2.3", ",5", "12,", "1000001", "1e3", "12 kr 50"} {
		t.Run(in, func(t *testing.T) {
			is := is.New(t)
			_, _, err := money.Parse(in)
			is.Equal(err, money.ErrInvalid)
		})
	}
}

func TestFormat(t *testing.T) {
	is := is.New(t)
	is.Equal(money.Format(124500), "1 245 kr")
	is.Equal(money.Format(124550), "1 245,50 kr")
	is.Equal(money.Format(8905), "89,05 kr")
	is.Equal(money.Format(0), "0 kr")
	is.Equal(money.FormatNumber(123456789), "1 234 567,89")
	is.Equal(money.FormatWhole(1299155), "12\u202f992 kr")
	is.Equal(money.FormatWhole(149), "1 kr")
	is.Equal(money.Input(124550), "1245,50")
	is.Equal(money.Input(124500), "1245")
}
