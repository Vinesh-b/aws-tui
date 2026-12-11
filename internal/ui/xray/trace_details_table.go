package xray

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/core"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/xray/types"

	"github.com/gdamore/tcell/v2"
)

// segmentDocument is the part of the json document of a segment, or of one of
// its subsegments, that is shown
type segmentDocument struct {
	Id         string   `json:"id"`
	ParentId   string   `json:"parent_id"`
	Name       string   `json:"name"`
	Origin     string   `json:"origin"`
	StartTime  *float64 `json:"start_time"`
	EndTime    *float64 `json:"end_time"`
	InProgress bool     `json:"in_progress"`
	Error      bool     `json:"error"`
	Fault      bool     `json:"fault"`
	Throttle   bool     `json:"throttle"`
	// Namespace is "aws" for a call to an AWS service and "remote" for a
	// call to another service
	Namespace string `json:"namespace"`
	// Cause is why the segment failed, which is set only for one that did
	Cause *segmentCause `json:"cause"`
	// Annotations are the values the segment is indexed by, and Metadata and
	// Aws what the application and the X-Ray SDK added to it. Their values
	// are of any json, so a document is read whatever is in them.
	Annotations map[string]any `json:"annotations"`
	Metadata    map[string]any `json:"metadata"`
	Aws         map[string]any `json:"aws"`
	Http        struct {
		Request struct {
			Method   string `json:"method"`
			Url      string `json:"url"`
			ClientIp string `json:"client_ip"`
		} `json:"request"`
		Response struct {
			Status *int32 `json:"status"`
		} `json:"response"`
	} `json:"http"`
	Sql struct {
		SanitizedQuery string `json:"sanitized_query"`
		DatabaseType   string `json:"database_type"`
		Url            string `json:"url"`
	} `json:"sql"`
	Subsegments []*segmentDocument `json:"subsegments"`
	// raw is the json of the document as it was given, with its subsegments
	raw []byte
}

// UnmarshalJSON reads the document and keeps its json, which the trace page
// shows
func (inst *segmentDocument) UnmarshalJSON(data []byte) error {
	// plain has the fields without this method, so reading it does not recurse
	type plain segmentDocument
	var document plain
	if err := json.Unmarshal(data, &document); err != nil {
		return err
	}
	*inst = segmentDocument(document)
	inst.raw = slices.Clone(data)
	return nil
}

// documentJson is the json of the segment without its subsegments, which are
// shown on their own, and is empty for a segment that was not json
func documentJson(document *segmentDocument) string {
	var fields map[string]any
	if document == nil || json.Unmarshal(document.raw, &fields) != nil {
		return ""
	}
	delete(fields, "subsegments")
	var encoded, err = json.Marshal(fields)
	if err != nil {
		return ""
	}
	return string(encoded)
}

// segmentCall is the kind of call a segment made, "aws" or "remote", with the
// AWS operation it called
func segmentCall(document *segmentDocument) string {
	return strings.TrimSpace(document.Namespace + " " + awsOperation(document))
}

// segmentDuration is how long the segment took, which is empty for one
// without both of its times
func segmentDuration(document *segmentDocument) string {
	if document.StartTime == nil || document.EndTime == nil {
		return ""
	}
	var duration = *document.EndTime - *document.StartTime
	return formatSeconds(&duration)
}

// segmentFlags are what went wrong with the segment, and whether it is still
// running
func segmentFlags(document *segmentDocument) []string {
	var flags []string
	for _, flag := range []struct {
		set  bool
		name string
	}{
		{document.Fault, "fault"},
		{document.Error, "error"},
		{document.Throttle, "throttle"},
		{document.InProgress, "in progress"},
		{document.Cause.recorded(), "exception"},
	} {
		if flag.set {
			flags = append(flags, flag.name)
		}
	}
	return flags
}

// segmentColour is the colour of a segment by what went wrong with it, as
// the traces are coloured
func segmentColour(document *segmentDocument) (tcell.Color, bool) {
	switch {
	case document.Fault:
		return traceFaultColour, true
	case document.Throttle:
		return traceThrottleColour, true
	case document.Error:
		return traceErrorColour, true
	}
	return 0, false
}

// awsOperation is the operation of the AWS service a subsegment called
func awsOperation(document *segmentDocument) string {
	var operation, _ = document.Aws["operation"].(string)
	return operation
}

// timelineWidth is how many cells the bar of the time of a segment is drawn in
const timelineWidth = 20

// segmentTree is the segments of a trace and their subsegments, each under
// the one it was called from, in the order they started
type segmentTree struct {
	// segments are all the segments of the trace, and roots those not called
	// from a subsegment of the trace
	segments []*segmentDocument
	roots    []*segmentDocument
	// children are the segments under a subsegment by its ID, which are the
	// segments that name it as their parent rather than its own subsegments
	children map[string][]*segmentDocument
	// start and end are the times of the whole trace, which the bars are
	// drawn within
	start, end float64
	// failures are where the failures of the trace started and spread to
	failures failurePaths
}

