package dynamodb

import (
	"slices"
	"strings"
	"testing"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/core"
	"aws-tui/internal/ui/dynamodb/dynamodbfake"
	"aws-tui/internal/ui/uitest"

	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/expression"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type searchTabsFixture struct {
	page *DynamoDBItemsPageView
	api  *dynamodbfake.Api
	app  *tview.Application
}

// newSearchTabsFixture shows the items of the table users, with the focus on
// them
func newSearchTabsFixture(t *testing.T, items ...map[string]any) *searchTabsFixture {
	t.Helper()
	return newSearchTabsFixtureWith(t, nil, items...)
}

// newSearchTabsFixtureWith is newSearchTabsFixture with more options for the
// api
func newSearchTabsFixtureWith(
	t *testing.T, options []dynamodbfake.Option, items ...map[string]any,
) *searchTabsFixture {
	t.Helper()
	var api = dynamodbfake.New(append([]dynamodbfake.Option{
		dynamodbfake.WithDescription(newDescriptionWithGsi()), dynamodbfake.WithItems(items),
	}, options...)...)
	var serviceCtx = uitest.NewServiceContextWith[awsapi.DynamoDBApi](api)
	var page = NewDynamoDBItemsPageView(NewDynamoDBGenericTable(serviceCtx), serviceCtx)
	var app = serviceCtx.App
	uitest.RunApp(t, app)
	uitest.OnUI(t, app, func() {
		app.SetRoot(page, true)
		page.LoadTableItems("users")
		app.SetFocus(page.ItemsTable)
	})
	uitest.Eventually(t, app, func() bool { return len(api.ScannedIndexes()) == 1 }, "the table is scanned")
	uitest.Eventually(t, app, func() bool { return page.ItemsTable.GetTable().GetRowCount() == len(items)+1 }, "the items show")
	return &searchTabsFixture{page: page, api: api, app: app}
}

