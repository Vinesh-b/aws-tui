package cloudwatch

import (
	"errors"
	"github.com/gdamore/tcell/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/settings"
	"aws-tui/internal/ui/cloudwatch/cloudwatchfake"
	"aws-tui/internal/ui/core"
	"aws-tui/internal/ui/uitest"

	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
)

func completeWith(rows ...[]types.ResultField) awsapi.InsightsQueryResults {
	return awsapi.InsightsQueryResults{Results: rows, Status: types.QueryStatusComplete}
}

func runningWith(rows ...[]types.ResultField) awsapi.InsightsQueryResults {
	return awsapi.InsightsQueryResults{
		Results: rows,
		Status:  types.QueryStatusRunning,
		Statistics: &types.QueryStatistics{
			RecordsMatched: float64(len(rows)),
			RecordsScanned: 2500,
		},
	}
}

func newInsightsPageView(t *testing.T, api awsapi.CloudWatchLogsApi) *LogsInsightsPageView {
	var view, _ = runInsightsPageView(t, api)
	return view
}

// runInsightsPageView runs the app with the page, and returns the screen it
// is drawn on
func runInsightsPageView(t *testing.T, api awsapi.CloudWatchLogsApi) (*LogsInsightsPageView, tcell.SimulationScreen) {
	var serviceCtx = uitest.NewServiceContextWith(api)
	var resultsTable = NewInsightsQueryResultsTable(serviceCtx)
	resultsTable.pollInterval = 5 * time.Millisecond
	var view = NewLogsInsightsPageView(
		NewSelectedGroupsTable(serviceCtx, NewLogGroupMarks()),
		resultsTable,
		serviceCtx,
	)
	var screen = uitest.RunApp(t, serviceCtx.App)
	return view, screen
}

func TestInsightsPageView__MarkedLogGroupsAreListed(t *testing.T) {
	var view = newInsightsPageView(t, cloudwatchfake.New())
	var app = view.serviceCtx.App

	uitest.OnUI(t, app, func() { view.SelectedGroupsTable.marks.Add("/aws/lambda/orders") })

	uitest.Eventually(t, app, func() bool {
		return view.SelectedGroupsTable.GetCellText(1, logGroupNameCol) == "/aws/lambda/orders"
	}, "the marked group is listed")
}

func TestInsightsPageView__RunningWithoutLogGroupsMovesToThemAndReportsIt(t *testing.T) {
	var api = cloudwatchfake.New()
	var view = newInsightsPageView(t, api)
	var app = view.serviceCtx.App
	var callback, received = uitest.CaptureErrors()
	view.ResultsTable.ErrorMessageCallback = callback
	uitest.OnUI(t, app, func() { view.TabView.SwitchToTab(InsightsTabQuery) })

	uitest.OnUI(t, app, func() { view.RunQuery() })

	if got := uitest.AwaitError(t, received); !strings.HasPrefix(got, "No log groups are marked") {
		t.Errorf("message = %q", got)
	}
	uitest.OnUI(t, app, func() {
		if name, _ := view.TabView.GetCurrentTab(); name != InsightsTabGroups {
			t.Errorf("tab = %q, want %q", name, InsightsTabGroups)
		}
		if !view.SelectedGroupsTable.HasFocus() {
			t.Error("the log groups do not have focus")
		}
	})
	if started := api.QueryLogGroups(); len(started) != 0 {
		t.Errorf("queries started = %v, want none", started)
	}
}

func TestInsightsPageView__RunningQueriesTheSelectedGroupsAndShowsTheResults(t *testing.T) {
	var api = cloudwatchfake.New(cloudwatchfake.WithInsightsResults([]awsapi.InsightsQueryResults{completeWith(resultRow("@message", "hello", "@ptr", "ptr-1"))}...))
	var view = newInsightsPageView(t, api)
	var app = view.serviceCtx.App
	uitest.OnUI(t, app, func() {
		view.SelectedGroupsTable.marks.Add("/aws/lambda/orders")
		view.QueryView.queryTextArea.SetText("fields @message", false)
		view.RunQuery()
	})

	uitest.Eventually(t, app, func() bool { return view.ResultsTable.GetCellText(1, 0) == "hello" })

	if started := api.QueryLogGroups(); len(started) != 1 || !slices.Equal(started[0], []string{"/aws/lambda/orders"}) {
		t.Errorf("queries started = %v, want one on /aws/lambda/orders", started)
	}
	if api.Queries()[0] != "fields @message" {
		t.Errorf("query = %q", api.Queries()[0])
	}
	uitest.OnUI(t, app, func() {
		if !view.ResultsTable.HasFocus() {
			t.Error("the results table does not have focus")
		}
	})
}

