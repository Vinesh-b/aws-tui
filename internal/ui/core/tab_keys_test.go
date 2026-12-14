package core

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// tabKeysFixture is a page of one split, as the pages of the services are
type tabKeysFixture struct {
	appCtx *AppContext
	page   *ServicePageView
}

func newTabKeysFixture(appCtx *AppContext, split *ResizableView) *tabKeysFixture {
	var page = NewServicePageView(appCtx)
	page.MainPage.AddItem(split, 0, 1, true)
	page.InitViewNavigation([][]View{{split}})
	return &tabKeysFixture{appCtx: appCtx, page: page}
}

func (f *tabKeysFixture) press(event *tcell.EventKey) {
	f.page.InputHandler()(event, func(p tview.Primitive) { f.appCtx.App.SetFocus(p) })
}

var (
	nextTabKey     = tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone)
	previousTabKey = tcell.NewEventKey(tcell.KeyBacktab, 0, tcell.ModNone)
)

func numberKey(number rune) *tcell.EventKey {
	return tcell.NewEventKey(tcell.KeyRune, number, tcell.ModNone)
}

func newNamedTabs(appCtx *AppContext, names ...string) *TabViewHorizontal {
	var tabs = NewTabViewHorizontal(appCtx)
	for _, name := range names {
		tabs.AddTab(name, tview.NewTable(), 0, 1, true)
	}
	return tabs.SwitchToTab(names[0])
}

func assertTab(t *testing.T, tabs *TabViewHorizontal, want string, when string) {
	t.Helper()
	if got, _ := tabs.GetCurrentTab(); got != want {
		t.Errorf("%s the tab = %q, want %q", when, got, want)
	}
}

// newListOfRows is a list with a row selected in the middle of it
func newListOfRows() *tview.Table {
	var list = tview.NewTable().SetSelectable(true, false)
	for row := range 5 {
		list.SetCellSimple(row, 0, "row")
	}
	return list.Select(3, 0)
}

func TestTabKeys__SwitchTheTabsFromTheListWhichStaysAsItIs(t *testing.T) {
	var appCtx = newTestAppContext()
	var tabs = newNamedTabs(appCtx, "Details", "Subnets", "Endpoints")
	var list = newListOfRows()
	var f = newTabKeysFixture(appCtx, NewResizableView(tabs, 1, list, 1, tview.FlexRow, appCtx))
	appCtx.App.SetFocus(list)

	var steps = []struct {
		name  string
		event *tcell.EventKey
		want  string
	}{
		{"after Tab", nextTabKey, "Subnets"},
		{"after Shift+Tab", previousTabKey, "Details"},
		{"after Shift+Tab on the first", previousTabKey, "Endpoints"},
		{"after 2", numberKey('2'), "Subnets"},
		{"after a number past the last", numberKey('9'), "Subnets"},
	}
	for _, step := range steps {
		f.press(step.event)

		assertTab(t, tabs, step.want, step.name)
		if appCtx.App.GetFocus() != list {
			t.Errorf("%s the list lost the focus", step.name)
		}
		if row, _ := list.GetSelection(); row != 3 {
			t.Errorf("%s the selected row = %d, want 3", step.name, row)
		}
	}
}

func TestTabKeys__SwitchTheTabsOnceFromTheTabs(t *testing.T) {
	var appCtx = newTestAppContext()
	var tabs = newNamedTabs(appCtx, "Details", "Subnets", "Endpoints")
	var f = newTabKeysFixture(appCtx, NewResizableView(tabs, 1, newListOfRows(), 1, tview.FlexRow, appCtx))
	appCtx.App.SetFocus(tabs)

	f.press(nextTabKey)

	assertTab(t, tabs, "Subnets", "after Tab")
	if !tabs.HasFocus() {
		t.Error("the tabs lost the focus")
	}
}

func TestTabKeys__FollowTheSwappedPanes(t *testing.T) {
	var appCtx = newTestAppContext()
	var tabs = newNamedTabs(appCtx, "Details", "Subnets")
	var list = newListOfRows()
	var f = newTabKeysFixture(appCtx, NewResizableView(tabs, 1, list, 1, tview.FlexRow, appCtx))
	appCtx.App.SetFocus(list)
	f.press(swapKey())

	f.press(nextTabKey)

	assertTab(t, tabs, "Subnets", "after Tab")
}

