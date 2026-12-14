package athena

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/settings"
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

// workGroupOutput is the option of the output that leaves the location of the
// results to the workgroup. It can't be the name of a bucket, which has no
// spaces.
const workGroupOutput = "Workgroup default"

// QueryInputView is the form of a query: its SQL beside the tables it can
// read and the saved queries, and the data source, database and workgroup it
// runs in and the bucket its results are written to
type QueryInputView struct {
	*tview.Flex
	CatalogView   *PickerView
	DatabaseView  *PickerView
	WorkGroupView *PickerView
	OutputView    *PickerView
	TablesView    *TablesTreeView
	SavedTable    *SavedQueriesTable
	RunButton     *core.Button
	StopButton    *core.Button

	queryTextArea *core.TextArea
	nameInput     *core.InputField
	saveButton    *core.Button
	// tables and columns are suggested as the query is typed, with the columns
	// of the results
	tables        []string
	columns       *tableColumns
	resultColumns func() []string
	serviceCtx    *core.ServiceContext[awsapi.AthenaApi]
}

func NewQueryInputView(serviceCtx *core.ServiceContext[awsapi.AthenaApi]) *QueryInputView {
	var appCtx = serviceCtx.AppContext
	var columns = newTableColumns(serviceCtx)
	var view = &QueryInputView{
		Flex:          tview.NewFlex().SetDirection(tview.FlexRow),
		CatalogView:   NewPickerView("Data source ", defaultCatalog, appCtx),
		DatabaseView:  NewPickerView("Database ", defaultDatabase, appCtx),
		WorkGroupView: NewPickerView("Workgroup ", defaultWorkGroup, appCtx),
		OutputView:    NewPickerView("Output bucket ", workGroupOutput, appCtx),
		TablesView:    NewTablesTreeView(columns, serviceCtx),
		SavedTable:    NewSavedQueriesTable(appCtx),
		RunButton:     core.NewButton("Run ("+core.FormatKey(core.APP_KEY_BINDINGS.RunQuery)+")", appCtx.Theme),
		StopButton:    core.NewButton("Stop", appCtx.Theme),
		queryTextArea: core.NewTextArea("Query", appCtx),
		nameInput:     core.NewInputField(appCtx.Theme),
		saveButton:    core.NewButton("Save", appCtx.Theme),
		columns:       columns,
		resultColumns: func() []string { return nil },
		serviceCtx:    serviceCtx,
	}

	var separator = tview.NewBox()

	view.
		AddItem(
			tview.NewFlex().SetDirection(tview.FlexColumn).
				AddItem(view.queryTextArea, 0, 2, true).
				AddItem(view.TablesView, 0, 1, false).
				AddItem(view.SavedTable, 0, 1, false),
			0, 1, true,
		).
		AddItem(
			tview.NewFlex().SetDirection(tview.FlexColumn).
				AddItem(view.CatalogView, 0, 1, false).
				AddItem(separator, 1, 0, false).
				AddItem(view.DatabaseView, 0, 1, false),
			1, 0, false,
		).
		AddItem(
			tview.NewFlex().SetDirection(tview.FlexColumn).
				AddItem(view.WorkGroupView, 0, 1, false).
				AddItem(separator, 1, 0, false).
				AddItem(view.OutputView, 0, 1, false),
			1, 0, false,
		).
		AddItem(
			tview.NewFlex().SetDirection(tview.FlexColumn).
				AddItem(view.nameInput, 0, 2, false).
				AddItem(separator, 1, 0, false).
				AddItem(view.saveButton, 0, 1, false).
				AddItem(separator, 1, 0, false).
				AddItem(view.RunButton, 0, 1, false).
				AddItem(separator, 1, 0, false).
				AddItem(view.StopButton, 0, 1, false),
			1, 0, false,
		)

	view.queryTextArea.SetSelectedStyle(appCtx.Theme.GetFocusFormItemStyle())
	view.queryTextArea.SetSyntaxHighlighting(lexSqlSpans)
	view.queryTextArea.SetSuggestionFunc(view.suggest)
	view.nameInput.SetLabel("Name ")
	view.saveButton.SetSelectedFunc(view.SaveQuery)
	view.SavedTable.SetQuerySelectedFunc(view.openSavedQuery)

	view.CatalogView.SetPickedFunc(view.loadDatabases)
	view.DatabaseView.SetPickedFunc(func(database string) {
		view.TablesView.LoadTables(view.CatalogView.Picked(), database)
	})
	view.TablesView.SetResetFunc(view.RefreshSources)
	view.TablesView.SetTableSelectedFunc(view.addTable)
	view.TablesView.SetColumnSelectedFunc(view.addColumn)
	view.TablesView.SetLoadedFunc(func(catalog string, database string, names []string) {
		view.tables = names
		view.columns.Reset(catalog, database, names)
	})

	view.showQuery(view.SavedTable.Last())
	view.OutputView.Prefer(view.SavedTable.LastOutputBucket())

	return view
}

// SetResultColumnsFunc gives the columns of the last results, to suggest as the
// query is typed
func (inst *QueryInputView) SetResultColumnsFunc(columns func() []string) {
	inst.resultColumns = columns
}

