package xray

import (
	"slices"
	"strings"
	"testing"

	"aws-tui/internal/ui/core"
	"aws-tui/internal/ui/uitest"
	"aws-tui/internal/ui/xray/xrayfake"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/xray/types"
	"github.com/gdamore/tcell/v2"
)

func TestSegmentTree__BarIsDrawnToTheNearestHalfCell(t *testing.T) {
	// The trace is drawn in 10 cells, so each half cell is a second
	var tree = segmentTree{start: 100, end: 120}
	for _, test := range []struct {
		name       string
		start, end *float64
		want       string
	}{
		{"the whole trace", aws.Float64(100), aws.Float64(120), "██████████"},
		{"whole cells", aws.Float64(104), aws.Float64(108), "··██······"},
		{"half a cell at both ends", aws.Float64(103), aws.Float64(109), "·▐██▌·····"},
		{"no time at the start", aws.Float64(100), aws.Float64(100), "▌·········"},
		{"no time in a cell", aws.Float64(105), aws.Float64(105.1), "··▐·······"},
		{"no time at the end", aws.Float64(120), aws.Float64(120), "·········▐"},
		{"still running", aws.Float64(100), nil, ""},
		{"no times", nil, nil, ""},
	} {
		if got := tree.bar(&segmentDocument{StartTime: test.start, EndTime: test.end}, 10); got != test.want {
			t.Errorf("%s: bar = %q, want %q", test.name, got, test.want)
		}
	}
}

func TestSegmentTree__ScaleHasTheLabelsThatFit(t *testing.T) {
	var tree = segmentTree{start: 100, end: 102.4}
	for _, test := range []struct {
		width int
		want  string
	}{
		// The labels at the end would touch with one for each quarter
		{40, "0                   1.20s          2.40s"},
		{48, "0           600ms       1.20s       1.80s  2.40s"},
		{24, "0           1.20s  2.40s"},
		{20, "0              2.40s"},
		{8, "0  2.40s"},
		{7, timelineHeading},
	} {
		if got := tree.scale(test.width); got != test.want {
			t.Errorf("scale of %d cells = %q, want %q", test.width, got, test.want)
		}
	}

	if got := (segmentTree{start: 5, end: 5}).scale(40); got != timelineHeading {
		t.Errorf("scale of a trace that took no time = %q, want the heading", got)
	}
}

func TestSegmentTree__CriticalBarIsSolidWhileTheResponseWaitedOnTheSegment(t *testing.T) {
	// The trace is drawn in 10 cells, so each half cell is a second
	var document = &segmentDocument{StartTime: aws.Float64(103), EndTime: aws.Float64(117)}
	var tree = segmentTree{start: 100, end: 120}
	for _, test := range []struct {
		name     string
		critical []interval
		want     string
	}{
		{"none of its time", nil, "·╺━━━━━━╸·"},
		{"all of its time", []interval{{103, 117}}, "·▐██████▌·"},
		{"whole cells", []interval{{104, 106}, {110, 114}}, "·╺█━━██━╸·"},
		{"half of a cell", []interval{{105, 107}}, "·╺▐▌━━━━╸·"},
		{"too short for half a cell", []interval{{108, 108.01}}, "·╺━━▌━━━╸·"},
	} {
		tree.critical.intervals = map[*segmentDocument][]interval{document: test.critical}
		if got := tree.criticalBar(document, 10); got != test.want {
			t.Errorf("%s: bar = %q, want %q", test.name, got, test.want)
		}
	}

	// Thin bars would say the response waited on none of the segments
	tree.critical.intervals = nil
	if got, want := tree.criticalBar(document, 10), "·▐██████▌·"; got != want {
		t.Errorf("bar without a critical path = %q, want %q", got, want)
	}
}

// drawnSegments is the text drawn of the rows of the list at the width
func drawnSegments(t *testing.T, table *TraceSegmentsTable, width int) []string {
	t.Helper()
	var screen = tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatalf("failed to init screen: %v", err)
	}
	defer screen.Fini()
	screen.SetSize(width, 7)
	table.SetRect(0, 0, width, 7)
	table.Draw(screen)
	screen.Show()

	var rows []string
	for _, line := range strings.Split(uitest.ScreenText(screen), "\n")[1:6] {
		var inner = []rune(line)
		rows = append(rows, strings.TrimRight(string(inner[1:len(inner)-1]), " "))
	}
	return rows
}

