package xray

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"aws-tui/internal/ui/core"

	"github.com/aws/aws-sdk-go-v2/service/xray/types"
)

// span is a segment, or a subsegment, of a name with its times
func span(name string, start, end float64, calls ...string) string {
	return fmt.Sprintf(`{"id":%q,"name":%q,"start_time":%g,"end_time":%g,"subsegments":[%s]}`,
		name, name, start, end, strings.Join(calls, ","))
}

// treeOf is the tree of the segments of the documents
func treeOf(documents ...string) segmentTree {
	var segments []types.Segment
	for idx, document := range documents {
		segments = append(segments, segmentOf(fmt.Sprintf("s%d", idx), document))
	}
	return newSegmentTree(segments)
}

func TestSegmentTree__CriticalPath(t *testing.T) {
	for _, test := range []struct {
		name      string
		documents []string
		// want is when the response waited on each segment, in seconds
		want map[string]string
	}{
		{"no calls", []string{span("fn", 100, 110)}, map[string]string{"fn": "100-110"}},
		{
			"one after another, with gaps",
			[]string{span("fn", 100, 110, span("a", 101, 103), span("b", 103, 105), span("c", 107, 109))},
			map[string]string{"fn": "100-101 105-107 109-110", "a": "101-103", "b": "103-105", "c": "107-109"},
		},
		{
			"nested",
			[]string{span("fn", 100, 110, span("a", 102, 108, span("b", 103, 105)))},
			map[string]string{"fn": "100-102 108-110", "a": "102-103 105-108", "b": "103-105"},
		},
		{
			// The call that ended last is followed back to its start, and
			// then the one that was running when it started
			"parallel",
			[]string{span("fn", 100, 110, span("a", 101, 105), span("b", 102, 108), span("c", 102, 104))},
			map[string]string{"fn": "100-101 108-110", "a": "101-102", "b": "102-108"},
		},
		{
			"parallel, ending together",
			[]string{span("fn", 100, 110, span("a", 105, 108), span("b", 101, 108))},
			map[string]string{"fn": "100-101 108-110", "b": "101-108"},
		},
		{
			"call that outlasts its caller",
			[]string{span("fn", 100, 110, span("a", 109, 120))},
			map[string]string{"fn": "100-109", "a": "109-110"},
		},
		{
			"call that seems to start before its caller",
			[]string{
				span("fn", 100, 110, span("sub", 101, 108)),
				`{"id":"b","parent_id":"sub","name":"b","start_time":99,"end_time":105,"subsegments":[` + span("c", 99, 102) + `]}`,
			},
			map[string]string{"fn": "100-101 108-110", "sub": "105-108", "b": "102-105", "c": "101-102"},
		},
		{
			// The worker is not called from the trace, so nothing waited on it
			"several segments without a caller",
			[]string{span("worker", 105, 130), `{"id":"bad","name":"bad"}`, span("fn", 100, 110)},
			map[string]string{"fn": "100-110"},
		},
		{
			"calls without an end, or that took no time",
			[]string{span("fn", 100, 110, `{"name":"a","start_time":102,"in_progress":true}`, span("b", 105, 105))},
			map[string]string{"fn": "100-110"},
		},
		{"no times", []string{`{"id":"fn","name":"fn","start_time":100,"in_progress":true}`}, map[string]string{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var tree = treeOf(test.documents...)
			var got = map[string]string{}
			var total = 0.0
			for document, intervals := range tree.critical.intervals {
				var texts []string
				for _, each := range intervals {
					texts = append(texts, fmt.Sprintf("%g-%g", each.start, each.end))
				}
				got[document.Name] = strings.Join(texts, " ")
				total += covered(intervals)
			}
			if fmt.Sprint(got) != fmt.Sprint(test.want) {
				t.Errorf("path = %v, want %v", got, test.want)
			}
			if math.Abs(total-tree.critical.total) > 1e-6 {
				t.Errorf("the path takes %g, want the %g the response took", total, tree.critical.total)
			}
		})
	}
}

func TestSegmentTree__CriticalPathOfSegmentsThatCallEachOtherEnds(t *testing.T) {
	// IDs given twice make segments each other's callers
	var tree = treeOf(
		span("e", 100, 110, span("s", 101, 109)),
		`{"id":"e","parent_id":"s","name":"e2","start_time":102,"end_time":108}`,
		`{"id":"s","parent_id":"e","name":"s2","start_time":103,"end_time":107}`,
	)

	var total = 0.0
	for _, intervals := range tree.critical.intervals {
		total += covered(intervals)
	}
	if math.Abs(total-10) > 1e-6 {
		t.Errorf("the path takes %g, want 10", total)
	}
}

func TestSegmentTree__CriticalPathRowsCountTheSameCallsTogether(t *testing.T) {
	// X-Ray adds a segment of the table under each of the calls to it, which
	// are the same calls though each is called from another
	var calls, documents []string
	for idx := range 5 {
		var start = 101 + float64(idx)
		calls = append(calls, fmt.Sprintf(`{"id":"get%d","name":"DynamoDB","namespace":"aws","start_time":%g,"end_time":%g,`+
			`"aws":{"operation":"GetItem","table_name":"orders"}}`, idx, start, start+1))
		documents = append(documents, fmt.Sprintf(`{"id":"table%d","parent_id":"get%d","name":"DynamoDB",`+
			`"origin":"AWS::DynamoDB::Table","start_time":%g,"end_time":%g}`, idx, idx, start+0.125, start+0.875))
	}
	calls = append(calls, span("tiny", 109, 109.01))
	var tree = treeOf(append(documents, span("orders", 100, 110, calls...))...)

	assertRows(t, tree.criticalPathRows(), []core.TableRow{
		{"orders", "4.99s, 50%"},
		{"DynamoDB", "5 calls, 3.75s, 38%, AWS::DynamoDB::Table"},
		{"DynamoDB aws GetItem", "5 calls, 1.25s, 12%, table orders"},
		{"tiny", "10ms, <1%"},
	})
}

func TestSegmentTree__CriticalPathRowsThatLookTheSameNameTheirCaller(t *testing.T) {
	var tree = treeOf(
		span("api", 100, 110, span("orders", 100, 106, span("Overhead", 102, 106)), span("payments", 106, 110)),
		`{"id":"o2","parent_id":"payments","name":"Overhead","start_time":107,"end_time":110}`,
	)

	assertRows(t, tree.criticalPathRows(), []core.TableRow{
		{"Overhead", "4.00s, 40%, from orders"},
		{"Overhead", "3.00s, 30%, from payments"},
		{"orders", "2.00s, 20%"},
		{"payments", "1.00s, 10%"},
	})
}