func (f *searchTabsFixture) pressRune(t *testing.T, r rune) {
	t.Helper()
	uitest.PressKeyEvent(t, f.app, tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
}

func (f *searchTabsFixture) currentTab(t *testing.T) string {
	t.Helper()
	var name string
	uitest.OnUI(t, f.app, func() { name, _ = f.page.TabView.GetCurrentTab() })
	return name
}

func (f *searchTabsFixture) focused(t *testing.T) tview.Primitive {
	t.Helper()
	var focused tview.Primitive
	uitest.OnUI(t, f.app, func() { focused = f.app.GetFocus() })
	return focused
}

func (f *searchTabsFixture) title(t *testing.T) string {
	t.Helper()
	var title string
	uitest.OnUI(t, f.app, func() { title = f.page.ItemsTable.GetTitle() })
	return title
}

func TestItemsPage__SearchFormsAreTabs(t *testing.T) {
	var f = newSearchTabsFixture(t, map[string]any{"id": "u1"})

	for _, name := range []string{DdbTabNameQuery, DdbTabNameScan} {
		if f.page.TabView.GetTab(name) == nil {
			t.Errorf("expected a %q tab", name)
		}
	}
}

func TestItemsPage__QueryKeyOpensTheQueryTabAtThePartitionKey(t *testing.T) {
	var f = newSearchTabsFixture(t, map[string]any{"id": "u1"})

	f.pressRune(t, core.APP_KEY_BINDINGS.TableQuery)

	if got := f.currentTab(t); got != DdbTabNameQuery {
		t.Errorf("tab = %q, want %q", got, DdbTabNameQuery)
	}
	if f.focused(t) != f.page.ItemsTable.queryInputView.pkInput {
		t.Error("expected the focus on the partition key")
	}
}

func TestItemsPage__ScanKeyOpensTheScanTabWhenThereAreNoItems(t *testing.T) {
	var f = newSearchTabsFixture(t)

	f.pressRune(t, core.APP_KEY_BINDINGS.TableScan)

	if got := f.currentTab(t); got != DdbTabNameScan {
		t.Errorf("tab = %q, want %q", got, DdbTabNameScan)
	}
	if f.focused(t) != f.page.ItemsTable.scanInputView.filterInputViews[0].AttributeNameInput {
		t.Error("expected the focus on the attribute of the first filter")
	}
}

func TestItemsPage__SearchKeysAreTypedWhileFindingInTheItems(t *testing.T) {
	var f = newSearchTabsFixture(t, map[string]any{"id": "u1"})

	f.pressRune(t, core.APP_KEY_BINDINGS.Find)
	f.pressRune(t, core.APP_KEY_BINDINGS.TableQuery)
	f.pressRune(t, clearSearchKey)

	if got := f.currentTab(t); got != DdbTabNameMessage {
		t.Errorf("tab = %q, want %q to stay", got, DdbTabNameMessage)
	}
	if got := len(f.api.ScannedIndexes()); got != 1 {
		t.Errorf("scans = %d, want only the first", got)
	}
}

func TestItemsPage__RunKeyRunsTheQueryAndShowsItInTheTitle(t *testing.T) {
	var f = newSearchTabsFixture(t, map[string]any{"id": "u1"})
	f.pressRune(t, core.APP_KEY_BINDINGS.TableQuery)
	uitest.OnUI(t, f.app, func() {
		var form = f.page.ItemsTable.queryInputView
		form.indexDropDown.SetCurrentOption(1)
		form.pkInput.SetText("a@b.c")
		f.api.SetItems([]map[string]any{{"id": "u1"}, {"id": "u2"}})
	})

	uitest.PressKey(t, f.app, core.APP_KEY_BINDINGS.RunQuery)

	uitest.Eventually(t, f.app, func() bool { return f.page.ItemsTable.GetTable().GetRowCount() == 3 }, "the results show")
	if got := f.api.QueriedIndexes(); !slices.Equal(got, []string{"byEmail"}) {
		t.Errorf("queried indexes = %q, want byEmail", got)
	}
	if want := `users · Query byEmail: email = "a@b.c"`; !strings.Contains(f.title(t), want) {
		t.Errorf("title = %q, want it to have %q", f.title(t), want)
	}
	if f.focused(t) != f.page.ItemsTable.GetTable() {
		t.Error("expected the focus on the results")
	}
}

func TestItemsPage__ClearKeyScansTheWholeTable(t *testing.T) {
	var f = newSearchTabsFixture(t, map[string]any{"id": "u1"})
	uitest.OnUI(t, f.app, func() {
		var form = f.page.ItemsTable.scanInputView
		form.indexDropDown.SetCurrentOption(2)
		setFilterFields(form.filterInputViews[0], filterFields{"age", "number", "gt", "18", ""})
		f.api.SetItems([]map[string]any{{"id": "u1"}, {"id": "u2"}})
		f.page.ItemsTable.RunScan()
	})
	uitest.Eventually(t, f.app, func() bool { return f.page.ItemsTable.GetTable().GetRowCount() == 3 }, "the scan results show")
	if want := "users · Scan byTeam: age > 18"; !strings.Contains(f.title(t), want) {
		t.Fatalf("title = %q, want it to have %q", f.title(t), want)
	}

	uitest.OnUI(t, f.app, func() { f.api.SetItems([]map[string]any{{"id": "u1"}, {"id": "u2"}, {"id": "u3"}}) })
	f.pressRune(t, clearSearchKey)

	uitest.Eventually(t, f.app, func() bool { return f.page.ItemsTable.GetTable().GetRowCount() == 4 }, "the whole table shows")
	if got := f.api.ScannedIndexes(); !slices.Equal(got, []string{"", "byTeam", ""}) {
		t.Errorf("scanned indexes = %q, want the table again last", got)
	}
	if strings.Contains(f.title(t), "Scan") {
		t.Errorf("title = %q, want no search in it", f.title(t))
	}
	if got := f.page.ItemsTable.lastSearchExpr.Filter(); got != nil {
		t.Errorf("filter = %q, want none", *got)
	}
}

func TestItemsPage__OpeningTheTableAgainClearsTheSearch(t *testing.T) {
	var f = newSearchTabsFixture(t, map[string]any{"id": "u1"})
	uitest.OnUI(t, f.app, func() {
		f.page.ItemsTable.searchSummary = "Scan byTeam"
		f.page.ItemsTable.ExecuteSearch(DDBTableScan, expression.Expression{}, true)
	})
	// The check of Eventually runs on the UI goroutine, so reads the title itself
	uitest.Eventually(t, f.app, func() bool {
		return strings.Contains(f.page.ItemsTable.GetTitle(), "Scan byTeam")
	}, "the search shows")

	uitest.OnUI(t, f.app, func() { f.page.LoadTableItems("users") })

	uitest.Eventually(t, f.app, func() bool { return len(f.api.ScannedIndexes()) == 3 }, "the table is scanned again")
	uitest.Eventually(t, f.app, func() bool {
		return !strings.Contains(f.page.ItemsTable.GetTitle(), "Scan byTeam")
	}, "the search is cleared")
}
