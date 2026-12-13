package xray

import (
	"slices"
	"strings"

	"aws-tui/internal/ui/core"
)

// SegmentDetailsTable shows all of one segment of a trace: when it ran and
// what it called, its exceptions, request, query and data
type SegmentDetailsTable struct {
	*core.DetailsTable
	tree    segmentTree
	segment *segmentDocument
}

func NewSegmentDetailsTable(appCtx *core.AppContext) *SegmentDetailsTable {
	var table = &SegmentDetailsTable{
		DetailsTable: core.NewDetailsTable("Segment", appCtx),
	}
	table.populateDetailsTable()
	return table
}

// SetSegment shows the segment, which is of the tree, and nothing when it is
// nil
func (inst *SegmentDetailsTable) SetSegment(tree segmentTree, segment *segmentDocument) {
	inst.tree = tree
	inst.segment = segment
	inst.populateDetailsTable()
}

// failureRows are the part the segment plays in the failures of the trace,
// which are none for a segment that did not fail
func failureRows(failures failurePaths, document *segmentDocument) []core.TableRow {
	if description := failures.description(document); description != "" {
		return []core.TableRow{{"Failure", description}}
	}
	return nil
}

func (inst *SegmentDetailsTable) populateDetailsTable() {
	var tableData []core.TableRow
	var document = inst.segment

	if document != nil {
		var duration = segmentDuration(document)
		if duration == "" && document.InProgress {
			duration = "in progress"
		}
		tableData = slices.Concat(
			[]core.TableRow{
				{"Name", document.Name},
				{"ID", document.Id},
				{"Origin", document.Origin},
				{"Call", segmentCall(document)},
				{"Started", inst.tree.offset(document)},
				{"Duration", duration},
			},
			inst.tree.ownTimeRows(document),
			[]core.TableRow{
				{"Status", core.FormatOptionalInt(document.Http.Response.Status)},
				{"Flags", strings.Join(segmentFlags(document), ", ")},
			},
			failureRows(inst.tree.failures, document),
			core.DetailsSection("Exceptions", segmentExceptionRows(document, "Exception", inst.tree.exceptionIndex())...),
			core.DetailsSection("Repeated Calls", inst.tree.segmentRepeatedCallRows(document)...),
			core.DetailsSection("Gaps", inst.tree.gapRows(document)...),
			segmentDataSections(document),
		)
		inst.SetTitleExtra(document.Name)
	} else {
		inst.SetTitleExtra("")
	}

	inst.SetData(tableData)
	inst.Select(0, 0)
	inst.ScrollToBeginning()
}
