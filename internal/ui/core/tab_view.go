package core

import (
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type TabView struct {
	*tview.Flex
	list       *tview.List
	pages      *tview.Pages
	pageIdxMap map[string]int
	tabs       map[string]*ServicePageView
	appCtx     *AppContext
}

func NewTabView(appCtx *AppContext) *TabView {
	var view = &TabView{
		Flex:       tview.NewFlex(),
		list:       tview.NewList(),
		pages:      tview.NewPages(),
		pageIdxMap: map[string]int{},
		tabs:       map[string]*ServicePageView{},
		appCtx:     appCtx,
	}

	view.list.
		ShowSecondaryText(false).
		SetHighlightFullLine(true).
		SetSelectedBackgroundColor(appCtx.Theme.PrimaryTextColour).
		SetSelectedTextColor(appCtx.Theme.InverseTextColour)
	view.list.
		SetBorder(true).
		SetTitle("Tabs").
		SetTitleAlign(tview.AlignLeft)

	view.list.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		var currentIdx = view.list.GetCurrentItem()
		var numItems = view.list.GetItemCount()
		switch event.Key() {
		case tcell.KeyRune:
			switch event.Rune() {
			case APP_KEY_BINDINGS.MoveUpRune:
				currentIdx = (currentIdx - 1 + numItems) % numItems
				view.list.SetCurrentItem(currentIdx)
				view.list.GetItemSelectedFunc(currentIdx)()
				return nil
			case APP_KEY_BINDINGS.MoveDownRune:
				currentIdx = (currentIdx + 1) % numItems
				view.list.SetCurrentItem(currentIdx)
				view.list.GetItemSelectedFunc(currentIdx)()
				return nil
			case APP_KEY_BINDINGS.MovePageTopRune, APP_KEY_BINDINGS.MovePageBottomRune:
				if numItems == 0 {
					return nil
				}
				currentIdx = 0
				if event.Rune() == APP_KEY_BINDINGS.MovePageBottomRune {
					currentIdx = numItems - 1
				}
				view.list.SetCurrentItem(currentIdx)
				view.list.GetItemSelectedFunc(currentIdx)()
				return nil
			}
		}

		return event
	})

	view.list.SetBorderPadding(0, 0, 1, 1)
	view.Flex.SetDirection(tview.FlexColumn).
		AddItem(view.list, 20, 0, true).
		AddItem(view.pages, 0, 1, true)

	return view
}

func (inst *TabView) GetTabsList() *tview.List {
	return inst.list
}

func (inst *TabView) AddTab(
	name string, view tview.Primitive, fixedSize int, proportion int, focus bool,
) *TabView {
	var servicePage = NewServicePageView(inst.appCtx)
	servicePage.MainPage.AddItem(view, fixedSize, proportion, focus)
	inst.pages.AddPage(name, servicePage, true, false)
	inst.tabs[name] = servicePage

	inst.pageIdxMap[name] = inst.list.GetItemCount()
	inst.list.AddItem(name, "", 0, func() {
		inst.pages.SwitchToPage(name)
	})
	return inst
}

func (inst *TabView) AddAndSwitchToTab(
	name string, view tview.Primitive, fixedSize int, proportion int, focus bool,
) *TabView {
	inst.AddTab(name, view, fixedSize, proportion, focus)
	inst.pages.SwitchToPage(name)
	return inst
}

func (inst *TabView) SwitchToTab(name string) *TabView {
	inst.pages.SwitchToPage(name)
	var idx = inst.pageIdxMap[name]
	inst.list.SetCurrentItem(idx)
	return inst
}

func (inst *TabView) GetTab(name string) *ServicePageView {
	if tab, ok := inst.tabs[name]; ok {
		return tab
	}
	return nil
}

func (inst *TabView) GetTabDisplayView() *tview.Pages {
	return inst.pages
}

// TabKeyHandler is implemented by views with tabs, and by those that pass the
// keys on to the views with tabs they contain.
type TabKeyHandler interface {
	// HandleTabKey switches tabs with the keys for it, wherever the focus is.
	// Returns false for the other keys, and without tabs to switch.
	HandleTabKey(event *tcell.EventKey) bool
}

