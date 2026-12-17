package dynamodb

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/settings"
	"aws-tui/internal/ui/core"
	"aws-tui/internal/ui/dynamodb/dynamodbfake"
	"aws-tui/internal/ui/uitest"

	"github.com/gdamore/tcell/v2"
)

// newSearchesFixture shows the table users, with the searches kept in the file
func newSearchesFixture(t *testing.T, path string) *searchTabsFixture {
	t.Helper()
	var api = dynamodbfake.New(
		dynamodbfake.WithDescription(newDescriptionWithIndexes()),
		dynamodbfake.WithItems([]map[string]any{{"id": "u1", "status": "active", "age": 31.0}}),
	)
	var serviceCtx = uitest.NewServiceContextWith[awsapi.DynamoDBApi](api)
	serviceCtx.DynamoDBSearchesPath = path
	var page = NewDynamoDBItemsPageView(NewDynamoDBGenericTable(serviceCtx), serviceCtx)
	var f = &searchTabsFixture{page: page, api: api, app: serviceCtx.App}
	uitest.RunApp(t, f.app)
	uitest.OnUI(t, f.app, func() { f.app.SetRoot(page, true) })
	f.openTable(t, "users")
	return f
}

func (f *searchTabsFixture) openTable(t *testing.T, name string) {
	t.Helper()
	uitest.OnUI(t, f.app, func() {
		f.page.LoadTableItems(name)
		f.app.SetFocus(f.page.ItemsTable)
	})
	uitest.Eventually(t, f.app, func() bool {
		return !f.page.ItemsTable.searching && f.page.ItemsTable.tableDescription != nil
	}, "the items of "+name)
}

func (f *searchTabsFixture) enter(t *testing.T, search settings.DynamoDBSearch) {
	t.Helper()
	uitest.OnUI(t, f.app, func() {
		if err := f.page.ItemsTable.searchInputView.SetSearch(search); err != nil {
			t.Errorf("unexpected error: %v", err)
		}
	})
}

func (f *searchTabsFixture) save(t *testing.T) {
	t.Helper()
	uitest.OnUI(t, f.app, f.page.SaveSearch)
}

func (f *searchTabsFixture) captureInfo(t *testing.T) chan string {
	t.Helper()
	var callback, received = uitest.CaptureErrors()
	uitest.OnUI(t, f.app, func() { f.page.SearchesView.InfoMessageCallback = callback })
	return received
}

func rowsOf[T any](t *testing.T, f *searchTabsFixture, table *core.SelectableTable[T]) []string {
	t.Helper()
	var rows []string
	uitest.OnUI(t, f.app, func() {
		for row := 1; row < table.GetTable().GetRowCount(); row++ {
			rows = append(rows, table.GetCellText(row, 0))
		}
	})
	return rows
}

func assertRows(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) || (len(want) > 0 && !reflect.DeepEqual(got, want)) {
		t.Errorf("rows = %q, want %q", got, want)
	}
}

var fullSearch = settings.DynamoDBSearch{
	Index: "byScore", Key: "u1", SortCondition: "between", SortValue: "1", SortValue2: "5",
	Filters: []settings.DynamoDBFilter{
		{Attribute: "age", Type: "number", Condition: "between", Value: "18", Value2: "40"},
		{Attribute: "gone", Type: "string", Condition: "nexists"},
	},
	Attributes: "id,age", StrongRead: true, Descending: true,
}

func TestSearchInputView__SearchIsWhatWasSet(t *testing.T) {
	var view = NewDynamoDBSearchInputView(uitest.NewAppContext())
	view.SetKeySchema(newDescriptionWithIndexes())
	for _, search := range []settings.DynamoDBSearch{fullSearch, {}, {Index: "byEmail", Key: "a@b.c"}} {
		if err := view.SetSearch(search); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got := view.Search(); !reflect.DeepEqual(got, search) {
			t.Errorf("search = %+v, want %+v", got, search)
		}
	}
}

func TestSearchInputView__SearchTheTableCantDoIsAnError(t *testing.T) {
	var view = NewDynamoDBSearchInputView(uitest.NewAppContext())
	view.SetKeySchema(newTypedDescription("S", "N"))
	view.pkInput.SetText("kept")

	var err = view.SetSearch(settings.DynamoDBSearch{Index: "byGone", Key: "x"})
	if err == nil || !strings.Contains(err.Error(), "no index byGone") || view.pkInput.GetText() != "kept" {
		t.Errorf("error, key = %v, %q, want no index and the form as it was", err, view.pkInput.GetText())
	}
	for _, search := range []settings.DynamoDBSearch{
		{Key: "x", SortCondition: "begins", SortValue: "1"},
		{Filters: []settings.DynamoDBFilter{{Attribute: "age", Type: "number", Condition: "contains", Value: "1"}}},
	} {
		if err := view.SetSearch(search); err == nil {
			t.Errorf("%+v: expected an error", search)
		}
	}
}

func TestSearches__SavedSearchIsThereNextTimeForItsTable(t *testing.T) {
	var path = filepath.Join(t.TempDir(), "dynamodb-searches.json")
	var f = newSearchesFixture(t, path)
	var infos = f.captureInfo(t)
	var named = fullSearch
	named.Name = "scores"
	f.enter(t, named)
	f.save(t)
	if got := uitest.AwaitError(t, infos); got != `Saved the search "scores"` {
		t.Errorf("message = %q", got)
	}

	var next = newSearchesFixture(t, path)
	assertRows(t, rowsOf(t, next, next.page.SearchesView.SavedTable.SelectableTable), "scores")
	next.openTable(t, "orders")
	assertRows(t, rowsOf(t, next, next.page.SearchesView.SavedTable.SelectableTable))
	next.openTable(t, "users")

	next.focusSaved(t)
	uitest.PressKey(t, next.app, tcell.KeyEnter)
	uitest.OnUI(t, next.app, func() {
		if got := next.page.ItemsTable.searchInputView.Search(); !reflect.DeepEqual(got, fullSearch) {
			t.Errorf("opened %+v, want %+v", got, fullSearch)
		}
	})
	if got := next.currentTab(t); got != DdbTabNameSearch {
		t.Errorf("tab = %q, want the form", got)
	}
	if got := len(next.api.Queries()); got != 0 {
		t.Errorf("queries = %d, want none until it is run", got)
	}
}

