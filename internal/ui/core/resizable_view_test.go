package core

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func drawResizableView(t *testing.T, view *ResizableView) {
	t.Helper()
	var screen = newTestScreen(t, 40, 10)
	view.SetRect(0, 0, 40, 10)
	view.Draw(screen)
}

func widthOf(view View) int {
	var _, _, width, _ = view.GetRect()
	return width
}

func TestResizableView__ResetRestoresUnevenDefaultSplit(t *testing.T) {
	var left, right = tview.NewBox(), tview.NewBox()
	var view = NewResizableView(left, 1, right, 3, tview.FlexColumn, newTestAppContext())
	drawResizableView(t, view)

	var handler = view.InputHandler()
	var resizeKey = func(r rune) *tcell.EventKey {
		return tcell.NewEventKey(tcell.KeyRune, r, APP_KEY_BINDINGS.ViewResizeModKey)
	}

	handler(resizeKey(APP_KEY_BINDINGS.MoveRightRune), func(tview.Primitive) {})
	drawResizableView(t, view)
	if got := widthOf(left); got == 10 {
		t.Fatalf("left width = %d, expected resize to change it", got)
	}

	handler(resizeKey(APP_KEY_BINDINGS.ViewResizeReset), func(tview.Primitive) {})
	drawResizableView(t, view)

	if gotLeft, gotRight := widthOf(left), widthOf(right); gotLeft != 10 || gotRight != 30 {
		t.Errorf("widths after reset = %d/%d, want 10/30", gotLeft, gotRight)
	}
}

type splitTabFixture struct {
	app   *tview.Application
	page  *ServicePageView
	left  *tview.Box
	right *tview.Box
	top   *tview.Box
	below *tview.Box
	table *tview.Box
}

// Layout:
//
//	row 0: [ tabView: "Split" tab {left | right}, "Rows" tab {top / below} ]
//	row 1: [ table ]
func newSplitTabFixture() *splitTabFixture {
	var appCtx = newTestAppContext()
	var f = &splitTabFixture{
		app:   appCtx.App,
		left:  tview.NewBox(),
		right: tview.NewBox(),
		top:   tview.NewBox(),
		below: tview.NewBox(),
		table: tview.NewBox(),
	}

	var tabView = NewTabViewHorizontal(appCtx).
		AddAndSwitchToTab("Split", NewResizableView(f.left, 1, f.right, 1, tview.FlexColumn, appCtx), 0, 1, true).
		AddTab("Rows", NewResizableView(f.top, 1, f.below, 1, tview.FlexRow, appCtx), 0, 1, true)

	f.page = NewServicePageView(appCtx)
	f.page.MainPage.
		AddItem(tabView, 0, 1, true).
		AddItem(f.table, 0, 1, false)
	f.page.InitViewNavigation([][]View{{tabView}, {f.table}})

	return f
}

func (f *splitTabFixture) press(key tcell.Key) {
	var event = tcell.NewEventKey(key, 0, tcell.ModNone)
	f.page.InputHandler()(event, func(p tview.Primitive) { f.app.SetFocus(p) })
}

func (f *splitTabFixture) assertFocus(t *testing.T, expected tview.Primitive, name string) {
	t.Helper()
	if f.app.GetFocus() != expected {
		t.Fatalf("expected focus on %s", name)
	}
}

func TestResizableView__FocusKeysMoveBetweenThePanesOfATab(t *testing.T) {
	var f = newSplitTabFixture()
	f.app.SetFocus(f.left)

	f.press(APP_KEY_BINDINGS.ViewFocusRight)
	f.assertFocus(t, f.right, "the right pane")

	f.press(APP_KEY_BINDINGS.ViewFocusLeft)
	f.assertFocus(t, f.left, "the left pane")
}

func TestResizableView__KeysAcrossTheSplitLeaveTheTab(t *testing.T) {
	var f = newSplitTabFixture()
	f.app.SetFocus(f.right)

	f.press(APP_KEY_BINDINGS.ViewFocusDown)
	f.assertFocus(t, f.table, "the table below the tabs")

	// Coming back focuses the pane that was focused last
	f.press(APP_KEY_BINDINGS.ViewFocusUp)
	f.assertFocus(t, f.right, "the right pane")
}

func TestResizableView__AtTheEdgeTheParentMovesFocus(t *testing.T) {
	var f = newSplitTabFixture()
	f.app.SetFocus(f.right)

	// The page has one column, so it wraps back into the tab from the left
	f.press(APP_KEY_BINDINGS.ViewFocusRight)
	f.assertFocus(t, f.left, "the left pane")
}

func TestResizableView__RowSplitMovesUpAndDownWithin(t *testing.T) {
	var f = newSplitTabFixture()
	var tabView = f.page.GetViewNavigation()[0][0].(*TabViewHorizontal)
	tabView.SwitchToTab("Rows")
	f.app.SetFocus(f.top)

	f.press(APP_KEY_BINDINGS.ViewFocusDown)
	f.assertFocus(t, f.below, "the lower pane")

	f.press(APP_KEY_BINDINGS.ViewFocusDown)
	f.assertFocus(t, f.table, "the table below the tabs")

	// Entering from below focuses the lower pane
	f.press(APP_KEY_BINDINGS.ViewFocusUp)
	f.assertFocus(t, f.below, "the lower pane")
}

func swapKey() *tcell.EventKey {
	return tcell.NewEventKey(tcell.KeyRune, APP_KEY_BINDINGS.ViewSwap, APP_KEY_BINDINGS.ViewResizeModKey)
}

func topOf(view tview.Primitive) int {
	var _, y, _, _ = view.GetRect()
	return y
}

func leftOf(view tview.Primitive) int {
	var x, _, _, _ = view.GetRect()
	return x
}

