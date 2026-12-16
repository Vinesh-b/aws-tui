package dynamodb

import (
	"aws-tui/internal/errors"
	"aws-tui/internal/ui/core"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/expression"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type DynamoDBDataType int

const (
	Number DynamoDBDataType = iota
	String
	Boolean
	Binary
	Null
)

func DynamoDBDataTypeString(val string) (DynamoDBDataType, error) {
	var stringEnumMap = map[string]DynamoDBDataType{
		"number": Number,
		"string": String,
		"bool":   Boolean,
		"binary": Binary,
		"null":   Null,
	}

	var cond, found = stringEnumMap[val]

	if !found {
		return -1, errors.NewDDBViewError(
			errors.InvalidOption,
			"Invalid data type set",
		)
	}

	return cond, nil
}

type DynamoDBCondition int

const (
	Equals DynamoDBCondition = iota
	NotEquals
	LessThan
	GreaterThan
	LessThanOrEqual
	GreaterThanOrEqual
	Exists
	NotExists
	Between
	Contains
	BeginsWith
)

func DynamoDBConditionFromString(val string) (DynamoDBCondition, error) {
	var stringEnumMap = map[string]DynamoDBCondition{
		"eq":       Equals,
		"neq":      NotEquals,
		"lt":       LessThan,
		"gt":       GreaterThan,
		"lte":      LessThanOrEqual,
		"gte":      GreaterThanOrEqual,
		"exists":   Exists,
		"nexists":  NotExists,
		"between":  Between,
		"contains": Contains,
		"begins":   BeginsWith,
	}

	var cond, found = stringEnumMap[val]

	if !found {
		return -1, errors.NewDDBViewError(
			errors.InvalidOption,
			"Invalid condition set",
		)
	}

	return cond, nil
}

func DynamoDBTypeOpMap() map[DynamoDBDataType][]DynamoDBCondition {
	return map[DynamoDBDataType][]DynamoDBCondition{
		String: {
			Equals, NotEquals, LessThan, GreaterThan, LessThanOrEqual, GreaterThanOrEqual,
			Exists, NotExists, Between, Contains, BeginsWith,
		},
		Binary: {
			Equals, NotEquals, LessThan, GreaterThan, LessThanOrEqual, GreaterThanOrEqual,
			Exists, NotExists, Between, Contains, BeginsWith,
		},
		Number: {
			Equals, NotEquals, LessThan, GreaterThan, LessThanOrEqual, GreaterThanOrEqual,
			Exists, NotExists, Between,
		},
		Boolean: {
			Equals, NotEquals, Exists, NotExists,
		},
		Null: {
			Exists, NotExists,
		},
	}
}

// choice is one of the fixed options of a drop down. The code is how it is
// known, and the label is what is shown.
type choice struct {
	code  string
	label string
}

var typeChoices = []choice{
	{"string", "string"},
	{"number", "number"},
	{"bool", "bool"},
	{"binary", "binary"},
	{"null", "null"},
}

var conditionChoices = []choice{
	{"eq", "="},
	{"neq", "≠"},
	{"lt", "<"},
	{"lte", "≤"},
	{"gt", ">"},
	{"gte", "≥"},
	{"begins", "begins with"},
	{"contains", "contains"},
	{"between", "between"},
	{"exists", "exists"},
	{"nexists", "not exists"},
}

// conditionChoicesFor are the conditions a filter can use on the type
func conditionChoicesFor(dataType DynamoDBDataType) []choice {
	var allowed = DynamoDBTypeOpMap()[dataType]
	var choices []choice
	for _, option := range conditionChoices {
		if cond, err := DynamoDBConditionFromString(option.code); err == nil && slices.Contains(allowed, cond) {
			choices = append(choices, option)
		}
	}
	return choices
}

// choiceDropDown is a drop down of fixed choices
type choiceDropDown struct {
	*core.DropDown
	choices []choice
	// onChange is called with the code of each choice that is selected
	onChange func(code string)
}

func newChoiceDropDown(theme *core.AppTheme, label string, width int) *choiceDropDown {
	var view = &choiceDropDown{DropDown: core.NewDropDown(theme), onChange: func(string) {}}
	view.SetLabel(label)
	view.SetFieldWidth(width)
	return view
}

// SetChoices lists the choices and selects the one with the code keep, or the
// first when there is none
func (inst *choiceDropDown) SetChoices(choices []choice, keep string) {
	inst.choices = choices

	var labels = make([]string, len(choices))
	var selected = 0
	for i, option := range choices {
		labels[i] = option.label
		if option.code == keep {
			selected = i
		}
	}
	inst.SetOptions(labels, func(string, int) { inst.onChange(inst.Selected()) })
	inst.SetCurrentOption(selected)
}

// Selected is the code of the selected choice, empty when there is none
func (inst *choiceDropDown) Selected() string {
	var idx, _ = inst.GetCurrentOption()
	if idx < 0 || idx >= len(inst.choices) {
		return ""
	}
	return inst.choices[idx].code
}

// SelectedLabel is what the selected choice shows
func (inst *choiceDropDown) SelectedLabel() string {
	var _, label = inst.GetCurrentOption()
	return label
}

// Select selects the choice with the code, and is false when there is none
func (inst *choiceDropDown) Select(code string) bool {
	for i, option := range inst.choices {
		if option.code == code {
			inst.SetCurrentOption(i)
			return true
		}
	}
	return false
}

type FilterInput struct {
	AttributeName string
	AttributeType DynamoDBDataType
	Condition     DynamoDBCondition
	Value1        any
	Value2        any
}

// FilterInputView is a condition on one attribute, on one line. Its type sets which
// conditions can be chosen, and the condition how many values are asked for.
type FilterInputView struct {
	*tview.Flex
	AttributeNameInput *core.InputField
	TypeDropDown       *choiceDropDown
	ConditionDropDown  *choiceDropDown
	Value1             *core.InputField
	Value2             *core.InputField

	valuesLine *valueInputs
	navigator  *core.ViewNavigation2D
	appCtx     *core.AppContext
	// onChange is called when what is entered changes
	onChange func()
	// guessType gives the type an attribute is known to have
	guessType func(attribute string) (code string, ok bool)
	// typeChosen is set once the user chooses the type, which is not guessed
	// from then on. guessing is set while a guess is selected.
	typeChosen bool
	guessing   bool
}

func NewFilterInputView(appContext *core.AppContext) *FilterInputView {
	var attrNameInput = core.NewInputField(appContext.Theme)
	var typeDropDown = newChoiceDropDown(appContext.Theme, "", typeFieldWidth)
	var conditionDropDown = newChoiceDropDown(appContext.Theme, "", conditionFieldWidth)
	var valuesLine = newValueInputs(appContext.Theme)

	attrNameInput.SetLabel("Filter").SetLabelWidth(formLabelWidth)
	attrNameInput.SetPlaceholder("attribute")

	var wrapper = formLine(attrNameInput, conditionDropDown, valuesLine, typeDropDown)

	var view = &FilterInputView{
		Flex:               wrapper,
		AttributeNameInput: attrNameInput,
		TypeDropDown:       typeDropDown,
		ConditionDropDown:  conditionDropDown,
		Value1:             valuesLine.first,
		Value2:             valuesLine.second,

		valuesLine: valuesLine,
		navigator:  core.NewViewNavigation2D(wrapper, nil, appContext.App),
		appCtx:     appContext,
		onChange:   func() {},
		guessType:  func(string) (string, bool) { return "", false },
	}

	typeDropDown.onChange = func(string) {
		view.typeChosen = !view.guessing
		view.listConditions()
	}
	conditionDropDown.onChange = func(string) {
		view.showValueInputs()
		view.onChange()
	}
	attrNameInput.SetChangedFunc(func(string) {
		view.selectGuessedType()
		view.onChange()
	})
	view.Value1.SetChangedFunc(func(string) { view.onChange() })
	view.Value2.SetChangedFunc(func(string) { view.onChange() })
	typeDropDown.SetChoices(typeChoices, "string")
	view.typeChosen = false

	return view
}

// selectGuessedType selects the type the attribute is known to have, or string
// when it isn't known, unless the user chose one. Clearing the attribute
// starts again.
func (inst *FilterInputView) selectGuessedType() {
	var name = strings.TrimSpace(inst.AttributeNameInput.GetText())
	if len(name) == 0 {
		inst.typeChosen = false
	}
	if inst.typeChosen {
		return
	}

	var code, ok = inst.guessType(name)
	if !ok {
		code = "string"
	}
	if code == inst.TypeDropDown.Selected() {
		return
	}
	inst.guessing = true
	defer func() { inst.guessing = false }()
	inst.TypeDropDown.Select(code)
}

// listConditions lists the conditions of the selected type, keeping the one
// selected when the type has it
func (inst *FilterInputView) listConditions() {
	var dataType, err = DynamoDBDataTypeString(inst.TypeDropDown.Selected())
	if err != nil {
		return
	}
	inst.ConditionDropDown.SetChoices(conditionChoicesFor(dataType), inst.ConditionDropDown.Selected())
}

// showValueInputs shows as many value inputs as the selected condition takes
func (inst *FilterInputView) showValueInputs() {
	var row = []core.View{inst.AttributeNameInput, inst.ConditionDropDown}
	for _, input := range inst.valuesLine.Show(inst.valueCount()) {
		row = append(row, input)
	}
	row = append(row, inst.TypeDropDown)
	inst.navigator.UpdateOrderedViews([][]core.View{row}, 0)
	inst.navigator.SetFocusedRow(0)
}

// valueCount is how many values the selected condition takes
func (inst *FilterInputView) valueCount() int {
	var cond, _ = DynamoDBConditionFromString(inst.ConditionDropDown.Selected())
	switch cond {
	case Exists, NotExists:
		return 0
	case Between:
		return 2
	}
	return 1
}

func (inst *FilterInputView) NavigateWithin(key tcell.Key) bool {
	return inst.navigator.NavigateWithin(key)
}

func (inst *FilterInputView) FocusFrom(key tcell.Key) {
	inst.navigator.FocusFrom(key)
}

// IsEmpty is true when neither the attribute nor the values the condition
// takes are filled in, so there is no filter to apply. The type and the
// condition always have a choice, so they don't count.
func (inst *FilterInputView) IsEmpty() bool {
	var inputs = []*core.InputField{inst.AttributeNameInput, inst.Value1, inst.Value2}
	for _, input := range inputs[:1+inst.valueCount()] {
		if len(strings.TrimSpace(input.GetText())) > 0 {
			return false
		}
	}
	return true
}

func (inst *FilterInputView) isConditionAllowed(attrType DynamoDBDataType, condition DynamoDBCondition) bool {
	var typeOpMapping = DynamoDBTypeOpMap()
	var conditions, _ = typeOpMapping[attrType]
	var res = slices.Index(conditions, condition)

	return res != -1
}

func (inst *FilterInputView) parseValue(value string, dataType DynamoDBDataType) (any, error) {
	var parsedValue any
	var err error = nil
	switch dataType {
	case Boolean:
		parsedValue, err = strconv.ParseBool(value)
	case Number:
		parsedValue, err = strconv.ParseFloat(value, 64)
	default:
		parsedValue = value
	}

	return parsedValue, err
}

func (inst *FilterInputView) parseInputFields() (FilterInput, error) {
	var attrName = strings.TrimSpace(inst.AttributeNameInput.GetText())
	var attrValue1 = strings.TrimSpace(inst.Value1.GetText())
	var attrValue2 = strings.TrimSpace(inst.Value2.GetText())

	var err error = nil
	var filterInput = FilterInput{}

	if filterInput.AttributeName = attrName; len(attrName) == 0 {
		return filterInput, errors.NewDDBViewError(
			errors.MissingRequiredInput,
			"Attribute name not set",
		)
	}

	if filterInput.AttributeType, err = DynamoDBDataTypeString(inst.TypeDropDown.Selected()); err != nil {
		return filterInput, err
	}

	if filterInput.Condition, err = DynamoDBConditionFromString(inst.ConditionDropDown.Selected()); err != nil {
		return filterInput, err
	}

	if !inst.isConditionAllowed(filterInput.AttributeType, filterInput.Condition) {
		return filterInput, errors.NewDDBViewError(
			errors.InvalidOption,
			"Attribute type does not support given condition",
		)
	}

	if filterInput.Condition != Exists && filterInput.Condition != NotExists {
		if len(attrValue1) == 0 {
			return filterInput, errors.NewDDBViewError(
				errors.MissingRequiredInput,
				"Attribute value not set",
			)
		}
		if filterInput.Value1, err = inst.parseValue(attrValue1, filterInput.AttributeType); err != nil {
			return filterInput, errors.NewDDBViewError(
				errors.InvalidOption,
				fmt.Sprintf("Value 1 conversion failed %v", err),
			)
		}
	}

	if filterInput.Condition == Between {
		if len(attrValue2) == 0 {
			return filterInput, errors.NewDDBViewError(
				errors.MissingRequiredInput,
				"Second attribute value not set",
			)
		}
		if filterInput.Value2, err = inst.parseValue(attrValue2, filterInput.AttributeType); err != nil {
			return filterInput, errors.NewDDBViewError(
				errors.InvalidOption,
				fmt.Sprintf("Value 2 conversion failed %v", err),
			)
		}
	}

	return filterInput, nil
}

func (inst *FilterInputView) GenerateFilterCondition() (expression.ConditionBuilder, error) {
	var filterInput, err = inst.parseInputFields()
	var filterCond = expression.ConditionBuilder{}

	if err != nil {
		return filterCond, err
	}

	var exprName = expression.Name(filterInput.AttributeName)
	var exprVal1 = expression.Value(filterInput.Value1)
	var exprVal2 = expression.Value(filterInput.Value2)

	switch filterInput.Condition {
	case Equals:
		filterCond = exprName.Equal(exprVal1)
	case NotEquals:
		filterCond = exprName.NotEqual(exprVal1)
	case LessThan:
		filterCond = exprName.LessThan(exprVal1)
	case LessThanOrEqual:
		filterCond = exprName.LessThanEqual(exprVal1)
	case GreaterThan:
		filterCond = exprName.GreaterThan(exprVal1)
	case GreaterThanOrEqual:
		filterCond = exprName.GreaterThanEqual(exprVal1)
	case Contains:
		filterCond = exprName.Contains(filterInput.Value1)
	case BeginsWith:
		filterCond = exprName.BeginsWith(filterInput.Value1.(string))
	case Exists:
		filterCond = exprName.AttributeExists()
		return filterCond, nil
	case NotExists:
		filterCond = exprName.AttributeNotExists()
		return filterCond, nil
	case Between:
		filterCond = exprName.Between(exprVal1, exprVal2)
	default:
		return filterCond, errors.NewDDBViewError(
			errors.InvalidOption,
			"Unsupported condition given",
		)
	}

	return filterCond, nil
}

// Summary describes the filter as it is entered, such as `age > 18`. String
// values are quoted.
func (inst *FilterInputView) Summary() string {
	var value = func(input *core.InputField) string {
		var text = strings.TrimSpace(input.GetText())
		if inst.TypeDropDown.Selected() == "string" {
			return strconv.Quote(text)
		}
		return text
	}

	var summary = strings.TrimSpace(inst.AttributeNameInput.GetText()) + " " + inst.ConditionDropDown.SelectedLabel()
	switch inst.valueCount() {
	case 1:
		summary += " " + value(inst.Value1)
	case 2:
		summary += " " + value(inst.Value1) + " and " + value(inst.Value2)
	}
	return summary
}