// runQuery runs a query on a group on the UI thread
func runQuery(t *testing.T, view *LogsInsightsPageView) {
	t.Helper()
	uitest.OnUI(t, view.serviceCtx.App, func() {
		view.SelectedGroupsTable.marks.Add("/aws/lambda/orders")
		view.RunQuery()
	})
}

func TestInsightsPageView__ResultsAndStatusComeInWhileTheQueryRuns(t *testing.T) {
	var api = cloudwatchfake.New(
		cloudwatchfake.WithInsightsResults([]awsapi.InsightsQueryResults{
			runningWith(resultRow("@message", "one")),
			completeWith(resultRow("@message", "one"), resultRow("@message", "two")),
		}...),
	)
	var view = newInsightsPageView(t, api)
	var app = view.serviceCtx.App

	runQuery(t, view)

	uitest.Eventually(t, app, func() bool { return view.ResultsTable.GetCellText(2, 0) == "two" })
	uitest.Eventually(t, app, func() bool { return strings.Contains(view.ResultsTable.GetTitle(), "Complete") })
}

func TestInsightsPageView__RunningStatusShowsMatchedAndScannedRecords(t *testing.T) {
	var api = cloudwatchfake.New(cloudwatchfake.WithInsightsResults([]awsapi.InsightsQueryResults{runningWith(resultRow("@message", "one"))}...))
	var view = newInsightsPageView(t, api)

	runQuery(t, view)

	uitest.Eventually(t, view.serviceCtx.App, func() bool {
		var title = view.ResultsTable.GetTitle()
		return strings.Contains(title, "Running") && strings.Contains(title, "1 matched") &&
			strings.Contains(title, "2.5k scanned")
	})
}

func TestInsightsPageView__QueryIsPolledUntilItIsDoneHoweverLongItTakes(t *testing.T) {
	uitest.RunInBubble(t, func(t *testing.T) {
		var responses []awsapi.InsightsQueryResults
		for range 30 {
			responses = append(responses, runningWith())
		}
		responses = append(responses, completeWith(resultRow("@message", "late")))
		var api = cloudwatchfake.New(cloudwatchfake.WithInsightsResults(responses...))
		var view = newInsightsPageView(t, api)

		runQuery(t, view)

		uitest.Eventually(t, view.serviceCtx.App, func() bool { return view.ResultsTable.GetCellText(1, 0) == "late" })
		if got := api.ResultPolls(); got != 31 {
			t.Errorf("polls = %d, want 31", got)
		}
	})
}

func TestInsightsPageView__FailedQueryIsReportedWithItsStatus(t *testing.T) {
	var api = cloudwatchfake.New(
		cloudwatchfake.WithInsightsResults([]awsapi.InsightsQueryResults{
			{Status: types.QueryStatusFailed},
		}...),
	)
	var view = newInsightsPageView(t, api)
	var callback, received = uitest.CaptureErrors()
	view.ResultsTable.ErrorMessageCallback = callback

	runQuery(t, view)

	if got := uitest.AwaitError(t, received); got != "Query failed with status Failed" {
		t.Errorf("message = %q", got)
	}
}

