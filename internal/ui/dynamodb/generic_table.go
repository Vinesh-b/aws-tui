package dynamodb

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/settings"
	"aws-tui/internal/ui/core"
	"aws-tui/internal/utils"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/expression"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type DDBTableOp int

const (
	DDBTableScan DDBTableOp = iota
	DDBTableQuery
)

// clearSearchKey scans the whole table again, in place of the last search
const clearSearchKey = 'c'

// The keys that copy the selected item
const (
	// copyItemKey copies the item as JSON
	copyItemKey = 'Y'
	// copyTypedItemKey copies the item as DynamoDB JSON, which names the type
	// of each value, as the AWS CLI takes it
	copyTypedItemKey = 'T'
	// copyKeyKey copies the key of the item as DynamoDB JSON, on one line, as
	// the --key of the AWS CLI takes it
	copyKeyKey = 'K'
)

// readStats add up what the pages of a search read
type readStats struct {
	pages    int
	scanned  int64
	capacity float64
	// capacityKnown is set once a page says the capacity it took
	capacityKnown bool
}

func (inst *readStats) add(page awsapi.DynamoDBPage) {
	inst.pages++
	inst.scanned += int64(page.ScannedCount)
	if page.ConsumedCapacity != nil {
		inst.capacity += *page.ConsumedCapacity
		inst.capacityKnown = true
	}
}

// String is such as `340 scanned · 12.5 RCU`, empty before a page is read
func (inst readStats) String() string {
	if inst.pages == 0 {
		return ""
	}
	var text = fmt.Sprintf("%d scanned", inst.scanned)
	if inst.capacityKnown {
		text += " · " + formatNumber(inst.capacity) + " RCU"
	}
	return text
}

type DynamoDBGenericTable struct {
	*core.SelectableTable[map[string]any]
	rootView             core.View
	DeleteView           *core.FloatingConfirmView
	toDelete             itemRef
	table                *tview.Table
	ErrorMessageCallback func(text string, a ...any)
	data                 []map[string]any
	tableDescription     *types.TableDescription
	searchInputView      *DynamoDBSearchInputView
	// showSearchForm opens the search form to enter the operation
	showSearchForm func(op DDBTableOp)
	// searchRun is called with each search of the form that is run
	searchRun     func(summary string, search settings.DynamoDBSearch)
	selectedTable string
	pkQueryString string
	skQueryString string
	// searchOptions are the index and consistency of the search
	searchOptions awsapi.DynamoDBReadOptions
	// searchSummary describes the search that is run next, and shownSummary
	// the one whose items are shown
	searchSummary string
	shownSummary  string
	// shownStats are what the pages of the items shown read
	shownStats readStats
	// morePages is true when the search shown has pages left to read
	morePages bool
	// searching is true until the latest search has loaded
	searching          bool
	serviceCtx         *core.ServiceContext[awsapi.DynamoDBApi]
	attributeIdxMap    map[string]int
	pkName             string
	skName             string
	lastTableOp        DDBTableOp
	lastSearchExpr     expression.Expression
	lastSelectedRowIdx int
	// A new search cancels the one in flight. searchDone is closed once that
	// search has stopped using the api, and searchId tells which search's
	// results are the latest.
	searchCancel context.CancelFunc
	searchDone   chan struct{}
	searchId     int
}

