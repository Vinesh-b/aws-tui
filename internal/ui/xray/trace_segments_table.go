package xray

import (
	"strings"

	"aws-tui/internal/ui/core"

	"github.com/gdamore/tcell/v2"
)

// segmentsTimelineWidth is how many cells the bars of the list of segments are
// drawn in, which have a column of their own after the time, so the time is
// seen in a narrow terminal
const segmentsTimelineWidth = 24

// TraceSegmentsTable lists the segments of a trace, each indented under the
// one it was called from, with the bar of when it ran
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
				"Timeline",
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
			inst.tree.bar(document, segmentsTimelineWidth),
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