func TestTraceSegmentsTable__BarsFitTheWidthOfTheTable(t *testing.T) {
	var table = NewTraceSegmentsTable(uitest.NewAppContext())
	table.SetTree(newSegmentTree(newPageTrace("t1").Segments))

	var narrow = []string{
		"Name            Time  0              2.40s",
		"↑ orders-api    2.40s ████━━━━━━━━━━━━▐███",
		"    orders      1.50s ····████▌━━━━━██▌···",
		"●     DynamoDB  600ms ········▐████▌······",
		"      orders-db 100ms ·············▐······",
	}
	var wide = []string{
		"Name            Time  0           600ms       1.20s       1.80s  2.40s Status                Call",
		"↑ orders-api    2.40s ██████████━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━████████ 502, fault",
		"    orders      1.50s ··········██████████━━━━━━━━━━━━━━██████········",
		"●     DynamoDB  600ms ····················████████████················ 400, error, exception aws PutItem",
		"      orders-db 100ms ································██··············                       remote",
	}
	// The widths are of the rows with the border
	const narrowWidth, wideWidth = 44, 106
	if got := drawnSegments(t, table, narrowWidth); !slices.Equal(got, narrow) {
		t.Errorf("narrow =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(narrow, "\n"))
	}
	if got := drawnSegments(t, table, wideWidth); !slices.Equal(got, wide) {
		t.Errorf("wide =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(wide, "\n"))
	}

	// Sorting makes the cells again, and the bars follow their rows
	table.CycleSort(segmentsColumnTime)
	table.CycleSort(segmentsColumnTime)
	table.CycleSort(segmentsColumnTime)
	if got := drawnSegments(t, table, wideWidth); !slices.Equal(got, wide) {
		t.Errorf("after sorting =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(wide, "\n"))
	}
	table.CycleSort(segmentsColumnName)
	for _, line := range drawnSegments(t, table, narrowWidth)[1:] {
		if strings.Contains(line, "orders-db") && line != narrow[4] {
			t.Errorf("sorted row = %q, want %q", line, narrow[4])
		}
	}
	table.CycleSort(segmentsColumnName)
	table.CycleSort(segmentsColumnName)

	// What is copied and saved does not follow the width
	uitest.AssertTableRows(t, table, pageTraceSegmentRows)
}

// newRepeatsTrace is a trace of a function that gets items one after another
// and charges payments some at a time
func newRepeatsTrace(id string) types.Trace {
	return types.Trace{Id: aws.String(id), Segments: []types.Segment{
		segmentOf("fn", `{"id":"fn","name":"orders","start_time":100,"end_time":110,"subsegments":[`+
			strings.Join([]string{
				getItem(101, 102), getItem(102, 103), getItem(103, 104), getItem(104, 105), getItem(105, 106),
				charge(106, 108), charge(106, 108), charge(107, 109), charge(108, 109), charge(108, 109),
			}, ",")+`]}`),
	}}
}

func TestTracePage__RepeatedCallsAreShownForTheirCallerAndTheTrace(t *testing.T) {
	var view = newTracePageTest(t, xrayfake.New())
	var app = view.serviceCtx.App
	var trace = newRepeatsTrace("t1")

	uitest.OnUI(t, app, func() { view.OpenTrace(newSummary("t1", "/orders", 30), &trace) })

	uitest.OnUI(t, app, func() {
		uitest.AssertDetailsRows(t, view.SegmentTable.DetailsTable, []core.TableRow{
			{"Name", "orders"},
			{"ID", "fn"},
			{"Origin", ""},
			{"Call", ""},
			{"Started", "+0ms"},
			{"Duration", "10.00s"},
			{"Own Time", "2.00s, 20%"},
			{"Status", ""},
			{"Flags", ""},
			{"Repeated Calls"},
			{"5 calls", "DynamoDB aws GetItem, one after another, 5.00s, 50% of orders, table orders"},
			{"5 calls", "payments remote, up to 3 at once, 3.00s, 30% of orders"},
			{"Gaps"},
			{"+0ms", "1.00s, before DynamoDB"},
			{"+9.00s", "1.00s, after payments"},
		})
		var first = len(summaryRows(newSummary("t1", "/orders", 30)))
		for idx, want := range []string{"Repeated Calls", "orders: 5 calls", "orders: 5 calls"} {
			if got := view.SummaryTable.GetCellText(first+idx, 0); got != want {
				t.Errorf("summary row = %q, want %q", got, want)
			}
		}
		// The calls themselves repeat nothing
		view.SegmentsTable.Select(2, 0)
		for row := 0; view.SegmentTable.GetCellText(row, 0) != ""; row++ {
			if view.SegmentTable.GetCellText(row, 0) == "Repeated Calls" {
				t.Error("a call is shown with the repeated calls of its caller")
			}
		}
	})
}
