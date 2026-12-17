package dynamodb

import (
	"slices"
	"strings"
	"testing"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/core"
	"aws-tui/internal/ui/uitest"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// drawnForm is the text of the form drawn at the size
func drawnForm(t *testing.T, form *DynamoDBSearchInputView, width int, height int) string {
	t.Helper()
	var screen = newDrawnScreen(t, form, width, height)
	defer screen.Fini()
	screen.Show()
	return uitest.ScreenText(screen)
}

func TestSearchInputView__BetweenOnTheSortKey(t *testing.T) {
	var view = newQueryView(queryFields{pk: "u1", sk: "2024", comparator: "between"})
	view.skValues.second.SetText("2025")

	var expr, err = view.GenerateExpression()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got, want := *expr.KeyCondition(), "(#0 = :0) AND (#1 BETWEEN :1 AND :2)"; got != want {
		t.Errorf("key condition = %q, want %q", got, want)
	}
	if got, want := view.Summary(), `Query: id = "u1" and ts between "2024" and "2025"`; got != want {
		t.Errorf("summary = %q, want %q", got, want)
	}
}

func TestSearchInputView__OrderIsOnlyForAQueryWithASortKey(t *testing.T) {
	var tests = []struct {
		name  string
		pk    string
		index int
		want  bool
	}{
		{"query", "u1", 0, true},
		{"scan", "", 0, false},
		{"index without a sort key", "a@b.c", 1, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var view = NewDynamoDBSearchInputView(uitest.NewAppContext())
			view.SetKeySchema(newDescriptionWithGsi())
			selectChoice(view.orderDropDown, "desc")
			view.indexDropDown.SetCurrentOption(tt.index)
			view.pkInput.SetText(tt.pk)

			var options, err = view.ReadOptions()

			if err != nil || options.Descending != tt.want {
				t.Errorf("descending = %v, %v, want %v", options.Descending, err, tt.want)
			}
			if got := view.rowOf(view.orderDropDown) >= 0; got != tt.want {
				t.Errorf("order shown = %v, want %v", got, tt.want)
			}
			if got := strings.Contains(view.Summary(), "descending"); got != tt.want {
				t.Errorf("summary = %q, want descending in it: %v", view.Summary(), tt.want)
			}
		})
	}
}

func TestSearchInputView__QueryReadsOnlyTheAttributesToShow(t *testing.T) {
	var view = newQueryView(queryFields{pk: "u1"})
	view.projectedAttributesInput.SetText(" name, ,age ")

	var expr, err = view.GenerateExpression()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var names = mapValues(expr.Names())
	slices.Sort(names)
	if expr.Projection() == nil || !slices.Equal(names, []string{"age", "id", "name"}) {
		t.Errorf("projection, names = %v, %q, want name and age read", expr.Projection(), names)
	}
}