func TestTabKeys__AreLeftToTextTypedInTheList(t *testing.T) {
	var theme = DefaultTheme()
	for name, event := range map[string]*tcell.EventKey{"number": numberKey('2'), "tab": nextTabKey} {
		t.Run(name, func(t *testing.T) {
			var appCtx = newTestAppContext()
			var tabs = newNamedTabs(appCtx, "Details", "Subnets")
			var search = NewInputField(&theme)
			var f = newTabKeysFixture(appCtx, NewResizableView(tabs, 1, search, 1, tview.FlexRow, appCtx))
			appCtx.App.SetFocus(search)

			f.press(event)

			assertTab(t, tabs, "Details", "after the key was typed")
			if name == "number" && search.GetText() != "2" {
				t.Errorf("text = %q, want the number typed", search.GetText())
			}
		})
	}
}

func TestTabKeys__SwitchTheTabsOfTheFocusedPaneWhenBothHaveThem(t *testing.T) {
	var appCtx = newTestAppContext()
	var details = newNamedTabs(appCtx, "Value", "Details", "Update")
	var lists = newNamedTabs(appCtx, "Parameters", "History")
	var f = newTabKeysFixture(appCtx, NewResizableView(details, 1, lists, 1, tview.FlexRow, appCtx))
	appCtx.App.SetFocus(lists)

	f.press(nextTabKey)
	assertTab(t, lists, "History", "after Tab in the lists")
	assertTab(t, details, "Value", "after Tab in the lists")

	// The details have a third tab, but the key belongs to the lists
	f.press(numberKey('3'))
	assertTab(t, details, "Value", "after 3 in the lists")
}

// Layout, as of the S3 buckets page:
//
//	row 0: [ objects | tabs ]
//	row 1: [ buckets ]
func TestTabKeys__ReachTheTabsInASplitOfTheOtherPane(t *testing.T) {
	var appCtx = newTestAppContext()
	var tabs = newNamedTabs(appCtx, "Details", "Preview")
	var objects, buckets = newListOfRows(), newListOfRows()
	var inner = NewResizableView(objects, 1, tabs, 1, tview.FlexColumn, appCtx)
	var f = newTabKeysFixture(appCtx, NewResizableView(inner, 1, buckets, 1, tview.FlexRow, appCtx))

	appCtx.App.SetFocus(buckets)
	f.press(nextTabKey)
	assertTab(t, tabs, "Preview", "after Tab in the buckets")

	appCtx.App.SetFocus(objects)
	f.press(nextTabKey)
	assertTab(t, tabs, "Details", "after Tab in the objects")
	if appCtx.App.GetFocus() != objects {
		t.Error("the objects lost the focus")
	}
}

// Layout, as of the API Gateway page:
//
//	row 0: [ tabs: "Endpoints" tab {tree | method} ]
//	row 1: [ apis ]
func TestTabKeys__InASplitInsideATabSwitchThatTab(t *testing.T) {
	var appCtx = newTestAppContext()
	var tree = newListOfRows()
	var inner = NewResizableView(tree, 1, tview.NewTable(), 1, tview.FlexColumn, appCtx)
	var tabs = NewTabViewHorizontal(appCtx).
		AddAndSwitchToTab("Endpoints", inner, 0, 1, true).
		AddTab("Test", tview.NewTable(), 0, 1, true).
		AddTab("Details", tview.NewTable(), 0, 1, true)
	var f = newTabKeysFixture(appCtx, NewResizableView(tabs, 1, newListOfRows(), 1, tview.FlexRow, appCtx))
	appCtx.App.SetFocus(tree)

	f.press(nextTabKey)

	assertTab(t, tabs, "Test", "after Tab in the tree")
}

func TestTabKeys__AreLeftToThePanesWithoutTabs(t *testing.T) {
	var appCtx = newTestAppContext()
	var received []tcell.Key
	var list = newListOfRows()
	list.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		received = append(received, event.Key())
		return event
	})
	var f = newTabKeysFixture(appCtx, NewResizableView(newListOfRows(), 1, list, 1, tview.FlexRow, appCtx))
	appCtx.App.SetFocus(list)

	f.press(nextTabKey)

	if len(received) != 1 || received[0] != tcell.KeyTab {
		t.Errorf("keys the list received = %v, want Tab", received)
	}
}
