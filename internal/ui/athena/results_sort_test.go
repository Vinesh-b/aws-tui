package athena

import (
	"strings"
	"testing"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/athena/athenafake"
	"aws-tui/internal/ui/core"
	"aws-tui/internal/ui/uitest"

	"github.com/gdamore/tcell/v2"
)

// showResultsToSort runs a query with two pages of results, and selects the
// total of the first row
func showResultsToSort(t *testing.T) *QueryPageView {
	t.Helper()
	var view, _ = showQueryPage(t, athenafake.New(sourceOptions(
		athenafake.WithResults("", awsapi.AthenaResultsPage{
			Columns:   []string{"name", "total"},
			Rows:      [][]*string{resultRow("b", "10"), resultRow("c", "NULL"), resultRow("a", "9")},
			NextToken: "t1",
		}),
		athenafake.WithResults("t1", awsapi.AthenaResultsPage{
			Columns: []string{"name", "total"},
			Rows:    [][]*string{resultRow("d", "9.5"), resultRow("e", "100")},
		}),
	)...))
	awaitTables(t, view, "events")
	runQuery(t, view, "SELECT name, total FROM t")
	uitest.AwaitRows(t, view.serviceCtx.App, view.ResultsTable,
		[]core.TableRow{{"name", "total"}, {"b", "10"}, {"c", ""}, {"a", "9"}})
	uitest.OnUI(t, view.serviceCtx.App, func() { view.ResultsTable.Select(1, 1) })
	return view
}

func assertResults(t *testing.T, view *QueryPageView, want []core.TableRow) {
	t.Helper()
	uitest.OnUI(t, view.serviceCtx.App, func() { uitest.AssertTableRows(t, view.ResultsTable, want) })
}

func TestQueryResults__TheSortKeySortsByTheSelectedColumn(t *testing.T) {
	var view = showResultsToSort(t)
	var app = view.serviceCtx.App

	// As numbers, in which 9 is before 10, with NULL last either way
	uitest.PressRune(t, app, core.APP_KEY_BINDINGS.Sort)
	assertResults(t, view, []core.TableRow{{"name", "total ▲"}, {"a", "9"}, {"b", "10"}, {"c", ""}})
	uitest.OnUI(t, app, func() {
		if row, column := view.ResultsTable.GetTable().GetSelection(); row != 2 || column != 1 {
			t.Errorf("selection = %d, %d, want the row it was on, 2, 1", row, column)
		}
		if got := view.RecordView.GetText(); !strings.Contains(got, `"name": "b"`) {
			t.Errorf("record = %s, want that of the selected row", got)
		}
	})

	uitest.PressRune(t, app, core.APP_KEY_BINDINGS.Sort)
	assertResults(t, view, []core.TableRow{{"name", "total ▼"}, {"b", "10"}, {"a", "9"}, {"c", ""}})

	uitest.PressRune(t, app, core.APP_KEY_BINDINGS.Sort)
	assertResults(t, view, []core.TableRow{{"name", "total"}, {"b", "10"}, {"c", ""}, {"a", "9"}})
}

func TestQueryResults__TheNextPageGoesWhereItBelongsInTheSort(t *testing.T) {
	var view = showResultsToSort(t)
	var app = view.serviceCtx.App
	uitest.PressRune(t, app, core.APP_KEY_BINDINGS.Sort)
	uitest.OnUI(t, app, func() { view.ResultsTable.Select(3, 1) })

	uitest.PressRune(t, app, 'j')

	uitest.AwaitRows(t, app, view.ResultsTable, []core.TableRow{
		{"name", "total ▲"}, {"a", "9"}, {"d", "9.5"}, {"b", "10"}, {"e", "100"}, {"c", ""},
	})
	uitest.OnUI(t, app, func() {
		if row, column := view.ResultsTable.GetTable().GetSelection(); row != 5 || column != 1 {
			t.Errorf("selection = %d, %d, want the row it was on, 5, 1", row, column)
		}
		if got := view.RecordView.GetText(); !strings.Contains(got, `"name": "c"`) {
			t.Errorf("record = %s, want that of the selected row", got)
		}
	})
}

// The column sorted by may not be one of the next query
func TestQueryResults__AnotherQueryIsNotSorted(t *testing.T) {
	var view = showResultsToSort(t)
	uitest.PressRune(t, view.serviceCtx.App, core.APP_KEY_BINDINGS.Sort)

	runQuery(t, view, "SELECT name, total FROM t")

	uitest.AwaitRows(t, view.serviceCtx.App, view.ResultsTable,
		[]core.TableRow{{"name", "total"}, {"b", "10"}, {"c", ""}, {"a", "9"}})
}

func TestQueryResults__AFirstPageWithoutRowsIsFollowedByTheNext(t *testing.T) {
	var view, _ = showQueryPage(t, athenafake.New())
	uitest.OnUI(t, view.serviceCtx.App, func() {
		view.ResultsTable.showResults([]string{"id"}, nil)
		view.ResultsTable.addResults([][]*string{resultRow("1")})
	})

	assertResults(t, view, []core.TableRow{{"id"}, {"1"}})
}

func TestQueryResults__NullIsToldFromEmptyTextButIsStillEmpty(t *testing.T) {
	var view, _ = showQueryPage(t, athenafake.New())
	var app = view.serviceCtx.App
	uitest.OnUI(t, app, func() {
		view.ResultsTable.showResults([]string{"id", "note"}, [][]*string{
			resultRow("1", "NULL"), resultRow("2", ""), resultRow("3", "text"),
		})

		for row, want := range map[int]string{1: nullText, 2: "", 3: "text"} {
			var cell = view.ResultsTable.GetCell(row, 1)
			if cell.Text != want {
				t.Errorf("row %d shows %q, want %q", row, cell.Text, want)
			}
			if dimmed := cell.Attributes&tcell.AttrDim != 0; dimmed != (want == nullText) && want != "" {
				t.Errorf("row %d is dimmed = %v", row, dimmed)
			}
		}
		// What is copied and saved is the value
		if got := view.ResultsTable.GetCellText(1, 1); got != "" {
			t.Errorf("value of NULL = %q, want none", got)
		}
	})
}

// The query is run from where it is typed, without leaving insert mode first
func TestQueryPage__TheRunKeyRunsTheQueryWhileItIsTyped(t *testing.T) {
	var api = athenafake.New(sourceOptions()...)
	var view, _ = showQueryPage(t, api)
	var app = view.serviceCtx.App
	awaitTables(t, view, "events")
	typeInQuery(t, view, "SELECT ", "42")

	uitest.PressKey(t, app, core.APP_KEY_BINDINGS.RunQuery)

	awaitStatus(t, view, "Succeeded")
	if got := api.Queries(); len(got) != 1 || got[0].Query != "SELECT 42" {
		t.Errorf("queries = %+v, want the one typed", got)
	}
	uitest.OnUI(t, app, func() {
		if !view.ResultsTable.HasFocus() {
			t.Error("the results do not have the focus")
		}
	})
	// The pane below the last is the first, so it is one key back to the query
	uitest.PressKey(t, app, core.APP_KEY_BINDINGS.ViewFocusDown)
	uitest.OnUI(t, app, func() {
		if !view.QueryView.queryTextArea.HasFocus() {
			t.Error("the query does not have the focus")
		}
	})
}
