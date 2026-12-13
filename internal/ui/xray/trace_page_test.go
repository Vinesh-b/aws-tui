package xray

import (
	"slices"
	"strings"
	"testing"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/core"
	"aws-tui/internal/ui/uitest"
	"aws-tui/internal/ui/xray/xrayfake"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/xray/types"
	"github.com/gdamore/tcell/v2"
)

var segmentHeadings = core.TableRow{"Name", "Time", "Timeline", "Status", "Call"}

// newPageTrace is a trace of an API, which calls its function, which puts an
// item that fails its condition and queries a database. It runs for 2.4
// seconds, so each cell of the bars of the list is a tenth of a second.
func newPageTrace(id string) types.Trace {
	return types.Trace{
		Id: aws.String(id),
		Segments: []types.Segment{
			segmentOf("api", `{"id":"api","name":"orders-api","origin":"AWS::ApiGateway::Stage",`+
				`"start_time":100,"end_time":102.4,"fault":true,`+
				`"http":{"request":{"method":"POST","url":"https://api.example.com/orders","client_ip":"203.0.113.7"},`+
				`"response":{"status":502}},"subsegments":[`+
				`{"id":"fn","name":"orders","start_time":100.5,"end_time":102,"subsegments":[`+
				`{"id":"sub-put","name":"DynamoDB","namespace":"aws","start_time":101,"end_time":101.6,"error":true,`+
				`"http":{"response":{"status":400}},"annotations":{"customer":"c-42"},`+
				`"aws":{"operation":"PutItem","table_name":"orders","xray":{"sdk":"X-Ray for Go"}},`+
				`"cause":{"working_directory":"/var/task","exceptions":[{"id":"e1",`+
				`"type":"ConditionalCheckFailedException","message":"The conditional request failed","remote":true,`+
				`"stack":[{"path":"/var/task/app/orders.py","line":88,"label":"save_order"}]}]}},`+
				`{"id":"q1","name":"orders-db","namespace":"remote","start_time":101.6,"end_time":101.7,"sql":`+
				`{"sanitized_query":"SELECT * FROM orders WHERE id = ?","database_type":"PostgreSQL","url":"db:5432"}}]}]}`),
		},
	}
}

var pageTraceSegmentRows = []core.TableRow{
	segmentHeadings,
	{"↑ orders-api", "2.40s", "█████━━━━━━━━━━━━━━━████", "502, fault", ""},
	{"    orders", "1.50s", "·····█████━━━━━━━███····", "", ""},
	{"●     DynamoDB", "600ms", strings.Repeat("·", 10) + strings.Repeat("█", 6) + strings.Repeat("·", 8), "400, error, exception", "aws PutItem"},
	{"      orders-db", "100ms", strings.Repeat("·", 16) + "█" + strings.Repeat("·", 7), "", "remote"},
}

func newTracePageTest(t *testing.T, api *xrayfake.Api) *TracePageView {
	t.Helper()
	var serviceCtx = uitest.NewServiceContextWith[awsapi.XRayApi](api)
	var view = NewTracePageView(serviceCtx)
	uitest.RunApp(t, serviceCtx.App)
	return view
}

