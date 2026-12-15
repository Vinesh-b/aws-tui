package core

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

var chartStart = time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)

func chartPoints(values ...float64) []ChartPoint {
	var points []ChartPoint
	for i, v := range values {
		points = append(points, ChartPoint{Time: chartStart.Add(time.Duration(i) * time.Minute), Value: v})
	}
	return points
}

// chartData gives one point a minute and a window that just covers them.
func chartData(values ...float64) ([]ChartPoint, ChartWindow) {
	return chartPoints(values...), minuteWindow(0, len(values))
}

func minuteWindow(from, to int) ChartWindow {
	return ChartWindow{
		Start:  chartStart.Add(time.Duration(from) * time.Minute),
		End:    chartStart.Add(time.Duration(to) * time.Minute),
		Period: time.Minute,
	}
}

func pointAt(minute int, value float64) ChartPoint {
	return ChartPoint{Time: chartStart.Add(time.Duration(minute) * time.Minute), Value: value}
}

func newTestChart() *TimeSeriesChart {
	var chart = NewTimeSeriesChart("chart", newTestAppContext())
	chart.SetBorder(false)
	chart.FormatTime = func(t time.Time, span time.Duration) string {
		if t.Equal(chartStart) {
			return "a"
		}
		return "b"
	}
	return chart
}

func drawChart(t *testing.T, chart *TimeSeriesChart, width, height int) []string {
	t.Helper()
	var screen = tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatalf("failed to init screen: %v", err)
	}
	t.Cleanup(screen.Fini)
	screen.SetSize(width, height)
	chart.SetRect(0, 0, width, height)
	chart.Draw(screen)

	var rows []string
	for row := range height {
		var line strings.Builder
		for col := range width {
			var str, _, _ = screen.Get(col, row)
			if str == "" {
				str = " "
			}
			line.WriteString(str)
		}
		rows = append(rows, line.String())
	}
	return rows
}

func assertRows(t *testing.T, got []string, want []string) {
	t.Helper()
	for i, wantRow := range want {
		if got[i] != wantRow {
			t.Errorf("row %d = %q, want %q", i, got[i], wantRow)
		}
	}
}

func TestTimeSeriesChart__DrawsBarsAxesAndLabels(t *testing.T) {
	var chart = newTestChart()
	chart.SetData(chartData(0, 4, 8, 2))

	var rows = drawChart(t, chart, 6, 5)

	assertRows(t, rows, []string{
		"8│  █ ",
		"4│ ▄█ ",
		"0│ ██▆",
		" └────",
		"  a  b",
	})
}

func TestTimeSeriesChart__ShowsTheLargestValueWhenPointsShareAColumn(t *testing.T) {
	var chart = newTestChart()
	chart.SetData(chartData(1, 8, 1, 1, 1, 1, 1, 1))

	var rows = drawChart(t, chart, 6, 5)

	// 8 points over 4 columns: the spike in the first pair fills column 0
	assertRows(t, rows, []string{"8│█   "})
}

func TestTimeSeriesChart__NonZeroValuesAlwaysShowABar(t *testing.T) {
	var chart = newTestChart()
	chart.SetData(chartData(0.001, 1000, 1000, 1000))

	var rows = drawChart(t, chart, 12, 5)

	if !strings.Contains(rows[2], "0│▁") {
		t.Errorf("bottom row = %q, want a sliver for the tiny value", rows[2])
	}
}

func TestTimeSeriesChart__MessageIsCentredWhenThereAreNoPoints(t *testing.T) {
	var chart = newTestChart()
	chart.SetMessage("No data")

	var rows = drawChart(t, chart, 11, 5)

	if got := strings.TrimSpace(rows[2]); got != "No data" || strings.Index(rows[2], "No data") != 2 {
		t.Errorf("message row = %q", rows[2])
	}
}

func TestTimeSeriesChart__SetDataClearsTheMessage(t *testing.T) {
	var chart = newTestChart()
	chart.SetMessage("Loading")

	chart.SetData(chartData(1))

	if chart.GetMessage() != "" || len(chart.GetPoints()) != 1 {
		t.Errorf("message=%q points=%d", chart.GetMessage(), len(chart.GetPoints()))
	}
}

func TestTimeSeriesChart__TooSmallToDrawDoesNotPanic(t *testing.T) {
	var chart = newTestChart()
	chart.SetData(chartData(1, 2, 3))

	drawChart(t, chart, 3, 2)
	drawChart(t, chart, 1, 1)
}

func TestTimeSeriesChart__SinglePointAndConstantValuesDraw(t *testing.T) {
	var chart = newTestChart()

	chart.SetData(chartData(5))
	drawChart(t, chart, 10, 6)
	chart.SetData(chartData(0, 0, 0))
	drawChart(t, chart, 10, 6)
	chart.SetZeroBased(false)
	chart.SetData(chartData(500, 500))
	drawChart(t, chart, 10, 6)
	chart.SetData(chartData(0, 0))
	drawChart(t, chart, 10, 6)
}