func (f *searchTabsFixture) focusSaved(t *testing.T) {
	t.Helper()
	uitest.OnUI(t, f.app, func() {
		f.page.TabView.SwitchToTab(DdbTabNameSearches)
		f.app.SetFocus(f.page.SearchesView.SavedTable)
	})
}

func TestSearches__SearchThatCantBeSavedIsAnError(t *testing.T) {
	var path = filepath.Join(t.TempDir(), "dynamodb-searches.json")
	var f = newSearchesFixture(t, path)
	var received = f.captureErrors(t)

	for _, tt := range []struct {
		search settings.DynamoDBSearch
		want   string
	}{
		{settings.DynamoDBSearch{Key: "u1"}, "Enter a name"},
		{settings.DynamoDBSearch{Name: "a", SortCondition: "eq", SortValue: "1"}, "needs one for the key id"},
		{settings.DynamoDBSearch{Name: "a", Index: "byEmail", StrongRead: true}, "strong consistency"},
	} {
		f.enter(t, tt.search)
		f.save(t)
		if got := uitest.AwaitError(t, received); !strings.Contains(got, tt.want) {
			t.Errorf("error = %q, want %q in it", got, tt.want)
		}
	}
	assertRows(t, rowsOf(t, f, f.page.SearchesView.SavedTable.SelectableTable))
}

func TestSearches__DeletedSearchIsNotKept(t *testing.T) {
	var path = filepath.Join(t.TempDir(), "dynamodb-searches.json")
	var f = newSearchesFixture(t, path)
	var infos = f.captureInfo(t)
	f.enter(t, settings.DynamoDBSearch{Name: "mine", Key: "u1"})
	f.save(t)
	uitest.AwaitError(t, infos)
	f.focusSaved(t)

	f.pressRune(t, core.APP_KEY_BINDINGS.RemoveItem)
	assertRows(t, rowsOf(t, f, f.page.SearchesView.SavedTable.SelectableTable), "mine")
	uitest.PressKey(t, f.app, core.APP_KEY_BINDINGS.ViewFocusRight)
	uitest.PressKey(t, f.app, tcell.KeyEnter)

	assertRows(t, rowsOf(t, f, f.page.SearchesView.SavedTable.SelectableTable))
	if kept, err := settings.LoadDynamoDBSearches(path); err != nil || len(kept.Tables) != 0 {
		t.Errorf("kept = %+v, %v, want none", kept, err)
	}
}

func TestSearches__SearchesRunAreListedLatestFirstAndNotInTheFile(t *testing.T) {
	var path = filepath.Join(t.TempDir(), "dynamodb-searches.json")
	var f = newSearchesFixture(t, path)
	var run = func(key string) {
		f.enter(t, settings.DynamoDBSearch{Name: "named " + key, Key: key})
		uitest.OnUI(t, f.app, f.page.ItemsTable.RunSearch)
		f.awaitSearch(t, fmt.Sprintf("Query: id = %q", key))
	}
	run("u1")
	run("u2[x]")
	run("u1")

	var recent = f.page.SearchesView.RecentTable
	uitest.OnUI(t, f.app, func() {
		if got := recent.GetTable().GetRowCount(); got != 3 {
			t.Errorf("rows = %d, want the headings and 2 searches", got)
		}
		if got := recent.GetPrivateData(1, 0).search; got.Key != "u1" || got.Name != "" {
			t.Errorf("first = %+v, want u1", got)
		}
	})
	if kept, err := settings.LoadDynamoDBSearches(path); err != nil || len(kept.Tables) != 0 {
		t.Errorf("kept = %+v, %v, want none", kept, err)
	}

	f.openTable(t, "orders")
	assertRows(t, rowsOf(t, f, recent))
}

func TestSearches__RunKeyRunsTheSelectedSearch(t *testing.T) {
	var f = newSearchesFixture(t, "")
	f.selectCell(t, 1, "status")
	f.pressRune(t, filterByCellKey)
	f.awaitSearch(t, `Scan: status = "active"`)
	f.pressRune(t, clearSearchKey)
	f.awaitSearch(t, "")

	uitest.OnUI(t, f.app, func() {
		f.page.TabView.SwitchToTab(DdbTabNameSearches)
		f.app.SetFocus(f.page.SearchesView.RecentTable)
	})
	uitest.PressKey(t, f.app, core.APP_KEY_BINDINGS.RunQuery)

	f.awaitSearch(t, `Scan: status = "active"`)
}

func TestRecentSearches__KeepsTheLatest(t *testing.T) {
	var recent = recentSearches{tables: map[string][]recentSearch{}}
	for i := range maxRecentSearches + 5 {
		recent.add("users", recentSearch{search: settings.DynamoDBSearch{Key: fmt.Sprint(i)}})
	}

	var got = recent.tables["users"]
	if len(got) != maxRecentSearches || got[0].search.Key != fmt.Sprint(maxRecentSearches+4) {
		t.Errorf("recent = %d, first %+v, want the latest %d", len(got), got[0], maxRecentSearches)
	}
}
