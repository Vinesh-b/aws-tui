package core

import (
	"slices"

	"github.com/aws/aws-sdk-go-v2/aws/arn"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

const SERVICE_PAGES_LIST = "SERVICE_PAGES_LIST"

// PagedServicePage is a service page with pages of its own, which says when
// another of them is shown so the app can come back to it
type PagedServicePage interface {
	ServicePage
	CurrentServicePage() string
	// ServicePages lists the names of the pages, in the order they are shown
	ServicePages() []string
	// ShowServicePage shows the page with the name, if there is one
	ShowServicePage(name string)
	MoveServicePage(offset int)
	SetServicePageChangedFunc(handler func(name string))
}

type ServiceRootView struct {
	*BaseView
	layout          *tview.Flex
	pages           *tview.Pages
	paginatorView   *PaginatorView
	pageIndex       int
	orderedPages    []string
	pageViewMap     map[string]ServicePage
	lastFocusedView tview.Primitive
	pagesListHidden bool
	pageList        *tview.List
	resourceOpeners map[string]resourceOpener
	pageChangedFunc func(name string)
	appCtx          *AppContext
}

func NewServiceRootView(
	serviceName string,
	appContext *AppContext,
) *ServiceRootView {
	var paginatorView = CreatePaginatorView(serviceName, appContext)

	var view = &ServiceRootView{
		BaseView:        NewBaseView(appContext),
		layout:          tview.NewFlex().SetDirection(tview.FlexRow),
		pages:           tview.NewPages(),
		paginatorView:   paginatorView,
		pageIndex:       0,
		orderedPages:    []string{},
		pageViewMap:     map[string]ServicePage{},
		lastFocusedView: nil,
		pagesListHidden: true,
		pageList:        tview.NewList(),
		resourceOpeners: map[string]resourceOpener{},
		pageChangedFunc: func(name string) {},
		appCtx:          appContext,
	}

	view.pageList.
		ShowSecondaryText(false).
		SetHighlightFullLine(true).
		SetSelectedBackgroundColor(appContext.Theme.PrimaryTextColour).
		SetSelectedTextColor(appContext.Theme.InverseTextColour)

	view.pageList.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		var currentIdx = view.pageList.GetCurrentItem()
		var numItems = view.pageList.GetItemCount()
		switch event.Key() {
		case tcell.KeyRune:
			switch event.Rune() {
			case APP_KEY_BINDINGS.MoveUpRune:
				currentIdx = (currentIdx - 1 + numItems) % numItems
				view.pageList.SetCurrentItem(currentIdx)
				return nil
			case APP_KEY_BINDINGS.MoveDownRune:
				currentIdx = (currentIdx + 1) % numItems
				view.pageList.SetCurrentItem(currentIdx)
				return nil
			case APP_KEY_BINDINGS.MovePageTopRune:
				view.pageList.SetCurrentItem(0)
				return nil
			case APP_KEY_BINDINGS.MovePageBottomRune:
				view.pageList.SetCurrentItem(numItems - 1)
				return nil
			}
		}

		return event
	})

	view.pageList.SetSelectedFunc(func(i int, pageName, s2 string, r rune) {
		view.pages.HidePage(SERVICE_PAGES_LIST)
		view.pagesListHidden = true
		view.switchToPage(pageName)
	})

	view.pages.AddPage(SERVICE_PAGES_LIST,
		FloatingView("Pages", view.pageList, 30, 10),
		true, false,
	)

	view.layout.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Key() {
		case APP_KEY_BINDINGS.Escape:
			if !view.pagesListHidden {
				view.pages.HidePage(SERVICE_PAGES_LIST)
				appContext.App.SetFocus(view.lastFocusedView)
				view.pagesListHidden = true
				return nil
			}
		case APP_KEY_BINDINGS.ToggleServicePages:
			if view.pagesListHidden {
				view.pages.ShowPage(SERVICE_PAGES_LIST)
				appContext.App.SetFocus(view.pageList)
			} else {
				view.pages.HidePage(SERVICE_PAGES_LIST)
				appContext.App.SetFocus(view.lastFocusedView)
			}
			view.pagesListHidden = !view.pagesListHidden
			return nil
		}
		return event
	})

	paginatorView.SetPageSelectedFunc(func(name string) {
		if !view.pagesListHidden {
			view.pages.HidePage(SERVICE_PAGES_LIST)
			view.pagesListHidden = true
		}
		view.switchToPage(name)
	})

	view.layout.
		AddItem(view.pages, 0, 1, true).
		AddItem(paginatorView, 1, 0, false)

	view.SetMainView(view.layout)

	return view
}