func TestTimeSeriesChart__MissingPeriodsShowAsGaps(t *testing.T) {
	var chart = newTestChart()
	var points = []ChartPoint{pointAt(0, 8), pointAt(1, 8), pointAt(6, 8), pointAt(7, 8)}
	chart.SetData(points, minuteWindow(0, 8))

	var rows = drawChart(t, chart, 10, 5)

	assertRows(t, rows, []string{
		"8│██    ██",
		"4│██    ██",
		"0│██····██",
	})
}

func TestTimeSeriesChart__PointsSpanTheColumnsOfTheirPeriod(t *testing.T) {
	var chart = newTestChart()
	chart.SetData([]ChartPoint{pointAt(0, 8), pointAt(1, 4)}, minuteWindow(0, 2))

	var rows = drawChart(t, chart, 10, 5)

	assertRows(t, rows, []string{
		"8│████    ",
		"4│████▄▄▄▄",
		"0│████████",
	})
}

func TestTimeSeriesChart__TimeAxisLabelsTheWholeWindow(t *testing.T) {
	var chart = newTestChart()
	chart.FormatTime = func(t time.Time, span time.Duration) string {
		return strconv.Itoa(int(t.Sub(chartStart).Minutes()))
	}
	// The data only starts 6 minutes into the window
	chart.SetData([]ChartPoint{pointAt(6, 8), pointAt(9, 8)}, minuteWindow(0, 10))

	var rows = drawChart(t, chart, 14, 5)

	if rows[4] != "  0    5    10" {
		t.Errorf("time row = %q, want the window start, middle and end", rows[4])
	}
}

func TestTimeSeriesChart__FittedAxisStartsNearTheSmallestValue(t *testing.T) {
	var chart = newTestChart()
	chart.SetZeroBased(false)
	chart.SetData(chartData(480, 500, 520))

	var rows = drawChart(t, chart, 10, 5)

	if !strings.HasPrefix(rows[2], "478│") {
		t.Errorf("bottom row = %q, want the axis to start at 478", rows[2])
	}
}

func TestTimeSeriesChart__FittedAxisOfPositiveValuesStopsAtZero(t *testing.T) {
	var chart = newTestChart()
	chart.SetZeroBased(false)
	chart.SetData(chartData(0, 10))

	var rows = drawChart(t, chart, 12, 5)

	if !strings.HasPrefix(rows[2], "    0│") {
		t.Errorf("bottom row = %q, want the axis to stop at 0", rows[2])
	}
}

func TestTimeSeriesChart__EmptyWindowIsTakenFromThePoints(t *testing.T) {
	var chart = newTestChart()

	chart.SetData(chartPoints(1, 2, 3), ChartWindow{})

	var window = chart.GetWindow()
	if !window.Start.Equal(chartStart) || !window.End.After(chartStart.Add(2*time.Minute)) {
		t.Errorf("window = %+v, want it to cover the points", window)
	}
	drawChart(t, chart, 10, 5)
}

func TestFormatCompactNumber__AbbreviatesLargeValues(t *testing.T) {
	var tests = map[float64]string{
		0:          "0",
		42:         "42",
		0.5:        "0.50",
		1500:       "1.5k",
		2_500_000:  "2.5M",
		3e9:        "3.0G",
		-1500:      "-1.5k",
		12.3456789: "12.35",
	}
	for value, want := range tests {
		if got := FormatCompactNumber(value); got != want {
			t.Errorf("FormatCompactNumber(%v) = %q, want %q", value, got, want)
		}
	}
}

func TestChartSummary__DescribesLastMinAndMax(t *testing.T) {
	var got = ChartSummary(chartPoints(3, 9, 1, 4), FormatCompactNumber)

	if got != "last 4, min 1, max 9" {
		t.Errorf("summary = %q", got)
	}
	if ChartSummary(nil, FormatCompactNumber) != "" {
		t.Error("empty data should have no summary")
	}
}

func TestTimeSeriesChart__DrawnCellsUseTheThemeBackground(t *testing.T) {
	var themeBackground = tcell.NewHexColor(0x2E3440)
	var appCtx = newTestAppContext()
	appCtx.Theme.BackgroundColour = themeBackground
	var chart = NewTimeSeriesChart("chart", appCtx)
	chart.SetBorder(false)

	var screen = tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatalf("failed to init screen: %v", err)
	}
	t.Cleanup(screen.Fini)
	screen.SetSize(12, 6)
	chart.SetRect(0, 0, 12, 6)
	chart.SetData(chartData(0, 3, 5, 8))
	chart.Draw(screen)

	for row := range 6 {
		for col := range 12 {
			var str, style, _ = screen.Get(col, row)
			if strings.TrimSpace(str) == "" {
				continue
			}
			if _, bg, _ := style.Decompose(); bg != themeBackground {
				t.Errorf("cell (%d,%d) %q background = %v, want the theme background", col, row, str, bg)
			}
		}
	}
}