// suggest is what to add to the query at the cursor
func (inst *QueryInputView) suggest(textBeforeCursor string) string {
	return completeSql(textBeforeCursor, sqlNames{
		tables:    inst.tables,
		databases: inst.DatabaseView.Names(),
		columns:   append(inst.columns.InQuery(inst.queryTextArea.GetText()), inst.resultColumns()...),
	})
}

// showQuery puts the query in, with where it runs. The data source comes
// first, as picking it loads the databases the one of the query is picked from.
func (inst *QueryInputView) showQuery(query settings.AthenaQuery) {
	inst.queryTextArea.SetText(query.Query, false)
	inst.CatalogView.Prefer(query.Catalog)
	inst.DatabaseView.Prefer(query.Database)
}

func (inst *QueryInputView) openSavedQuery(query settings.AthenaQuery) {
	inst.showQuery(query)
	inst.nameInput.SetText(query.Name)
	inst.serviceCtx.App.SetFocus(inst.queryTextArea)
}

// SaveQuery keeps the query that is entered, and where it runs, under the name
// that is entered, replacing the one that has the name
func (inst *QueryInputView) SaveQuery() {
	var name = strings.TrimSpace(inst.nameInput.GetText())
	var query = strings.TrimSpace(inst.queryTextArea.GetText())
	if name == "" {
		inst.SavedTable.ErrorMessageCallback("Enter a name to save the query as")
		return
	}
	if query == "" {
		inst.SavedTable.ErrorMessageCallback("The query is empty")
		return
	}

	inst.SavedTable.Save(settings.AthenaQuery{
		Name:     name,
		Query:    query,
		Catalog:  inst.CatalogView.Picked(),
		Database: inst.DatabaseView.Picked(),
	})
}

// RememberQuery keeps the query as the one run last, to be put back next time
func (inst *QueryInputView) RememberQuery(query awsapi.AthenaQuery) {
	inst.SavedTable.RememberLast(settings.AthenaQuery{
		Query:    query.Query,
		Catalog:  query.Catalog,
		Database: query.Database,
	}, query.OutputBucket)
}

// SetErrorMessageCallback sets what reports the sources failing to load, and
// the queries failing to be kept
func (inst *QueryInputView) SetErrorMessageCallback(callback func(text string, a ...any)) {
	inst.CatalogView.ErrorMessageCallback = callback
	inst.DatabaseView.ErrorMessageCallback = callback
	inst.WorkGroupView.ErrorMessageCallback = callback
	inst.OutputView.ErrorMessageCallback = callback
	inst.TablesView.ErrorMessageCallback = callback
	inst.SavedTable.ErrorMessageCallback = callback
}

// NavigationRows are the views to move between in the order they are laid out
func (inst *QueryInputView) NavigationRows() [][]core.View {
	return [][]core.View{
		{inst.queryTextArea, inst.TablesView, inst.SavedTable},
		{inst.CatalogView, inst.DatabaseView},
		{inst.WorkGroupView, inst.OutputView},
		{inst.nameInput, inst.saveButton, inst.RunButton, inst.StopButton},
	}
}

// RefreshSources loads the data sources, workgroups and buckets, and then the
// databases and tables of those that are picked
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
	inst.OutputView.Load(func(ctx context.Context) ([]string, error) {
		// The location of the workgroup can be used if the buckets can't be
		// listed
		var names = []string{workGroupOutput}
		var buckets, err = api.ListOutputBuckets(ctx)
		for _, bucket := range buckets {
			names = append(names, aws.ToString(bucket.Name))
		}
		if err != nil {
			return names, fmt.Errorf("Can't list the buckets for the output: %w", err)
		}
		return names, nil
	})
}

// outputBucket is the bucket picked, which is empty for the location of the
// workgroup
func (inst *QueryInputView) outputBucket() string {
	if bucket := inst.OutputView.Picked(); bucket != workGroupOutput {
		return bucket
	}
	return ""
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
	if strings.TrimSpace(inst.queryTextArea.GetText()) == "" {
		inst.queryTextArea.SetText("SELECT *\nFROM "+quoteName(name)+"\nLIMIT 100", true)
		inst.serviceCtx.App.SetFocus(inst.queryTextArea)
		return
	}
	inst.insert(quoteName(name))
}

// addColumn puts the name of the column in at the cursor, in quotes only if it
// needs them, as it is suggested while typing, and moves to the query
func (inst *QueryInputView) addColumn(name string) {
	if !isPlainName(name) {
		name = quoteName(name)
	}
	inst.insert(name)
}

// insert puts the text in at the cursor, and moves to the query
func (inst *QueryInputView) insert(text string) {
	var _, _, cursor = inst.queryTextArea.GetSelection()
	inst.queryTextArea.Replace(cursor, cursor, text)
	inst.serviceCtx.App.SetFocus(inst.queryTextArea)
}

func quoteName(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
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
	if inst.CatalogView.IsLoading() || inst.DatabaseView.IsLoading() ||
		inst.WorkGroupView.IsLoading() || inst.OutputView.IsLoading() {
		return awsapi.AthenaQuery{}, errors.New("The data sources, databases, workgroups and buckets are still loading")
	}

	return awsapi.AthenaQuery{
		Query:        text,
		Catalog:      inst.CatalogView.Picked(),
		Database:     inst.DatabaseView.Picked(),
		WorkGroup:    inst.WorkGroupView.Picked(),
		OutputBucket: inst.outputBucket(),
	}, nil
}
