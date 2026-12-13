package xray

import (
	"strings"

	"aws-tui/internal/ui/core"

	"github.com/gdamore/tcell/v2"
)

// segmentsTimelineWidth is how many cells the bars of the list of segments
// have before the status and the call get theirs. The bars have a column of
// their own after the time, so the time is seen in a narrow terminal.
const segmentsTimelineWidth = 24

// The columns of the list of segments
const (
	segmentsColumnName = iota
	segmentsColumnTime
	segmentsColumnTimeline
	segmentsColumnStatus
	segmentsColumnCall
)

// TraceSegmentsTable lists the segments of a trace, each indented under the
// one it was called from, with the bar of when it ran, which is solid while the
// response was waiting on it
type TraceSegmentsTable struct {
	*core.SelectableTable[segmentRow]
	tree     segmentTree
	selected segmentRow
}

func NewTraceSegmentsTable(appCtx *core.AppContext) *TraceSegmentsTable {
	var table = &TraceSegmentsTable{
		SelectableTable: core.NewSelectableTable[segmentRow](
			"Segments",
			core.TableRow{
				"Name",
				"Time",
				timelineHeading,
				"Status",
				"Call",
			},
			appCtx,
		),
	}

	// The rows are searched rather than filtered, as a segment without the
	// segments it was called from would be shown out of its place
	table.HighlightSearch = true
	table.SetRowColourFunc(func(_ core.TableRow, row segmentRow) (tcell.Color, bool) {
		if row.document == nil {
			return 0, false
		}
		return segmentColour(row.document)
	})
	table.populateSegmentsTable()
	table.SetSelectionChangedFunc(func(row, column int) {})

	return table
}

func (inst *TraceSegmentsTable) populateSegmentsTable() {
	var tableData []core.TableRow
	var rows = inst.tree.list()
	for _, row := range rows {
		var document = row.document
		var time = segmentDuration(document)
		if time == "" && document.InProgress {
			time = "in progress"
		}
		// The status is the HTTP status with what went wrong
		var status = segmentFlags(document)
		if code := core.FormatOptionalInt(document.Http.Response.Status); code != "" {
			status = append([]string{code}, status...)
		}
		tableData = append(tableData, core.TableRow{
			inst.tree.name(row),
			time,
			inst.tree.criticalBar(document, segmentsTimelineWidth),
			strings.Join(status, ", "),
			segmentCall(document),
		})
	}

	if len(rows) == 0 {
		inst.selected = segmentRow{}
	} else {
		inst.selected = rows[0]
	}
	inst.SetData(tableData, rows, 0)
	inst.Select(1, 0)
}

// Draw fits the bars to the width of the table, with their scale as the
// heading. Only the text drawn is changed, so the text copied and saved does
// not follow the size of the terminal. It is done each time, as the cells are
// made again when the table is sorted.
func (inst *TraceSegmentsTable) Draw(screen tcell.Screen) {
	var _, _, width, _ = inst.GetInnerRect()
	inst.fitTimeline(width)
	inst.SelectableTable.Draw(screen)
}

func (inst *TraceSegmentsTable) fitTimeline(tableWidth int) {
	var table = inst.GetTable()
	if table.GetRowCount() < 2 {
		return
	}

	// Each column is followed by a separator. The bars take what the others
	// leave, and the status and the call are cut off before the bars are
	// narrower than usual.
	var room = tableWidth - columnWidth(table, segmentsColumnName) - columnWidth(table, segmentsColumnTime) - 2
	var spare = room - columnWidth(table, segmentsColumnStatus) - columnWidth(table, segmentsColumnCall) - 2
	var width = max(spare, min(room, segmentsTimelineWidth), 1)

	table.GetCell(0, segmentsColumnTimeline).SetText(inst.tree.scale(width))
	for row := 1; row < table.GetRowCount(); row++ {
		if document := inst.GetPrivateData(row, 0).document; document != nil {
			table.GetCell(row, segmentsColumnTimeline).SetText(inst.tree.criticalBar(document, width))
		}
	}
}

// SelectSegment selects the row of the segment, and keeps the selection
// where it is when the segment is not listed
func (inst *TraceSegmentsTable) SelectSegment(document *segmentDocument) {
	for idx, row := range inst.tree.list() {
		if row.document == document {
			inst.selected = row
			inst.Select(idx+1, 0)
			return
		}
	}
}

// SetTree shows the segments of the tree, with the first selected
func (inst *TraceSegmentsTable) SetTree(tree segmentTree) {
	inst.tree = tree
	inst.populateSegmentsTable()
}

func (inst *TraceSegmentsTable) SetSelectionChangedFunc(handler func(row int, column int)) {
	inst.SelectableTable.SetSelectionChangedFunc(func(row, column int) {
		if row < 1 {
			return
		}
		inst.selected = inst.GetPrivateData(row, 0)
		handler(row, column)
	})
}

// GetSelectedSegment is the segment selected, which has no document when the
// list is empty
func (inst *TraceSegmentsTable) GetSelectedSegment() segmentRow {
	return inst.selected
}
