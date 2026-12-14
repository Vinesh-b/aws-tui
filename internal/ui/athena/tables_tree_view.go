package athena

import (
	"context"
	"fmt"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/core"
	"aws-tui/internal/utils"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/athena/types"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

const (
	loadingColumnsMessage = "Loading…"
	noColumnsMessage      = "No columns"
	columnsFailedMessage  = "Could not be loaded"
)

const (
	collapsedMarker = "▸ "
	expandedMarker  = "▾ "
)

// tableNodeRef is the reference of a node that shows a table
type tableNodeRef struct {
	name string
}

// columnNodeRef is the reference of a node that shows a column of a table
type columnNodeRef struct {
	name string
	// text is the name with the type
	text  string
	table *tview.TreeNode
}

// TablesTreeView lists the tables and views of the database that is picked,
// each with its columns below it. The tables are collapsed at first, and the
// columns of one are loaded once it is expanded.
type TablesTreeView struct {
	*core.SearchableView
	HelpView             *core.FloatingHelpView
	ErrorMessageCallback func(text string, a ...any)

	tree *tview.TreeView
	// fullRow shows the selected row in full below the tree when it is cut
	// off, as the tree can't be scrolled sideways
	fullRow *tview.TextView
	content *tview.Flex
	columns *tableColumns
	// tables are the nodes of all the tables, of which those that match the
	// filter are in the tree
	tables   []*tview.TreeNode
	filter   string
	database string
	// loadId is the load under way, which tells the tables of a database
	// picked earlier from those of the one picked
	loadId       int
	resetFunc    func()
	selectedFunc func(name string)
	columnFunc   func(name string)
	// loadedFunc is called with the names of the tables when they change
	loadedFunc func(catalog string, database string, names []string)
	serviceCtx *core.ServiceContext[awsapi.AthenaApi]
}

func NewTablesTreeView(
	columns *tableColumns, serviceCtx *core.ServiceContext[awsapi.AthenaApi],
) *TablesTreeView {
	var tree = tview.NewTreeView()
	var fullRow = tview.NewTextView().SetWordWrap(false).
		SetTextColor(serviceCtx.Theme.SecondaryTextColour)
	var content = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(tree, 0, 1, true).
		AddItem(fullRow, 0, 0, false)
	var view = &TablesTreeView{
		SearchableView:       core.NewSearchableView(content, serviceCtx.AppContext),
		HelpView:             core.NewFloatingHelpView(serviceCtx.AppContext),
		ErrorMessageCallback: func(text string, a ...any) {},
		tree:                 tree,
		fullRow:              fullRow,
		content:              content,
		columns:              columns,
		resetFunc:            func() {},
		selectedFunc:         func(name string) {},
		columnFunc:           func(name string) {},
		loadedFunc:           func(catalog string, database string, names []string) {},
		serviceCtx:           serviceCtx,
	}

	view.SetBorder(true).SetTitleAlign(tview.AlignLeft)
	view.SetSearchChangedFunc(view.setFilter)

	tree.SetGraphics(true).SetTopLevel(1)
	tree.SetInputCapture(view.handleKey)
	// The keys that select are handled before, so this is for the mouse
	tree.SetSelectedFunc(func(node *tview.TreeNode) {
		if _, isTable := node.GetReference().(*tableNodeRef); isTable {
			view.toggle(node)
		}
	})

	view.HelpView.View.
		AddKey(core.APP_KEY_BINDINGS.Escape, "Hide current floating view").
		AddRune(core.APP_KEY_BINDINGS.Help, "Help for selected view").
		AddRune(core.APP_KEY_BINDINGS.Reset, "Load the tables again").
		AddItem("Enter", "Add the table or column to the query", nil).
		AddItem("Space", "Show or hide the columns of the table", nil).
		AddRune(core.APP_KEY_BINDINGS.TextCopy, "Copy the name to clipboard").
		AddRune('j', "Move down one row").
		AddRune('k', "Move up one row").
		AddRune(core.APP_KEY_BINDINGS.MovePageTopRune, "Go to first item").
		AddRune(core.APP_KEY_BINDINGS.MovePageBottomRune, "Go to last item").
		AddRune(core.APP_KEY_BINDINGS.Find, "Filter the tables")
	view.AddRuneToggleOverlay("HELP", view.HelpView, core.APP_KEY_BINDINGS.Help, true)

	view.showTables(nil)

	return view
}

// SetResetFunc sets what loads the tables again
func (inst *TablesTreeView) SetResetFunc(handler func()) {
	inst.resetFunc = handler
}

// SetLoadedFunc sets what is called with the tables once they are loaded, and
// without any when those of another database are about to be
func (inst *TablesTreeView) SetLoadedFunc(handler func(catalog string, database string, names []string)) {
	inst.loadedFunc = handler
}

// SetTableSelectedFunc sets what is called with the name of the table that is
// opened
func (inst *TablesTreeView) SetTableSelectedFunc(handler func(name string)) {
	inst.selectedFunc = handler
}

// SetColumnSelectedFunc sets what is called with the name of the column that is
// opened
func (inst *TablesTreeView) SetColumnSelectedFunc(handler func(name string)) {
	inst.columnFunc = handler
}

// minTreeRows are the rows kept for the tree, however long the selected row is
const minTreeRows = 3

// columnIndent is the width of the line drawn before a column
const columnIndent = 3

// Draw makes room to show the selected row in full if it is cut off, while the
// tables have the focus
func (inst *TablesTreeView) Draw(screen tcell.Screen) {
	var _, _, width, height = inst.GetInnerRect()
	var text = ""
	if node := inst.tree.GetCurrentNode(); node != nil && inst.HasFocus() {
		var indent = 0
		switch ref := node.GetReference().(type) {
		case *tableNodeRef:
			text, indent = ref.name, tview.TaggedStringWidth(collapsedMarker)
		case *columnNodeRef:
			text, indent = ref.text, columnIndent
		}
		if tview.TaggedStringWidth(tview.Escape(text))+indent <= width {
			text = ""
		}
	}

	var rows = 0
	if text != "" && width > 0 {
		rows = (tview.TaggedStringWidth(tview.Escape(text)) + width - 1) / width
		rows = max(min(rows, height-minTreeRows), 0)
	}
	inst.fullRow.SetText(text)
	inst.content.ResizeItem(inst.fullRow, rows, 0)
	inst.SearchableView.Draw(screen)
}

func (inst *TablesTreeView) handleKey(event *tcell.EventKey) *tcell.EventKey {
	// There can be no tables to select, but they can still be loaded again
	if event.Rune() == core.APP_KEY_BINDINGS.Reset {
		inst.resetFunc()
		return nil
	}

	var node = inst.tree.GetCurrentNode()
	if node == nil {
		return event
	}
	var table, isTable = node.GetReference().(*tableNodeRef)
	var column, isColumn = node.GetReference().(*columnNodeRef)

	switch event.Key() {
	case tcell.KeyEnter:
		if isTable {
			inst.selectedFunc(table.name)
		} else if isColumn {
			inst.columnFunc(column.name)
		}
		return nil
	case tcell.KeyHome:
		inst.selectFirst()
		return nil
	case tcell.KeyEnd:
		inst.selectLast()
		return nil
	}

	switch event.Rune() {
	case ' ':
		if isColumn {
			node = column.table
			inst.tree.SetCurrentNode(node)
		}
		inst.toggle(node)
		return nil
	case core.APP_KEY_BINDINGS.TextCopy:
		if isTable {
			inst.serviceCtx.CopyText(table.name)
		} else if isColumn {
			inst.serviceCtx.CopyText(column.name)
		}
		return nil
	// The tree only scrolls for these, and leaves the cursor where it is
	case core.APP_KEY_BINDINGS.MovePageTopRune:
		inst.selectFirst()
		return nil
	case core.APP_KEY_BINDINGS.MovePageBottomRune:
		inst.selectLast()
		return nil
	}
	return event
}

func (inst *TablesTreeView) selectFirst() {
	if tables := inst.tree.GetRoot().GetChildren(); len(tables) > 0 {
		inst.tree.SetCurrentNode(tables[0])
	}
}

// selectLast moves to the last row, which is a column if the last table is
// expanded
func (inst *TablesTreeView) selectLast() {
	var tables = inst.tree.GetRoot().GetChildren()
	if len(tables) == 0 {
		return
	}
	var last = tables[len(tables)-1]
	if columns := last.GetChildren(); last.IsExpanded() && len(columns) > 0 {
		// A message in place of the columns can't be selected
		if _, isColumn := columns[len(columns)-1].GetReference().(*columnNodeRef); isColumn {
			last = columns[len(columns)-1]
		}
	}
	inst.tree.SetCurrentNode(last)
}

// setExpanded shows or hides what is below the table, and which of them it is
func setExpanded(node *tview.TreeNode, expanded bool) {
	var marker = collapsedMarker
	if expanded {
		marker = expandedMarker
	}
	var table, _ = node.GetReference().(*tableNodeRef)
	node.SetExpanded(expanded).SetText(marker + tview.Escape(table.name))
}

// toggle shows or hides the columns of the table. Those that could not be
// loaded are asked for again when they are shown again.
func (inst *TablesTreeView) toggle(node *tview.TreeNode) {
	var table, isTable = node.GetReference().(*tableNodeRef)
	if !isTable {
		return
	}
	if node.IsExpanded() {
		setExpanded(node, false)
		return
	}

	setExpanded(node, true)
	showMessageBelow(node, loadingColumnsMessage)
	inst.columns.Load(table.name, func(schema *tableSchema) {
		if schema.err != nil {
			showMessageBelow(node, columnsFailedMessage)
			inst.ErrorMessageCallback("%s", core.ErrorText(schema.err))
			return
		}
		showColumns(node, schema)
	})
}

func showMessageBelow(node *tview.TreeNode, message string) {
	node.ClearChildren().AddChild(tview.NewTreeNode(message).
		SetSelectable(false).
		SetColor(tcell.ColorGrey))
}

// showColumns puts the columns below the table with their types, and those it
// is partitioned by last
func showColumns(node *tview.TreeNode, schema *tableSchema) {
	if len(schema.columns)+len(schema.partitions) == 0 {
		showMessageBelow(node, noColumnsMessage)
		return
	}

	node.ClearChildren()
	var add = func(column types.Column, suffix string) {
		var name = aws.ToString(column.Name)
		var text = name
		if columnType := aws.ToString(column.Type); columnType != "" {
			text += "  " + columnType
		}
		text += suffix
		node.AddChild(tview.NewTreeNode(tview.Escape(text)).
			SetReference(&columnNodeRef{name: name, text: text, table: node}))
	}
	for _, column := range schema.columns {
		add(column, "")
	}
	for _, column := range schema.partitions {
		add(column, " (partition)")
	}
}

func (inst *TablesTreeView) showTables(names []string) {
	inst.tables = nil
	for _, name := range names {
		var node = tview.NewTreeNode("").SetReference(&tableNodeRef{name: name})
		setExpanded(node, false)
		inst.tables = append(inst.tables, node)
	}
	inst.arrange()
}

// setFilter shows only the tables whose name matches the text, best first
func (inst *TablesTreeView) setFilter(text string) {
	if text == inst.filter {
		return
	}
	inst.filter = text
	inst.arrange()
}

// arrange puts the tables that match the filter in the tree, with the cursor on
// the first
func (inst *TablesTreeView) arrange() {
	var shown = utils.FuzzySearch(inst.filter, inst.tables, func(node *tview.TreeNode) string {
		var table, _ = node.GetReference().(*tableNodeRef)
		return table.name
	})
	// Adding to the root must not write to the nodes that are kept
	var root = tview.NewTreeNode("").SetSelectable(false)
	for _, node := range shown {
		root.AddChild(node)
	}
	inst.tree.SetRoot(root).SetCurrentNode(nil)
	inst.selectFirst()
	inst.refreshTitle()
}

func (inst *TablesTreeView) refreshTitle() {
	var title = fmt.Sprintf("Tables ❬%d❭", len(inst.tree.GetRoot().GetChildren()))
	if inst.database != "" {
		title += fmt.Sprintf(" ❬%s❭", inst.database)
	}
	if inst.filter != "" {
		title += fmt.Sprintf(" ❬filter: %s of %d❭", inst.filter, len(inst.tables))
	}
	inst.SetTitle(title)
}

// LoadTables lists the tables of the database, which has none without a
// database
func (inst *TablesTreeView) LoadTables(catalog string, database string) {
	inst.loadId++
	inst.SetSearchText("")
	inst.database = database
	inst.showTables(nil)
	inst.loadedFunc(catalog, database, nil)
	if catalog == "" || database == "" {
		return
	}

	var loadId = inst.loadId
	var names []string
	var dataLoader = core.NewUiDataLoader(inst.serviceCtx.AppContext, int(sourcesLoadTimeout.Seconds()))

	dataLoader.AsyncLoadData(func(ctx context.Context) {
		var tables, err = inst.serviceCtx.Api.ListTables(ctx, catalog, database)
		if err != nil {
			inst.ErrorMessageCallback("%s", core.ErrorText(err))
		}
		for _, table := range tables {
			names = append(names, aws.ToString(table.Name))
		}
	})

	dataLoader.AsyncUpdateView(inst.Box, func() {
		if loadId != inst.loadId {
			// The title put back is that of the earlier database
			inst.refreshTitle()
			return
		}
		inst.showTables(names)
		inst.loadedFunc(catalog, database, names)
	})
}