func NewDynamoDBGenericTable(
	serviceContext *core.ServiceContext[awsapi.DynamoDBApi],
) *DynamoDBGenericTable {
	var selectableTable = core.NewSelectableTable[map[string]any]("Results", nil, serviceContext.AppContext)

	var searchView = NewDynamoDBSearchInputView(serviceContext.AppContext)

	var deleteView = core.NewFloatingConfirmView(serviceContext.AppContext, "Delete Item", "Delete")
	// Removing the item from the table deletes it, after it is confirmed
	selectableTable.AddRuneToggleOverlay(deleteItemOverlayId, deleteView, core.APP_KEY_BINDINGS.RemoveItem, false)

	var table = &DynamoDBGenericTable{
		SelectableTable:      selectableTable,
		DeleteView:           deleteView,
		rootView:             selectableTable.Box,
		table:                selectableTable.GetTable(),
		ErrorMessageCallback: func(text string, a ...any) {},
		data:                 []map[string]any{},
		attributeIdxMap:      map[string]int{},
		searchInputView:      searchView,
		showSearchForm:       func(DDBTableOp) {},
		searchRun:            func(string, settings.DynamoDBSearch) {},
		selectedTable:        "",
		pkQueryString:        "",
		skQueryString:        "",
		lastTableOp:          DDBTableScan,
		lastSelectedRowIdx:   0,
		serviceCtx:           serviceContext,
	}

	table.HighlightSearch = true
	table.populateDynamoDBTable(false)
	table.SetSelectionChangedFunc(func(row, column int) {})
	table.SetLoadMoreFunc(func() { table.ExecuteSearch(table.lastTableOp, table.lastSearchExpr, false) })
	table.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Rune() {
		case core.APP_KEY_BINDINGS.Reset:
			table.ExecuteSearch(table.lastTableOp, table.lastSearchExpr, true)
			return nil
		case copyItemKey:
			table.copySelectedItem(itemAsJson)
			return nil
		case copyTypedItemKey:
			table.copySelectedItem(itemAsDynamoDBJson)
			return nil
		case copyKeyKey:
			table.copySelectedItem(table.keyAsDynamoDBJson)
			return nil
		case filterByCellKey:
			table.FilterByCell()
			return nil
		case queryByCellKey:
			table.QueryByCell()
			return nil
		}
		return event
	})

	searchView.SetGuessTypeFunc(table.attributeType)
	table.captureSearchKeys()

	deleteView.Input.SetOnShowFunc(table.prepareDeleteItem)
	deleteView.Input.SetOnConfirmFunc(func() {
		table.ToggleOverlay(deleteItemOverlayId, true)
		table.deleteItem(table.toDelete)
	})
	deleteView.Input.SetOnCancelFunc(func() {
		table.ToggleOverlay(deleteItemOverlayId, true)
	})

	var deleteKeys = core.FormatRune(core.APP_KEY_BINDINGS.RemoveItem)
	if sequence := core.APP_KEY_BINDINGS.RemoveItemSequence; len(sequence) > 0 {
		deleteKeys += ", " + sequence
	}
	table.HelpView.View.
		AddItem(deleteKeys, "Delete the selected item", nil).
		AddItem("f", "Jump to next search result", nil).
		AddItem("F", "Jump to previous search result", nil).
		AddItem(core.FormatRune(core.APP_KEY_BINDINGS.TableQuery), "Search by the key, with a query", nil).
		AddItem(core.FormatRune(core.APP_KEY_BINDINGS.TableScan), "Search by filters only, with a scan", nil).
		AddItem(core.FormatRune(filterByCellKey), "Filter by the value of the selected cell", nil).
		AddItem(core.FormatRune(queryByCellKey), "Query by the value of the selected cell, if it is a partition key", nil).
		AddItem(core.FormatRune(clearSearchKey), "Clear the search and scan the whole table", nil).
		AddItem(core.FormatRune(copyItemKey), "Copy the selected item as JSON", nil).
		AddItem(core.FormatRune(copyTypedItemKey), "Copy the selected item as DynamoDB JSON", nil).
		AddItem(core.FormatRune(copyKeyKey), "Copy the key of the selected item as DynamoDB JSON", nil)

	return table
}

// captureSearchKeys opens the search form for a query or a scan, and clears the search.
// They are taken before the table, which ignores keys while it is empty, as
// that is when a search most needs changing. Not while an overlay such as the
// search is shown, where they are typed text.
func (inst *DynamoDBGenericTable) captureSearchKeys() {
	var overlays = inst.BaseView.GetInputCapture()
	inst.BaseView.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyRune && event.Modifiers() == tcell.ModNone && !inst.IsAnOverlayVisible() {
			switch event.Rune() {
			case core.APP_KEY_BINDINGS.TableQuery:
				inst.showSearchForm(DDBTableQuery)
				return nil
			case core.APP_KEY_BINDINGS.TableScan:
				inst.showSearchForm(DDBTableScan)
				return nil
			case clearSearchKey:
				inst.ClearSearch()
				return nil
			}
		}
		if core.IsMoveDownKey(event) && inst.canReadOn() && !inst.IsAnOverlayVisible() {
			if !inst.searching {
				inst.ExecuteSearch(inst.lastTableOp, inst.lastSearchExpr, false)
			}
			return nil
		}
		return overlays(event)
	})
}

// canReadOn is true when none of the pages read had a match, but there are more
// to read. The table can't ask for them itself, as it has no last row to move
// down from.
func (inst *DynamoDBGenericTable) canReadOn() bool {
	return len(inst.data) == 0 && inst.morePages
}

