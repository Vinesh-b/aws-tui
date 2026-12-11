package xray

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"aws-tui/internal/ui/core"
	"aws-tui/internal/ui/uitest"
	"aws-tui/internal/ui/xray/xrayfake"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/xray/types"
)

func assertRows(t *testing.T, got, want []core.TableRow) {
	t.Helper()
	if !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("rows =\n%s\nwant\n%s", formatRows(got), formatRows(want))
	}
}

func TestSegmentTree__ExceptionsShowTheirStackUnderTheSegmentThatRecordedThem(t *testing.T) {
	var segments = []types.Segment{
		segmentOf("fn", `{"id":"fn","name":"orders","start_time":1,"end_time":2,"subsegments":[`+
			`{"id":"sub-put","name":"DynamoDB","namespace":"aws","start_time":1.1,"end_time":1.5,"error":true,`+
			`"aws":{"operation":"PutItem"},"cause":{"working_directory":"/var/task/","exceptions":[`+
			`{"id":"e1","type":"ConditionalCheckFailedException","message":"The conditional request failed",`+
			`"remote":true,"stack":[`+
			`{"path":"/var/task/app/orders.py","line":88,"label":"save_order"},`+
			`{"path":"/opt/python/botocore/client.py","line":12},`+
			`{"label":"<module>"}]}]}},`+
			`{"id":"sub-http","name":"payments.internal","namespace":"remote","start_time":1.5,"end_time":1.9,`+
			`"fault":true,"cause":{"exceptions":[{"id":"e2","message":"503 Service Unavailable"}]}}]}`),
	}

	var tree = newSegmentTree(segments)

	assertRows(t, tree.exceptionRows(), []core.TableRow{
		{"DynamoDB", "ConditionalCheckFailedException: The conditional request failed (remote)"},
		{"", "  at save_order (app/orders.py:88)"},
		{"", "  at /opt/python/botocore/client.py:12"},
		{"", "  at <module>"},
		{"payments.internal", "503 Service Unavailable"},
	})
	assertRows(t, tree.rows(), []core.TableRow{
		{"  orders", "████████████████████ 1.00s"},
		{"●   DynamoDB", "··████████·········· aws PutItem, 400ms, error, exception"},
		{"●   payments.internal", "··········████████·· remote, 400ms, fault, exception"},
	})
}

func TestSegmentTree__CauseGivenAsAnIdPointsToTheSegmentWithTheException(t *testing.T) {
	var segments = []types.Segment{
		segmentOf("fn", `{"id":"fn","name":"orders","start_time":1,"end_time":2,"fault":true,"cause":"e1",`+
			`"subsegments":[{"id":"sub","name":"DynamoDB","start_time":1.2,"end_time":1.4,`+
			`"cause":{"exceptions":[{"id":"e1","type":"ThrottlingException","message":"Rate exceeded"}]}}]}`),
		segmentOf("other", `{"id":"other","name":"worker","start_time":1,"end_time":1.5,"cause":"missing"}`),
	}

	var tree = newSegmentTree(segments)

	// The segments keep their names and times, which they would lose if a
	// cause of this form failed the reading of the document
	assertRows(t, tree.rows(), []core.TableRow{
		// The fault of orders started at the exception DynamoDB recorded
		{"↑ orders", "████████████████████ 1.00s, fault, exception"},
		{"●   DynamoDB", "····████············ 200ms, exception"},
		{"  worker", "██████████·········· 500ms, exception"},
	})
	assertRows(t, tree.exceptionRows(), []core.TableRow{
		{"orders", "see DynamoDB: ThrottlingException: Rate exceeded"},
		{"DynamoDB", "ThrottlingException: Rate exceeded"},
		{"worker", "exception missing"},
	})
}

func TestSegmentTree__ChainedExceptionsShowWhatCausedThem(t *testing.T) {
	var segments = []types.Segment{
		segmentOf("fn", `{"id":"fn","name":"orders","start_time":1,"end_time":2,"cause":{"exceptions":[`+
			`{"id":"e1","type":"OrderFailed","cause":"e2","stack":[{"label":"place"}]},`+
			`{"id":"e2","type":"HTTPError","message":"503","cause":"e3","stack":[{"label":"post"}]},`+
			`{"id":"e3","type":"TimeoutError","cause":"elsewhere"}]},"subsegments":[`+
			// A chain that comes back to itself is shown once
			`{"id":"sub-loop","name":"looped","cause":{"exceptions":[`+
			`{"id":"l1","type":"A","cause":"l2"},{"id":"l2","type":"B","cause":"l1"}]}},`+
			// The cause of an exception may be recorded by another segment
			`{"id":"sub-remote","name":"retry","cause":{"exceptions":[{"id":"r1","type":"RetryFailed","cause":"e3"}]}}]}`),
	}

	assertRows(t, newSegmentTree(segments).exceptionRows(), []core.TableRow{
		{"orders", "OrderFailed"},
		{"", "  at place"},
		{"", "  caused by: HTTPError: 503"},
		{"", "  at post"},
		{"", "  caused by: TimeoutError"},
		{"", "  caused by: exception elsewhere"},
		{"looped", "A"},
		{"", "  caused by: B"},
		{"retry", "RetryFailed"},
		{"", "  caused by: see orders: TimeoutError"},
	})
}

