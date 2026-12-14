package athena

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/athena/athenafake"
	"aws-tui/internal/ui/core"
	"aws-tui/internal/ui/uitest"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/athena/types"
	"github.com/gdamore/tcell/v2"
)

func execution(state types.QueryExecutionState) types.QueryExecution {
	return types.QueryExecution{Status: &types.QueryExecutionStatus{State: state}}
}

// resultRow is a row of results, where NULL is a value that is not set
func resultRow(values ...string) []*string {
	var row []*string
	for _, value := range values {
		if value == "NULL" {
			row = append(row, nil)
		} else {
			row = append(row, aws.String(value))
		}
	}
	return row
}

func sourceOptions(options ...athenafake.Option) []athenafake.Option {
	return append([]athenafake.Option{
		athenafake.WithCatalogs("AwsDataCatalog", "redshift"),
		athenafake.WithWorkGroups("analysts", "primary"),
		athenafake.WithOutputBuckets("archive", "results"),
		athenafake.WithDatabases("AwsDataCatalog", "billing", "default", "sales"),
		athenafake.WithDatabases("redshift", "warehouse"),
		athenafake.WithTables("AwsDataCatalog", "default", "events"),
		athenafake.WithTables("AwsDataCatalog", "sales", "customers", "orders"),
		athenafake.WithTables("redshift", "warehouse", "stock"),
	}, options...)
}

// showQueryPage runs the app with the page, and waits for its first tables
func showQueryPage(t *testing.T, api *athenafake.Api) (*QueryPageView, tcell.SimulationScreen) {
	t.Helper()
	var serviceCtx = uitest.NewServiceContextWith[awsapi.AthenaApi](api)
	var resultsTable = NewQueryResultsTable(serviceCtx)
	resultsTable.pollInterval = 5 * time.Millisecond
	var view = NewQueryPageView(NewQueryInputView(serviceCtx), resultsTable, serviceCtx)
	var screen = uitest.ShowPage(t, serviceCtx.App, view)
	// The page loads its sources when it is drawn, as the app does when a
	// service is opened
	serviceCtx.App.Draw()
	return view, screen
}

// isLoading is whether there is something a query waits for
func isLoading(view *QueryPageView) bool {
	var form = view.QueryView
	return slices.ContainsFunc(
		[]*PickerView{form.CatalogView, form.DatabaseView, form.WorkGroupView, form.OutputView},
		(*PickerView).IsLoading,
	)
}

// awaitTables waits for the tables, and for the rest to be loaded as well, so
// that a query can be run
func awaitTables(t *testing.T, view *QueryPageView, names ...string) {
	t.Helper()
	uitest.Eventually(t, view.serviceCtx.App, func() bool {
		return !isLoading(view) && slices.Equal(tableNames(view.QueryView.TablesView), names)
	}, "the tables are", strings.Join(names, ", "))
}

// tableNames are the names of the tables that are shown
func tableNames(view *TablesTreeView) []string {
	var names []string
	for _, node := range view.tree.GetRoot().GetChildren() {
		names = append(names, node.GetReference().(*tableNodeRef).name)
	}
	return names
}

func pick(t *testing.T, view *QueryPageView, picker *PickerView, name string) {
	t.Helper()
	uitest.OnUI(t, view.serviceCtx.App, func() {
		var index = slices.Index(picker.Names(), name)
		if index < 0 {
			t.Errorf("%q is not one of the names %v", name, picker.Names())
			return
		}
		picker.SetCurrentOption(index)
	})
}

func runQuery(t *testing.T, view *QueryPageView, query string) {
	t.Helper()
	uitest.OnUI(t, view.serviceCtx.App, func() {
		view.QueryView.queryTextArea.SetText(query, false)
		view.RunQuery()
	})
}

func awaitStatus(t *testing.T, view *QueryPageView, status string) {
	t.Helper()
	uitest.Eventually(t, view.serviceCtx.App, func() bool {
		return strings.Contains(view.ResultsTable.GetTitle(), status)
	}, "the status is", status)
}

