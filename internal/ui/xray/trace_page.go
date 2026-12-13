package xray

import (
	"context"
	"slices"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/core"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/xray/types"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// The tabs of the trace page
const (
	traceTabSummary    = "Summary"
	traceTabExceptions = "Exceptions"
	traceTabCritical   = "Critical Path"
	traceTabDocument   = "Document"
)

// TracePageView is one trace opened from the list, laid out as the execution
// details of Step Functions are: the summary, the exceptions, the critical
// path and the json of the selected segment in tabs over the list of segments,
// beside all of the segment selected
type TracePageView struct {
	*core.ServicePageView
	TabView         *core.TabViewHorizontal
	SummaryTable    *core.DetailsTable
	ExceptionsTable *core.DetailsTable
	CriticalTable   *core.DetailsTable
	DocumentView    *core.SearchableTextView
	SegmentsTable   *TraceSegmentsTable
	SegmentTable    *SegmentDetailsTable
	documentView    core.JsonTextView[*segmentDocument]
	summary         types.TraceSummary
	tree            segmentTree
	// loads counts the traces opened, so a trace that loads after another
	// was opened is not shown
	loads      int
	serviceCtx *core.ServiceContext[awsapi.XRayApi]
}

func NewTracePageView(serviceCtx *core.ServiceContext[awsapi.XRayApi]) *TracePageView {
	var appCtx = serviceCtx.AppContext
	var view = &TracePageView{
		SummaryTable:    core.NewDetailsTable("Trace", appCtx),
		ExceptionsTable: core.NewDetailsTable("Exceptions", appCtx),
		CriticalTable:   core.NewDetailsTable("Critical Path", appCtx),
		SegmentsTable:   NewTraceSegmentsTable(appCtx),
		SegmentTable:    NewSegmentDetailsTable(appCtx),
		serviceCtx:      serviceCtx,
	}
	view.DocumentView = core.NewSearchableTextView("", appCtx)
	view.documentView = core.JsonTextView[*segmentDocument]{
		TextView:        view.DocumentView,
		ExtractTextFunc: documentJson,
	}
	view.documentView.SetTitle("Segment Document")

	view.TabView = core.NewTabViewHorizontal(appCtx).
		AddAndSwitchToTab(traceTabSummary, view.SummaryTable, 0, 1, true).
		AddTab(traceTabExceptions, view.ExceptionsTable, 0, 1, true).
		AddTab(traceTabCritical, view.CriticalTable, 0, 1, true).
		AddTab(traceTabDocument, view.DocumentView, 0, 1, true)

	const segmentsSize = 55
	const segmentSize = 45
	var segmentsView = core.NewResizableView(
		view.SegmentsTable, segmentsSize,
		view.SegmentTable, segmentSize,
		tview.FlexColumn,
		appCtx,
	)

	const tabsSize = 35
	const segmentsViewSize = 65
	var mainPage = core.NewResizableView(
		view.TabView, tabsSize,
		segmentsView, segmentsViewSize,
		tview.FlexRow,
		appCtx,
	).SetFocusedPane(segmentsView)

	view.ServicePageView = core.NewServicePageView(appCtx)
	view.MainPage.AddItem(mainPage, 0, 1, true)
	view.InitViewNavigation([][]core.View{{mainPage}})

	var errorHandler = func(text string, a ...any) {
		view.DisplayMessage(core.ErrorPrompt, text, a...)
	}
	view.SegmentsTable.ErrorMessageCallback = errorHandler
	view.SegmentTable.ErrorMessageCallback = errorHandler
	view.SummaryTable.ErrorMessageCallback = errorHandler
	view.ExceptionsTable.ErrorMessageCallback = errorHandler
	view.CriticalTable.ErrorMessageCallback = errorHandler

	// The segments are all loaded with the trace, so the one selected is
	// shown at once
	view.SegmentsTable.SetSelectionChangedFunc(func(row, column int) {
		view.showSegment()
	})
	view.SegmentsTable.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Rune() == core.APP_KEY_BINDINGS.Reset {
			view.Reload()
			return nil
		}
		return event
	})

	view.showTrace(nil)
	return view
}

