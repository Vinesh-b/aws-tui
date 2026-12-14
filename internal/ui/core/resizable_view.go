package core

import (
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// ResizableView splits its space between two views, whose sizes the resize
// keys change and whose places the swap key exchanges. The focus keys along the
// split move between the two views, so a page puts the split itself in its
// navigation, rather than its views, and the keys follow the views when they
// are swapped.
type ResizableView struct {
	*tview.Flex
	view1           View
	view1Defaultlen int
	view2           View
	view2Defaultlen int
	direction       int
	// focusedView is the pane focused last, which is focused again when the
	// view is entered from a side that doesn't pick one, or focused itself
	focusedView View
	appCtx      *AppContext
}

func NewResizableView(
	view1 View, view1Len int, view2 View, view2Len int, direction int, appCtx *AppContext,
) *ResizableView {
	var view = &ResizableView{
		Flex:            tview.NewFlex(),
		view1:           view1,
		view1Defaultlen: view1Len,
		view2:           view2,
		view2Defaultlen: view2Len,
		direction:       direction,
		focusedView:     view1,
		appCtx:          appCtx,
	}
	view.SetDirection(direction).
		AddItem(view1, 0, view1Len, true).
		AddItem(view2, 0, view2Len, true)

	view.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		event = view.paneResizeHightHandler(event)
		return event
	})

	return view
}

func (inst *ResizableView) paneResizeHightHandler(event *tcell.EventKey) *tcell.EventKey {
	var _, _, view1wSize, view1hSize = inst.view1.GetRect()
	var _, _, view2wSize, view2hSize = inst.view2.GetRect()
	var view1Size, view2Size int
	var movePositiveKey, moveNegativeKey rune

	if inst.direction == tview.FlexRow {
		view1Size = view1hSize
		view2Size = view2hSize
		movePositiveKey = APP_KEY_BINDINGS.MoveDownRune
		moveNegativeKey = APP_KEY_BINDINGS.MoveUpRune
	} else {
		view1Size = view1wSize
		view2Size = view2wSize
		movePositiveKey = APP_KEY_BINDINGS.MoveRightRune
		moveNegativeKey = APP_KEY_BINDINGS.MoveLeftRune
	}

	switch event.Modifiers() {
	case APP_KEY_BINDINGS.ViewResizeModKey:
		switch event.Rune() {
		case movePositiveKey:
			if view2Size > 0 {
				inst.ResizeItem(inst.view1, 0, view1Size+1)
				inst.ResizeItem(inst.view2, 0, view2Size-1)
			}
			return nil
		case moveNegativeKey:
			if view1Size > 0 {
				inst.ResizeItem(inst.view1, 0, view1Size-1)
				inst.ResizeItem(inst.view2, 0, view2Size+1)
			}
			return nil
		case APP_KEY_BINDINGS.ViewResizeReset:
			inst.ResizeItem(inst.view1, 0, inst.view1Defaultlen)
			inst.ResizeItem(inst.view2, 0, inst.view2Defaultlen)
			// Propagate reset command to all views
			return event
		}
	}

	return event
}

// splitPane is any view that is or embeds a ResizableView, such as a tab of a
// split, which the swap key is left to when it is inside the focused pane
type splitPane interface {
	isResizableView()
}

func (inst *ResizableView) isResizableView() {}

// InputHandler swaps the panes with the swap key, unless the focus is in a
// split inside one of the panes, which swaps instead. The keys that switch tabs
// go to the tabs of either pane, unless text is typed. Every other key goes to
// the panes, after the resize keys.
func (inst *ResizableView) InputHandler() func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
	var handler = inst.Flex.InputHandler()
	return func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
		inst.syncFocusedPane()
		if !isTextEntry(inst.appCtx.App.GetFocus()) && inst.HandleTabKey(event) {
			return
		}
		if !isSwapKey(event) {
			handler(event, setFocus)
			return
		}
		if inst.focusedPane() == nil {
			return
		}
		if containsFocusedSplit(inst.focusedView) {
			handler(event, setFocus)
			return
		}
		inst.swapPanes()
	}
}

// HandleTabKey switches the tabs of the focused pane, or else those of the
// other one, so the tabs beside a list are switched while the list keeps the
// focus
func (inst *ResizableView) HandleTabKey(event *tcell.EventKey) bool {
	var first, second = inst.view1, inst.view2
	if inst.view2.HasFocus() {
		first, second = second, first
	}
	for _, pane := range []View{first, second} {
		if tabs, ok := pane.(TabKeyHandler); ok && tabs.HandleTabKey(event) {
			return true
		}
	}
	return false
}

func isSwapKey(event *tcell.EventKey) bool {
	return event.Key() == tcell.KeyRune &&
		event.Modifiers() == APP_KEY_BINDINGS.ViewResizeModKey &&
		event.Rune() == APP_KEY_BINDINGS.ViewSwap
}