func captureErrors(t *testing.T, view *QueryPageView) chan string {
	t.Helper()
	var callback, received = uitest.CaptureErrors()
	uitest.OnUI(t, view.serviceCtx.App, func() {
		view.QueryView.SetErrorMessageCallback(callback)
		view.ResultsTable.ErrorMessageCallback = callback
	})
	return received
}

func TestQueryPage__SourcesAreLoadedOnceWhenThePageIsShown(t *testing.T) {
	var api = athenafake.New(sourceOptions()...)
	var appCtx = uitest.NewAppContext()
	var page = NewAthenaHomeView(appCtx, api)
	if loads := api.CatalogLoads(); loads != 0 {
		t.Fatalf("the data sources were loaded %d times before the page was shown", loads)
	}

	var screen = uitest.ShowPage(t, appCtx.App, page)
	appCtx.App.Draw()
	appCtx.App.Draw()

	uitest.AwaitScreenText(t, appCtx.App, screen, "Data source AwsDataCatalog")
	uitest.AwaitScreenText(t, appCtx.App, screen, "Database default")
	uitest.AwaitScreenText(t, appCtx.App, screen, "Workgroup primary")
	uitest.AwaitScreenText(t, appCtx.App, screen, "Output bucket Workgroup default")
	uitest.AwaitScreenText(t, appCtx.App, screen, "events")
	if loads := api.CatalogLoads(); loads != 1 {
		t.Errorf("the data sources were loaded %d times, want once", loads)
	}
}

func TestQueryPage__TheQueryIsFocusedFirst(t *testing.T) {
	var view, _ = showQueryPage(t, athenafake.New())

	uitest.OnUI(t, view.serviceCtx.App, func() {
		if !view.QueryView.queryTextArea.HasFocus() {
			t.Errorf("focus = %T, want the query", view.serviceCtx.App.GetFocus())
		}
	})
}

func TestQueryPage__PickingADatabaseListsItsTables(t *testing.T) {
	var view, _ = showQueryPage(t, athenafake.New(sourceOptions()...))
	awaitTables(t, view, "events")

	pick(t, view, view.QueryView.DatabaseView, "sales")

	awaitTables(t, view, "customers", "orders")
}

func TestQueryPage__PickingADataSourceLoadsItsDatabasesAndTables(t *testing.T) {
	var view, _ = showQueryPage(t, athenafake.New(sourceOptions()...))
	awaitTables(t, view, "events")

	pick(t, view, view.QueryView.CatalogView, "redshift")

	awaitTables(t, view, "stock")
	uitest.OnUI(t, view.serviceCtx.App, func() {
		if got := view.QueryView.DatabaseView.Names(); !slices.Equal(got, []string{"warehouse"}) {
			t.Errorf("databases = %v, want those of the data source picked", got)
		}
	})
}

func TestQueryPage__PickingWithTheKeysPicksTheDataSource(t *testing.T) {
	var view, _ = showQueryPage(t, athenafake.New(sourceOptions()...))
	var app = view.serviceCtx.App
	awaitTables(t, view, "events")
	uitest.OnUI(t, app, func() { app.SetFocus(view.QueryView.CatalogView) })

	uitest.PressKey(t, app, tcell.KeyEnter)
	uitest.PressKey(t, app, tcell.KeyDown)
	uitest.PressKey(t, app, tcell.KeyEnter)

	awaitTables(t, view, "stock")
}

// The databases of the first data source come after another was picked
func TestQueryPage__DatabasesOfADataSourcePickedEarlierAreNotShown(t *testing.T) {
	var gate = make(chan struct{})
	var api = athenafake.New(sourceOptions(athenafake.WithDatabasesGate("AwsDataCatalog", gate))...)
	var view, _ = showQueryPage(t, api)
	var app = view.serviceCtx.App
	uitest.Eventually(t, app, func() bool { return view.QueryView.CatalogView.Picked() == "AwsDataCatalog" })

	pick(t, view, view.QueryView.CatalogView, "redshift")
	awaitTables(t, view, "stock")
	close(gate)

	uitest.Consistently(t, app, 100*time.Millisecond, func() bool {
		return view.QueryView.DatabaseView.Picked() == "warehouse"
	}, "the database picked is of the data source picked")
}