func TestInsightsPageView__StoppingStopsTheQueryAndKeepsTheResultsSoFar(t *testing.T) {
	uitest.RunInBubble(t, func(t *testing.T) {
		var api = cloudwatchfake.New(cloudwatchfake.WithInsightsResults([]awsapi.InsightsQueryResults{runningWith(resultRow("@message", "one"))}...))
		var view = newInsightsPageView(t, api)
		var app = view.serviceCtx.App
		runQuery(t, view)
		uitest.Eventually(t, app, func() bool { return view.ResultsTable.GetCellText(1, 0) == "one" })

		uitest.OnUI(t, app, func() { view.ResultsTable.StopQuery() })

		uitest.Eventually(t, app, func() bool { return strings.Contains(view.ResultsTable.GetTitle(), "Cancelled") })
		if got := api.StoppedQueries(); !slices.Equal(got, []string{"query-1"}) {
			t.Errorf("queries stopped = %v, want [query-1]", got)
		}
		var polls = api.ResultPolls()
		uitest.Consistently(t, app, 50*time.Millisecond, func() bool { return api.ResultPolls() <= polls+1 },
			"the query was still polled after it was stopped")
		uitest.OnUI(t, app, func() {
			if got := view.ResultsTable.GetCellText(1, 0); got != "one" {
				t.Errorf("results after stopping = %q, want the ones so far", got)
			}
		})
	})
}

func TestInsightsPageView__StartingAnotherQueryStopsTheRunningOne(t *testing.T) {
	var api = cloudwatchfake.New(cloudwatchfake.WithInsightsResults([]awsapi.InsightsQueryResults{runningWith()}...))
	var view = newInsightsPageView(t, api)
	var app = view.serviceCtx.App
	runQuery(t, view)
	uitest.Eventually(t, app, func() bool { return api.ResultPolls() > 0 })

	uitest.OnUI(t, app, func() { view.RunQuery() })

	uitest.Eventually(t, app, func() bool { return len(api.QueryLogGroups()) == 2 })
	uitest.Eventually(t, app, func() bool { return slices.Equal(api.StoppedQueries(), []string{"query-1"}) })
}

func TestInsightsPageView__EmptyOrBackwardsQueriesAreNotRun(t *testing.T) {
	var api = cloudwatchfake.New()
	var view = newInsightsPageView(t, api)
	var app = view.serviceCtx.App
	var callback, received = uitest.CaptureErrors()
	view.ResultsTable.ErrorMessageCallback = callback
	uitest.OnUI(t, app, func() {
		view.SelectedGroupsTable.marks.Add("/aws/lambda/orders")
		view.QueryView.queryTextArea.SetText("  ", false)
		view.RunQuery()
	})

	if got := uitest.AwaitError(t, received); got != "The query is empty" {
		t.Errorf("message = %q", got)
	}
	if started := api.QueryLogGroups(); len(started) != 0 {
		t.Errorf("queries started = %v, want none", started)
	}
}