func TestTracePage__OpeningATraceLoadsItAndSelectsWhereItsFailureStarted(t *testing.T) {
	var api = xrayfake.New(xrayfake.WithTrace(newPageTrace("t1")))
	var view = newTracePageTest(t, api)
	var app = view.serviceCtx.App

	uitest.OnUI(t, app, func() { view.OpenTrace(newSummary("t1", "/orders", 30), nil) })

	uitest.Eventually(t, app, func() bool { return view.SegmentsTable.GetCellText(4, 0) == "      orders-db" },
		"the segments of the trace to be shown")
	uitest.OnUI(t, app, func() {
		uitest.AssertTableRows(t, view.SegmentsTable, pageTraceSegmentRows)
		// The segment the failure started at is selected and shown
		if got := view.SegmentsTable.GetSelectedSegment().document.Name; got != "DynamoDB" {
			t.Errorf("segment selected = %q, want DynamoDB", got)
		}
		if row, _ := view.SegmentsTable.GetTable().GetSelection(); row != 3 {
			t.Errorf("row selected = %d, want 3, the row of DynamoDB", row)
		}
		uitest.AssertDetailsRows(t, view.SegmentTable.DetailsTable, []core.TableRow{
			{"Name", "DynamoDB"},
			{"ID", "sub-put"},
			{"Origin", ""},
			{"Call", "aws PutItem"},
			{"Started", "+1.00s"},
			{"Duration", "600ms"},
			{"Status", "400"},
			{"Flags", "error, exception"},
			{"Failure", "started here, spread to orders-api"},
			{"Exceptions"},
			{"Exception", "ConditionalCheckFailedException: The conditional request failed (remote)"},
			{"", "  at save_order (app/orders.py:88)"},
			{"Annotations"},
			{"customer", "c-42"},
			{"AWS"},
			{"operation", "PutItem"},
			{"table_name", "orders"},
		})
		if got := view.SummaryTable.GetCellText(0, 1); got != "t1" {
			t.Errorf("summary trace ID = %q, want t1", got)
		}
		if got := view.ExceptionsTable.GetCellText(0, 0); got != "DynamoDB" {
			t.Errorf("first exception is of %q, want DynamoDB", got)
		}
		uitest.AssertDetailsRows(t, view.CriticalTable, []core.TableRow{
			{"orders-api", "900ms, 38%, AWS::ApiGateway::Stage"},
			{"orders", "800ms, 33%"},
			{"DynamoDB aws PutItem", "600ms, 25%, table orders"},
			{"orders-db remote", "100ms, 4%, SELECT * FROM orders WHERE id = ?"},
		})
	})
	if got := api.TracesAskedFor(); !slices.Equal(got, []string{"t1"}) {
		t.Errorf("traces loaded = %q, want t1 once", got)
	}
}

func TestTracePage__SelectingASegmentShowsAllOfItAndNothingOfTheOthers(t *testing.T) {
	var trace = newPageTrace("t1")
	var view = newTracePageTest(t, xrayfake.New())
	var app = view.serviceCtx.App
	uitest.OnUI(t, app, func() { view.OpenTrace(newSummary("t1", "/orders", 30), &trace) })

	uitest.OnUI(t, app, func() { view.SegmentsTable.Select(1, 0) })

	uitest.OnUI(t, app, func() {
		uitest.AssertDetailsRows(t, view.SegmentTable.DetailsTable, []core.TableRow{
			{"Name", "orders-api"},
			{"ID", "api"},
			{"Origin", "AWS::ApiGateway::Stage"},
			{"Call", ""},
			{"Started", "+0ms"},
			{"Duration", "2.40s"},
			{"Own Time", "900ms, 38%"},
			{"Status", "502"},
			{"Flags", "fault"},
			{"Failure", "from DynamoDB"},
			{"Gaps"},
			{"+0ms", "500ms, before orders"},
			{"+2.00s", "400ms, after orders"},
			{"HTTP"},
			{"Method", "POST"},
			{"URL", "https://api.example.com/orders"},
			{"Client IP", "203.0.113.7"},
		})
	})

	uitest.OnUI(t, app, func() { view.SegmentsTable.Select(3, 0) })

	uitest.OnUI(t, app, func() {
		// The document is of the segment, without the segments under it
		var document = view.DocumentView.GetText()
		if !strings.Contains(document, `"operation": "PutItem"`) || strings.Contains(document, "orders-db") {
			t.Errorf("document =\n%s\nwant the json of DynamoDB alone", document)
		}
	})

	uitest.OnUI(t, app, func() { view.SegmentsTable.Select(4, 0) })

	uitest.OnUI(t, app, func() {
		uitest.AssertDetailsRows(t, view.SegmentTable.DetailsTable, []core.TableRow{
			{"Name", "orders-db"},
			{"ID", "q1"},
			{"Origin", ""},
			{"Call", "remote"},
			{"Started", "+1.60s"},
			{"Duration", "100ms"},
			{"Status", ""},
			{"Flags", ""},
			{"SQL"},
			{"Query", "SELECT * FROM orders WHERE id = ?"},
			{"Database", "PostgreSQL"},
			{"URL", "db:5432"},
		})
	})
}