func TestQueryPage__LoadingAgainKeepsWhatIsPicked(t *testing.T) {
	var api = athenafake.New(sourceOptions()...)
	var view, _ = showQueryPage(t, api)
	var app = view.serviceCtx.App
	awaitTables(t, view, "events")
	pick(t, view, view.QueryView.DatabaseView, "sales")
	pick(t, view, view.QueryView.WorkGroupView, "analysts")
	awaitTables(t, view, "customers", "orders")
	api.SetDatabases("AwsDataCatalog", "default", "new", "sales")

	uitest.OnUI(t, app, func() { app.SetFocus(view.QueryView.TablesView) })
	uitest.PressRune(t, app, core.APP_KEY_BINDINGS.Reset)

	uitest.Eventually(t, app, func() bool { return slices.Contains(view.QueryView.DatabaseView.Names(), "new") })
	awaitTables(t, view, "customers", "orders")
	uitest.Eventually(t, app, func() bool {
		return view.QueryView.DatabaseView.Picked() == "sales" && view.QueryView.WorkGroupView.Picked() == "analysts"
	}, "the database and workgroup are still picked")
}

func TestQueryPage__SourcesFailingToLoadIsReported(t *testing.T) {
	var view, screen = showQueryPage(t, athenafake.New(athenafake.WithSourcesErr(errors.New("access denied to athena"))))

	uitest.AwaitScreenText(t, view.serviceCtx.App, screen, "access denied to athena")
}

func TestQueryPage__OpeningATableAddsItToTheQuery(t *testing.T) {
	var tests = []struct {
		name  string
		query string
		want  string
	}{
		{"no query", "", "SELECT *\nFROM \"customers\"\nLIMIT 100"},
		{"query", "SELECT id FROM ", "SELECT id FROM \"customers\""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var view, _ = showQueryPage(t, athenafake.New(sourceOptions()...))
			var app = view.serviceCtx.App
			awaitTables(t, view, "events")
			pick(t, view, view.QueryView.DatabaseView, "sales")
			awaitTables(t, view, "customers", "orders")

			uitest.OnUI(t, app, func() {
				view.QueryView.queryTextArea.SetText(tt.query, true)
				app.SetFocus(view.QueryView.TablesView)
			})
			uitest.PressKey(t, app, tcell.KeyEnter)

			uitest.OnUI(t, app, func() {
				if got := view.QueryView.queryTextArea.GetText(); got != tt.want {
					t.Errorf("query = %q, want %q", got, tt.want)
				}
				if !view.QueryView.queryTextArea.HasFocus() {
					t.Error("the query does not have the focus")
				}
			})
		})
	}
}

func TestQueryPage__RunningQueriesWhatIsPickedAndShowsTheResults(t *testing.T) {
	var api = athenafake.New(sourceOptions(
		athenafake.WithExecutions(
			execution(types.QueryExecutionStateQueued),
			execution(types.QueryExecutionStateRunning),
			types.QueryExecution{
				Status:     &types.QueryExecutionStatus{State: types.QueryExecutionStateSucceeded},
				Statistics: &types.QueryExecutionStatistics{DataScannedInBytes: aws.Int64(2500)},
			},
		),
		athenafake.WithResults("", awsapi.AthenaResultsPage{
			Columns: []string{"id", "name"},
			Rows:    [][]*string{resultRow("1", "alice"), resultRow("2", "NULL")},
		}),
	)...)
	var view, _ = showQueryPage(t, api)
	var app = view.serviceCtx.App
	awaitTables(t, view, "events")
	pick(t, view, view.QueryView.DatabaseView, "sales")
	pick(t, view, view.QueryView.WorkGroupView, "analysts")

	runQuery(t, view, "  SELECT id, name FROM customers\n")

	uitest.AwaitRows(t, app, view.ResultsTable, []core.TableRow{{"id", "name"}, {"1", "alice"}, {"2", ""}})
	awaitStatus(t, view, "Succeeded")
	awaitStatus(t, view, "2.5kB scanned")
	var want = awsapi.AthenaQuery{
		Query: "SELECT id, name FROM customers", Catalog: "AwsDataCatalog", Database: "sales", WorkGroup: "analysts",
	}
	if got := api.Queries(); !slices.Equal(got, []awsapi.AthenaQuery{want}) {
		t.Errorf("queries = %+v, want %+v", got, want)
	}
	uitest.OnUI(t, app, func() {
		if !view.ResultsTable.HasFocus() {
			t.Error("the results do not have the focus")
		}
	})
}