func newSegmentTree(segments []types.Segment) segmentTree {
	var tree = segmentTree{children: map[string][]*segmentDocument{}}
	var documents []*segmentDocument
	var ids = map[string]bool{}
	var timed = false

	var visit func(document *segmentDocument)
	visit = func(document *segmentDocument) {
		if document.Id != "" {
			ids[document.Id] = true
		}
		if document.StartTime != nil {
			if !timed || *document.StartTime < tree.start {
				tree.start = *document.StartTime
			}
			tree.end = max(tree.end, *document.StartTime)
			timed = true
		}
		if document.EndTime != nil {
			tree.end = max(tree.end, *document.EndTime)
		}
		for _, subsegment := range document.Subsegments {
			visit(subsegment)
		}
	}

	for _, segment := range segments {
		var document = &segmentDocument{}
		if err := json.Unmarshal([]byte(aws.ToString(segment.Document)), document); err != nil {
			// A document that is not json is shown by the ID of the segment
			document = &segmentDocument{}
		}
		if document.Id == "" {
			document.Id = aws.ToString(segment.Id)
		}
		if document.Name == "" {
			document.Name = aws.ToString(segment.Id)
		}
		documents = append(documents, document)
		visit(document)
	}

	tree.segments = documents
	for _, document := range documents {
		if document.ParentId != "" && document.ParentId != document.Id && ids[document.ParentId] {
			tree.children[document.ParentId] = append(tree.children[document.ParentId], document)
		} else {
			tree.roots = append(tree.roots, document)
		}
	}
	tree.failures = newFailurePaths(tree.list(), tree.exceptionIndex())
	return tree
}

// byStart sorts the segments in the order they started, those without a time
// first, as they were before
func byStart(documents []*segmentDocument) []*segmentDocument {
	var sorted = slices.Clone(documents)
	slices.SortStableFunc(sorted, func(a, b *segmentDocument) int {
		return cmp.Compare(aws.ToFloat64(a.StartTime), aws.ToFloat64(b.StartTime))
	})
	return sorted
}

// walk visits the segments, each after the one it was called from, with how
// deep it is under the top. Segments whose callers lead back to themselves,
// which no root reaches, are visited at the top after the others, and each
// segment only once.
func (inst segmentTree) walk(visit func(document *segmentDocument, depth int)) {
	var visited = map[*segmentDocument]bool{}

	var walk func(document *segmentDocument, depth int)
	walk = func(document *segmentDocument, depth int) {
		if visited[document] {
			return
		}
		visited[document] = true
		visit(document, depth)

		var under = slices.Concat(document.Subsegments, inst.children[document.Id])
		for _, child := range byStart(under) {
			walk(child, depth+1)
		}
	}
	for _, root := range byStart(inst.roots) {
		walk(root, 0)
	}
	for _, segment := range byStart(inst.segments) {
		walk(segment, 0)
	}
}

// segmentRow is a segment as the lists show it, with how deep it is under the
// segment it was called from
type segmentRow struct {
	document *segmentDocument
	depth    int
}

// indentedName is the name of the segment indented under the one it was
// called from
func (inst segmentRow) indentedName() string {
	return strings.Repeat("  ", inst.depth) + inst.document.Name
}

// name is the name of the segment indented under the one it was called from,
// after the marker of its part in the failures of the trace
func (inst segmentTree) name(row segmentRow) string {
	return inst.failures.marker(row.document) + row.indentedName()
}

// list is the segments in the order they are shown
func (inst segmentTree) list() []segmentRow {
	var rows []segmentRow
	inst.walk(func(document *segmentDocument, depth int) {
		rows = append(rows, segmentRow{document, depth})
	})
	return rows
}

// rows are the rows of the segments, each indented under the one it was
// called from
func (inst segmentTree) rows() []core.TableRow {
	var rows []core.TableRow
	for _, row := range inst.list() {
		rows = append(rows, core.TableRow{inst.name(row), inst.value(row.document)})
	}
	return rows
}

// offset is when the segment started after the start of the trace, which is
// empty for one without a start time
func (inst segmentTree) offset(document *segmentDocument) string {
	if document.StartTime == nil {
		return ""
	}
	var offset = *document.StartTime - inst.start
	return "+" + formatSeconds(&offset)
}