func TestSegmentTree__LongStacksAreCutWithTheCountOfFramesLeftOut(t *testing.T) {
	var frames []string
	for i := range stackFramesShown + 2 {
		frames = append(frames, fmt.Sprintf(`{"label":"frame%d"}`, i))
	}
	var segments = []types.Segment{
		segmentOf("fn", `{"id":"fn","name":"orders","start_time":1,"end_time":2,"cause":{"exceptions":[`+
			`{"id":"e1","type":"RecursionError","truncated":30,"skipped":4,"stack":[`+strings.Join(frames, ",")+`]}]}}`),
	}

	var want = []core.TableRow{{"orders", "RecursionError"}}
	for i := range stackFramesShown {
		want = append(want, core.TableRow{"", fmt.Sprintf("  at frame%d", i)})
	}
	want = append(want,
		core.TableRow{"", "  … 32 more frames"},
		core.TableRow{"", "  … 4 exceptions left out"},
	)
	assertRows(t, newSegmentTree(segments).exceptionRows(), want)
}

func TestSegmentTree__CauseOfAnotherFormIsLeftOutWithoutLosingTheSegment(t *testing.T) {
	for _, cause := range []string{`42`, `null`, `["e1"]`, `{"exceptions":"e1"}`} {
		var tree = newSegmentTree([]types.Segment{
			segmentOf("s1", `{"id":"s1","name":"orders","start_time":1,"end_time":2,"cause":`+cause+`}`),
		})

		if got, want := tree.rows(), []core.TableRow{{"  orders", "████████████████████ 1.00s"}}; !slices.EqualFunc(got, want, slices.Equal) {
			t.Errorf("cause %s: rows = %q, want the segment with its name and times, and no exception", cause, got)
		}
		if got := tree.exceptionRows(); len(got) != 0 {
			t.Errorf("cause %s: exception rows = %q, want none", cause, got)
		}
	}
}

func TestSegmentTree__SqlQueriesAreShownBySegment(t *testing.T) {
	var segments = []types.Segment{
		segmentOf("fn", `{"id":"fn","name":"orders","start_time":1,"end_time":2,"subsegments":[`+
			`{"id":"q1","name":"orders-db","namespace":"remote","start_time":1.1,"end_time":1.2,"sql":`+
			`{"sanitized_query":"SELECT * FROM orders WHERE id = ?","database_type":"PostgreSQL","url":"db:5432"}},`+
			`{"id":"q2","name":"cache-db","start_time":1.2,"end_time":1.3,"sql":{"sanitized_query":"SELECT 1"}},`+
			`{"id":"q3","name":"no-query","start_time":1.3,"end_time":1.4,"sql":{"database_type":"MySQL"}}]}`),
	}

	assertRows(t, newSegmentTree(segments).dataSections(), []core.TableRow{
		{"SQL"},
		{"orders-db", "PostgreSQL: SELECT * FROM orders WHERE id = ?"},
		{"cache-db", "SELECT 1"},
	})
}

func TestTracesPage__ExceptionsOfTheSegmentsAreShownAfterThem(t *testing.T) {
	var summary = newSummary("t1", "/orders", 30)
	var api = xrayfake.New(
		xrayfake.WithTracePages([]types.TraceSummary{summary}),
		xrayfake.WithTrace(types.Trace{Id: aws.String("t1"), Segments: []types.Segment{
			segmentOf("fn", `{"id":"fn","name":"orders","start_time":1,"end_time":2,"fault":true,`+
				`"annotations":{"customer":"c-42"},`+
				`"cause":{"exceptions":[{"id":"e1","type":"KeyError","message":"'sku'",`+
				`"stack":[{"path":"app.py","line":7,"label":"handler"}]}]}}`),
		}}),
	)
	var view = newTracesTest(t, api)
	var app = view.TracesTable.serviceCtx.App

	view.TracesTable.RefreshTraces(true)

	// The summary is shown before the segments, so the wait is for the
	// section only the segments give
	var want = []core.TableRow{
		{"Trace ID", "t1"},
		{"Start Time", "2026-11-14 09:30:00"},
		{"Duration", "1.50s"},
		{"Response Time", "125ms"},
		{"Entry Point", "orders-api (AWS::ApiGateway::Stage)"},
		{"Method", "POST"},
		{"URL", "/orders"},
		{"Status", "502"},
		{"Client IP", "203.0.113.7"},
		{"Fault", "true"},
		{"Error", "false"},
		{"Throttle", "false"},
		{"Partial", "false"},
		{"Users", "alice"},
		{"Root Causes"},
		{"orders", "Fault: ProvisionedThroughputExceededException: Rate exceeded"},
		{"Services"},
		{"orders-api", "AWS::ApiGateway::Stage"},
		{"orders", "AWS::Lambda::Function"},
		{"Resources"},
		{"ARN", "arn:aws:lambda:us-east-1:123456789012:function:orders"},
		{"Segments"},
		{"● orders", "████████████████████ 1.00s, fault, exception"},
		{"Exceptions"},
		{"orders", "KeyError: 'sku'"},
		{"", "  at handler (app.py:7)"},
		{"Annotations"},
		{"orders: customer", "c-42"},
	}
	uitest.Eventually(t, app, func() bool {
		return view.DetailsTable.GetCellText(len(want)-1, 0) == "orders: customer"
	}, "the segments of the trace to be shown")
	uitest.OnUI(t, app, func() { uitest.AssertDetailsRows(t, view.DetailsTable.DetailsTable, want) })
}
