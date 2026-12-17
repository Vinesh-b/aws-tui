package dynamodb

import (
	"slices"
	"strings"
	"testing"

	"aws-tui/internal/ui/core"
	"aws-tui/internal/ui/uitest"
)

// selectCell moves to the attribute of the item in the row
func (f *searchTabsFixture) selectCell(t *testing.T, row int, attribute string) {
	t.Helper()
	uitest.OnUI(t, f.app, func() {
		var column, ok = f.page.ItemsTable.attributeIdxMap[attribute]
		if !ok {
			t.Errorf("no column %q", attribute)
		}
		f.page.ItemsTable.GetTable().Select(row, column)
	})
}

// awaitSearch waits for the results of the search, which the title names
func (f *searchTabsFixture) awaitSearch(t *testing.T, summary string) {
	t.Helper()
	uitest.Eventually(t, f.app, func() bool {
		return f.page.ItemsTable.shownSummary == summary && !f.page.ItemsTable.searching
	}, "the results of "+summary)
}

func (f *searchTabsFixture) captureErrors(t *testing.T) chan string {
	t.Helper()
	var callback, received = uitest.CaptureErrors()
	uitest.OnUI(t, f.app, func() { f.page.ItemsTable.ErrorMessageCallback = callback })
	return received
}

func TestItemsTable__FilterByCellNarrowsTheSearch(t *testing.T) {
	var f = newSearchTabsFixture(t,
		map[string]any{"id": "u1", "status": "active", "age": 31.0, "admin": true},
		map[string]any{"id": "u2", "status": "active"},
	)

	f.selectCell(t, 1, "status")
	f.pressRune(t, filterByCellKey)
	f.awaitSearch(t, `Scan: status = "active"`)

	f.selectCell(t, 1, "age")
	f.pressRune(t, filterByCellKey)
	f.awaitSearch(t, `Scan: status = "active" and age = 31`)

	f.selectCell(t, 1, "admin")
	f.pressRune(t, filterByCellKey)
	f.awaitSearch(t, `Scan: status = "active" and age = 31 and admin = true`)

	if f.focused(t) != f.page.ItemsTable.GetTable() {
		t.Error("expected the focus to stay on the items")
	}
}

func TestItemsTable__FilterByBlankCellFindsItemsWithoutTheAttribute(t *testing.T) {
	var f = newSearchTabsFixture(t, map[string]any{"id": "u1", "age": 31.0}, map[string]any{"id": "u2"})

	f.selectCell(t, 2, "age")
	f.pressRune(t, filterByCellKey)

	f.awaitSearch(t, "Scan: age not exists")
}

func TestItemsTable__FilterByTheSameAttributeReplacesItsValue(t *testing.T) {
	var f = newSearchTabsFixture(t,
		map[string]any{"id": "u1", "status": "active"}, map[string]any{"id": "u2", "status": "closed"},
	)

	f.selectCell(t, 1, "status")
	f.pressRune(t, filterByCellKey)
	f.awaitSearch(t, `Scan: status = "active"`)
	f.selectCell(t, 2, "status")
	f.pressRune(t, filterByCellKey)

	f.awaitSearch(t, `Scan: status = "closed"`)
}

func TestItemsTable__FilterAfterClearingStartsAgain(t *testing.T) {
	var f = newSearchTabsFixture(t, map[string]any{"id": "u1", "status": "active", "age": 31.0})
	f.selectCell(t, 1, "status")
	f.pressRune(t, filterByCellKey)
	f.awaitSearch(t, `Scan: status = "active"`)
	f.pressRune(t, clearSearchKey)
	f.awaitSearch(t, "")

	f.selectCell(t, 1, "age")
	f.pressRune(t, filterByCellKey)

	f.awaitSearch(t, "Scan: age = 31")
}

func TestItemsTable__FilterByTheSortKeyOfAQueryIsAKeyCondition(t *testing.T) {
	var f = newSearchTabsFixture(t, map[string]any{"id": "u1", "ts": "2024", "age": 31.0})
	f.selectCell(t, 1, "id")
	f.pressRune(t, queryByCellKey)
	f.awaitSearch(t, `Query: id = "u1"`)

	f.selectCell(t, 1, "ts")
	f.pressRune(t, filterByCellKey)
	f.awaitSearch(t, `Query: id = "u1" and ts = "2024"`)

	f.selectCell(t, 1, "age")
	f.pressRune(t, filterByCellKey)
	f.awaitSearch(t, `Query: id = "u1" and ts = "2024", filter: age = 31`)
}