type TabViewHorizontal struct {
	*tview.Flex
	pages           *tview.Pages
	pageIdxMap      map[string]int
	pageViewMap     map[string]*ServicePageView
	orderedTabs     []string
	tabBar          *PillBar
	currentTabIdx   int
	defaultTabIdx   int
	onTabChangeFunc func(tabName string, index int)
	appCtx          *AppContext
}

func NewTabViewHorizontal(appCtx *AppContext) *TabViewHorizontal {
	var view = &TabViewHorizontal{
		Flex:          tview.NewFlex(),
		pages:         tview.NewPages(),
		pageIdxMap:    map[string]int{},
		pageViewMap:   map[string]*ServicePageView{},
		orderedTabs:   []string{},
		tabBar:        NewPillBar(appCtx.Theme),
		currentTabIdx: 0,
		appCtx:        appCtx,
	}

	view.Flex.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if _, isNumber := tabNumberKey(event); isNumber && isTextEntry(appCtx.App.GetFocus()) {
			return event
		}
		if taker, ok := appCtx.App.GetFocus().(tabKeyTaker); ok && event.Key() == tcell.KeyTab && taker.TakesTabKey() {
			return event
		}
		if view.HandleTabKey(event) {
			return nil
		}
		return event
	})

	view.Flex.SetDirection(tview.FlexRow).
		AddItem(view.pages, 0, 1, true)

	const TAB_BAR_OFFSET = 1

	view.pages.SetDrawFunc(
		func(screen tcell.Screen, x, y, width, height int) (int, int, int, int) {
			var rectX, rectY, rectW, rectH = view.pages.GetRect()
			view.tabBar.
				SetCurrent(view.currentTabIdx).
				Draw(screen, rectX+TAB_BAR_OFFSET, rectY, rectX+rectW)

			return rectX, rectY + 1, rectW, rectH - 1
		},
	)

	view.pages.SetMouseCapture(func(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {

		if action != tview.MouseLeftClick {
			return action, event
		}

		var x, y = event.Position()

		if !view.pages.InRect(x, y) {
			return action, event
		}

		var rectX, rectY, _, _ = view.pages.GetRect()
		// We are only interested in clicks on the tab bar on the top row
		if y != rectY {
			return action, event
		}

		if idx, ok := view.tabBar.PillAt(x - rectX - TAB_BAR_OFFSET); ok {
			view.SwitchToTab(view.orderedTabs[idx])
			return tview.MouseConsumed, nil
		}

		return action, event
	})

	return view
}

func (inst *TabViewHorizontal) AddTab(
	name string, view tview.Primitive, fixedSize int, proportion int, focus bool,
) *TabViewHorizontal {
	var servicePage = NewServicePageView(inst.appCtx)
	servicePage.MainPage.AddItem(view, fixedSize, proportion, focus)
	inst.pages.AddPage(name, servicePage, true, false)
	inst.pageViewMap[name] = servicePage
	inst.orderedTabs = append(inst.orderedTabs, name)
	inst.tabBar.SetPills(tabLabels(inst.orderedTabs))

	return inst
}

// tabKeyDigits are the superscript numbers shown before the tabs that have a
// number key, which take one cell
var tabKeyDigits = []string{"¹", "²", "³", "⁴", "⁵", "⁶", "⁷", "⁸", "⁹"}

// tabLabels are the names of the tabs with the number of their key before the
// first nine
func tabLabels(names []string) []string {
	var labels = make([]string, 0, len(names))
	for idx, name := range names {
		if idx < len(tabKeyDigits) {
			name = tabKeyDigits[idx] + name
		}
		labels = append(labels, name)
	}
	return labels
}

// tabNumberKey is the index of the tab a key from 1 to 9 switches to
func tabNumberKey(event *tcell.EventKey) (int, bool) {
	var key = event.Rune()
	if event.Modifiers() != tcell.ModNone || key < '1' || key > '9' {
		return 0, false
	}
	return int(key - '1'), true
}

