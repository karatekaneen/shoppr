package web

import (
	"testing"

	"github.com/matryer/is"

	"github.com/karatekaneen/shoppr/internal/store"
)

func TestSortByStoreOrder(t *testing.T) {
	is := is.New(t)
	items := []store.Item{
		{Name: "Mjölk"}, {Name: "Ny vara"}, {Name: "Bananer"}, {Name: "Bröd", Checked: true}, {Name: "Annan ny"},
	}
	order := store.NewStoreOrder([][]string{{"Bananer", "Bröd", "Mjölk"}})

	is.True(sortByStoreOrder(items, order))
	got := make([]string, len(items))
	for i, it := range items {
		got[i] = it.Name
	}
	// Known items by position, then new items in the order they were added,
	// then checked items.
	is.Equal(got, []string{"Bananer", "Mjölk", "Ny vara", "Annan ny", "Bröd"})

	unknown := []store.Item{{Name: "B"}, {Name: "A"}}
	is.True(!sortByStoreOrder(unknown, order)) // nothing learned, nothing changed
	is.Equal(unknown[0].Name, "B")
}
