package xray

import (
	"fmt"
	"testing"

	"aws-tui/internal/ui/core"
)

func TestSegmentTree__OwnTimeAndGaps(t *testing.T) {
	// The gaps after the calls get longer, so the longest are the last
	var many []string
	for idx, start := range []float64{100, 101.1, 102.3, 103.6, 105, 106.5, 108.1} {
		many = append(many, span(fmt.Sprintf("c%d", idx), start, start+1))
	}

	for _, test := range []struct {
		name     string
		document string
		own      []core.TableRow
		gaps     []core.TableRow
	}{
		{"no calls", span("fn", 100, 110), nil, nil},
		{
			"before, between and after the calls",
			span("fn", 100, 110, span("a", 101, 103), span("b", 103, 105), span("c", 107, 109.5)),
			[]core.TableRow{{"Own Time", "3.50s, 35%"}},
			[]core.TableRow{
				{"+0ms", "1.00s, before a"},
				{"+5.00s", "2.00s, between b and c"},
				{"+9.50s", "500ms, after c"},
			},
		},
		{
			// The second call is within the first, which is the one that ends
			// as the gap starts
			"overlapping calls",
			span("fn", 100, 110, span("a", 100, 106), span("b", 101, 103), span("c", 105, 107)),
			[]core.TableRow{{"Own Time", "3.00s, 30%"}},
			[]core.TableRow{{"+7.00s", "3.00s, after c"}},
		},
		{
			"calls for all of its time",
			span("fn", 100, 110, span("a", 99, 105), span("b", 105, 120)),
			[]core.TableRow{{"Own Time", "0ms, 0%"}}, nil,
		},
		{
			"gap too short to show",
			span("fn", 100, 110, span("a", 100, 105), span("b", 105.0001, 110)),
			[]core.TableRow{{"Own Time", "0ms, <1%"}}, nil,
		},
		{
			"more gaps than are shown",
			span("fn", 100, 109.8, many...),
			[]core.TableRow{{"Own Time", "2.80s, 29%"}},
			[]core.TableRow{
				{"+3.30s", "300ms, between c2 and c3"},
				{"+4.60s", "400ms, between c3 and c4"},
				{"+6.00s", "500ms, between c4 and c5"},
				{"+7.50s", "600ms, between c5 and c6"},
				{"+9.10s", "700ms, after c6"},
				{"…", "2 more, 300ms"},
			},
		},
		{
			"call still running",
			span("fn", 100, 110, span("a", 100, 104), `{"name":"b","start_time":104,"in_progress":true}`),
			[]core.TableRow{{"Own Time", "6.00s, 60%, with 1 call not timed"}},
			[]core.TableRow{{"+4.00s", "6.00s, after a"}},
		},
		{
			"only calls without times",
			span("fn", 100, 110, `{"name":"a"}`, `{"name":"b"}`),
			[]core.TableRow{{"Own Time", "10.00s, 100%, with 2 calls not timed"}}, nil,
		},
		{
			"still running itself",
			`{"name":"fn","start_time":100,"in_progress":true,"subsegments":[` + span("a", 101, 102) + `]}`, nil, nil,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var tree = treeOf(test.document)
			var document = tree.list()[0].document
			assertRows(t, tree.ownTimeRows(document), test.own)
			assertRows(t, tree.gapRows(document), test.gaps)
		})
	}
}
