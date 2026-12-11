package xray

import (
	"testing"

	"aws-tui/internal/ui/core"

	"github.com/aws/aws-sdk-go-v2/service/xray/types"
)

// failureTable is the segments of the tree with their markers, and the part
// each plays in the failures of the trace
func failureTable(tree segmentTree) []core.TableRow {
	var rows []core.TableRow
	for _, row := range tree.list() {
		rows = append(rows, core.TableRow{tree.name(row), tree.failures.description(row.document)})
	}
	return rows
}

func TestFailurePaths__DeepestFailingSegmentIsTheOriginAndItsFailingCallersSpreadIt(t *testing.T) {
	var tree = newSegmentTree([]types.Segment{
		segmentOf("api", `{"id":"api","name":"orders-api","start_time":1,"end_time":3,"fault":true,"subsegments":[`+
			`{"id":"sub-lambda","name":"Lambda","start_time":1.1,"end_time":2.9,"fault":true,"subsegments":[`+
			// The function does not say it failed, as is often the case
			`{"id":"fn","name":"orders","start_time":1.2,"end_time":2.8,"subsegments":[`+
			`{"id":"get","name":"DynamoDB","start_time":1.3,"end_time":1.4},`+
			`{"id":"put","name":"DynamoDB","start_time":1.5,"end_time":2,"error":true}]}]}]}`),
	})

	assertRows(t, failureTable(tree), []core.TableRow{
		{"↑ orders-api", "from DynamoDB"},
		{"↑   Lambda", "from DynamoDB"},
		{"      orders", ""},
		{"        DynamoDB", ""},
		{"●       DynamoDB", "started here, spread to orders-api"},
	})
	if got := tree.failures.first; got == nil || got.Id != "put" {
		t.Errorf("first origin = %v, want the DynamoDB that failed", got)
	}
}

func TestFailurePaths__ParallelFailuresAreEachAnOrigin(t *testing.T) {
	var tree = newSegmentTree([]types.Segment{
		segmentOf("fn", `{"id":"fn","name":"orders","start_time":1,"end_time":3,"fault":true,"subsegments":[`+
			`{"id":"put","name":"DynamoDB","start_time":1.1,"end_time":2,"throttle":true},`+
			`{"id":"pay","name":"payments","start_time":1.1,"end_time":2.5,"fault":true}]}`),
	})

	assertRows(t, failureTable(tree), []core.TableRow{
		{"↑ orders", "from DynamoDB, payments"},
		{"●   DynamoDB", "started here, spread to orders"},
		{"●   payments", "started here, spread to orders"},
	})
}

func TestFailurePaths__FailureThatDidNotSpreadIsAnOriginOnItsOwn(t *testing.T) {
	var tree = newSegmentTree([]types.Segment{
		segmentOf("fn", `{"id":"fn","name":"orders","start_time":1,"end_time":3,"subsegments":[`+
			`{"id":"put","name":"DynamoDB","start_time":1.1,"end_time":2,"error":true}]}`),
	})

	assertRows(t, failureTable(tree), []core.TableRow{
		{"  orders", ""},
		{"●   DynamoDB", "started here"},
	})
}

func TestFailurePaths__SegmentCalledThroughAParentIdIsUnderItsCaller(t *testing.T) {
	var tree = newSegmentTree([]types.Segment{
		// The table is a segment of its own, which names the subsegment that
		// called it, and it is where the failure started
		segmentOf("table", `{"id":"table","parent_id":"put","name":"orders-table","origin":"AWS::DynamoDB::Table",`+
			`"inferred":true,"start_time":1.2,"end_time":1.8,"throttle":true}`),
		segmentOf("fn", `{"id":"fn","name":"orders","start_time":1,"end_time":3,"fault":true,"subsegments":[`+
			`{"id":"put","name":"DynamoDB","start_time":1.1,"end_time":2,"error":true}]}`),
	})

	assertRows(t, failureTable(tree), []core.TableRow{
		{"↑ orders", "from orders-table"},
		{"↑   DynamoDB", "from orders-table"},
		{"●     orders-table", "started here, spread to orders"},
	})
}

func TestFailurePaths__CauseRecordedElsewhereIsNeverAnOrigin(t *testing.T) {
	var tree = newSegmentTree([]types.Segment{
		// The function faulted with the exception its subsegment recorded,
		// which does not say it failed
		segmentOf("fn", `{"id":"fn","name":"orders","start_time":1,"end_time":3,"fault":true,"cause":"e1",`+
			`"subsegments":[{"id":"put","name":"DynamoDB","start_time":1.1,"end_time":2,`+
			`"cause":{"exceptions":[{"id":"e1","type":"ValidationException"}]}}]}`),
		// An exception that is not in the trace leaves where it started unknown
		segmentOf("worker", `{"id":"worker","name":"worker","start_time":1,"end_time":2,"fault":true,"cause":"missing"}`),
	})

	assertRows(t, failureTable(tree), []core.TableRow{
		{"↑ orders", "from DynamoDB"},
		{"●   DynamoDB", "started here, spread to orders"},
		{"↑ worker", "spread from a segment it called"},
	})
}

func TestFailurePaths__TraceWithoutFailuresHasNoMarkers(t *testing.T) {
	var tree = newSegmentTree([]types.Segment{
		segmentOf("fn", `{"id":"fn","name":"orders","start_time":1,"end_time":3,"subsegments":[`+
			`{"id":"put","name":"DynamoDB","start_time":1.1,"end_time":2}]}`),
	})

	assertRows(t, failureTable(tree), []core.TableRow{
		{"  orders", ""},
		{"    DynamoDB", ""},
	})
	if tree.failures.first != nil {
		t.Errorf("first origin = %v, want none", tree.failures.first)
	}
}

func TestFailurePaths__ExceptionRecordedInAnotherBranchSpreadsToTheSegmentThatNamesIt(t *testing.T) {
	// The handler faulted with the exception the worker beside it recorded,
	// and is shown before it
	var tree = newSegmentTree([]types.Segment{
		segmentOf("fn", `{"id":"fn","name":"orders","start_time":1,"end_time":3,"subsegments":[`+
			`{"id":"handler","name":"handler","start_time":1.1,"end_time":2.5,"fault":true,"cause":"e1"},`+
			`{"id":"worker","name":"worker","start_time":1.2,"end_time":2,"error":true,`+
			`"cause":{"exceptions":[{"id":"e1","type":"TimeoutError"}]}}]}`),
	})

	assertRows(t, failureTable(tree), []core.TableRow{
		{"  orders", ""},
		{"↑   handler", "from worker"},
		{"●   worker", "started here, spread to handler"},
	})
}