func TestInsightsPageView__OpeningARecordGivesItsLogGroupAndStream(t *testing.T) {
	var api = cloudwatchfake.New(
		cloudwatchfake.WithInsightsResults([]awsapi.InsightsQueryResults{completeWith(resultRow("@message", "hello", "@ptr", "ptr-1"))}...),
		cloudwatchfake.WithInsightsRecord(map[string]string{"@log": "123456789012:/aws/lambda/orders", "@logStream": "2024/01/02/[$LATEST]abc"}),
	)
	var view = newInsightsPageView(t, api)
	var app = view.serviceCtx.App
	runQuery(t, view)
	uitest.Eventually(t, app, func() bool { return view.ResultsTable.GetCellText(1, 0) == "hello" })
	var opened = make(chan [2]string, 1)

	uitest.OnUI(t, app, func() {
		view.OpenRecord(1, func(logGroup string, logStream string) { opened <- [2]string{logGroup, logStream} })
	})

	select {
	case got := <-opened:
		if want := [2]string{"/aws/lambda/orders", "2024/01/02/[$LATEST]abc"}; got != want {
			t.Errorf("opened = %v, want %v", got, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the record was not opened")
	}
	if !slices.Equal(api.RecordPointers(), []string{"ptr-1"}) {
		t.Errorf("record pointers asked for = %v", api.RecordPointers())
	}
}

func TestInsightsPageView__RecordThatFailsToLoadIsReportedAndNotOpened(t *testing.T) {
	var api = cloudwatchfake.New(
		cloudwatchfake.WithInsightsResults([]awsapi.InsightsQueryResults{completeWith(resultRow("@message", "hello", "@ptr", "ptr-1"))}...),
		cloudwatchfake.WithInsightsRecordErr(errors.New("access denied")),
	)
	var view = newInsightsPageView(t, api)
	var app = view.serviceCtx.App
	var callback, received = uitest.CaptureErrors()
	view.ResultsTable.ErrorMessageCallback = callback
	runQuery(t, view)
	uitest.Eventually(t, app, func() bool { return view.ResultsTable.GetCellText(1, 0) == "hello" })

	uitest.OnUI(t, app, func() {
		view.OpenRecord(1, func(string, string) { t.Error("a record that failed to load was opened") })
	})

	if got := uitest.AwaitError(t, received); got != "access denied" {
		t.Errorf("message = %q", got)
	}
}

func TestInsightsPageView__ResultWithoutARecordIsReportedAndNotLoaded(t *testing.T) {
	var api = cloudwatchfake.New(cloudwatchfake.WithInsightsResults([]awsapi.InsightsQueryResults{completeWith(resultRow("count", "42"))}...))
	var view = newInsightsPageView(t, api)
	var app = view.serviceCtx.App
	var callback, received = uitest.CaptureErrors()
	view.ResultsTable.ErrorMessageCallback = callback
	runQuery(t, view)
	uitest.Eventually(t, app, func() bool { return view.ResultsTable.GetCellText(1, 0) == "42" })

	uitest.OnUI(t, app, func() {
		view.OpenRecord(1, func(string, string) { t.Error("a result without a record was opened") })
	})

	if got := uitest.AwaitError(t, received); got != "This result has no log record to open" {
		t.Errorf("message = %q", got)
	}
	if len(api.RecordPointers()) != 0 {
		t.Errorf("records loaded = %v, want none", api.RecordPointers())
	}
}

func TestLogsHomeView__OpenedQueryRunsOnItsGroupsInPlaceOfTheMarkedOnes(t *testing.T) {
	var appCtx = uitest.NewAppContext()
	var api = cloudwatchfake.New(cloudwatchfake.WithInsightsResults(
		completeWith(resultRow("@message", "trace line", "@ptr", "ptr-1")),
	))
	var page = NewLogsHomeView(appCtx, api)
	var screen = uitest.ShowPage(t, appCtx.App, page)
	var root = page.(*logsRootView)
	var start = time.Date(2026, 11, 14, 9, 25, 0, 0, time.UTC)
	var query = core.LogsQuery{
		Query:     "fields @message | filter @message like \"1-abc\"",
		LogGroups: []string{"/aws/lambda/orders", "/ecs/carts"},
		Start:     start,
		End:       start.Add(11 * time.Minute),
	}
	uitest.OnUI(t, appCtx.App, func() { root.insightsView.SelectedGroupsTable.marks.Add("/aws/lambda/other") })

	uitest.OnUI(t, appCtx.App, func() { page.(core.LogsQueryOpener).OpenLogsQuery(query) })

	uitest.AwaitScreenText(t, appCtx.App, screen, "trace line")
	if got := api.Queries(); !slices.Equal(got, []string{query.Query}) {
		t.Errorf("queries = %q, want the query opened", got)
	}
	if got := api.QueryLogGroups(); len(got) != 1 || !slices.Equal(got[0], query.LogGroups) {
		t.Errorf("log groups = %v, want those of the query", got)
	}
	if got := api.QueryWindows(); len(got) != 1 || !got[0].Start.Equal(query.Start) || !got[0].End.Equal(query.End) {
		t.Errorf("times = %v, want %v - %v", got, query.Start, query.End)
	}
	uitest.OnUI(t, appCtx.App, func() {
		var view = root.insightsView
		if got := root.CurrentServicePage(); got != "Insights" {
			t.Errorf("page = %q, want Insights", got)
		}
		if got := view.SelectedGroupsTable.marks.All(); !slices.Equal(got, query.LogGroups) {
			t.Errorf("marked groups = %v, want only those of the query", got)
		}
		if got := view.QueryView.queryTextArea.GetText(); got != query.Query {
			t.Errorf("query in the form = %q, want the query", got)
		}
		if got := currentInsightsRange(view.QueryView); got != "Custom" {
			t.Errorf("range = %q, want Custom", got)
		}
		if got := root.GetLastFocusedView(); got != view.ResultsTable {
			t.Errorf("view focused when the page is shown = %T, want the results", got)
		}
	})
}

func currentInsightsRange(view *InsightsQueryInputView) string {
	var _, text = view.rangeDropDown.GetCurrentOption()
	return text
}

// The query is run from where it is typed, without leaving insert mode first
func TestInsightsPageView__TheRunKeyRunsTheQueryWhileItIsTyped(t *testing.T) {
	var api = cloudwatchfake.New(cloudwatchfake.WithInsightsResults(
		[]awsapi.InsightsQueryResults{completeWith(resultRow("@message", "hello"))}...,
	))
	var view = newInsightsPageView(t, api)
	var app = view.serviceCtx.App
	uitest.OnUI(t, app, func() {
		app.SetRoot(view, true)
		view.SelectedGroupsTable.marks.Add("/aws/lambda/orders")
		view.TabView.SwitchToTab(InsightsTabQuery)
		view.QueryView.queryTextArea.SetText("fields @message | limit ", true)
		app.SetFocus(view.QueryView.queryTextArea)
	})
	for _, r := range string(core.APP_KEY_BINDINGS.TextViewInsertMode) + "5" {
		uitest.PressKeyEvent(t, app, tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}

	uitest.PressKey(t, app, core.APP_KEY_BINDINGS.RunQuery)

	uitest.Eventually(t, app, func() bool { return view.ResultsTable.GetCellText(1, 0) == "hello" })
	if got := api.Queries(); len(got) != 1 || got[0] != "fields @message | limit 5" {
		t.Errorf("queries = %q, want the one typed", got)
	}
}

func TestInsightsPageView__SavedQueriesAreNotReplacedOrDeletedUntilConfirmed(t *testing.T) {
	var view = newInsightsPageView(t, cloudwatchfake.New())
	var app = view.serviceCtx.App
	var form = view.QueryView
	var save = func(name string, query string) {
		form.nameInput.SetText(name)
		form.queryTextArea.SetText(query, false)
		form.SaveQuery()
	}
	uitest.OnUI(t, app, func() {
		app.SetRoot(view, true)
		view.TabView.SwitchToTab(InsightsTabQuery)
		for _, name := range []string{"a", "b", "c"} {
			save(name, "fields "+name)
		}
		app.SetFocus(form.savedTable)
	})
	var assertSaved = func(want ...settings.SavedQuery) {
		t.Helper()
		uitest.OnUI(t, app, func() {
			if !slices.Equal(form.queries.Saved, want) {
				t.Errorf("saved = %+v, want %+v", form.queries.Saved, want)
			}
		})
	}
	var a, b, c = settings.SavedQuery{Name: "a", Query: "fields a"}, settings.SavedQuery{Name: "b", Query: "fields b"},
		settings.SavedQuery{Name: "c", Query: "fields c"}

	uitest.OnUI(t, app, func() { save("a", "fields new") })
	uitest.PressKey(t, app, core.APP_KEY_BINDINGS.Escape)
	assertSaved(a, b, c)

	// Sorted the other way, the first row is the last query
	uitest.OnUI(t, app, func() {
		form.savedTable.CycleSort(0)
		form.savedTable.CycleSort(0)
		form.savedTable.Select(1, 0)
		form.savedTable.DeleteSelected()
	})
	assertSaved(a, b, c)
	uitest.PressKey(t, app, core.APP_KEY_BINDINGS.ViewFocusRight)
	uitest.PressKey(t, app, tcell.KeyEnter)
	assertSaved(a, b)
}

func TestInsightsPageView__TheRecordHasItsTitle(t *testing.T) {
	var view = newInsightsPageView(t, cloudwatchfake.New())

	uitest.OnUI(t, view.serviceCtx.App, func() {
		view.RecordView.SetSearchText("")
		if got := view.RecordView.GetTitle(); got != "Record" {
			t.Errorf("title = %q, want Record", got)
		}
	})
}