// OpenTrace shows the trace of the summary, with its segments when they are
// given and after they are loaded when they are not
func (inst *TracePageView) OpenTrace(summary types.TraceSummary, trace *types.Trace) {
	inst.summary = summary
	inst.loads++
	inst.showTrace(trace)
	if trace == nil {
		inst.loadTrace()
	}
}

// Reload loads the segments of the trace shown again
func (inst *TracePageView) Reload() {
	inst.loads++
	inst.loadTrace()
}

// Summary is the summary of the trace shown
func (inst *TracePageView) Summary() types.TraceSummary {
	return inst.summary
}

func (inst *TracePageView) loadTrace() {
	var traceId = aws.ToString(inst.summary.Id)
	if traceId == "" {
		return
	}

	var load = inst.loads
	var trace types.Trace
	var loaded = false
	var dataLoader = core.NewUiDataLoader(inst.serviceCtx.AppContext, 10)

	dataLoader.AsyncLoadData(func(ctx context.Context) {
		var err error
		trace, err = inst.serviceCtx.Api.GetTrace(ctx, traceId)
		if err != nil {
			inst.SegmentsTable.ErrorMessageCallback("%s", err.Error())
			return
		}
		loaded = true
	})

	dataLoader.AsyncUpdateView(inst.SegmentsTable.Box, func() {
		// Another trace was opened while this one loaded
		if !loaded || load != inst.loads {
			return
		}
		inst.showTrace(&trace)
	})
}

// showTrace shows the summary, and the segments of the trace, which are none
// when it is nil
func (inst *TracePageView) showTrace(trace *types.Trace) {
	var traceId = aws.ToString(inst.summary.Id)
	inst.tree = segmentTree{}
	if trace != nil {
		inst.tree = newSegmentTree(trace.Segments)
	}

	var summaryRowsShown []core.TableRow
	var rawSummary any
	if traceId != "" {
		summaryRowsShown = slices.Concat(
			summaryRows(inst.summary),
			core.DetailsSection("Repeated Calls", inst.tree.repeatedCallRows()...),
		)
		rawSummary = inst.summary
	}
	inst.SummaryTable.SetTitleExtra(traceId)
	inst.SummaryTable.SetRawData(rawSummary)
	inst.SummaryTable.SetData(summaryRowsShown)
	inst.SummaryTable.Select(0, 0)
	inst.SummaryTable.ScrollToBeginning()

	inst.ExceptionsTable.SetData(inst.tree.exceptionRows())
	inst.ExceptionsTable.Select(0, 0)
	inst.ExceptionsTable.ScrollToBeginning()

	// The title has the time the parts of the path add up to
	inst.CriticalTable.SetTitleExtra("")
	if total := inst.tree.critical.total; total > 0 {
		inst.CriticalTable.SetTitleExtra(formatSeconds(&total))
	}
	inst.CriticalTable.SetData(inst.tree.criticalPathRows())
	inst.CriticalTable.Select(0, 0)
	inst.CriticalTable.ScrollToBeginning()

	inst.SegmentsTable.SetTitleExtra(traceId)
	inst.SegmentsTable.SetTree(inst.tree)
	// A failing trace opens on where its failure started
	if origin := inst.tree.failures.first; origin != nil {
		inst.SegmentsTable.SelectSegment(origin)
	}
	inst.showSegment()
}

// showSegment shows the segment selected, which is shown again when the
// selection stays on the first row as another trace is shown
func (inst *TracePageView) showSegment() {
	var document = inst.SegmentsTable.GetSelectedSegment().document
	inst.SegmentTable.SetSegment(inst.tree, document)
	inst.documentView.SetText(document)
}