// containsFocusedSplit reports whether a split has the focus in view, or in
// the flexes and pages it is made of
func containsFocusedSplit(view tview.Primitive) bool {
	if view == nil || !view.HasFocus() {
		return false
	}
	if _, ok := view.(splitPane); ok {
		return true
	}

	switch container := view.(type) {
	case interface {
		GetItemCount() int
		GetItem(index int) tview.Primitive
	}:
		for idx := range container.GetItemCount() {
			if containsFocusedSplit(container.GetItem(idx)) {
				return true
			}
		}
	case interface {
		GetPageNames(visibleOnly bool) []string
		GetPage(name string) tview.Primitive
	}:
		for _, name := range container.GetPageNames(true) {
			if containsFocusedSplit(container.GetPage(name)) {
				return true
			}
		}
	}
	return false
}

// swapPanes exchanges the places of the panes, which keep their sizes, and
// the focus stays on the pane it is on
func (inst *ResizableView) swapPanes() {
	var size1, size2 = inst.paneSize(inst.view1), inst.paneSize(inst.view2)
	if size1 <= 0 || size2 <= 0 {
		size1, size2 = inst.view1Defaultlen, inst.view2Defaultlen
	}

	inst.view1, inst.view2 = inst.view2, inst.view1
	inst.view1Defaultlen, inst.view2Defaultlen = inst.view2Defaultlen, inst.view1Defaultlen
	inst.Clear().
		AddItem(inst.view1, 0, size2, true).
		AddItem(inst.view2, 0, size1, true)
}

func (inst *ResizableView) paneSize(pane View) int {
	var _, _, width, height = pane.GetRect()
	if inst.direction == tview.FlexRow {
		return height
	}
	return width
}

// focusedPane is the pane that has the focus, if one has
func (inst *ResizableView) focusedPane() View {
	switch {
	case inst.view1.HasFocus():
		return inst.view1
	case inst.view2.HasFocus():
		return inst.view2
	}
	return nil
}

// syncFocusedPane remembers the pane with the focus, which can have been
// given to it by the mouse rather than the focus keys
func (inst *ResizableView) syncFocusedPane() {
	if pane := inst.focusedPane(); pane != nil {
		inst.focusedView = pane
	}
}

// SetFocusedPane makes pane, one of the two, the one focused when the split is
// shown first, which is otherwise the first pane
func (inst *ResizableView) SetFocusedPane(pane View) *ResizableView {
	if pane == inst.view1 || pane == inst.view2 {
		inst.focusedView = pane
	}
	return inst
}

// Focus focuses the view focused last in the pane focused last
func (inst *ResizableView) Focus(delegate func(p tview.Primitive)) {
	delegate(inst.GetLastFocusedView())
}

// GetLastFocusedView is the view focused last in the pane focused last
func (inst *ResizableView) GetLastFocusedView() tview.Primitive {
	inst.syncFocusedPane()
	if page, ok := inst.focusedView.(ServicePage); ok {
		return page.GetLastFocusedView()
	}
	return inst.focusedView
}

// paneKeys are the focus keys that move to the first and the second pane,
// which are those along the direction of the split
func (inst *ResizableView) paneKeys() (tcell.Key, tcell.Key) {
	if inst.direction == tview.FlexRow {
		return APP_KEY_BINDINGS.ViewFocusUp, APP_KEY_BINDINGS.ViewFocusDown
	}
	return APP_KEY_BINDINGS.ViewFocusLeft, APP_KEY_BINDINGS.ViewFocusRight
}

func (inst *ResizableView) focusPane(pane View, key tcell.Key) {
	inst.focusedView = pane
	if nested, ok := pane.(NestedNavigation); ok {
		nested.FocusFrom(key)
		return
	}
	inst.appCtx.App.SetFocus(pane)
}

// NavigateWithin moves focus within the focused pane, or to the other pane
// with the focus keys along the split. It is false at the edge of the split
// and for the other keys, so the parent navigation moves focus instead.
func (inst *ResizableView) NavigateWithin(key tcell.Key) bool {
	var focused, other = inst.view1, inst.view2
	if inst.view2.HasFocus() {
		focused, other = inst.view2, inst.view1
	}
	inst.focusedView = focused

	if nested, ok := focused.(NestedNavigation); ok && nested.NavigateWithin(key) {
		return true
	}

	var toFirst, toSecond = inst.paneKeys()
	if (focused == inst.view1 && key == toSecond) || (focused == inst.view2 && key == toFirst) {
		inst.focusPane(other, key)
		return true
	}
	return false
}

// FocusFrom focuses the pane nearest the side being entered from, or the pane
// focused last when entered across the split or without a key.
func (inst *ResizableView) FocusFrom(key tcell.Key) {
	var toFirst, toSecond = inst.paneKeys()
	switch key {
	case toSecond:
		inst.focusPane(inst.view1, key)
	case toFirst:
		inst.focusPane(inst.view2, key)
	default:
		inst.focusPane(inst.focusedView, key)
	}
}