func TestTracePage__TraceWithoutFailuresOpensOnItsFirstSegment(t *testing.T) {
	var trace = types.Trace{Id: aws.String("t1"), Segments: []types.Segment{
		segmentOf("api", `{"id":"api","name":"orders-api","start_time":1,"end_time":2,"subsegments":[`+
			`{"id":"sub","name":"DynamoDB","start_time":1.2,"end_time":1.4}]}`),
	}}
	var view = newTracePageTest(t, xrayfake.New())
	var app = view.serviceCtx.App

	uitest.OnUI(t, app, func() { view.OpenTrace(newSummary("t1", "/orders", 30), &trace) })

	uitest.OnUI(t, app, func() {
		if got := view.SegmentsTable.GetSelectedSegment().document.Name; got != "orders-api" {
			t.Errorf("segment selected = %q, want orders-api", got)
		}
		if got := view.SegmentTable.GetCellText(0, 1); got != "orders-api" {
			t.Errorf("segment shown = %q, want orders-api", got)
		}
		if got := view.SegmentsTable.GetCellText(1, 0); got != "  orders-api" {
			t.Errorf("first row = %q, want no marker", got)
		}
	})
}

func TestTracePage__TraceThatLoadsAfterAnotherIsOpenedIsNotShown(t *testing.T) {
	var second = newTrace("t2")
	var api = xrayfake.New(xrayfake.WithTrace(newPageTrace("t1")))
	var release = api.HoldTrace("t1")
	t.Cleanup(release)
	var view = newTracePageTest(t, api)
	var app = view.serviceCtx.App

	uitest.OnUI(t, app, func() { view.OpenTrace(newSummary("t1", "/orders", 30), nil) })
	uitest.Eventually(t, app, func() bool { return len(api.TracesAskedFor()) == 1 }, "t1 to be loading")
	uitest.OnUI(t, app, func() { view.OpenTrace(newSummary("t2", "/carts", 20), &second) })
	release()

	uitest.Consistently(t, app, 2*core.SelectionLoadDelay, func() bool {
		// t2 has three segments, the first of which is not json
		return view.SegmentsTable.GetCellText(1, 0) == "  s3" && view.SegmentsTable.GetCellText(4, 0) == "" &&
			view.SummaryTable.GetCellText(0, 1) == "t2"
	}, "the segments of t2 to stay")
}

func TestTracePage__ResetLoadsTheTraceAgain(t *testing.T) {
	var api = xrayfake.New(xrayfake.WithTrace(newPageTrace("t1")))
	var view = newTracePageTest(t, api)
	var app = view.serviceCtx.App
	uitest.OnUI(t, app, func() {
		view.OpenTrace(newSummary("t1", "/orders", 30), nil)
		app.SetFocus(view.SegmentsTable)
	})
	uitest.Eventually(t, app, func() bool { return view.SegmentsTable.GetCellText(4, 0) == "      orders-db" },
		"the segments of the trace to be shown")

	uitest.PressRune(t, app, core.APP_KEY_BINDINGS.Reset)

	uitest.Eventually(t, app, func() bool { return len(api.TracesAskedFor()) == 2 }, "the trace to be loaded again")
}

func TestTracePage__ErrorLoadingTheTraceIsShown(t *testing.T) {
	var view = newTracePageTest(t, xrayfake.New())
	var callback, received = uitest.CaptureErrors()
	view.SegmentsTable.ErrorMessageCallback = callback

	uitest.OnUI(t, view.serviceCtx.App, func() { view.OpenTrace(newSummary("t1", "/orders", 30), nil) })

	if got := uitest.AwaitError(t, received); !strings.Contains(got, "t1") {
		t.Errorf("error = %q, want it to name the trace", got)
	}
}

