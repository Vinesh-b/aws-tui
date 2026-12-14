package athena

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/settings"
	"aws-tui/internal/ui/athena/athenafake"
	"aws-tui/internal/ui/core"
	"aws-tui/internal/ui/uitest"

	"github.com/gdamore/tcell/v2"
)

// showQueryPageWithFile is showQueryPage with the queries kept in the file
func showQueryPageWithFile(t *testing.T, path string) *QueryPageView {
	t.Helper()
	var serviceCtx = uitest.NewServiceContextWith[awsapi.AthenaApi](athenafake.New(sourceOptions()...))
	serviceCtx.AthenaQueriesPath = path
	var view = NewQueryPageView(NewQueryInputView(serviceCtx), NewQueryResultsTable(serviceCtx), serviceCtx)
	uitest.ShowPage(t, serviceCtx.App, view)
	serviceCtx.App.Draw()
	return view
}

func saveQuery(t *testing.T, view *QueryPageView, name string, query string) {
	t.Helper()
	uitest.OnUI(t, view.serviceCtx.App, func() {
		view.QueryView.nameInput.SetText(name)
		view.QueryView.queryTextArea.SetText(query, false)
		view.QueryView.SaveQuery()
	})
}

// confirm moves from the cancel button, which has the focus first, to the
// other one and presses it
func confirm(t *testing.T, view *QueryPageView) {
	t.Helper()
	uitest.PressKey(t, view.serviceCtx.App, core.APP_KEY_BINDINGS.ViewFocusRight)
	uitest.PressKey(t, view.serviceCtx.App, tcell.KeyEnter)
}

func keptQueries(t *testing.T, path string) settings.AthenaQueries {
	t.Helper()
	var kept, err = settings.LoadAthenaQueries(path)
	if err != nil {
		t.Fatal(err)
	}
	return kept
}

func TestSavedQueries__AreKeptByNameWithWhereTheyRun(t *testing.T) {
	var path = filepath.Join(t.TempDir(), "athena-queries.json")
	var view = showQueryPageWithFile(t, path)
	awaitTables(t, view, "events")

	saveQuery(t, view, "z", "SELECT 1")
	saveQuery(t, view, "a", "SELECT 2")
	pick(t, view, view.QueryView.DatabaseView, "sales")
	saveQuery(t, view, "z", " SELECT 3\n")
	confirm(t, view)

	uitest.OnUI(t, view.serviceCtx.App, func() {
		uitest.AssertTableRows(t, view.QueryView.SavedTable, []core.TableRow{{"Name"}, {"a"}, {"z"}})
	})
	var want = []settings.AthenaQuery{
		{Name: "a", Query: "SELECT 2", Catalog: "AwsDataCatalog", Database: "default"},
		{Name: "z", Query: "SELECT 3", Catalog: "AwsDataCatalog", Database: "sales"},
	}
	if got := keptQueries(t, path).Saved; !slices.Equal(got, want) {
		t.Errorf("kept = %+v, want %+v", got, want)
	}
}

func TestSavedQueries__SavingNeedsANameAndAQuery(t *testing.T) {
	var path = filepath.Join(t.TempDir(), "athena-queries.json")
	var view = showQueryPageWithFile(t, path)
	var received = captureErrors(t, view)

	saveQuery(t, view, " ", "SELECT 1")
	if got := uitest.AwaitError(t, received); got != "Enter a name to save the query as" {
		t.Errorf("message = %q", got)
	}
	saveQuery(t, view, "a", " ")
	if got := uitest.AwaitError(t, received); got != "The query is empty" {
		t.Errorf("message = %q", got)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("a file was written for queries that were not saved")
	}
}

