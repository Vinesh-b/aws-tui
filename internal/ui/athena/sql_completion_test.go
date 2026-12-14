package athena

import (
	"slices"
	"testing"
	"time"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/safetest"
	"aws-tui/internal/ui/athena/athenafake"
	"aws-tui/internal/ui/core"
	"aws-tui/internal/ui/uitest"

	"github.com/gdamore/tcell/v2"
)

func TestCompleteSql__SuggestsWhatFitsWhereTheWordIs(t *testing.T) {
	var names = sqlNames{
		tables:    []string{"customers", "my-table", "orders"},
		databases: []string{"default", "sales"},
		columns:   []string{"customer_id", "Total", "order day", "limit_kind"},
	}
	var tests = []struct {
		name   string
		before string
		want   string
	}{
		{"statement at the start", "SEL", "ECT"},
		{"in the case of the word", "sel", "ect"},
		{"statement after another", "SELECT 1;\nde", "scribe"},
		{"table after from", "SELECT * FROM cu", "stomers"},
		{"table on the next line", "SELECT *\nFROM\n  or", "ders"},
		{"table after a join", "SELECT * FROM a JOIN or", "ders"},
		{"table after a comma", "SELECT * FROM orders, cu", "stomers"},
		{"query in place of a table", "SELECT * FROM (sel", "ect"},
		{"database after from", "SELECT * FROM sa", "les"},
		{"table of a database", "SELECT * FROM sales.or", "ders"},
		{"keyword after a table", "SELECT * FROM orders WH", "ERE"},
		{"keyword after a quoted table", "SELECT * FROM \"orders\" wh", "ere"},
		{"column", "SELECT cust", "omer_id"},
		{"column in another case", "SELECT tot", "al"},
		{"column after where", "SELECT * FROM orders WHERE cu", "stomer_id"},
		{"column of a table", "SELECT * FROM orders o WHERE o.cu", "stomer_id"},
		{"only columns after a dot", "SELECT o.wh", ""},
		{"by after group", "SELECT 1 FROM t GROUP b", "y"},
		{"column after by", "SELECT 1 FROM t ORDER BY cu", "stomer_id"},
		{"function", "SELECT date_tr", "unc"},
		{"function in capitals", "SELECT COAL", "ESCE"},
		{"quoted table", "SELECT * FROM \"my", "-table\""},
		{"quoted column", "SELECT \"order", " day\""},
		{"complete quoted table", "SELECT * FROM \"orders", "\""},
		{"name that needs quotes is not suggested without", "SELECT * FROM my", ""},
		{"clause in a string is not one", "SELECT 'x FROM ', cust", "omer_id"},
		{"clause in a comment is not one", "SELECT -- from\ncust", "omer_id"},
		{"no word", "SELECT ", ""},
		{"empty", "", ""},
		{"complete word", "SELECT * FROM orders", ""},
		{"no match", "SELECT zzz", ""},
		{"number", "SELECT 1", ""},
		{"in a string", "SELECT 'cust", ""},
		{"in a comment", "-- sel", ""},
		{"after a closed quote", "SELECT \"order day\"", ""},
		{"not latin", "SELECT é", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := completeSql(tt.before, names); got != tt.want {
				t.Errorf("completeSql(%q) = %q, want %q", tt.before, got, tt.want)
			}
		})
	}
}

// typeInQuery puts the text in and then types the rest in insert mode
func typeInQuery(t *testing.T, view *QueryPageView, text string, typed string) {
	t.Helper()
	var app = view.serviceCtx.App
	uitest.OnUI(t, app, func() {
		view.QueryView.queryTextArea.SetText(text, true)
		app.SetFocus(view.QueryView.queryTextArea)
	})
	uitest.PressRune(t, app, core.APP_KEY_BINDINGS.TextViewInsertMode)
	for _, r := range typed {
		uitest.PressKeyEvent(t, app, tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
}

func assertQuery(t *testing.T, view *QueryPageView, want string) {
	t.Helper()
	uitest.OnUI(t, view.serviceCtx.App, func() {
		if got := view.QueryView.queryTextArea.GetText(); got != want {
			t.Errorf("query = %q, want %q", got, want)
		}
	})
}

func TestQueryPage__TablesOfTheDatabaseAreSuggested(t *testing.T) {
	var view, _ = showQueryPage(t, athenafake.New(sourceOptions()...))
	awaitTables(t, view, "events")
	pick(t, view, view.QueryView.DatabaseView, "sales")
	awaitTables(t, view, "customers", "orders")

	typeInQuery(t, view, "SELECT * ", "from cus")
	uitest.PressKey(t, view.serviceCtx.App, tcell.KeyRight)

	assertQuery(t, view, "SELECT * from customers")
}

func TestQueryPage__ColumnsOfTheTablesInTheQueryAreLoadedOnceAndSuggested(t *testing.T) {
	var api = athenafake.New(sourceOptions(
		athenafake.WithColumns("AwsDataCatalog", "default", "events", "event_name", "region_code"),
	)...)
	var view, screen = showQueryPage(t, api)
	var app = view.serviceCtx.App
	awaitTables(t, view, "events")

	typeInQuery(t, view, "SELECT * FROM events\nWHERE ", "regi")
	app.Draw()
	uitest.AwaitScreenText(t, app, screen, "WHERE region_code")
	uitest.PressKey(t, app, tcell.KeyEnd)

	assertQuery(t, view, "SELECT * FROM events\nWHERE region_code")
	app.Draw()
	if got := api.TablesAsked(); !slices.Equal(got, []string{"events"}) {
		t.Errorf("tables asked for = %v, want only the one in the query, once", got)
	}
}

func TestQueryPage__ColumnsOfTheResultsAreSuggested(t *testing.T) {
	var api = athenafake.New(sourceOptions(athenafake.WithResults("", awsapi.AthenaResultsPage{
		Columns: []string{"weekly_total"}, Rows: [][]*string{resultRow("1")},
	}))...)
	var view, _ = showQueryPage(t, api)
	awaitTables(t, view, "events")
	runQuery(t, view, "SELECT 1")
	uitest.Eventually(t, view.serviceCtx.App, func() bool { return len(view.ResultsTable.Columns()) == 1 })

	typeInQuery(t, view, "SELECT ", "week")
	uitest.PressKey(t, view.serviceCtx.App, tcell.KeyRight)

	assertQuery(t, view, "SELECT weekly_total")
}

// Columns that come after another database is picked are not of its tables
func TestTableColumns__ThoseOfADatabasePickedEarlierAreLeftOut(t *testing.T) {
	var api = athenafake.New(athenafake.WithColumns("c", "old", "t", "old_column", "day"))
	var serviceCtx = uitest.NewServiceContextWith[awsapi.AthenaApi](api)
	var app = serviceCtx.App
	uitest.RunApp(t, app)
	var columns = newTableColumns(serviceCtx)
	var shown safetest.Recorder[[]string]

	uitest.OnUI(t, app, func() {
		columns.Reset("c", "old", []string{"t"})
		columns.InQuery("SELECT * FROM t")
		columns.Load("t", func(schema *tableSchema) { shown.Record(schema.names()) })
		columns.Reset("c", "new", []string{"t"})
	})

	uitest.Eventually(t, app, func() bool { return len(api.TablesAsked()) == 1 }, "the columns are asked for")
	uitest.Consistently(t, app, 100*time.Millisecond, func() bool { return len(columns.InQuery("SELECT * FROM t")) == 0 },
		"the columns are not those of the earlier database")
	if got := shown.Calls(); len(got) != 0 {
		t.Errorf("columns given = %v, want none as another database is picked", got)
	}
}
