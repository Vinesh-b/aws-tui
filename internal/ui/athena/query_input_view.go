package athena

import (
	"context"
	"errors"
	"strings"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/core"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/rivo/tview"
)

// What is picked first, which are the names AWS gives those of every account
const (
	defaultCatalog   = "AwsDataCatalog"
	defaultDatabase  = "default"
	defaultWorkGroup = "primary"
)

// QueryInputView is the form of a query: its SQL beside the tables it can
// read, and the data source, database and workgroup it runs in
type QueryInputView struct {
	*tview.Flex
	CatalogView   *PickerView
	DatabaseView  *PickerView
	WorkGroupView *PickerView
	TablesTable   *TablesTable
	RunButton     *core.Button
	StopButton    *core.Button

	queryTextArea *core.TextArea
	serviceCtx    *core.ServiceContext[awsapi.AthenaApi]
}

func NewQueryInputView(serviceCtx *core.ServiceContext[awsapi.AthenaApi]) *QueryInputView {
	var appCtx = serviceCtx.AppContext
	var view = &QueryInputView{
		Flex:          tview.NewFlex().SetDirection(tview.FlexRow),
		CatalogView:   NewPickerView("Data source ", defaultCatalog, appCtx),
		DatabaseView:  NewPickerView("Database ", defaultDatabase, appCtx),
		WorkGroupView: NewPickerView("Workgroup ", defaultWorkGroup, appCtx),
		TablesTable:   NewTablesTable(serviceCtx),
		RunButton:     core.NewButton("Run", appCtx.Theme),
		StopButton:    core.NewButton("Stop", appCtx.Theme),
		queryTextArea: core.NewTextArea("Query", appCtx),
		serviceCtx:    serviceCtx,
	}

	var separator = tview.NewBox()

	view.
		AddItem(
			tview.NewFlex().SetDirection(tview.FlexColumn).
				AddItem(view.queryTextArea, 0, 2, true).
				AddItem(view.TablesTable, 0, 1, false),
			0, 1, true,
		).
		AddItem(
			tview.NewFlex().SetDirection(tview.FlexColumn).
				AddItem(view.CatalogView, 0, 1, false).
				AddItem(separator, 1, 0, false).
				AddItem(view.DatabaseView, 0, 1, false).
				AddItem(separator, 1, 0, false).
				AddItem(view.WorkGroupView, 0, 1, false),
			1, 0, false,
		).
		AddItem(
			tview.NewFlex().SetDirection(tview.FlexColumn).
				AddItem(view.RunButton, 0, 1, false).
				AddItem(separator, 1, 0, false).
				AddItem(view.StopButton, 0, 1, false),
			1, 0, false,
		)

	view.queryTextArea.SetSelectedStyle(appCtx.Theme.GetFocusFormItemStyle())

	view.CatalogView.SetPickedFunc(view.loadDatabases)
	view.DatabaseView.SetPickedFunc(func(database string) {
		view.TablesTable.LoadTables(view.CatalogView.Picked(), database)
	})
	view.TablesTable.SetResetFunc(view.RefreshSources)
	view.TablesTable.SetTableSelectedFunc(view.addTable)

	return view
}

// SetErrorMessageCallback sets what reports the sources failing to load
func (inst *QueryInputView) SetErrorMessageCallback(callback func(text string, a ...any)) {
	inst.CatalogView.ErrorMessageCallback = callback
	inst.DatabaseView.ErrorMessageCallback = callback
	inst.WorkGroupView.ErrorMessageCallback = callback
	inst.TablesTable.ErrorMessageCallback = callback
}

// NavigationRows are the views to move between in the order they are laid out
func (inst *QueryInputView) NavigationRows() [][]core.View {
	return [][]core.View{
		{inst.queryTextArea, inst.TablesTable},
		{inst.CatalogView, inst.DatabaseView, inst.WorkGroupView},
		{inst.RunButton, inst.StopButton},
	}
}

// RefreshSources loads the data sources and workgroups, and then the databases
// and tables of those that are picked
func (inst *QueryInputView) RefreshSources() {
	var api = inst.serviceCtx.Api

	inst.CatalogView.Load(func(ctx context.Context) ([]string, error) {
		var catalogs, err = api.ListDataCatalogs(ctx)
		var names []string
		for _, catalog := range catalogs {
			names = append(names, aws.ToString(catalog.CatalogName))
		}
		return names, err
	})
	inst.WorkGroupView.Load(func(ctx context.Context) ([]string, error) {
		var workGroups, err = api.ListWorkGroups(ctx)
		var names []string
		for _, workGroup := range workGroups {
			names = append(names, aws.ToString(workGroup.Name))
		}
		return names, err
	})
}

func (inst *QueryInputView) loadDatabases(catalog string) {
	if catalog == "" {
		inst.DatabaseView.Reset()
		return
	}

	var api = inst.serviceCtx.Api
	inst.DatabaseView.Load(func(ctx context.Context) ([]string, error) {
		var databases, err = api.ListDatabases(ctx, catalog)
		var names []string
		for _, database := range databases {
			names = append(names, aws.ToString(database.Name))
		}
		return names, err
	})
}

// addTable puts the name of the table in at the cursor, or a query to look at
// the table if there is no query yet, and moves to the query
func (inst *QueryInputView) addTable(name string) {
	var identifier = `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
	if strings.TrimSpace(inst.queryTextArea.GetText()) == "" {
		inst.queryTextArea.SetText("SELECT *\nFROM "+identifier+"\nLIMIT 100", true)
	} else {
		var _, _, cursor = inst.queryTextArea.GetSelection()
		inst.queryTextArea.Replace(cursor, cursor, identifier)
	}
	inst.serviceCtx.App.SetFocus(inst.queryTextArea)
}

// GenerateQuery is the query as it is entered, which is empty with an error if
// it can't be run. Without a data source, such as when they can't be listed,
// it runs in the default one.
func (inst *QueryInputView) GenerateQuery() (awsapi.AthenaQuery, error) {
	var text = strings.TrimSpace(inst.queryTextArea.GetText())
	if text == "" {
		return awsapi.AthenaQuery{}, errors.New("The query is empty")
	}
	// It would run in other ones than those that are about to be picked
	if inst.CatalogView.IsLoading() || inst.DatabaseView.IsLoading() || inst.WorkGroupView.IsLoading() {
		return awsapi.AthenaQuery{}, errors.New("The data sources, databases and workgroups are still loading")
	}

	return awsapi.AthenaQuery{
		Query:     text,
		Catalog:   inst.CatalogView.Picked(),
		Database:  inst.DatabaseView.Picked(),
		WorkGroup: inst.WorkGroupView.Picked(),
	}, nil
}