func TestItemsTable__QueryByCellStartsANewSearchOnTheIndex(t *testing.T) {
	var f = newSearchTabsFixture(t, map[string]any{"id": "u1", "team": "dev", "status": "active"})
	f.selectCell(t, 1, "status")
	f.pressRune(t, filterByCellKey)
	f.awaitSearch(t, `Scan: status = "active"`)

	f.selectCell(t, 1, "team")
	f.pressRune(t, queryByCellKey)

	f.awaitSearch(t, `Query byTeam: team = "dev"`)
	if got := f.api.QueriedIndexes(); !slices.Equal(got, []string{"byTeam"}) {
		t.Errorf("queried indexes = %q, want byTeam", got)
	}
}

func TestItemsTable__CellsThatCantBeSearchedByAreErrors(t *testing.T) {
	var item = map[string]any{
		"id": "u1", "status": "active", "tags": []any{"a"}, "gone": nil, "blank": "", "padded": " a ",
		"lines": "a\nb", "long": 12345678901234567890.0, "data": []byte("hi"), "email": 5.0,
		"a.b": "x",
	}
	var f = newSearchTabsFixture(t, item, map[string]any{"id": "u2", "team": "dev"})
	uitest.OnUI(t, f.app, func() {
		for i := range f.page.ItemsTable.searchInputView.indexes {
			f.page.ItemsTable.searchInputView.indexes[i].pkType = "S"
		}
	})
	var received = f.captureErrors(t)

	for _, tt := range []struct {
		attribute string
		key       rune
		want      string
	}{
		{"tags", filterByCellKey, "tags is a list, map or set"},
		{"gone", filterByCellKey, "gone is null"},
		{"blank", filterByCellKey, "blank is an empty string"},
		{"padded", filterByCellKey, "spaces around it"},
		{"lines", filterByCellKey, "line breaks"},
		{"long", filterByCellKey, "long has more digits than are shown"},
		{"data", filterByCellKey, "data is binary"},
		{"a.b", filterByCellKey, "a.b can't be searched by"},
		{"status", queryByCellKey, "status isn't the partition key of the table or of an index"},
		{"team", queryByCellKey, "The item has no team"},
		{"email", queryByCellKey, "email is a number here, but the index only has items where it is a string"},
	} {
		f.selectCell(t, 1, tt.attribute)
		f.pressRune(t, tt.key)
		if got := uitest.AwaitError(t, received); !strings.Contains(got, tt.want) {
			t.Errorf("%s: error = %q, want %q in it", tt.attribute, got, tt.want)
		}
	}
	if scans, queries := len(f.api.Scans()), len(f.api.Queries()); scans != 1 || queries != 0 {
		t.Errorf("scans, queries = %d, %d, want only the first scan", scans, queries)
	}
}

func TestSearchText__NumbersAreExactOrRefused(t *testing.T) {
	for _, tt := range []struct {
		value float64
		want  string
	}{
		{0, "0"}, {-31, "-31"}, {0.1, "0.1"}, {0.0001, "0.0001"},
		{1765000000123456, "1765000000123456"}, {1 << 53, ""}, {1e20, ""}, {0.12345678901234567, ""},
	} {
		var text, _, err = searchText("n", tt.value)
		if text != tt.want || (err != nil) != (tt.want == "") {
			t.Errorf("%v = %q, %v, want %q", tt.value, text, err, tt.want)
		}
	}
}

func TestItemsTable__CellKeysAreTypedWhileFinding(t *testing.T) {
	var f = newSearchTabsFixture(t, map[string]any{"id": "u1"})

	f.pressRune(t, core.APP_KEY_BINDINGS.Find)
	f.pressRune(t, filterByCellKey)
	f.pressRune(t, queryByCellKey)

	if scans, queries := len(f.api.Scans()), len(f.api.Queries()); scans != 1 || queries != 0 {
		t.Errorf("scans, queries = %d, %d, want only the first scan", scans, queries)
	}
}