// SetShowSearchFormFunc sets how the form is opened for a query or scan
func (inst *DynamoDBGenericTable) SetShowSearchFormFunc(show func(op DDBTableOp)) {
	inst.showSearchForm = show
}

// SetSearchRunFunc sets what is called with each search of the form that is run
func (inst *DynamoDBGenericTable) SetSearchRunFunc(handler func(summary string, search settings.DynamoDBSearch)) {
	inst.searchRun = handler
}

// RunSearch runs the query or scan of the search form and moves to its results
func (inst *DynamoDBGenericTable) RunSearch() {
	var expr, err = inst.searchInputView.GenerateExpression()
	if err != nil {
		inst.serviceCtx.Logger.Println(err.Error())
		inst.ErrorMessageCallback("%s", err.Error())
		return
	}
	var options, optionsErr = inst.searchInputView.ReadOptions()
	if optionsErr != nil {
		inst.ErrorMessageCallback("%s", optionsErr.Error())
		return
	}
	inst.searchOptions = options
	inst.searchSummary = inst.searchInputView.Summary()
	inst.searchRun(inst.searchSummary, inst.searchInputView.Search())
	inst.ExecuteSearch(inst.searchInputView.Operation(), expr, true)
	inst.serviceCtx.App.SetFocus(inst)
}

// attributeType is the type filters name the attribute by, from the keys of
// the table and the items shown. It isn't known for types filters can't
// compare, such as lists.
func (inst *DynamoDBGenericTable) attributeType(name string) (string, bool) {
	if inst.tableDescription != nil {
		for _, definition := range inst.tableDescription.AttributeDefinitions {
			if aws.ToString(definition.AttributeName) == name && definition.AttributeType != types.ScalarAttributeTypeB {
				return keyTypeName(definition.AttributeType), true
			}
		}
	}
	for _, item := range inst.data {
		switch item[name].(type) {
		case nil:
			// Another item can have a value for it
			continue
		case string:
			return "string", true
		case float64:
			return "number", true
		case bool:
			return "bool", true
		}
		return "", false
	}
	return "", false
}

// ClearSearch scans the whole table, in place of the last query or scan. The
// form keeps what was entered, to change it and run it again.
func (inst *DynamoDBGenericTable) ClearSearch() {
	inst.searchOptions = awsapi.DynamoDBReadOptions{}
	inst.searchSummary = ""
	inst.ExecuteSearch(DDBTableScan, expression.Expression{}, true)
}

// cellText is the attribute of the item as its cell shows it, which is empty
// when the item doesn't have the attribute
func cellText(item map[string]any, name string) string {
	var value, ok = item[name]
	if !ok {
		return ""
	}
	if value == nil {
		return "null"
	}
	return fmt.Sprintf("%v", value)
}

func (inst *DynamoDBGenericTable) populateDynamoDBTable(extend bool) {
	if inst.tableDescription == nil {
		return
	}

	inst.table.Clear()

	if !extend {
		inst.attributeIdxMap = make(map[string]int)
		inst.lastSelectedRowIdx = 1
	}

	var fixedCols = 0
	for _, atter := range inst.tableDescription.KeySchema {
		switch atter.KeyType {
		case types.KeyTypeHash:
			inst.pkName = *atter.AttributeName
			inst.attributeIdxMap[*atter.AttributeName] = 0
			fixedCols++
		case types.KeyTypeRange:
			inst.skName = *atter.AttributeName
			inst.attributeIdxMap[*atter.AttributeName] = 1
			fixedCols++
		}
	}
	inst.table.SetFixed(1, fixedCols)
	inst.searchInputView.SetKeySchema(inst.tableDescription)

	// New attributes go after the columns already shown, in order of name, so
	// the columns stay in the same place between loads
	var newHeadings []string
	for _, rowData := range inst.data {
		for heading := range rowData {
			if _, ok := inst.attributeIdxMap[heading]; !ok && !slices.Contains(newHeadings, heading) {
				newHeadings = append(newHeadings, heading)
			}
		}
	}
	slices.Sort(newHeadings)
	for _, heading := range newHeadings {
		inst.attributeIdxMap[heading] = len(inst.attributeIdxMap)
	}

	for rowIdx, rowData := range inst.data {
		for heading, colIdx := range inst.attributeIdxMap {
			var text = cellText(rowData, heading)
			var cell *tview.TableCell

			if colIdx == 0 {
				// Store the ref to the full row data in the first cell. It will
				// always exist as a PK is required for all tables
				cell = core.NewTableCell(text, &rowData)
			} else {
				cell = core.NewTableCell(text, &map[string]any{heading: rowData[heading]})
			}

			inst.table.SetCell(rowIdx+1, colIdx, cell)
		}
	}

	for heading, colIdx := range inst.attributeIdxMap {
		core.SetTableHeading(inst.table, inst.serviceCtx.Theme, heading, colIdx)
	}

	inst.table.SetSelectable(true, true).SetSelectedStyle(
		tcell.Style{}.Background(inst.serviceCtx.Theme.MoreContrastBackgroundColor),
	)

	var titleExtra = utils.ClampStringLen(inst.tableDescription.TableName, 100)
	if inst.canReadOn() {
		// First, as a long search would push it out of the title
		titleExtra += fmt.Sprintf(" · no matches yet, %s reads on", core.FormatRune(core.APP_KEY_BINDINGS.MoveDownRune))
	}
	if len(inst.shownSummary) > 0 {
		// Typed values can hold [ ], which the title would take as colours
		titleExtra += " · " + tview.Escape(utils.ClampStringLen(&inst.shownSummary, 120))
	}
	if stats := inst.shownStats.String(); len(stats) > 0 {
		titleExtra += " · " + stats
	}
	inst.SetTitleExtra(titleExtra)
	inst.SetHasMore(inst.morePages)
	inst.RefreshTitle(len(inst.data))

	inst.table.Select(inst.lastSelectedRowIdx, 0)
	inst.MoreLoaded()
}