func TestSavedQueries__OpeningOnePutsItInWithItsDataSourceAndDatabase(t *testing.T) {
	var tests = []struct {
		name  string
		query settings.AthenaQuery
		// tables are those of the database that is then picked
		tables []string
	}{
		{"another database", settings.AthenaQuery{Catalog: "AwsDataCatalog", Database: "sales"}, []string{"customers", "orders"}},
		{"another data source", settings.AthenaQuery{Catalog: "redshift", Database: "warehouse"}, []string{"stock"}},
		{"a data source that is gone", settings.AthenaQuery{Catalog: "gone", Database: "gone"}, []string{"events"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var path = filepath.Join(t.TempDir(), "athena-queries.json")
			tt.query.Name, tt.query.Query = "mine", "SELECT 1"
			if err := settings.SaveAthenaQueries(path, settings.AthenaQueries{Saved: []settings.AthenaQuery{tt.query}}); err != nil {
				t.Fatal(err)
			}
			var view = showQueryPageWithFile(t, path)
			awaitTables(t, view, "events")

			uitest.OnUI(t, view.serviceCtx.App, func() { uitest.PressEnter(view.QueryView.SavedTable) })

			awaitTables(t, view, tt.tables...)
			assertQuery(t, view, "SELECT 1")
			uitest.OnUI(t, view.serviceCtx.App, func() {
				if got := view.QueryView.nameInput.GetText(); got != "mine" {
					t.Errorf("name = %q, want that of the query so it can be replaced", got)
				}
			})
		})
	}
}

func TestSavedQueries__DeletingForgetsTheSelectedOneWhenSorted(t *testing.T) {
	var path = filepath.Join(t.TempDir(), "athena-queries.json")
	var view = showQueryPageWithFile(t, path)
	saveQuery(t, view, "a", "SELECT 1")
	saveQuery(t, view, "b", "SELECT 2")
	saveQuery(t, view, "c", "SELECT 3")

	uitest.OnUI(t, view.serviceCtx.App, func() {
		var table = view.QueryView.SavedTable
		// Sorted the other way, c is first
		table.CycleSort(0)
		table.CycleSort(0)
		table.Select(1, 0)
		uitest.PressTableRune(table, core.APP_KEY_BINDINGS.RemoveItem)
	})
	confirm(t, view)

	var names []string
	for _, query := range keptQueries(t, path).Saved {
		names = append(names, query.Name)
	}
	if !slices.Equal(names, []string{"a", "b"}) {
		t.Errorf("kept = %v, want a and b", names)
	}
}

func TestSavedQueries__TheLastQueryRunComesBackNextTime(t *testing.T) {
	var path = filepath.Join(t.TempDir(), "athena-queries.json")
	var view = showQueryPageWithFile(t, path)
	awaitTables(t, view, "events")
	pick(t, view, view.QueryView.CatalogView, "redshift")
	awaitTables(t, view, "stock")
	runQuery(t, view, "SELECT * FROM stock")
	if got := keptQueries(t, path).Last.Query; got != "SELECT * FROM stock" {
		t.Fatalf("last = %q, want the query run", got)
	}

	var next = showQueryPageWithFile(t, path)

	awaitTables(t, next, "stock")
	assertQuery(t, next, "SELECT * FROM stock")
}

func TestSavedQueries__AreNotReplacedOrDeletedUntilConfirmed(t *testing.T) {
	var path = filepath.Join(t.TempDir(), "athena-queries.json")
	var view = showQueryPageWithFile(t, path)
	var app = view.serviceCtx.App
	awaitTables(t, view, "events")
	saveQuery(t, view, "mine", "SELECT 1")
	// Saving it as it is replaces nothing, so it isn't asked
	saveQuery(t, view, "mine", "SELECT 1")
	uitest.OnUI(t, app, func() {
		app.SetFocus(view.QueryView.SavedTable)
		if !view.MainPage.HasFocus() {
			t.Error("asked to replace a query with itself")
		}
	})
	var want = keptQueries(t, path).Saved

	var tests = []struct {
		name   string
		action func()
		cancel tcell.Key
	}{
		{"replace, with the button", view.QueryView.SaveQuery, tcell.KeyEnter},
		{"replace, with escape", view.QueryView.SaveQuery, core.APP_KEY_BINDINGS.Escape},
		{"delete", view.QueryView.SavedTable.DeleteSelected, tcell.KeyEnter},
	}
	for _, tt := range tests {
		uitest.OnUI(t, app, func() {
			view.QueryView.queryTextArea.SetText("SELECT 2", false)
			tt.action()
		})
		uitest.PressKey(t, app, tt.cancel)

		if got := keptQueries(t, path).Saved; !slices.Equal(got, want) {
			t.Errorf("%s: kept = %+v, want %+v", tt.name, got, want)
		}
		uitest.OnUI(t, app, func() {
			if !view.QueryView.SavedTable.HasFocus() {
				t.Errorf("%s: the focus did not go back to the saved queries", tt.name)
			}
		})
	}
}
