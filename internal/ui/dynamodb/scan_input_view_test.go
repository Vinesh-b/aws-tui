package dynamodb

import (
	"slices"
	"strings"
	"testing"

	"aws-tui/internal/ui/core"
	"aws-tui/internal/ui/uitest"
)

func newScanView(projection string, filters ...filterFields) *DynamoDBScanInputView {
	var view = NewDynamoDBScanInputView(uitest.NewAppContext())
	view.projectedAttributesInput.SetText(projection)
	for i, fields := range filters {
		setFilterFields(view.filterInputViews[i], fields)
	}
	return view
}

func TestScanInputView__NoFiltersScansEverything(t *testing.T) {
	var expr, err = newScanView("").GenerateScanExpression()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if expr.Filter() != nil || expr.Projection() != nil {
		t.Errorf("filter, projection = %v, %v, want neither", expr.Filter(), expr.Projection())
	}
}

func TestScanInputView__ProjectionWithoutFilters(t *testing.T) {
	var expr, err = newScanView("id,name").GenerateScanExpression()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if expr.Filter() != nil {
		t.Errorf("unexpected filter %q", *expr.Filter())
	}
	if got := *expr.Projection(); got != "#0, #1" {
		t.Errorf("projection = %q, want %q", got, "#0, #1")
	}
}

func TestScanInputView__EmptyFiltersAreSkipped(t *testing.T) {
	var view = newScanView("",
		filterFields{},
		filterFields{"age", "number", "gt", "18", ""},
	)

	var expr, err = view.GenerateScanExpression()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := *expr.Filter(); got != "#0 > :0" {
		t.Errorf("filter = %q, want %q", got, "#0 > :0")
	}
}

func TestScanInputView__SingleFilter(t *testing.T) {
	var view = newScanView("", filterFields{"age", "number", "between", "1", "5"})

	var expr, err = view.GenerateScanExpression()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := *expr.Filter(); got != "#0 BETWEEN :0 AND :1" {
		t.Errorf("filter = %q", got)
	}
	if expr.Projection() != nil {
		t.Errorf("unexpected projection %q", *expr.Projection())
	}
}

func TestScanInputView__CombinesValidFiltersWithAnd(t *testing.T) {
	var view = newScanView("",
		filterFields{"age", "number", "gt", "18", ""},
		filterFields{"name", "string", "exists", "", ""},
	)

	var expr, err = view.GenerateScanExpression()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := *expr.Filter(); got != "(#0 > :0) AND (attribute_exists (#1))" {
		t.Errorf("filter = %q", got)
	}
}

func TestScanInputView__InvalidFilterIsAnError(t *testing.T) {
	var view = newScanView("",
		filterFields{"age", "number", "gt", "18", ""},
		filterFields{"name", "number", "eq", "x", ""},
	)

	var _, err = view.GenerateScanExpression()

	if err == nil || !strings.HasPrefix(err.Error(), "Filter 2: INVALID_OPTION: Value 1 conversion failed") {
		t.Errorf("error = %v, want the value of filter 2 to be invalid", err)
	}
}

func TestScanInputView__ListsTableAndIndexes(t *testing.T) {
	var view = NewDynamoDBScanInputView(uitest.NewAppContext())

	view.SetKeySchema(newDescriptionWithGsi())

	var names []string
	for _, index := range view.indexes {
		names = append(names, index.name)
	}
	if want := []string{"", "byEmail", "byTeam"}; !slices.Equal(names, want) {
		t.Errorf("indexes = %q, want %q", names, want)
	}
	if got := view.GetSelectedIndexName(); got != "" {
		t.Errorf("selected index = %q, want the table", got)
	}

	view.indexDropDown.SetCurrentOption(2)
	if got := view.GetSelectedIndexName(); got != "byTeam" {
		t.Errorf("selected index = %q, want byTeam", got)
	}

	view.SetKeySchema(newDescriptionWithGsi())
	if got := view.GetSelectedIndexName(); got != "byTeam" {
		t.Errorf("selected index after reload = %q, want byTeam to be kept", got)
	}
}

func TestScanInputView__ProjectsListedAttributes(t *testing.T) {
	var view = newScanView("id,name", filterFields{"age", "number", "gt", "18", ""})

	var expr, err = view.GenerateScanExpression()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := *expr.Projection(); got != "#1, #2" {
		t.Errorf("projection = %q, want %q", got, "#1, #2")
	}
	if names := expr.Names(); names["#1"] != "id" || names["#2"] != "name" {
		t.Errorf("names = %v, want #1=id and #2=name", names)
	}
}

func TestScanInputView__NavigatesIntoAndOutOfTheFilters(t *testing.T) {
	var view = NewDynamoDBScanInputView(uitest.NewAppContext())
	var first, second = view.filterInputViews[0], view.filterInputViews[1]
	var app = view.appCtx.App

	app.SetFocus(view.projectedAttributesInput)
	view.navigator.NavigateWithin(core.APP_KEY_BINDINGS.ViewFocusDown)
	if app.GetFocus() != first.AttributeNameInput {
		t.Fatalf("Expected focus on the attribute of the first filter")
	}

	view.navigator.NavigateWithin(core.APP_KEY_BINDINGS.ViewFocusRight)
	view.navigator.NavigateWithin(core.APP_KEY_BINDINGS.ViewFocusRight)
	if app.GetFocus() != first.ConditionDropDown {
		t.Fatalf("Expected focus on the condition of the first filter")
	}

	view.navigator.NavigateWithin(core.APP_KEY_BINDINGS.ViewFocusRight)
	if app.GetFocus() != first.Value1 {
		t.Fatalf("Expected focus on the value of the first filter")
	}

	view.navigator.NavigateWithin(core.APP_KEY_BINDINGS.ViewFocusDown)
	if app.GetFocus() != second.AttributeNameInput {
		t.Fatalf("Expected focus on the attribute of the second filter")
	}
}

func TestScanInputView__Summary(t *testing.T) {
	var tests = []struct {
		name string
		view *DynamoDBScanInputView
		want string
	}{
		{"nothing", newScanView(""), "Scan"},
		{"projection", newScanView("id,name"), "Scan: attributes: id,name"},
		{
			"filters",
			newScanView("id",
				filterFields{"age", "number", "gt", "18", ""},
				filterFields{},
				filterFields{"name", "string", "exists", "", ""},
			),
			"Scan: age > 18 and name exists, attributes: id",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.view.Summary(); got != tt.want {
				t.Errorf("summary = %q, want %q", got, tt.want)
			}
		})
	}
}
