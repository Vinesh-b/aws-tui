package xray

import (
	"math"
	"strings"

	"github.com/rivo/tview"
)

// timelineHeading is the heading of the bars when there is no scale to show
const timelineHeading = "Timeline"

// scaleLabelGap is how many cells are kept between the labels of a scale
const scaleLabelGap = 2

// halfCells are the half cells of a bar of width cells an interval is drawn
// in, which is at least one, and all of them when the trace took no time
func (inst segmentTree) halfCells(ran interval, width int) (from int, to int) {
	var halves = width * 2
	var span = inst.end - inst.start
	if span <= 0 {
		return 0, halves
	}
	var half = func(time float64) int {
		return min(max(int(math.Round((time-inst.start)/span*float64(halves))), 0), halves)
	}
	from, to = half(ran.start), half(ran.end)
	if to <= from {
		from = min(from, halves-1)
		to = from + 1
	}
	return from, to
}

// drawBar draws width cells, each half of which is solid, thin or empty. A
// cell with a solid half is drawn as if its other half were not thin, so what
// is solid is never hidden.
func drawBar(width int, solid func(half int) bool, thin func(half int) bool) string {
	var text strings.Builder
	for cell := range width {
		var left, right = cell * 2, cell*2 + 1
		switch {
		case solid(left) && solid(right):
			text.WriteRune('█')
		case solid(left):
			text.WriteRune('▌')
		case solid(right):
			text.WriteRune('▐')
		case thin(left) && thin(right):
			text.WriteRune('━')
		case thin(left):
			text.WriteRune('╸')
		case thin(right):
			text.WriteRune('╺')
		default:
			text.WriteRune('·')
		}
	}
	return text.String()
}

// bar is when the segment ran within the trace, drawn in width cells to the
// nearest half cell, which is empty for a segment without both of its times.
// A segment too short for half a cell is drawn in one.
func (inst segmentTree) bar(document *segmentDocument, width int) string {
	if document.StartTime == nil || document.EndTime == nil {
		return ""
	}
	var from, to = inst.halfCells(interval{*document.StartTime, *document.EndTime}, width)
	return drawBar(width,
		func(half int) bool { return from <= half && half < to },
		func(half int) bool { return false },
	)
}

// criticalBar is the bar of the segment, solid while the response was waiting
// on the segment and thin for the rest of its time. It is all solid in a trace
// whose critical path is not known.
func (inst segmentTree) criticalBar(document *segmentDocument, width int) string {
	if document.StartTime == nil || document.EndTime == nil || len(inst.critical.intervals) == 0 {
		return inst.bar(document, width)
	}
	var critical = make([]bool, width*2)
	for _, each := range inst.critical.intervals[document] {
		var from, to = inst.halfCells(each, width)
		for half := from; half < to; half++ {
			critical[half] = true
		}
	}
	var from, to = inst.halfCells(interval{*document.StartTime, *document.EndTime}, width)
	return drawBar(width,
		func(half int) bool { return critical[half] },
		func(half int) bool { return from <= half && half < to },
	)
}

// scale is the times along bars of width cells, from the start of the trace.
// Each label starts at the cell of its time, but for the last, which ends at
// the end of the trace. It has as many labels as fit, and is the plain heading
// when the start and the end do not, or when the trace took no time.
func (inst segmentTree) scale(width int) string {
	var span = inst.end - inst.start
	if span <= 0 {
		return timelineHeading
	}

	for _, steps := range []int{4, 2, 1} {
		var text = "0"
		var fits = true
		for step := 1; step <= steps; step++ {
			var time = span * float64(step) / float64(steps)
			var label = formatSeconds(&time)
			var at = int(math.Round(float64(width*step) / float64(steps)))
			if step == steps {
				at = width - len(label)
			}
			if at < len(text)+scaleLabelGap {
				fits = false
				break
			}
			text += strings.Repeat(" ", at-len(text)) + label
		}
		if fits {
			return text
		}
	}
	return timelineHeading
}

// columnWidth is the width of the widest cell of the column, of all the rows
// rather than those shown, so it stays the same as the table scrolls
func columnWidth(table *tview.Table, column int) int {
	var width = 0
	for row := range table.GetRowCount() {
		width = max(width, tview.TaggedStringWidth(table.GetCell(row, column).Text))
	}
	return width
}