// isTextEntry is true for the views text is typed into, which keep the number
// keys. Views that can't be told apart are taken to be typed into, so a key is
// never lost.
func isTextEntry(focused tview.Primitive) bool {
	switch view := focused.(type) {
	case nil:
		return false
	case *syntaxTextArea:
		// The text of read only views such as SearchableTextView
		return false
	case *TextArea:
		return true
	case *tview.TextArea:
		return !view.GetDisabled()
	case interface {
		SetAcceptanceFunc(handler func(textToCheck string, lastChar rune) bool) *tview.InputField
	}:
		return true
	}
	return false
}

func (inst *TabViewHorizontal) AddAndSwitchToTab(
	name string, view tview.Primitive, fixedSize int, proportion int, focus bool,
) *TabViewHorizontal {
	//Used to set the default Tab
	inst.AddTab(name, view, fixedSize, proportion, focus)
	inst.pages.SwitchToPage(name)
	for i, tabName := range inst.orderedTabs {
		if tabName == name {
			inst.currentTabIdx = i
			inst.defaultTabIdx = i
			break
		}
	}
	return inst
}

func (inst *TabViewHorizontal) SwitchToTab(name string) *TabViewHorizontal {
	// the view that has the focus is hidden by the switch, and the keys would
	// still go to it
	var hadFocus = inst.Flex.HasFocus()
	inst.pages.SwitchToPage(name)
	for i, tabName := range inst.orderedTabs {
		if tabName == name {
			inst.currentTabIdx = i
			if hadFocus {
				inst.currentPage().FocusFrom(0)
			}
			if inst.onTabChangeFunc != nil {
				inst.onTabChangeFunc(name, i)
			}
			break
		}
	}
	return inst
}

// HandleTabKey switches to the next, previous or numbered tab. A number past the
// last tab is taken as well, so that it doesn't reach the tabs of another view.
func (inst *TabViewHorizontal) HandleTabKey(event *tcell.EventKey) bool {
	var count = len(inst.orderedTabs)
	if count == 0 {
		return false
	}

	var next int
	switch event.Key() {
	case tcell.KeyTab:
		next = (inst.currentTabIdx + 1) % count
	case tcell.KeyBacktab:
		next = (inst.currentTabIdx - 1 + count) % count
	case tcell.KeyRune:
		var idx, ok = tabNumberKey(event)
		if !ok {
			return false
		}
		if idx >= count {
			return true
		}
		next = idx
	default:
		return false
	}
	inst.SwitchToTab(inst.orderedTabs[next])
	return true
}

func (inst *TabViewHorizontal) GetTab(name string) *ServicePageView {
	if tab, ok := inst.pageViewMap[name]; ok {
		return tab
	}
	return nil
}

func (inst *TabViewHorizontal) GetTabDisplayView() *tview.Pages {
	return inst.pages
}

func (inst *TabViewHorizontal) SetOnTabChangeFunc(f func(tabName string, index int)) {
	inst.onTabChangeFunc = f
}

func (inst *TabViewHorizontal) GetDefaultTab() (string, int) {
	return inst.orderedTabs[inst.defaultTabIdx], inst.defaultTabIdx
}

func (inst *TabViewHorizontal) GetCurrentTab() (string, int) {
	return inst.orderedTabs[inst.currentTabIdx], inst.currentTabIdx
}

func (inst *TabViewHorizontal) currentPage() *ServicePageView {
	if len(inst.orderedTabs) == 0 {
		return nil
	}
	return inst.pageViewMap[inst.orderedTabs[inst.currentTabIdx]]
}

func (inst *TabViewHorizontal) NavigateWithin(key tcell.Key) bool {
	if page := inst.currentPage(); page != nil {
		return page.NavigateWithin(key)
	}
	return false
}

func (inst *TabViewHorizontal) FocusFrom(key tcell.Key) {
	if page := inst.currentPage(); page != nil {
		page.FocusFrom(key)
		return
	}
	inst.appCtx.App.SetFocus(inst.Flex)
}
