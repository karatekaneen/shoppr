package fuzzy

import (
	"testing"

	"github.com/matryer/is"
)

func TestScore(t *testing.T) {
	is := is.New(t)
	m, ok := Score("hmj", "Havremjölk")
	is.True(ok)
	is.Equal(m.Indices, []int{0, 5, 6})
	_, ok = Score("mjolk", "Mjölk") // diacritics are ignored
	is.True(ok)
	_, ok = Score("ÖL", "öl")
	is.True(ok)
	_, ok = Score("kml", "Mjölk") // letters out of order
	is.True(!ok)
	_, ok = Score("", "Mjölk")
	is.True(!ok)

	// Word starts and runs of letters beat scattered letters.
	start, _ := Score("st", "Städa trappan")
	scattered, _ := Score("st", "Testa")
	is.True(start.Score > scattered.Score)
}

func TestSearch(t *testing.T) {
	is := is.New(t)
	names := []string{"Mjölk", "Havremjölk", "Mjukost", "Bröd"}
	got := Search("mjl", names, func(s string) string { return s }, 2)
	is.Equal(len(got), 2)
	is.Equal(got[0].Item, "Mjölk") // the shortest, closest match first
	is.Equal(len(Search("  ", names, func(s string) string { return s }, 5)), 0)
}

func TestSegments(t *testing.T) {
	is := is.New(t)
	is.Equal(Segments("Mjölk", []int{0, 1}), []Segment{{"Mj", true}, {"ölk", false}})
}