// value is the bar of when the segment ran within the trace, followed by its
// origin, the kind of call it was and the AWS operation it called, how long it
// took, its status and what went wrong
func (inst segmentTree) value(document *segmentDocument) string {
	var parts []string
	if document.Origin != "" {
		parts = append(parts, document.Origin)
	}
	if call := segmentCall(document); call != "" {
		parts = append(parts, call)
	}
	if duration := segmentDuration(document); duration != "" {
		parts = append(parts, duration)
	}
	if status := core.FormatOptionalInt(document.Http.Response.Status); status != "" {
		parts = append(parts, status)
	}
	parts = append(parts, segmentFlags(document)...)

	var text = strings.Join(parts, ", ")
	if bar := inst.bar(document, timelineWidth); bar != "" {
		return strings.TrimRight(bar+" "+text, " ")
	}
	return text
}

// bar is when the segment ran within the trace, drawn in width cells, which
// is empty for a segment without both of its times. A segment too short for a
// cell of its own is drawn in one.
func (inst segmentTree) bar(document *segmentDocument, width int) string {
	if document.StartTime == nil || document.EndTime == nil {
		return ""
	}
	var span = inst.end - inst.start
	var cell = func(time float64) int {
		if span <= 0 {
			return 0
		}
		return min(max(int(math.Round((time-inst.start)/span*float64(width))), 0), width)
	}

	var from, to = cell(*document.StartTime), cell(*document.EndTime)
	if span <= 0 {
		to = width
	}
	if to <= from {
		from, to = min(from, width-1), min(from, width-1)+1
	}
	return strings.Repeat("·", from) + strings.Repeat("█", to-from) + strings.Repeat("·", width-to)
}

// rootCause is the first exception of the path of a root cause, or what kind
// of root cause it is when it has none
func rootCause(kind string, exceptions [][]types.RootCauseException) string {
	for _, entity := range exceptions {
		if len(entity) == 0 {
			continue
		}
		var exception = entity[0]
		var text = kind + ": " + aws.ToString(exception.Name)
		if message := aws.ToString(exception.Message); message != "" {
			text += ": " + message
		}
		return text
	}
	return kind
}

func rootCauseRows(summary types.TraceSummary) []core.TableRow {
	var rows []core.TableRow
	for _, cause := range summary.FaultRootCauses {
		for _, service := range cause.Services {
			var exceptions [][]types.RootCauseException
			for _, entity := range service.EntityPath {
				exceptions = append(exceptions, entity.Exceptions)
			}
			rows = append(rows, core.TableRow{aws.ToString(service.Name), rootCause("Fault", exceptions)})
		}
	}
	for _, cause := range summary.ErrorRootCauses {
		for _, service := range cause.Services {
			var exceptions [][]types.RootCauseException
			for _, entity := range service.EntityPath {
				exceptions = append(exceptions, entity.Exceptions)
			}
			rows = append(rows, core.TableRow{aws.ToString(service.Name), rootCause("Error", exceptions)})
		}
	}
	return rows
}

// summaryRows are the rows of the summary of a trace, with its root causes,
// services and resources
func summaryRows(summary types.TraceSummary) []core.TableRow {
	var http = traceHttp(summary)
	var entryPoint = entryPointName(summary)
	if summary.EntryPoint != nil && summary.EntryPoint.Type != nil {
		entryPoint = fmt.Sprintf("%s (%s)", entryPoint, aws.ToString(summary.EntryPoint.Type))
	}
	var users []string
	for _, user := range summary.Users {
		users = append(users, aws.ToString(user.UserName))
	}

	var tableData = []core.TableRow{
		{"Trace ID", aws.ToString(summary.Id)},
		{"Start Time", core.FormatTime(summary.StartTime)},
		{"Duration", formatSeconds(summary.Duration)},
		{"Response Time", formatSeconds(summary.ResponseTime)},
		{"Entry Point", entryPoint},
		{"Method", aws.ToString(http.HttpMethod)},
		{"URL", aws.ToString(http.HttpURL)},
		{"Status", core.FormatOptionalInt(http.HttpStatus)},
		{"Client IP", aws.ToString(http.ClientIp)},
		{"Fault", formatBool(summary.HasFault)},
		{"Error", formatBool(summary.HasError)},
		{"Throttle", formatBool(summary.HasThrottle)},
		{"Partial", formatBool(summary.IsPartial)},
		{"Users", strings.Join(users, ", ")},
	}

	tableData = append(tableData, core.DetailsSection("Root Causes", rootCauseRows(summary)...)...)

	var services []core.TableRow
	for _, service := range summary.ServiceIds {
		services = append(services, core.TableRow{aws.ToString(service.Name), aws.ToString(service.Type)})
	}
	tableData = append(tableData, core.DetailsSection("Services", services...)...)

	var resources []core.TableRow
	for _, resource := range summary.ResourceARNs {
		resources = append(resources, core.TableRow{"ARN", aws.ToString(resource.ARN)})
	}
	tableData = append(tableData, core.DetailsSection("Resources", resources...)...)
	return tableData
}

