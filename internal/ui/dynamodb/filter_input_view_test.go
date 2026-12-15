package dynamodb

import (
	"slices"
	"testing"

	"aws-tui/internal/ui/core"
)

func TestFilterInputView__ParseInputFields(t *testing.T) {
	var tests = []struct {
		name   string
		fields filterFields
		want   FilterInput
	}{
		{
			"string equality",
			filterFields{"name", "string", "eq", "alice", ""},
			FilterInput{"name", String, Equals, "alice", nil},
		},
		{
			"number is parsed as float",
			filterFields{"age", "number", "gt", "18", ""},
			FilterInput{"age", Number, GreaterThan, 18.0, nil},
		},
		{
			"bool is parsed",
			filterFields{"active", "bool", "eq", "true", ""},
			FilterInput{"active", Boolean, Equals, true, nil},
		},
		{
			"between uses both values",
			filterFields{"age", "number", "between", "1", "5"},
			FilterInput{"age", Number, Between, 1.0, 5.0},
		},
		{
			"exists needs no value",
			filterFields{"name", "string", "exists", "", ""},
			FilterInput{"name", String, Exists, nil, nil},
		},
		{
			"input is trimmed",
			filterFields{"  name ", "string", "eq", " alice ", ""},
			FilterInput{"name", String, Equals, "alice", nil},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got, err = newFilterView(tt.fields).parseInputFields()

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestFilterInputView__ParseInputFieldsErrors(t *testing.T) {
	var tests = []struct {
		name    string
		fields  filterFields
		wantErr string
	}{
		{
			"missing attribute name",
			filterFields{"", "string", "eq", "x", ""},
			"MISSING_REQUIRED_INPUT: Attribute name not set",
		},
		{
			"missing value",
			filterFields{"a", "string", "eq", "", ""},
			"MISSING_REQUIRED_INPUT: Attribute value not set",
		},
		{
			"value does not match type",
			filterFields{"a", "number", "eq", "abc", ""},
			"INVALID_OPTION: Value 1 conversion failed strconv.ParseFloat: parsing \"abc\": invalid syntax",
		},
		{
			"between without second value",
			filterFields{"a", "number", "between", "1", ""},
			"MISSING_REQUIRED_INPUT: Second attribute value not set",
		},
		{
			"second value does not match type",
			filterFields{"a", "number", "between", "1", "abc"},
			"INVALID_OPTION: Value 2 conversion failed strconv.ParseFloat: parsing \"abc\": invalid syntax",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var _, err = newFilterView(tt.fields).parseInputFields()

			if err == nil || err.Error() != tt.wantErr {
				t.Errorf("error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestFilterInputView__GenerateFilterCondition(t *testing.T) {
	var tests = []struct {
		name   string
		fields filterFields
		want   string
	}{
		{"equals", filterFields{"a", "string", "eq", "x", ""}, "#0 = :0"},
		{"not equals", filterFields{"a", "string", "neq", "x", ""}, "#0 <> :0"},
		{"less than", filterFields{"a", "number", "lt", "1", ""}, "#0 < :0"},
		{"less than or equal", filterFields{"a", "number", "lte", "1", ""}, "#0 <= :0"},
		{"greater than", filterFields{"a", "number", "gt", "1", ""}, "#0 > :0"},
		{"greater than or equal", filterFields{"a", "number", "gte", "1", ""}, "#0 >= :0"},
		{"between", filterFields{"a", "number", "between", "1", "5"}, "#0 BETWEEN :0 AND :1"},
		{"contains", filterFields{"a", "string", "contains", "x", ""}, "contains (#0, :0)"},
		{"begins with", filterFields{"a", "string", "begins", "x", ""}, "begins_with (#0, :0)"},
		{"exists", filterFields{"a", "string", "exists", "", ""}, "attribute_exists (#0)"},
		{"not exists", filterFields{"a", "string", "nexists", "", ""}, "attribute_not_exists (#0)"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cond, err = newFilterView(tt.fields).GenerateFilterCondition()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			var expr = buildFilterExpression(t, cond)

			if got := *expr.Filter(); got != tt.want {
				t.Errorf("filter = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFilterInputView__GenerateFilterConditionPropagatesInputError(t *testing.T) {
	var _, err = newFilterView(filterFields{"", "string", "eq", "x", ""}).GenerateFilterCondition()

	if err == nil {
		t.Error("expected an error for missing attribute name")
	}
}

// valueInputsShown are the value inputs on the second line of the filter
// with the condition chosen
func valueInputsShown(condition string) []*core.InputField {
	return valueInputsOf(newFilterView(filterFields{"name", "string", condition, "", ""}))
}

func TestFilterInputView__ValueInputsMatchTheCondition(t *testing.T) {
	var tests = []struct {
		condition string
		want      int
	}{
		{"exists", 0},
		{"nexists", 0},
		{"eq", 1},
		{"begins", 1},
		{"between", 2},
	}
	for _, tt := range tests {
		t.Run(tt.condition, func(t *testing.T) {
			if got := valueInputsShown(tt.condition); len(got) != tt.want {
				t.Errorf("value inputs shown = %d, want %d", len(got), tt.want)
			}
		})
	}
}

func choiceLabels(dropDown *choiceDropDown) []string {
	var labels []string
	for _, option := range dropDown.choices {
		labels = append(labels, option.label)
	}
	return labels
}

func TestFilterInputView__ConditionsAreThoseOfTheType(t *testing.T) {
	var tests = []struct {
		dataType string
		want     []string
	}{
		{"string", []string{"=", "≠", "<", "≤", ">", "≥", "begins with", "contains", "between", "exists", "not exists"}},
		{"number", []string{"=", "≠", "<", "≤", ">", "≥", "between", "exists", "not exists"}},
		{"bool", []string{"=", "≠", "exists", "not exists"}},
		{"null", []string{"exists", "not exists"}},
	}
	for _, tt := range tests {
		t.Run(tt.dataType, func(t *testing.T) {
			var view = newFilterView(filterFields{dataType: tt.dataType})

			if got := choiceLabels(view.ConditionDropDown); !slices.Equal(got, tt.want) {
				t.Errorf("conditions = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestFilterInputView__ConditionIsKeptWhenTheTypeHasIt(t *testing.T) {
	var view = newFilterView(filterFields{dataType: "string", condition: "exists"})

	selectChoice(view.TypeDropDown, "number")
	if got := view.ConditionDropDown.Selected(); got != "exists" {
		t.Errorf("condition = %q, want exists to be kept", got)
	}

	selectChoice(view.ConditionDropDown, "between")
	selectChoice(view.TypeDropDown, "bool")
	if got := view.ConditionDropDown.Selected(); got != "eq" {
		t.Errorf("condition = %q, want the first of bool for between", got)
	}
	if got := len(valueInputsOf(view)); got != 1 {
		t.Errorf("value inputs shown = %d, want 1 for =", got)
	}
}

func valueInputsOf(view *FilterInputView) []*core.InputField {
	var shown []*core.InputField
	for i := range view.valuesLine.GetItemCount() {
		if input, ok := view.valuesLine.GetItem(i).(*core.InputField); ok {
			shown = append(shown, input)
		}
	}
	return shown
}

func TestFilterInputView__IsEmpty(t *testing.T) {
	var tests = []struct {
		name   string
		fields filterFields
		want   bool
	}{
		{"nothing entered", filterFields{}, true},
		{"type and condition only", filterFields{dataType: "number", condition: "gt"}, true},
		{"attribute", filterFields{name: "age"}, false},
		{"value", filterFields{value1: "18"}, false},
		{"value hidden by exists", filterFields{condition: "exists", value1: "18"}, true},
		{"second value of between", filterFields{dataType: "number", condition: "between", value2: "5"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := newFilterView(tt.fields).IsEmpty(); got != tt.want {
				t.Errorf("IsEmpty = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestFilterInputView__Summary(t *testing.T) {
	var tests = []struct {
		fields filterFields
		want   string
	}{
		{filterFields{"name", "string", "begins", "al", ""}, `name begins with "al"`},
		{filterFields{"age", "number", "between", "1", "5"}, "age between 1 and 5"},
		{filterFields{"gone", "string", "nexists", "", ""}, "gone not exists"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			if got := newFilterView(tt.fields).Summary(); got != tt.want {
				t.Errorf("summary = %q, want %q", got, tt.want)
			}
		})
	}
}
