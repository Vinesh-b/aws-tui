package core

import (
	"slices"
	"testing"

	"github.com/gdamore/tcell/v2"
)

type testQuery struct {
	name string
	text string
}

// newSavedQueriesTest is a table with the queries a, b and c, and what it last
// had kept
func newSavedQueriesTest() (*SavedQueriesTable[testQuery], *[]testQuery) {
	var kept []testQuery
	var table = NewSavedQueriesTable(func(query testQuery) string { return query.name }, newTestAppContext())
	table.SetChangedFunc(func(queries []testQuery) { kept = queries })
	for _, name := range []string{"c", "a", "b"} {
		table.Save(testQuery{name, "query " + name})
	}
	return table, &kept
}

func TestSavedQueriesTable__KeepsQueriesInTheOrderOfTheirNames(t *testing.T) {
	var _, kept = newSavedQueriesTest()

	if want := []testQuery{{"a", "query a"}, {"b", "query b"}, {"c", "query c"}}; !slices.Equal(*kept, want) {
		t.Errorf("kept = %v, want %v", *kept, want)
	}
}

func TestSavedQueriesTable__ShowingThoseThatWereKeptDoesNotKeepThemAgain(t *testing.T) {
	var table = NewSavedQueriesTable(func(query testQuery) string { return query.name }, newTestAppContext())
	table.SetChangedFunc(func(queries []testQuery) { t.Errorf("kept %v", queries) })

	table.SetQueries([]testQuery{{"a", "query a"}})

	if got := table.GetCellText(1, 0); got != "a" {
		t.Errorf("row = %q, want a", got)
	}
}

func TestSavedQueriesTable__ReplacesOnlyOnceConfirmed(t *testing.T) {
	var table, kept = newSavedQueriesTest()
	var replace func()
	var asked string
	table.SetConfirmFunc(func(title string, message string, confirmLabel string, action func()) {
		asked, replace = message, action
	})

	table.Save(testQuery{"b", "query b"})
	if asked != "" {
		t.Errorf("asked %q for a query that is the same", asked)
	}

	table.Save(testQuery{"b", "new"})
	if asked != `Replace the saved query "b"?` {
		t.Fatalf("asked %q", asked)
	}
	if (*kept)[1].text != "query b" {
		t.Error("the query was replaced before that was confirmed")
	}

	replace()
	if want := []testQuery{{"a", "query a"}, {"b", "new"}, {"c", "query c"}}; !slices.Equal(*kept, want) {
		t.Errorf("kept = %v, want %v", *kept, want)
	}
}

func TestSavedQueriesTable__DeletesTheSelectedOneWhenFiltered(t *testing.T) {
	var table, kept = newSavedQueriesTest()
	table.SetSearchText("c")
	if got := table.GetCellText(1, 0); got != "c" {
		t.Fatalf("first row = %q, want only c shown", got)
	}

	table.GetTable().InputHandler()(
		tcell.NewEventKey(tcell.KeyRune, APP_KEY_BINDINGS.RemoveItem, tcell.ModNone), nil,
	)

	if want := []testQuery{{"a", "query a"}, {"b", "query b"}}; !slices.Equal(*kept, want) {
		t.Errorf("kept = %v, want %v", *kept, want)
	}
}