func TestQueryPage__TheRecordIsTheWholeRowWhicheverColumnIsSelected(t *testing.T) {
	var view, _ = showQueryPage(t, athenafake.New(athenafake.WithResults("", awsapi.AthenaResultsPage{
		Columns: []string{"id", "name", "id"},
		Rows:    [][]*string{resultRow("1", "alice", "9"), resultRow("2", "NULL", "8")},
	})))
	var app = view.serviceCtx.App
	uitest.Eventually(t, app, func() bool {
		return !isLoading(view)
	})
	runQuery(t, view, "SELECT 1")
	uitest.Eventually(t, app, func() bool { return view.ResultsTable.GetCellText(2, 0) == "2" })

	uitest.OnUI(t, app, func() { view.ResultsTable.Select(2, 1) })

	uitest.OnUI(t, app, func() {
		if got := view.RecordView.GetTitle(); got != "Record" {
			t.Errorf("title = %q, want Record", got)
		}
		// In the order of the columns
		var want = "{\n  \"id\": \"2\",\n  \"name\": null,\n  \"id (2)\": \"8\"\n}"
		if got := view.RecordView.GetText(); got != want {
			t.Errorf("record = %s, want %s", got, want)
		}
	})
}

func TestQueryPage__MovingPastTheLastRowLoadsTheNextPage(t *testing.T) {
	var api = athenafake.New(
		athenafake.WithResults("", awsapi.AthenaResultsPage{
			Columns: []string{"id"}, Rows: [][]*string{resultRow("1"), resultRow("2")}, NextToken: "t1",
		}),
		athenafake.WithResults("t1", awsapi.AthenaResultsPage{
			Columns: []string{"id"}, Rows: [][]*string{resultRow("3")},
		}),
	)
	var view, _ = showQueryPage(t, api)
	var app = view.serviceCtx.App
	uitest.Eventually(t, app, func() bool {
		return !isLoading(view)
	})
	runQuery(t, view, "SELECT id FROM t")
	uitest.AwaitRows(t, app, view.ResultsTable, []core.TableRow{{"id"}, {"1"}, {"2"}})
	uitest.OnUI(t, app, func() {
		if title := view.ResultsTable.GetTitle(); !strings.Contains(title, "more") {
			t.Errorf("title = %q, want it to say there are more rows", title)
		}
	})

	uitest.PressRune(t, app, 'G')
	uitest.PressRune(t, app, 'j')

	uitest.AwaitRows(t, app, view.ResultsTable, []core.TableRow{{"id"}, {"1"}, {"2"}, {"3"}})
	uitest.OnUI(t, app, func() {
		if row, _ := view.ResultsTable.GetTable().GetSelection(); row != 2 {
			t.Errorf("selected row = %d, want the one it was on, 2", row)
		}
		if title := view.ResultsTable.GetTitle(); strings.Contains(title, "more") {
			t.Errorf("title = %q, want it not to say there are more rows", title)
		}
	})

	// There is nothing after the last page to ask for
	uitest.PressRune(t, app, 'G')
	uitest.PressRune(t, app, 'j')
	uitest.OnUI(t, app, func() {})
	if got := api.ResultTokens(); !slices.Equal(got, []string{"", "t1"}) {
		t.Errorf("tokens asked for = %q, want each page once", got)
	}
}