func TestSearchInputView__SwitchingToAScanKeepsTheFilters(t *testing.T) {
	var view = newQueryView(queryFields{pk: "u1", sk: "2024", filter: filterFields{"age", "number", "gt", "18", ""}})

	view.EnterFilters()

	if got, want := view.Summary(), "Scan: age > 18"; got != want {
		t.Errorf("summary = %q, want %q", got, want)
	}
	if _, err := view.GenerateExpression(); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestSearchInputView__ThereIsOneEmptyFilterAtTheEnd(t *testing.T) {
	var view = NewDynamoDBSearchInputView(uitest.NewAppContext())
	var filterCount = func(want int) {
		t.Helper()
		if got := len(view.filters); got != want {
			t.Fatalf("filters = %d, want %d", got, want)
		}
	}
	filterCount(1)

	view.filters[0].AttributeNameInput.SetText("age")
	filterCount(2)
	view.filters[1].AttributeNameInput.SetText("name")
	filterCount(3)

	view.filters[1].AttributeNameInput.SetText("")
	filterCount(2)
	view.filters[0].AttributeNameInput.SetText("")
	filterCount(1)
}

func TestSearchInputView__EmptyFilterWithTheFocusIsKept(t *testing.T) {
	var view = NewDynamoDBSearchInputView(uitest.NewAppContext())
	view.filters[0].AttributeNameInput.SetText("age")
	var last = view.filters[1]
	view.appCtx.App.SetFocus(last.AttributeNameInput)

	view.filters[0].AttributeNameInput.SetText("")

	if !slices.Contains(view.filters, last) {
		t.Error("expected the filter with the focus to be kept")
	}
}

func TestSearchInputView__FilterTypeIsGuessedUntilItIsChosen(t *testing.T) {
	var view = NewDynamoDBSearchInputView(uitest.NewAppContext())
	view.SetGuessTypeFunc(func(attribute string) (string, bool) {
		var code, ok = map[string]string{"age": "number", "active": "bool"}[attribute]
		return code, ok
	})
	var filter = view.filters[0]
	var typeIs = func(attribute string, want string) {
		t.Helper()
		filter.AttributeNameInput.SetText(attribute)
		if got := filter.TypeDropDown.Selected(); got != want {
			t.Errorf("type of %q = %q, want %q", attribute, got, want)
		}
	}

	typeIs("age", "number")
	typeIs("active", "bool")
	typeIs("ag", "string")

	selectChoice(filter.TypeDropDown, "number")
	typeIs("active", "number")

	typeIs("", "string")
	typeIs("age", "number")
}

func TestGenericTable__AttributeTypesComeFromTheKeysAndItems(t *testing.T) {
	var table = newResultsTable(
		map[string]any{"id": "u1", "nick": nil, "tags": []any{"a"}},
		map[string]any{"id": "u2", "nick": "al", "age": 30.0, "active": true},
	)
	table.tableDescription = newTypedDescription("S", "N")

	for name, want := range map[string]string{
		"id": "string", "ts": "number", "nick": "string", "age": "number", "active": "bool", "tags": "", "other": "",
	} {
		if got, ok := table.attributeType(name); got != want || ok != (want != "") {
			t.Errorf("type of %s = %q, %v, want %q", name, got, ok, want)
		}
	}
}

func TestSearchInputView__MovesThroughTheRows(t *testing.T) {
	var view = NewDynamoDBSearchInputView(uitest.NewAppContext())
	view.SetKeySchema(newDescriptionWithGsi())
	view.filters[0].AttributeNameInput.SetText("age")
	var app = view.appCtx.App
	var keys = core.APP_KEY_BINDINGS
	app.SetFocus(view.pkInput)

	var first, second = view.filters[0], view.filters[1]
	for i, step := range []struct {
		key  tcell.Key
		want tview.Primitive
	}{
		{keys.ViewFocusDown, view.skComparator},
		{keys.ViewFocusRight, view.skInput},
		{keys.ViewFocusLeft, view.skComparator},
		{keys.ViewFocusDown, first.AttributeNameInput},
		{keys.ViewFocusRight, first.ConditionDropDown},
		{keys.ViewFocusRight, first.Value1},
		{keys.ViewFocusRight, first.TypeDropDown},
		{keys.ViewFocusDown, second.AttributeNameInput},
		{keys.ViewFocusDown, view.projectedAttributesInput},
		{keys.ViewFocusDown, view.nameInput},
		{keys.ViewFocusRight, view.saveButton},
	} {
		view.NavigateWithin(step.key)
		if app.GetFocus() != step.want {
			t.Fatalf("step %d: focus is on %T, want %T", i, app.GetFocus(), step.want)
		}
	}
}

func TestSearchInputView__ReloadKeepsTheRowToFocus(t *testing.T) {
	var view = NewDynamoDBSearchInputView(uitest.NewAppContext())
	view.SetKeySchema(newDescriptionWithGsi())
	view.EnterFilters()

	// The sort key has no line for this table, so the rows change
	view.SetKeySchema(newTableDescription("orders", hashKey("id")))
	view.FocusFrom(0)

	if got := view.appCtx.App.GetFocus(); got != view.filters[0].AttributeNameInput {
		t.Errorf("focus is on %T, want the first filter", got)
	}
}

func TestSearchInputView__BorderNamesTheSearch(t *testing.T) {
	var view = NewDynamoDBSearchInputView(uitest.NewAppContext())
	view.SetKeySchema(newDescriptionWithGsi())

	if got, want := drawnForm(t, view, 78, 10), "Scan, as id is empty · Ctrl+G runs"; !strings.Contains(got, want) {
		t.Errorf("form = %s\nwant %q", got, want)
	}
	view.pkInput.SetText("u1")
	if got, want := drawnForm(t, view, 78, 10), "Query · Ctrl+G runs"; !strings.Contains(got, want) {
		t.Errorf("form = %s\nwant %q", got, want)
	}
}

func TestSearchInputView__ScrollsToTheRowWithTheFocus(t *testing.T) {
	var view = NewDynamoDBSearchInputView(uitest.NewAppContext())
	view.SetKeySchema(newDescriptionWithGsi())
	for i, name := range []string{"first", "second", "third"} {
		view.filters[i].AttributeNameInput.SetText(name)
	}
	view.projectedAttributesInput.SetText("shown")
	var shows = func(want []string, not []string) {
		t.Helper()
		var text = drawnForm(t, view, 78, 6)
		for _, part := range want {
			if !strings.Contains(text, part) {
				t.Errorf("form = %s\nwant %q in it", text, part)
			}
		}
		for _, part := range not {
			if strings.Contains(text, part) {
				t.Errorf("form = %s\nwant no %q in it", text, part)
			}
		}
	}

	view.appCtx.App.SetFocus(view.pkInput)
	shows([]string{"Search ⇣", "Index", "first"}, []string{"second", "shown"})

	view.appCtx.App.SetFocus(view.nameInput)
	shows([]string{"Search ⇡", "shown", "Save as"}, []string{"Index", "first", "⇣"})

	view.appCtx.App.SetFocus(view.indexDropDown)
	shows([]string{"Search ⇣", "Index"}, []string{"shown"})
}

func TestItemsPage__RunsTheQueryDescending(t *testing.T) {
	var f = newSearchTabsFixture(t, map[string]any{"id": "u1"})
	uitest.OnUI(t, f.app, func() {
		var form = f.page.ItemsTable.searchInputView
		form.pkInput.SetText("u1")
		selectChoice(form.orderDropDown, "desc")
		f.page.ItemsTable.RunSearch()
	})

	uitest.Eventually(t, f.app, func() bool { return len(f.api.Queries()) == 1 }, "the query is made")
	if got := f.api.Queries()[0]; got != (awsapi.DynamoDBReadOptions{Descending: true}) {
		t.Errorf("query options = %+v, want descending", got)
	}
}

func TestItemsPage__TypingAKeyAfterTheQueryKeyMakesAQuery(t *testing.T) {
	var f = newSearchTabsFixture(t, map[string]any{"id": "u1"})

	f.pressRune(t, core.APP_KEY_BINDINGS.TableQuery)
	// Typing changes the rows, which must not move the focus
	f.pressRune(t, 'u')
	f.pressRune(t, '9')
	uitest.PressKey(t, f.app, core.APP_KEY_BINDINGS.RunQuery)

	uitest.Eventually(t, f.app, func() bool {
		return strings.Contains(f.page.ItemsTable.GetTitle(), `Query: id = "u9"`)
	}, "the query shows")
	if got := len(f.api.Queries()); got != 1 {
		t.Errorf("queries = %d, want 1", got)
	}
}
