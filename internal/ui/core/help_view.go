package core

import (
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type HelpView struct {
	*tview.Flex
	table *tview.Table
}

func NewHelpView(appCtx *AppContext) *HelpView {
	var table = tview.NewTable()
	table.
		SetSelectable(true, false).
		SetSelectedStyle(
			tcell.Style{}.Background(appCtx.Theme.MoreContrastBackgroundColor),
		)

	SetTableHeading(table, appCtx.Theme, "Shortcut", 0)
	SetTableHeading(table, appCtx.Theme, "Description", 1)
	table.GetCell(0, 1).SetExpansion(1)

	table.SetSelectedFunc(func(row, column int) {
		if handlerPtr := GetPrivateData[*func()](table.GetCell(row, 0)); handlerPtr != nil {
			(*handlerPtr)()
		}
	})

	var flex = tview.NewFlex().
		SetDirection(tview.FlexRow).
		AddItem(table, 0, 1, true)

	return &HelpView{
		Flex:  flex,
		table: table,
	}
}

func (inst *HelpView) AddItem(shortcut string, descirption string, handler func()) *HelpView {
	var rows = inst.table.GetRowCount()
	if handler == nil {
		handler = func() {}
	}
	inst.table.SetCell(rows, 0, NewTableCell(shortcut, &handler))
	inst.table.SetCell(rows, 1, NewTableCell[*func()](descirption, nil))

	return inst
}

// textSize is the width and height that show every row in full
func (inst *HelpView) textSize() (int, int) {
	const columnGap = 1
	var width = columnGap
	for col := range inst.table.GetColumnCount() {
		var widest = 0
		for row := range inst.table.GetRowCount() {
			widest = max(widest, tview.TaggedStringWidth(inst.table.GetCell(row, col).Text))
		}
		width += widest
	}
	return width, inst.table.GetRowCount()
}

// AddRune lists a rune binding, formatted from the binding itself so the help
// follows any change to APP_KEY_BINDINGS.
func (inst *HelpView) AddRune(key rune, description string) *HelpView {
	return inst.AddItem(FormatRune(key), description, nil)
}

// AddKey lists a special key binding, such as Esc or Ctrl+X.
func (inst *HelpView) AddKey(key tcell.Key, description string) *HelpView {
	return inst.AddItem(FormatKey(key), description, nil)
}

type FloatingHelpView struct {
	*tview.Flex
	View *HelpView
}

func NewFloatingHelpView(appCtx *AppContext) *FloatingHelpView {
	var helpView = NewHelpView(appCtx)
	var window = tview.NewFlex().AddItem(helpView, 0, 1, true)
	window.SetBorder(true).SetTitle("Available actions")

	return &FloatingHelpView{Flex: window, View: helpView}
}

// Draw makes the view as large as its text, in the middle of the pane it was
// given. A pane can be too small for that, so it reaches over those around it
// while it has the focus, as the view with the focus is drawn last. Without
// the focus they would be drawn over it, so it stays in its pane.
func (inst *FloatingHelpView) Draw(screen tcell.Screen) {
	var paneX, paneY, paneWidth, paneHeight = inst.GetRect()
	var x, y, maxWidth, maxHeight = paneX, paneY, paneWidth, paneHeight
	if inst.HasFocus() {
		x, y = 0, 0
		maxWidth, maxHeight = screen.Size()
	}

	const borders = 2
	var width, height = inst.View.textSize()
	width, height = min(width+borders, maxWidth), min(height+borders, maxHeight)
	var left = paneX + (paneWidth-width)/2
	var top = paneY + (paneHeight-height)/2
	inst.SetRect(
		max(min(left, x+maxWidth-width), x), max(min(top, y+maxHeight-height), y), width, height,
	)
	inst.Flex.Draw(screen)
}

func (inst *FloatingHelpView) GetLastFocusedView() tview.Primitive {
	return inst
}