func TestQueryPage__FailuresAreReported(t *testing.T) {
	var tests = []struct {
		name    string
		option  athenafake.Option
		message string
		status  string
	}{
		{"start", athenafake.WithStartErr(errors.New("no output location")), "no output location", "Failed to start"},
		{"query", athenafake.WithExecutions(types.QueryExecution{Status: &types.QueryExecutionStatus{
			State: types.QueryExecutionStateFailed, StateChangeReason: aws.String("TABLE_NOT_FOUND"),
		}}), "Query failed: TABLE_NOT_FOUND", "Failed"},
		{"results", athenafake.WithResultsErr(errors.New("access denied")), "access denied", "failed to get the results"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var view, _ = showQueryPage(t, athenafake.New(sourceOptions(tt.option)...))
			awaitTables(t, view, "events")
			var received = captureErrors(t, view)

			runQuery(t, view, "SELECT 1")

			if got := uitest.AwaitError(t, received); got != tt.message {
				t.Errorf("message = %q, want %q", got, tt.message)
			}
			awaitStatus(t, view, tt.status)
			uitest.OnUI(t, view.serviceCtx.App, func() {
				if !view.ResultsTable.run.done {
					t.Error("the query is still taken to be running, so another can't be run")
				}
			})
		})
	}
}

func TestQueryPage__StoppingStopsTheQuery(t *testing.T) {
	var api = athenafake.New(sourceOptions(athenafake.WithExecutions(execution(types.QueryExecutionStateRunning)))...)
	var view, _ = showQueryPage(t, api)
	awaitTables(t, view, "events")
	runQuery(t, view, "SELECT 1")
	awaitStatus(t, view, "Running")

	uitest.OnUI(t, view.serviceCtx.App, func() { view.ResultsTable.StopQuery() })

	awaitStatus(t, view, "Cancelled")
	if got := api.StoppedQueries(); !slices.Equal(got, []string{"query-1"}) {
		t.Errorf("queries stopped = %v, want query-1 once", got)
	}
}

// The id of the query isn't known yet when it is stopped as soon as it is run
func TestQueryPage__StoppingWhileTheQueryStartsStopsIt(t *testing.T) {
	var api = athenafake.New(sourceOptions(athenafake.WithExecutions(execution(types.QueryExecutionStateRunning)))...)
	var view, _ = showQueryPage(t, api)
	awaitTables(t, view, "events")

	uitest.OnUI(t, view.serviceCtx.App, func() {
		view.QueryView.queryTextArea.SetText("SELECT 1", false)
		view.RunQuery()
		view.ResultsTable.StopQuery()
	})

	awaitStatus(t, view, "Cancelled")
	if got := api.StoppedQueries(); !slices.Equal(got, []string{"query-1"}) {
		t.Errorf("queries stopped = %v, want query-1 once", got)
	}
}

func TestQueryPage__FailingToStopIsReportedAndTheQueryIsStillWatched(t *testing.T) {
	var api = athenafake.New(sourceOptions(
		athenafake.WithExecutions(execution(types.QueryExecutionStateRunning)),
		athenafake.WithStopErr(errors.New("not allowed to stop")),
	)...)
	var view, _ = showQueryPage(t, api)
	awaitTables(t, view, "events")
	var received = captureErrors(t, view)
	runQuery(t, view, "SELECT 1")
	awaitStatus(t, view, "Running")

	uitest.OnUI(t, view.serviceCtx.App, func() { view.ResultsTable.StopQuery() })

	if got := uitest.AwaitError(t, received); got != "not allowed to stop" {
		t.Errorf("message = %q", got)
	}
	awaitStatus(t, view, "Running")
	api.SetExecutions(execution(types.QueryExecutionStateSucceeded))
	awaitStatus(t, view, "Succeeded")
}

