package core

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type ChartPoint struct {
	Time  time.Time
	Value float64
}

// ChartWindow is the time range a chart covers. Each point covers Period from
// its own time, so a period with no point shows as a gap.
type ChartWindow struct {
	Start  time.Time
	End    time.Time
	Period time.Duration
}

// barGlyphs fill a cell from the bottom in eighths.
var barGlyphs = [...]rune{'▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}

// gapGlyph marks a column with no points, so missing data looks different
// from a value at the bottom of the axis.
const gapGlyph = '·'

// TimeSeriesChart draws points as a bar chart with value and time axes. The
// columns are spread evenly over the window, so missing periods show as gaps.
// When several points share a column, it shows the largest value so spikes
// stay visible.
type TimeSeriesChart struct {
	*tview.Box
	points      []ChartPoint
	window      ChartWindow
	zeroBased   bool
	message     string
	barStyle    tcell.Style
	axisStyle   tcell.Style
	gapStyle    tcell.Style
	FormatValue func(value float64) string
	FormatTime  func(t time.Time, span time.Duration) string
}

func NewTimeSeriesChart(title string, appContext *AppContext) *TimeSeriesChart {
	// The background is set as cells drawn with the default style, such as the
	// space above a partly filled bar, show the terminal background instead
	var background = tcell.StyleDefault.Background(appContext.Theme.BackgroundColour)
	var axisStyle = background.Foreground(appContext.Theme.PrimaryTextColour)

	var chart = &TimeSeriesChart{
		Box:         tview.NewBox(),
		zeroBased:   true,
		barStyle:    background.Foreground(appContext.Theme.TertiaryTextColour),
		axisStyle:   axisStyle,
		gapStyle:    axisStyle.Dim(true),
		FormatValue: FormatCompactNumber,
		FormatTime:  formatChartTime,
	}

	chart.Box.
		SetTitle(title).
		SetTitleAlign(tview.AlignLeft).
		SetBorder(true)

	return chart
}

func FormatCompactNumber(value float64) string {
	var abs = math.Abs(value)
	switch {
	case abs >= 1e9:
		return strconv.FormatFloat(value/1e9, 'f', 1, 64) + "G"
	case abs >= 1e6:
		return strconv.FormatFloat(value/1e6, 'f', 1, 64) + "M"
	case abs >= 1e3:
		return strconv.FormatFloat(value/1e3, 'f', 1, 64) + "k"
	case value == math.Trunc(value):
		return strconv.FormatFloat(value, 'f', 0, 64)
	}
	return strconv.FormatFloat(value, 'f', 2, 64)
}

func formatChartTime(t time.Time, span time.Duration) string {
	if span > 24*time.Hour {
		return t.Local().Format("01-02 15:04")
	}
	return t.Local().Format("15:04")
}

// SetData shows the points, which must be in ascending time order, over the
// window. A window that does not end after it starts is taken from the points.
func (inst *TimeSeriesChart) SetData(points []ChartPoint, window ChartWindow) {
	if window.Period <= 0 {
		window.Period = time.Nanosecond
	}
	if len(points) > 0 && !window.End.After(window.Start) {
		window.Start = points[0].Time
		window.End = points[len(points)-1].Time.Add(window.Period)
	}

	inst.points = points
	inst.window = window
	inst.message = ""
}

// SetZeroBased chooses whether the value axis always includes zero. Counts
// read best from zero, while values such as latency that stay well above it
// are easier to read on an axis fitted to the data.
func (inst *TimeSeriesChart) SetZeroBased(zeroBased bool) {
	inst.zeroBased = zeroBased
}

// SetMessage replaces the chart with a centred message.
func (inst *TimeSeriesChart) SetMessage(message string) {
	inst.points = nil
	inst.window = ChartWindow{}
	inst.message = message
}

func (inst *TimeSeriesChart) GetPoints() []ChartPoint {
	return inst.points
}

func (inst *TimeSeriesChart) GetWindow() ChartWindow {
	return inst.window
}

func (inst *TimeSeriesChart) IsZeroBased() bool {
	return inst.zeroBased
}

func (inst *TimeSeriesChart) GetMessage() string {
	return inst.message
}

func (inst *TimeSeriesChart) valueRange() (low float64, high float64) {
	low, high = inst.points[0].Value, inst.points[0].Value
	for _, p := range inst.points {
		low = math.Min(low, p.Value)
		high = math.Max(high, p.Value)
	}

	if inst.zeroBased {
		low, high = math.Min(low, 0), math.Max(high, 0)
		if high == low {
			high = low + 1
		}
		return low, high
	}

	var pad = (high - low) * 0.05
	if pad == 0 {
		pad = math.Max(math.Abs(high)*0.05, 1)
	}
	var dataLow = low
	low, high = low-pad, high+pad
	// Padding should not take an axis of positive values below zero
	if dataLow >= 0 && low < 0 {
		low = 0
	}
	return low, high
}

func (inst *TimeSeriesChart) Draw(screen tcell.Screen) {
	inst.Box.DrawForSubclass(screen, inst)
	var x, y, width, height = inst.GetInnerRect()

	if len(inst.points) == 0 {
		var offset = max((width-utf8.RuneCountInString(inst.message))/2, 0)
		inst.print(screen, x+offset, y+height/2, x+width, inst.message)
		return
	}

	var low, high = inst.valueRange()
	var labels = [...]string{
		inst.FormatValue(high),
		inst.FormatValue((high + low) / 2),
		inst.FormatValue(low),
	}
	var labelWidth = 0
	for _, label := range labels {
		labelWidth = max(labelWidth, utf8.RuneCountInString(label))
	}

	var plotX = x + labelWidth + 1
	var plotWidth = width - labelWidth - 1
	var plotHeight = height - 2
	if plotWidth < 2 || plotHeight < 1 {
		return
	}

	inst.drawAxes(screen, x, y, labelWidth, plotX, plotWidth, plotHeight, labels[:])
	inst.drawBars(screen, plotX, y, plotWidth, plotHeight, low, high)
}

func (inst *TimeSeriesChart) drawAxes(
	screen tcell.Screen, x, y, labelWidth, plotX, plotWidth, plotHeight int, labels []string,
) {
	var axisX = plotX - 1
	for row := range plotHeight {
		screen.SetContent(axisX, y+row, '│', nil, inst.axisStyle)
	}
	screen.SetContent(axisX, y+plotHeight, '└', nil, inst.axisStyle)
	for col := range plotWidth {
		screen.SetContent(plotX+col, y+plotHeight, '─', nil, inst.axisStyle)
	}

	var labelRows = [...]int{0, plotHeight / 2, plotHeight - 1}
	for i, label := range labels {
		var pad = labelWidth - utf8.RuneCountInString(label)
		inst.print(screen, x+pad, y+labelRows[i], plotX, label)
	}

	inst.drawTimeLabels(screen, plotX, plotWidth, y+plotHeight+1)
}

// drawTimeLabels labels the start, middle and end of the window. The middle
// label is dropped first when there is no room, then the end label.
func (inst *TimeSeriesChart) drawTimeLabels(screen tcell.Screen, plotX, plotWidth, row int) {
	var start, end = inst.window.Start, inst.window.End
	var span = end.Sub(start)
	var first = inst.FormatTime(start, span)
	var middle = inst.FormatTime(start.Add(span/2), span)
	var last = inst.FormatTime(end, span)
	var firstLen = utf8.RuneCountInString(first)
	var middleLen = utf8.RuneCountInString(middle)
	var lastLen = utf8.RuneCountInString(last)
	var plotEnd = plotX + plotWidth

	inst.print(screen, plotX, row, plotEnd, first)
	if plotWidth < firstLen+lastLen+1 {
		return
	}
	inst.print(screen, plotEnd-lastLen, row, plotEnd, last)

	var middleX = plotX + (plotWidth-middleLen)/2
	if middleX > plotX+firstLen && middleX+middleLen < plotEnd-lastLen {
		inst.print(screen, middleX, row, plotEnd, middle)
	}
}

// print writes text without going past maxX.
func (inst *TimeSeriesChart) print(screen tcell.Screen, x, y, maxX int, text string) {
	for i, r := range []rune(text) {
		if x+i >= maxX {
			return
		}
		screen.SetContent(x+i, y, r, nil, inst.axisStyle)
	}
}

func (inst *TimeSeriesChart) drawBars(
	screen tcell.Screen, plotX, plotY, plotWidth, plotHeight int, low, high float64,
) {
	var start = inst.window.Start
	var span = float64(inst.window.End.Sub(start))
	var period = inst.window.Period
	var columnTime = func(col int) time.Time {
		return start.Add(time.Duration(span * float64(col) / float64(plotWidth)))
	}

	// next is the first point that can still overlap this column or a later one
	var next = 0
	for col := range plotWidth {
		var colStart, colEnd = columnTime(col), columnTime(col + 1)
		for next < len(inst.points) && !inst.points[next].Time.Add(period).After(colStart) {
			next++
		}

		var value, found = 0.0, false
		for _, p := range inst.points[next:] {
			if !p.Time.Before(colEnd) {
				break
			}
			if !found || p.Value > value {
				value, found = p.Value, true
			}
		}

		var bottomY = plotY + plotHeight - 1
		if !found {
			screen.SetContent(plotX+col, bottomY, gapGlyph, nil, inst.gapStyle)
			continue
		}

		var eighths = int(math.Round((value - low) / (high - low) * float64(plotHeight*8)))
		if value > low && eighths == 0 {
			eighths = 1
		}

		for row := range plotHeight {
			var filled = min(max(eighths-row*8, 0), 8)
			if filled == 0 {
				break
			}
			screen.SetContent(plotX+col, bottomY-row, barGlyphs[filled-1], nil, inst.barStyle)
		}
	}
}

// ChartSummary describes the range of the values, for use in a title.
func ChartSummary(points []ChartPoint, format func(float64) string) string {
	if len(points) == 0 {
		return ""
	}

	var low, high = points[0].Value, points[0].Value
	for _, p := range points {
		low = math.Min(low, p.Value)
		high = math.Max(high, p.Value)
	}

	return strings.TrimSpace(fmt.Sprintf(
		"last %s, min %s, max %s",
		format(points[len(points)-1].Value), format(low), format(high),
	))
}