// TraceDetailsTable shows the summary of a trace, which the list holds, and
// its segments, which are loaded for the trace. A trace opened by its ID has
// its summary made from its segments.
type TraceDetailsTable struct {
	*core.DetailsTable
	summary types.TraceSummary
	trace   *types.Trace
	// opened is set for a trace opened by its ID, rather than from the list
	opened bool
	// queryLogs is called to query the logs of the trace shown
	queryLogs  func()
	serviceCtx *core.ServiceContext[awsapi.XRayApi]
}

func NewTraceDetailsTable(
	serviceContext *core.ServiceContext[awsapi.XRayApi],
) *TraceDetailsTable {
	var table = &TraceDetailsTable{
		DetailsTable: core.NewDetailsTable("Trace Details", serviceContext.AppContext),
		serviceCtx:   serviceContext,
		queryLogs:    func() {},
	}

	table.populateDetailsTable()
	table.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Rune() {
		case core.APP_KEY_BINDINGS.Reset:
			table.RefreshSegments()
			return nil
		case core.APP_KEY_BINDINGS.TableQuery:
			table.queryLogs()
			return nil
		}
		return event
	})

	return table
}

func (inst *TraceDetailsTable) populateDetailsTable() {
	var tableData []core.TableRow
	var rawData any

	if inst.summary.Id != nil {
		var summary = inst.summary
		tableData = summaryRows(summary)

		rawData = summary
		if inst.trace != nil {
			var tree = newSegmentTree(inst.trace.Segments)
			tableData = append(tableData, core.DetailsSection("Segments", tree.rows()...)...)
			tableData = append(tableData, core.DetailsSection("Exceptions", tree.exceptionRows()...)...)
			tableData = append(tableData, tree.dataSections()...)
			rawData = rawTrace(summary, *inst.trace)
		}
	}

	inst.SetRawData(rawData)
	inst.SetData(tableData)
	inst.Select(0, 0)
	inst.ScrollToBeginning()
}

// rawTrace is the summary with the documents of the segments, which are json
// text, as objects
func rawTrace(summary types.TraceSummary, trace types.Trace) any {
	var segments []any
	for _, segment := range trace.Segments {
		var document any
		if err := json.Unmarshal([]byte(aws.ToString(segment.Document)), &document); err != nil {
			document = aws.ToString(segment.Document)
		}
		segments = append(segments, document)
	}
	return map[string]any{"Summary": summary, "Segments": segments}
}

// SetTrace shows the summary of the trace, without its segments until those
// are loaded
func (inst *TraceDetailsTable) SetTrace(summary types.TraceSummary) {
	inst.summary = summary
	inst.trace = nil
	inst.opened = false
	inst.SetTitleExtra("")
	inst.populateDetailsTable()
}

// OpenTrace loads the trace of the ID, which need not be one of those listed,
// and shows it with the summary its segments give
func (inst *TraceDetailsTable) OpenTrace(traceId string) {
	inst.summary = types.TraceSummary{Id: aws.String(traceId)}
	inst.trace = nil
	inst.opened = true
	inst.SetTitleExtra(traceId)
	inst.populateDetailsTable()
	inst.RefreshSegments()
}

// SetQueryLogsFunc sets what queries the logs of the trace shown
func (inst *TraceDetailsTable) SetQueryLogsFunc(queryLogs func()) {
	inst.queryLogs = queryLogs
}

// Summary is the summary of the trace shown
func (inst *TraceDetailsTable) Summary() types.TraceSummary {
	return inst.summary
}

// LoadedTrace is the trace shown with its segments, which is nil until they
// are loaded
func (inst *TraceDetailsTable) LoadedTrace() *types.Trace {
	return inst.trace
}

// RefreshSegments loads the segments of the trace shown
func (inst *TraceDetailsTable) RefreshSegments() {
	var traceId = aws.ToString(inst.summary.Id)
	if len(traceId) == 0 {
		return
	}

	var trace types.Trace
	var loaded = false
	var dataLoader = core.NewUiDataLoader(inst.serviceCtx.AppContext, 10)

	dataLoader.AsyncLoadData(func(ctx context.Context) {
		var err error
		trace, err = inst.serviceCtx.Api.GetTrace(ctx, traceId)
		if err != nil {
			inst.ErrorMessageCallback("%s", err.Error())
			return
		}
		loaded = true
	})

	dataLoader.AsyncUpdateView(inst.Box, func() {
		// Another trace was selected while this one loaded
		if !loaded || aws.ToString(inst.summary.Id) != traceId {
			return
		}
		inst.trace = &trace
		if inst.opened {
			inst.summary = traceSummaryOf(trace)
		}
		inst.populateDetailsTable()
	})
}