// ExecuteSearch loads the items, cancelling any search still in flight. Only
// the results of the latest search are shown.
func (inst *DynamoDBGenericTable) ExecuteSearch(operation DDBTableOp, expr expression.Expression, reset bool) {
	inst.lastTableOp = operation
	inst.lastSearchExpr = expr

	if inst.searchCancel != nil {
		inst.searchCancel()
	}
	var searchCtx, cancel = context.WithCancel(inst.serviceCtx.Ctx)
	var previousDone = inst.searchDone
	var done = make(chan struct{})
	inst.searchCancel = cancel
	inst.searchDone = done
	inst.searchId++
	inst.searching = true

	var searchId = inst.searchId
	var tableName = inst.selectedTable
	var options = inst.searchOptions
	var summary = inst.searchSummary
	var description = inst.tableDescription
	var page awsapi.DynamoDBPage
	var pageRead = false

	var dataLoader = core.NewUiDataLoader(inst.serviceCtx.AppContext, 10)

	dataLoader.AsyncLoadData(func(loadCtx context.Context) {
		defer close(done)

		// Ends at the timeout of the load and when a newer search takes over
		var ctx, stop = context.WithCancel(loadCtx)
		defer stop()
		defer context.AfterFunc(searchCtx, stop)()

		// The api keeps the pages of the last search, so searches can't overlap
		if previousDone != nil {
			<-previousDone
		}

		if len(tableName) <= 0 || searchCtx.Err() != nil || ctx.Err() != nil {
			return
		}

		var reportErr = func(err error) {
			if err != nil && searchCtx.Err() == nil {
				inst.ErrorMessageCallback("%s", err.Error())
			}
		}

		var err error = nil
		if reset || description == nil {
			description, err = inst.serviceCtx.Api.DescribeTable(ctx, tableName)
			if err != nil {
				reportErr(err)
				return
			}
		}

		switch operation {
		case DDBTableScan:
			page, err = inst.serviceCtx.Api.ScanTable(ctx, tableName, expr, options, reset)
		case DDBTableQuery:
			page, err = inst.serviceCtx.Api.QueryTable(ctx, tableName, expr, options, reset)
		}
		pageRead = err == nil
		reportErr(err)
	})

	dataLoader.AsyncUpdateView(inst.table.Box, func() {
		cancel()
		if searchId != inst.searchId {
			return
		}

		inst.searching = false
		inst.tableDescription = description
		inst.shownSummary = summary
		if reset {
			inst.data = nil
			inst.shownStats = readStats{}
			inst.morePages = false
		}
		inst.data = append(inst.data, page.Items...)
		if pageRead {
			inst.shownStats.add(page)
			inst.morePages = page.HasMore
		}
		inst.populateDynamoDBTable(!reset)
	})
}

// GetSelectedItem returns all the attributes of the item in the selected row.
func (inst *DynamoDBGenericTable) GetSelectedItem() (map[string]any, bool) {
	var row, _ = inst.table.GetSelection()
	if row < 1 || row >= inst.table.GetRowCount() {
		return nil, false
	}

	// The first column is the partition key, which holds the full item
	var item = inst.GetPrivateData(row, 0)
	return item, len(item) > 0
}