// The query that is running could be changing a table, so it isn't stopped
func TestQueryPage__AnotherQueryIsNotRunWhileOneIsRunning(t *testing.T) {
	var api = athenafake.New(sourceOptions(athenafake.WithExecutions(execution(types.QueryExecutionStateRunning)))...)
	var view, _ = showQueryPage(t, api)
	awaitTables(t, view, "events")
	var received = captureErrors(t, view)
	runQuery(t, view, "INSERT INTO a SELECT 1")
	awaitStatus(t, view, "Running")

	runQuery(t, view, "SELECT 2")

	if got := uitest.AwaitError(t, received); got != "A query is still running, wait for it or stop it first" {
		t.Errorf("message = %q", got)
	}
	if got := api.Queries(); len(got) != 1 {
		t.Errorf("queries started = %+v, want only the first", got)
	}
	if got := api.StoppedQueries(); len(got) != 0 {
		t.Errorf("queries stopped = %v, want none", got)
	}

	api.SetExecutions(execution(types.QueryExecutionStateSucceeded))
	awaitStatus(t, view, "Succeeded")
	runQuery(t, view, "SELECT 2")
	uitest.Eventually(t, view.serviceCtx.App, func() bool { return len(api.Queries()) == 2 }, "the next query runs")
}

func TestQueryPage__QueriesThatCannotBeRunAreReported(t *testing.T) {
	var gate = make(chan struct{})
	t.Cleanup(func() { close(gate) })
	var api = athenafake.New(sourceOptions(athenafake.WithDatabasesGate("AwsDataCatalog", gate))...)
	var view, _ = showQueryPage(t, api)
	var received = captureErrors(t, view)

	runQuery(t, view, " \n ")
	if got := uitest.AwaitError(t, received); got != "The query is empty" {
		t.Errorf("message = %q", got)
	}

	// The databases are held back, so the query would run without one
	runQuery(t, view, "SELECT 1")
	if got := uitest.AwaitError(t, received); got != "The data sources, databases, workgroups and buckets are still loading" {
		t.Errorf("message = %q", got)
	}
	if got := api.Queries(); len(got) != 0 {
		t.Errorf("queries started = %+v, want none", got)
	}
}

func TestQueryPage__TheFocusKeysReachEveryView(t *testing.T) {
	var view, _ = showQueryPage(t, athenafake.New(sourceOptions()...))
	var app = view.serviceCtx.App
	awaitTables(t, view, "events")
	var form = view.QueryView
	var steps = []struct {
		key  tcell.Key
		want interface{ HasFocus() bool }
		name string
	}{
		{core.APP_KEY_BINDINGS.ViewFocusRight, form.TablesView, "tables"},
		{core.APP_KEY_BINDINGS.ViewFocusRight, form.SavedTable, "saved queries"},
		{core.APP_KEY_BINDINGS.ViewFocusLeft, form.TablesView, "tables"},
		{core.APP_KEY_BINDINGS.ViewFocusLeft, form.queryTextArea, "query"},
		{core.APP_KEY_BINDINGS.ViewFocusDown, form.CatalogView, "data source"},
		{core.APP_KEY_BINDINGS.ViewFocusRight, form.DatabaseView, "database"},
		{core.APP_KEY_BINDINGS.ViewFocusDown, form.OutputView, "output"},
		{core.APP_KEY_BINDINGS.ViewFocusLeft, form.WorkGroupView, "workgroup"},
		{core.APP_KEY_BINDINGS.ViewFocusDown, form.nameInput, "name"},
		{core.APP_KEY_BINDINGS.ViewFocusRight, form.saveButton, "save"},
		{core.APP_KEY_BINDINGS.ViewFocusRight, form.RunButton, "run"},
		{core.APP_KEY_BINDINGS.ViewFocusRight, form.StopButton, "stop"},
		{core.APP_KEY_BINDINGS.ViewFocusLeft, form.RunButton, "run"},
		{core.APP_KEY_BINDINGS.ViewFocusLeft, form.saveButton, "save"},
		{core.APP_KEY_BINDINGS.ViewFocusLeft, form.nameInput, "name"},
		{core.APP_KEY_BINDINGS.ViewFocusDown, view.ResultsTable, "results"},
		{core.APP_KEY_BINDINGS.ViewFocusUp, form.nameInput, "name"},
	}

	for _, step := range steps {
		uitest.PressKey(t, app, step.key)
		uitest.OnUI(t, app, func() {
			if !step.want.HasFocus() {
				t.Errorf("focus = %T, want the %s", app.GetFocus(), step.name)
			}
		})
	}
}