func heightOf(view tview.Primitive) int {
	var _, _, _, height = view.GetRect()
	return height
}

type swapPageFixture struct {
	app   *tview.Application
	page  *ServicePageView
	split *ResizableView
	top   *tview.Box
	below *tview.Box
	table *tview.Box
}

// Layout: a page whose navigation is the split of top over below, with below
// focused first, as the pages of the services are, over a table
//
//	row 0: [ split: top / below ]
//	row 1: [ table ]
func newSwapPageFixture() *swapPageFixture {
	var appCtx = newTestAppContext()
	var f = &swapPageFixture{app: appCtx.App, top: tview.NewBox(), below: tview.NewBox(), table: tview.NewBox()}
	f.split = NewResizableView(f.top, 1, f.below, 3, tview.FlexRow, appCtx).SetFocusedPane(f.below)
	f.page = NewServicePageView(appCtx)
	f.page.MainPage.
		AddItem(f.split, 0, 3, true).
		AddItem(f.table, 0, 1, false)
	f.page.InitViewNavigation([][]View{{f.split}, {f.table}})
	return f
}

func (f *swapPageFixture) handle(t *testing.T, event *tcell.EventKey) {
	t.Helper()
	f.page.InputHandler()(event, func(p tview.Primitive) { f.app.SetFocus(p) })
	var screen = newTestScreen(t, 40, 20)
	f.page.SetRect(0, 0, 40, 20)
	f.page.Draw(screen)
}

func (f *swapPageFixture) press(t *testing.T, key tcell.Key) {
	t.Helper()
	f.handle(t, tcell.NewEventKey(key, 0, tcell.ModNone))
}

func TestResizableView__SwapExchangesThePlacesOfThePanesAndKeepsTheirSizes(t *testing.T) {
	var f = newSwapPageFixture()
	f.app.SetFocus(f.below)
	f.press(t, tcell.KeyF20)
	var topHeight, belowHeight = heightOf(f.top), heightOf(f.below)

	f.handle(t, swapKey())

	if topOf(f.below) != 0 || topOf(f.top) <= topOf(f.below) {
		t.Fatalf("tops after swap = top %d, below %d, want below first", topOf(f.top), topOf(f.below))
	}
	if heightOf(f.top) != topHeight || heightOf(f.below) != belowHeight {
		t.Errorf("heights after swap = %d/%d, want %d/%d",
			heightOf(f.top), heightOf(f.below), topHeight, belowHeight)
	}
	if f.app.GetFocus() != f.below {
		t.Errorf("focus moved off the swapped pane")
	}

	f.handle(t, swapKey())
	if topOf(f.top) != 0 {
		t.Errorf("a second swap did not put the panes back")
	}
}

func TestResizableView__FocusKeysFollowTheSwappedPanes(t *testing.T) {
	var f = newSwapPageFixture()
	f.app.SetFocus(f.top)
	f.handle(t, swapKey())

	// top is now the lower pane, so down leaves the split for the table
	f.press(t, APP_KEY_BINDINGS.ViewFocusDown)
	if f.app.GetFocus() != f.table {
		t.Fatalf("expected focus on the table below the split after the swap")
	}
	// and coming back up enters the split at its lower pane, top
	f.press(t, APP_KEY_BINDINGS.ViewFocusUp)
	if f.app.GetFocus() != f.top {
		t.Fatalf("expected focus on the lower pane after the swap")
	}
	f.press(t, APP_KEY_BINDINGS.ViewFocusUp)
	if f.app.GetFocus() != f.below {
		t.Fatalf("expected focus on the upper pane after the swap")
	}
}

func TestResizableView__PageFocusesThePaneFocusedLast(t *testing.T) {
	var f = newSwapPageFixture()
	f.page.SetFocusedRow(0)
	if got := f.page.GetLastFocusedView(); got != f.below {
		t.Fatalf("pane focused first is not the one set")
	}
	f.app.SetFocus(f.split)
	if f.app.GetFocus() != f.below {
		t.Fatalf("focusing the split did not focus the pane set")
	}

	// The mouse focuses a pane without the focus keys
	f.app.SetFocus(f.top)
	f.press(t, tcell.KeyF20)
	f.app.SetFocus(tview.NewBox())
	if got := f.page.GetLastFocusedView(); got != f.top {
		t.Fatalf("pane focused last is not the one focused")
	}

}

func TestResizableView__SwapInASplitInsideAPaneSwapsOnlyTheInnerSplit(t *testing.T) {
	var appCtx = newTestAppContext()
	var left, right, table = tview.NewBox(), tview.NewBox(), tview.NewBox()
	var inner = NewResizableView(left, 1, right, 1, tview.FlexColumn, appCtx)
	var tabView = NewTabViewHorizontal(appCtx).AddAndSwitchToTab("Split", inner, 0, 1, true)
	var outer = NewResizableView(tabView, 1, table, 1, tview.FlexRow, appCtx)
	var page = NewServicePageView(appCtx)
	page.MainPage.AddItem(outer, 0, 1, true)
	page.InitViewNavigation([][]View{{outer}})

	appCtx.App.SetFocus(left)
	page.InputHandler()(swapKey(), func(p tview.Primitive) { appCtx.App.SetFocus(p) })
	var screen = newTestScreen(t, 40, 20)
	page.SetRect(0, 0, 40, 20)
	page.Draw(screen)

	if leftOf(right) >= leftOf(left) {
		t.Errorf("inner panes were not swapped: left at %d, right at %d", leftOf(left), leftOf(right))
	}
	if topOf(tabView) >= topOf(table) {
		t.Errorf("outer panes were swapped: tabs at %d, table at %d", topOf(tabView), topOf(table))
	}
}
