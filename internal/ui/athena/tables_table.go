package athena

import (
	"context"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/core"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/athena/types"
	"github.com/gdamore/tcell/v2"
)

// TablesTable lists the tables and views of the database that is picked
type TablesTable struct {
	*core.SelectableTable[any]
	// loadId is the load under way, which tells the tables of a database
	// picked earlier from those of the one picked
	loadId    int
	resetFunc func()
	// loadedFunc is called with the names of the tables when they change
	loadedFunc func(catalog string, database string, names []string)
	serviceCtx *core.ServiceContext[awsapi.AthenaApi]
}

func NewTablesTable(serviceCtx *core.ServiceContext[awsapi.AthenaApi]) *TablesTable {
	var table = &TablesTable{
		SelectableTable: core.NewSelectableTable[any](
			"Tables", core.TableRow{"Name"}, serviceCtx.AppContext,
		).SetColumnExpansion(0, 1).SetFilterColumns(0),
		resetFunc:  func() {},
		loadedFunc: func(catalog string, database string, names []string) {},
		serviceCtx: serviceCtx,
	}

	table.showTables(nil)
	table.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Rune() == core.APP_KEY_BINDINGS.Reset {
			table.resetFunc()
			return nil
		}
		return event
	})
	table.HelpView.View.
		AddItem("Enter", "Add the table to the query", nil)

	return table
}

// SetResetFunc sets what loads the tables again
func (inst *TablesTable) SetResetFunc(handler func()) {
	inst.resetFunc = handler
}

// SetLoadedFunc sets what is called with the tables once they are loaded, and
// without any when those of another database are about to be
func (inst *TablesTable) SetLoadedFunc(handler func(catalog string, database string, names []string)) {
	inst.loadedFunc = handler
}

// SetTableSelectedFunc sets what is called with the name of the table that is
// opened
func (inst *TablesTable) SetTableSelectedFunc(handler func(name string)) {
	inst.SetSelectedFunc(func(row, column int) {
		if row < 1 {
			return
		}
		handler(inst.GetCellText(row, 0))
	})
}

func (inst *TablesTable) showTables(tables []types.TableMetadata) {
	var rows []core.TableRow
	for _, table := range tables {
		rows = append(rows, core.TableRow{aws.ToString(table.Name)})
	}
	inst.SetData(rows, nil, 0)
	inst.Select(1, 0)
}

// LoadTables lists the tables of the database, which has none without a
// database
func (inst *TablesTable) LoadTables(catalog string, database string) {
	inst.loadId++
	inst.ClearFilter()
	inst.SetTitleExtra(database)
	inst.showTables(nil)
	inst.loadedFunc(catalog, database, nil)
	if catalog == "" || database == "" {
		return
	}

	var loadId = inst.loadId
	var tables []types.TableMetadata
	var dataLoader = core.NewUiDataLoader(inst.serviceCtx.AppContext, int(sourcesLoadTimeout.Seconds()))

	dataLoader.AsyncLoadData(func(ctx context.Context) {
		var err error
		tables, err = inst.serviceCtx.Api.ListTables(ctx, catalog, database)
		if err != nil {
			inst.ErrorMessageCallback("%s", err.Error())
		}
	})

	dataLoader.AsyncUpdateView(inst.Box, func() {
		if loadId != inst.loadId {
			// The title put back is that of the earlier database
			inst.RefreshTitle(0)
			return
		}
		inst.showTables(tables)
		var names []string
		for _, table := range tables {
			names = append(names, aws.ToString(table.Name))
		}
		inst.loadedFunc(catalog, database, names)
	})
}