func (inst *DynamoDBGenericTable) SetSelectedTable(tableName string) {
	inst.selectedTable = tableName
}

func (inst *DynamoDBGenericTable) SetSelectionChangedFunc(
	handler func(row int, column int),
) *DynamoDBGenericTable {
	inst.SelectableTable.SetSelectionChangedFunc(func(row, column int) {
		if row < 1 {
			return
		}
		inst.lastSelectedRowIdx = row
		handler(row, column)
	})
	return inst
}

const deleteItemOverlayId = "DELETE_ITEM"

// itemRef is an item to delete, by its key
type itemRef struct {
	tableName string
	key       map[string]any
}

// keyNames are the names of the key attributes of the table
func (inst *DynamoDBGenericTable) keyNames() []string {
	var names []string
	for _, name := range []string{inst.pkName, inst.skName} {
		if name != "" {
			names = append(names, name)
		}
	}
	return names
}

// prepareDeleteItem notes the key of the selected item and asks about it. It is
// kept so the table changing underneath can't change what is deleted.
func (inst *DynamoDBGenericTable) prepareDeleteItem() {
	var view = inst.DeleteView.Input
	inst.toDelete = itemRef{}

	var item, ok = inst.GetSelectedItem()
	if !ok {
		view.SetMessage("No item selected")
		return
	}

	var key = map[string]any{}
	for _, name := range inst.keyNames() {
		var value, found = item[name]
		if !found {
			view.SetMessage(fmt.Sprintf("The key attribute %q isn't in the selected item", name))
			return
		}
		key[name] = value
	}
	if len(key) == 0 {
		view.SetMessage("The key of the table is unknown")
		return
	}

	inst.toDelete = itemRef{tableName: inst.selectedTable, key: key}

	var keyText, _ = json.Marshal(key)
	view.SetMessage(fmt.Sprintf(
		"Delete the item %s from %s?\n\nThis can't be undone.", keyText, inst.selectedTable,
	))
}

// deleteItem deletes the item without blocking the UI, then reloads the items.
// Failures are shown as errors.
func (inst *DynamoDBGenericTable) deleteItem(item itemRef) {
	if item.tableName == "" {
		inst.ErrorMessageCallback("No item selected")
		return
	}

	go func() {
		var err = inst.serviceCtx.Api.DeleteItem(inst.serviceCtx.Ctx, item.tableName, item.key)

		inst.serviceCtx.App.QueueUpdateDraw(func() {
			if err != nil {
				inst.ErrorMessageCallback("%s", err.Error())
				return
			}

			if inst.selectedTable == item.tableName {
				inst.ExecuteSearch(inst.lastTableOp, inst.lastSearchExpr, true)
			}
		})
	}()
}

// copySelectedItem copies the selected item as the text written by toText
func (inst *DynamoDBGenericTable) copySelectedItem(toText func(item map[string]any) (string, error)) {
	var item, ok = inst.GetSelectedItem()
	if !ok {
		inst.ErrorMessageCallback("No item selected")
		return
	}

	var text, err = toText(item)
	if err != nil {
		inst.ErrorMessageCallback("%s", err.Error())
		return
	}
	inst.serviceCtx.CopyText(text)
}

func itemAsJson(item map[string]any) (string, error) {
	var text, err = json.MarshalIndent(item, "", "  ")
	return string(text), err
}

func itemAsDynamoDBJson(item map[string]any) (string, error) {
	var converted, err = itemDynamoDBJson(item)
	if err != nil {
		return "", err
	}
	var text, _ = json.MarshalIndent(converted, "", "  ")
	return string(text), nil
}

// keyAsDynamoDBJson is the key of the item on one line, such as
// {"id":{"S":"u1"}}
func (inst *DynamoDBGenericTable) keyAsDynamoDBJson(item map[string]any) (string, error) {
	var names = inst.keyNames()
	if len(names) == 0 {
		return "", fmt.Errorf("The key of the table is unknown")
	}

	var key = map[string]any{}
	for _, name := range names {
		var value, found = item[name]
		if !found {
			return "", fmt.Errorf("The key attribute %q isn't in the selected item", name)
		}
		key[name] = value
	}

	var converted, err = itemDynamoDBJson(key)
	if err != nil {
		return "", err
	}
	var text, _ = json.Marshal(converted)
	return string(text), nil
}