func TestTimeSeriesChart__ThresholdAboveTheDataRaisesTheAxisAndIsDrawn(t *testing.T) {
	var chart = newTestChart()
	chart.SetThresholds([]ChartThreshold{{Value: 8}})
	chart.SetData(chartData(2, 2, 2, 2))

	var rows = drawChart(t, chart, 6, 5)

	assertRows(t, rows, []string{
		"8│╌╌╌╌",
		"4│    ",
		"0│▆▆▆▆",
	})
}

// drawChartCells draws the chart and gives its screen, to read the styles of
// the cells
func drawChartCells(t *testing.T, chart *TimeSeriesChart, width, height int) tcell.SimulationScreen {
	t.Helper()
	var screen = tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatalf("failed to init screen: %v", err)
	}
	t.Cleanup(screen.Fini)
	screen.SetSize(width, height)
	chart.SetRect(0, 0, width, height)
	chart.Draw(screen)
	return screen
}

func cellColoursAt(screen tcell.SimulationScreen, x, y int) (fg tcell.Color, bg tcell.Color) {
	var _, style, _ = screen.Get(x, y)
	fg, bg, _ = style.Decompose()
	return fg, bg
}

func TestTimeSeriesChart__LineIsDrawnThroughTheBars(t *testing.T) {
	var chart = newTestChart()
	chart.SetThresholds([]ChartThreshold{{Value: 4}})
	chart.SetData(chartData(8, 0, 0, 0))

	assertRows(t, drawChart(t, chart, 6, 5), []string{"8│█   ", "4│╌╌╌╌"})

	var screen = drawChartCells(t, chart, 6, 5)
	if _, bg := cellColoursAt(screen, 2, 1); bg != chart.barColour {
		t.Errorf("background of the line over the bar = %v, want the bar colour", bg)
	}
	if _, bg := cellColoursAt(screen, 3, 1); bg == chart.barColour {
		t.Error("the line away from the bars has the bar colour behind it")
	}
}

func TestTimeSeriesChart__LineTakesTheBarColourWhereTheBarFillsHalfTheCell(t *testing.T) {
	var chart = newTestChart()
	chart.SetThresholds([]ChartThreshold{{Value: 4}})
	// In the row of the line, the second bar fills 3 eighths, the third 5
	chart.SetData(chartData(8, 11.0/3, 13.0/3, 0))

	var screen = drawChartCells(t, chart, 6, 5)

	if _, bg := cellColoursAt(screen, 3, 1); bg == chart.barColour {
		t.Error("a bar under half the cell gives the line its colour")
	}
	if _, bg := cellColoursAt(screen, 4, 1); bg != chart.barColour {
		t.Error("a bar over half the cell does not give the line its colour")
	}
}

func TestTimeSeriesChart__ThresholdValueIsOnTheAxisInTheColourOfTheLine(t *testing.T) {
	var chart = newTestChart()
	chart.SetThresholds([]ChartThreshold{{Value: 5}})
	chart.SetData(chartData(8, 0, 0, 0))

	assertRows(t, drawChart(t, chart, 6, 7), []string{"8│█   ", "5│╌╌╌╌", "4│█   "})

	var screen = drawChartCells(t, chart, 6, 7)
	var lineColour, _ = cellColoursAt(screen, 3, 1)
	if fg, _ := cellColoursAt(screen, 0, 1); fg != lineColour {
		t.Errorf("axis value colour = %v, want %v of the line", fg, lineColour)
	}
}

func TestTimeSeriesChart__LabelsAreInALegendUnderTheTimeAxis(t *testing.T) {
	var chart = newTestChart()
	chart.SetThresholds([]ChartThreshold{{Value: 8, Label: "hi"}, {Value: 4, Label: "lo"}})
	chart.SetData(chartData(0, 0, 0, 0))

	var rows = drawChart(t, chart, 16, 6)

	if rows[3] != " └──────────────" {
		t.Errorf("row 3 = %q, want the time axis, as the legend takes a row", rows[3])
	}
	if got := strings.TrimRight(rows[5], " "); got != "  ╌ hi  ╌ lo" {
		t.Errorf("legend = %q, want both labels", got)
	}
}

func TestTimeSeriesChart__LongLegendIsCut(t *testing.T) {
	var chart = newTestChart()
	chart.SetThresholds([]ChartThreshold{{Value: 8, Label: "orders-alarm"}})
	chart.SetData(chartData(0, 0, 0, 0))

	var rows = drawChart(t, chart, 7, 6)

	if rows[5] != "  ╌ or…" {
		t.Errorf("legend = %q, want it cut to the plot", rows[5])
	}
}

func TestTimeSeriesChart__NoLegendWithoutLabels(t *testing.T) {
	var chart = newTestChart()
	chart.SetThresholds([]ChartThreshold{{Value: 8}})
	chart.SetData(chartData(0, 0, 0, 0))

	var rows = drawChart(t, chart, 6, 5)

	if rows[3] != " └────" {
		t.Errorf("row 3 = %q, want the time axis in its usual row", rows[3])
	}
}
