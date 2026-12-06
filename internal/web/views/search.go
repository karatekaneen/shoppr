package views

import (
	"github.com/karatekaneen/shoppr/internal/fuzzy"
	"github.com/karatekaneen/shoppr/internal/store"
)

// SearchView is the data of the search page of a household.
type SearchView struct {
	Household store.Household
	Query     string
	Results   []SearchResult
}

// SearchResult is an entry that matched, split for highlighting.
type SearchResult struct {
	Entry    store.SearchEntry
	Segments []fuzzy.Segment
}

// SearchURL is the search page of a household.
func SearchURL(householdID int64) string { return householdURL(householdID) + "/search" }

func searchHref(e store.SearchEntry) string {
	switch e.Kind {
	case store.SearchTodoList:
		return TodoURL(e.ID)
	case store.SearchTask:
		return TodoURL(e.ParentID, "tasks", e.ID)
	default:
		return ListURL(e.ParentID)
	}
}

func searchIcon(e store.SearchEntry) string {
	switch e.Kind {
	case store.SearchList:
		return "list"
	case store.SearchTodoList:
		return "todo"
	case store.SearchTask:
		return "check"
	case store.SearchStaple:
		return "basket"
	default:
		return "cart"
	}
}

func searchSub(e store.SearchEntry) string {
	switch e.Kind {
	case store.SearchList:
		return "Inköpslista"
	case store.SearchTodoList:
		return "Att göra-lista"
	case store.SearchTask:
		return "Uppgift i " + e.ParentName
	case store.SearchStaple:
		return "Standardvara på " + e.ParentName
	case store.SearchItem:
		if e.Checked {
			return "I korgen på " + e.ParentName
		}
		return "På " + e.ParentName
	}
	return ""
}