func TestTracesPage__SelectedTraceHasItsSegmentsOnceTheDetailsLoadedThem(t *testing.T) {
	var api = xrayfake.New(
		xrayfake.WithTracePages([]types.TraceSummary{newSummary("t1", "/orders", 30)}),
		xrayfake.WithTrace(newTrace("t1")),
		xrayfake.WithTrace(newOpenedTrace()),
	)
	var view = newTracesTest(t, api)
	var app = view.TracesTable.serviceCtx.App

	uitest.OnUI(t, app, func() { view.TracesTable.RefreshTraces(true) })
	uitest.Eventually(t, app, func() bool { return view.DetailsTable.LoadedTrace() != nil }, "the segments of t1 to load")

	uitest.OnUI(t, app, func() {
		var summary, trace = view.SelectedTrace()
		if aws.ToString(summary.Id) != "t1" || trace == nil || aws.ToString(trace.Id) != "t1" {
			t.Errorf("selected = %q with trace %v, want t1 with its segments", aws.ToString(summary.Id), trace)
		}
		// The details then show a trace opened by its ID, which is not the
		// one selected
		view.DetailsTable.OpenTrace(openedTraceId)
	})
	uitest.Eventually(t, app, func() bool { return view.DetailsTable.LoadedTrace() != nil }, "the opened trace to load")

	uitest.OnUI(t, app, func() {
		if summary, trace := view.SelectedTrace(); aws.ToString(summary.Id) != "t1" || trace != nil {
			t.Errorf("selected = %q with trace %v, want t1 without the segments of the opened trace",
				aws.ToString(summary.Id), trace)
		}
	})
}

func TestHomeView__EnterOnATraceOpensItsPage(t *testing.T) {
	var api = xrayfake.New(
		xrayfake.WithTracePages([]types.TraceSummary{newSummary("t1", "/orders", 30)}),
		xrayfake.WithTrace(newPageTrace("t1")),
	)
	var appCtx = uitest.NewAppContext()
	var root = NewXRayHomeView(appCtx, api).(*core.ServiceRootView)
	var screen = uitest.ShowPage(t, appCtx.App, root)
	uitest.PressRune(t, appCtx.App, core.APP_KEY_BINDINGS.Reset)
	uitest.AwaitScreenText(t, appCtx.App, screen, "/orders")

	uitest.PressKey(t, appCtx.App, tcell.KeyEnter)

	// The scale of the bars, to the end of the trace
	uitest.AwaitScreenText(t, appCtx.App, screen, "0              2.40s║")
	uitest.AwaitScreenText(t, appCtx.App, screen, "orders-db")
	uitest.OnUI(t, appCtx.App, func() {
		if got := root.CurrentServicePage(); got != "Trace" {
			t.Errorf("page = %q, want Trace", got)
		}
	})
}

func TestDocumentJson__IsTheSegmentWithoutItsSubsegments(t *testing.T) {
	var tree = newSegmentTree([]types.Segment{
		segmentOf("s1", `{"id":"s1","name":"orders","subsegments":[{"id":"sub","name":"DynamoDB"}]}`),
		segmentOf("s2", "not json"),
	})
	var rows = tree.list()

	if got, want := documentJson(rows[0].document), `{"id":"s1","name":"orders"}`; got != want {
		t.Errorf("document of orders = %s, want %s", got, want)
	}
	if got, want := documentJson(rows[1].document), `{"id":"sub","name":"DynamoDB"}`; got != want {
		t.Errorf("document of DynamoDB = %s, want %s", got, want)
	}
	if got := documentJson(rows[2].document); got != "" {
		t.Errorf("document of a segment that is not json = %s, want none", got)
	}
	if got := documentJson(nil); got != "" {
		t.Errorf("document of no segment = %s, want none", got)
	}
}
