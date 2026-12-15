package dynamodb

import (
	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/core"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type DdbTabName = string

const (
	DdbTabNameDetails DdbTabName = "Details"
	DdbTabNameMessage DdbTabName = "Message"
	DdbTabNameAddItem DdbTabName = "Add Item"
	DdbTabNameQuery   DdbTabName = "Query"
	DdbTabNameScan    DdbTabName = "Scan"
)

type DynamoDBDetailsPageView struct {
	*core.ServicePageView
	TablesTable  *DynamoDBTablesTable
	DetailsTable *DynamoDBDetailsTable
	TabView      *core.TabViewHorizontal
	serviceCtx   *core.ServiceContext[awsapi.DynamoDBApi]
}

func NewDynamoDBDetailsPageView(
	tablesTable *DynamoDBTablesTable,
	detailsTable *DynamoDBDetailsTable,
	serviceCtx *core.ServiceContext[awsapi.DynamoDBApi],
) *DynamoDBDetailsPageView {
	var tabView = core.NewTabViewHorizontal(serviceCtx.AppContext).
		AddAndSwitchToTab(DdbTabNameDetails, detailsTable, 0, 1, true)

	const tabViewSize = 3000
	const tablesTableSize = 5000

	var mainPage = core.NewResizableView(
		tabView, tabViewSize,
		tablesTable, tablesTableSize,
		tview.FlexRow,
		serviceCtx.AppContext,
	).SetFocusedPane(tablesTable)
	var serviceView = core.NewServicePageView(serviceCtx.AppContext)
	serviceView.MainPage.AddItem(mainPage, 0, 1, true)

	var view = &DynamoDBDetailsPageView{
		ServicePageView: serviceView,
		TablesTable:     tablesTable,
		DetailsTable:    detailsTable,
		TabView:         tabView,
		serviceCtx:      serviceCtx,
	}

	var errorHandler = func(text string, a ...any) {
		serviceView.DisplayMessage(core.ErrorPrompt, text, a...)
	}

	tablesTable.ErrorMessageCallback = errorHandler
	detailsTable.ErrorMessageCallback = errorHandler

	view.InitViewNavigation([][]core.View{{mainPage}})
	view.initInputCapture()

	return view
}

func (inst *DynamoDBDetailsPageView) initInputCapture() {
	inst.TablesTable.SetSelectionSettledFunc(func(row, column int) {
		inst.DetailsTable.SetSelectedTable(inst.TablesTable.GetSelectedTable())
		inst.DetailsTable.RefreshDetails()
	})
}

type DynamoDBItemsPageView struct {
	*core.ServicePageView
	ItemsTable     *DynamoDBGenericTable
	TabView        *core.TabViewHorizontal
	AddItemView    *DynamoDBAddItemPageView
	UpdateItemView *DynamoDBUpdateItemPageView
	MessageView    *DynamoDBItemMessageView
	serviceCtx     *core.ServiceContext[awsapi.DynamoDBApi]
}

func NewDynamoDBItemsPageView(
	itemsTable *DynamoDBGenericTable,
	serviceCtx *core.ServiceContext[awsapi.DynamoDBApi],
) *DynamoDBItemsPageView {
	var expandItemView = core.CreateJsonTableDataView(
		serviceCtx.AppContext, itemsTable, -1,
	)
	expandItemView.SetJsonHighlighting(true)

	var addItemView = NewDynamoDBAddItemPageView(serviceCtx)
	var updateItemView = NewDynamoDBUpdateItemPageView(serviceCtx)
	var messageView = NewDynamoDBItemMessageView(serviceCtx.AppContext, expandItemView, updateItemView)

	var tabView = core.NewTabViewHorizontal(serviceCtx.AppContext).
		AddAndSwitchToTab(DdbTabNameMessage, messageView, 0, 1, true).
		AddTab(DdbTabNameAddItem, addItemView, 0, 1, true).
		AddTab(DdbTabNameQuery, itemsTable.queryInputView, 0, 1, true).
		AddTab(DdbTabNameScan, itemsTable.scanInputView, 0, 1, true)

	// The run key runs the search wherever the focus is in its form
	tabView.GetTab(DdbTabNameQuery).SetRunFunc(itemsTable.RunQuery)
	tabView.GetTab(DdbTabNameScan).SetRunFunc(itemsTable.RunScan)

	const tabViewSize = 3
	const itemsTableSize = 7

	var mainPage = core.NewResizableView(
		tabView, tabViewSize,
		itemsTable, itemsTableSize,
		tview.FlexRow,
		serviceCtx.AppContext,
	).SetFocusedPane(itemsTable)
	var serviceView = core.NewServicePageView(serviceCtx.AppContext)
	serviceView.MainPage.AddItem(mainPage, 0, 1, true)

	var view = &DynamoDBItemsPageView{
		ServicePageView: serviceView,
		ItemsTable:      itemsTable,
		TabView:         tabView,
		AddItemView:     addItemView,
		UpdateItemView:  updateItemView,
		MessageView:     messageView,
		serviceCtx:      serviceCtx,
	}

	addItemView.SetOnItemAdded(view.LoadTableItems)
	addItemView.SetSelectedItemFunc(itemsTable.GetSelectedItem)

	updateItemView.SetSelectedItemFunc(itemsTable.GetSelectedItem)
	updateItemView.SetKeyNamesFunc(itemsTable.keyNames)
	updateItemView.SetOnItemUpdated(func(tableName string) {
		// Reload with the same search so the changes show
		if itemsTable.selectedTable == tableName {
			itemsTable.ExecuteSearch(itemsTable.lastTableOp, itemsTable.lastSearchExpr, true)
		}
	})
	itemsTable.ErrorMessageCallback = func(text string, a ...any) {
		serviceView.DisplayMessage(core.ErrorPrompt, text, a...)
	}
	expandItemView.ErrorMessageCallback = itemsTable.ErrorMessageCallback
	itemsTable.SetShowSearchFormFunc(view.ShowSearchForm)

	view.InitViewNavigation([][]core.View{{mainPage}})

	return view
}

func (inst *DynamoDBItemsPageView) LoadTableItems(tableName string) {
	inst.ItemsTable.SetSelectedTable(tableName)
	inst.AddItemView.SetSelectedTable(tableName)
	inst.UpdateItemView.SetSelectedTable(tableName)
	// Opening a table scans the table itself, not the last search
	inst.ItemsTable.ClearSearch()
}

// ShowSearchForm switches to the tab of the form of the operation and moves
// into it
func (inst *DynamoDBItemsPageView) ShowSearchForm(op DDBTableOp) {
	var tabName = DdbTabNameScan
	if op == DDBTableQuery {
		tabName = DdbTabNameQuery
	}
	inst.TabView.SwitchToTab(tabName)
	inst.TabView.FocusFrom(0)
}

func NewDynamoDBHomeView(appCtx *core.AppContext, api awsapi.DynamoDBApi) core.ServicePage {
	appCtx.Theme.ChangeColourScheme(tcell.NewHexColor(0x003388))
	defer appCtx.Theme.ResetGlobalStyle()

	var (
		serviceCtx = core.NewServiceViewContext(appCtx, api)

		ddbDetailsView = NewDynamoDBDetailsPageView(
			NewDynamoDBTablesTable(serviceCtx),
			NewDynamoDBDetailsTable(serviceCtx),
			serviceCtx,
		)
		ddbItemsView = NewDynamoDBItemsPageView(
			NewDynamoDBGenericTable(serviceCtx),
			serviceCtx,
		)
	)

	var serviceRootView = core.NewServiceRootView(string(core.DYNAMODB), appCtx)

	serviceRootView.
		AddAndSwitchToPage("Tables", ddbDetailsView, true).
		AddPage("Items", ddbItemsView, true, true)

	serviceRootView.InitPageNavigation()

	ddbDetailsView.TablesTable.SetSelectedFunc(func(row, column int) {
		if selectedTable := ddbDetailsView.TablesTable.GetSelectedTable(); len(selectedTable) > 0 {
			ddbItemsView.LoadTableItems(selectedTable)
			serviceRootView.ChangePage(1, nil)
		}
	})

	return serviceRootView
}
