package athena

import (
	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/core"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type QueryTabName = string

const (
	QueryTabQuery  QueryTabName = "Query"
	QueryTabRecord QueryTabName = "Record"
)

// QueryPageView is a page to write a query on a database and look through its
// results, which are listed with the selected one expanded
type QueryPageView struct {
	*core.ServicePageView
	QueryView    *QueryInputView
	ResultsTable *QueryResultsTable
	RecordView   *core.SearchableTextView
	TabView      *core.TabViewHorizontal

	serviceCtx *core.ServiceContext[awsapi.AthenaApi]
	// sourcesLoaded is set once the data sources have been asked for
	sourcesLoaded bool
}

func NewQueryPageView(
	queryView *QueryInputView,
	resultsTable *QueryResultsTable,
	serviceCtx *core.ServiceContext[awsapi.AthenaApi],
) *QueryPageView {
	var recordView = core.CreateJsonTableDataView(serviceCtx.AppContext, resultsTable, recordCol)
	recordView.Rename("Record")
	recordView.SetJsonHighlighting(true)

	var tabView = core.NewTabViewHorizontal(serviceCtx.AppContext).
		AddAndSwitchToTab(QueryTabQuery, queryView, 0, 1, true).
		AddTab(QueryTabRecord, recordView, 0, 1, true)

	var queryTab = tabView.GetTab(QueryTabQuery)
	queryTab.InitViewNavigation(queryView.NavigationRows())
	queryTab.SetFocusedRow(0)

	const tabViewSize = 5000
	const resultsTableSize = 5000

	var mainPage = core.NewResizableView(
		tabView, tabViewSize,
		resultsTable, resultsTableSize,
		tview.FlexRow,
		serviceCtx.AppContext,
	)
	var serviceView = core.NewServicePageView(serviceCtx.AppContext)
	serviceView.MainPage.AddItem(mainPage, 0, 1, true)
	serviceView.InitViewNavigation([][]core.View{{mainPage}})

	var view = &QueryPageView{
		ServicePageView: serviceView,
		QueryView:       queryView,
		ResultsTable:    resultsTable,
		RecordView:      recordView,
		TabView:         tabView,
		serviceCtx:      serviceCtx,
	}

	var errorHandler = func(text string, a ...any) {
		serviceView.DisplayMessage(core.ErrorPrompt, text, a...)
	}
	queryView.SetErrorMessageCallback(errorHandler)
	queryView.SavedTable.SetConfirmFunc(serviceView.Confirm)
	resultsTable.ErrorMessageCallback = errorHandler
	recordView.ErrorMessageCallback = errorHandler

	queryView.SetResultColumnsFunc(resultsTable.Columns)
	queryView.RunButton.SetSelectedFunc(view.RunQuery)
	view.SetRunFunc(view.RunQuery)
	queryView.StopButton.SetSelectedFunc(resultsTable.StopQuery)

	return view
}

// Draw loads the data sources when the page is first shown, as there is
// nothing to pick a database from until then. The pages of every service are
// built when the app starts, which is too early to ask for them.
func (inst *QueryPageView) Draw(screen tcell.Screen) {
	if !inst.sourcesLoaded {
		inst.sourcesLoaded = true
		inst.QueryView.RefreshSources()
	}
	inst.ServicePageView.Draw(screen)
}

// RunQuery runs the query that is entered and moves to the results
func (inst *QueryPageView) RunQuery() {
	var query, err = inst.QueryView.GenerateQuery()
	if err != nil {
		inst.ResultsTable.ErrorMessageCallback("%s", err.Error())
		return
	}
	if !inst.ResultsTable.ExecuteQuery(query) {
		return
	}
	inst.QueryView.RememberQuery(query)
	inst.RecordView.SetText("", false)
	inst.serviceCtx.App.SetFocus(inst.ResultsTable)
}

func NewAthenaHomeView(appCtx *core.AppContext, api awsapi.AthenaApi) core.ServicePage {
	appCtx.Theme.ChangeColourScheme(tcell.NewHexColor(0x4D27AA))
	defer appCtx.Theme.ResetGlobalStyle()

	var serviceCtx = core.NewServiceViewContext(appCtx, api)
	var queryView = NewQueryPageView(
		NewQueryInputView(serviceCtx),
		NewQueryResultsTable(serviceCtx),
		serviceCtx,
	)

	var serviceRootView = core.NewServiceRootView(string(core.ATHENA), appCtx)
	serviceRootView.AddAndSwitchToPage("Query", queryView, true)
	serviceRootView.InitPageNavigation()

	return serviceRootView
}