func (inst *ServiceRootView) switchToPage(name string) {
	inst.pages.SwitchToPage(name)
	if page, ok := inst.pageViewMap[name]; ok {
		inst.lastFocusedView = page.GetLastFocusedView()
		inst.appCtx.App.SetFocus(inst.lastFocusedView)
	}

	var idx = slices.IndexFunc(
		inst.orderedPages,
		func(n string) bool { return n == name },
	)

	inst.pageIndex = max(idx, 0)
	inst.paginatorView.SetCurrentPage(inst.pageIndex)
	inst.pageChangedFunc(name)
}

func (inst *ServiceRootView) CurrentServicePage() string {
	if len(inst.orderedPages) == 0 {
		return ""
	}
	return inst.orderedPages[inst.pageIndex]
}

func (inst *ServiceRootView) ServicePages() []string {
	return slices.Clone(inst.orderedPages)
}

func (inst *ServiceRootView) ShowServicePage(name string) {
	if slices.Contains(inst.orderedPages, name) {
		inst.switchToPage(name)
	}
}

// SetServicePageChangedFunc sets what is called with the name of each page
// that is shown after it is set
func (inst *ServiceRootView) SetServicePageChangedFunc(handler func(name string)) {
	inst.pageChangedFunc = handler
}

func (inst *ServiceRootView) ChangePage(pageIdx int, focusView tview.Primitive) {
	var pageName = inst.orderedPages[min(pageIdx, len(inst.orderedPages))]
	inst.switchToPage(pageName)
}

// Close stops the background work of the view. It is used when the view is
// replaced by a new one.
func (inst *ServiceRootView) Close() {
	inst.paginatorView.Stop()
}

func (inst *ServiceRootView) InitPageNavigation() {
	inst.ChangePage(0, nil)
}

// MoveServicePage shows the page offset from the one shown, such as 1 for the
// next, going round from the last page to the first
func (inst *ServiceRootView) MoveServicePage(offset int) {
	var count = len(inst.orderedPages)
	if count == 0 {
		return
	}
	inst.ChangePage(((inst.pageIndex+offset)%count+count)%count, nil)
}

func (inst *ServiceRootView) GetLastFocusedView() tview.Primitive {
	var pageName = inst.orderedPages[inst.pageIndex]
	return inst.pageViewMap[pageName].GetLastFocusedView()
}

func (inst *ServiceRootView) AddPage(
	name string, item ServicePage, resize bool, visible bool,
) *ServiceRootView {
	inst.pages.AddPage(name, item, resize, visible)
	inst.orderedPages = append(inst.orderedPages, name)
	inst.pageViewMap[name] = item
	inst.pageList.AddItem(name, "", 0, nil)
	inst.paginatorView.SetPages(inst.orderedPages)
	inst.pages.SendToFront(SERVICE_PAGES_LIST)
	return inst
}

func (inst *ServiceRootView) AddAndSwitchToPage(
	name string, item ServicePage, resize bool,
) *ServiceRootView {
	inst.AddPage(name, item, resize, true)
	inst.pages.SwitchToPage(name)
	return inst
}

// resourceOpener is how a service opens the resources of its ARNs that it can
type resourceOpener struct {
	opens func(resource arn.ARN) bool
	open  func(resource arn.ARN)
}

// SetResourceOpener sets how the service opens resources from links in other
// services, for ARNs of the service, such as "lambda". Only the resources
// that opens is true for are linked to, and are passed to open.
func (inst *ServiceRootView) SetResourceOpener(
	arnService string,
	opens func(resource arn.ARN) bool,
	open func(resource arn.ARN),
) *ServiceRootView {
	inst.resourceOpeners[arnService] = resourceOpener{opens: opens, open: open}
	return inst
}

func (inst *ServiceRootView) OpensArn(resource arn.ARN) bool {
	var opener, ok = inst.resourceOpeners[resource.Service]
	return ok && opener.opens(resource)
}

func (inst *ServiceRootView) OpenResource(resource arn.ARN) {
	if opener, ok := inst.resourceOpeners[resource.Service]; ok && opener.opens(resource) {
		opener.open(resource)
	}
}
