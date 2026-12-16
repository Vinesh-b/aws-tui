package dynamodb

import (
	"aws-tui/internal/awsapi"
	"aws-tui/internal/errors"
	"aws-tui/internal/ui/core"
	"encoding/base64"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/expression"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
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

// queryIndex is the table or one of its GSIs or LSIs. The table has no name.
type queryIndex struct {
	name   string
	pkName string
	skName string
	// pkType and skType are the types of the keys, empty when not known
	pkType types.ScalarAttributeType
	skType types.ScalarAttributeType
	// global is set for a GSI, which can't be read with strong consistency
	global bool
}

func newQueryIndex(
	name string, keySchema []types.KeySchemaElement, definitions []types.AttributeDefinition,
) queryIndex {
	var typeOf = func(attrName *string) types.ScalarAttributeType {
		for _, definition := range definitions {
			if aws.ToString(definition.AttributeName) == aws.ToString(attrName) {
				return definition.AttributeType
			}
		}
		return ""
	}

	var index = queryIndex{name: name}
	for _, attr := range keySchema {
		switch attr.KeyType {
		case types.KeyTypeHash:
			index.pkName = aws.ToString(attr.AttributeName)
			index.pkType = typeOf(attr.AttributeName)
		case types.KeyTypeRange:
			index.skName = aws.ToString(attr.AttributeName)
			index.skType = typeOf(attr.AttributeName)
		}
	}
	return index
}

func (inst queryIndex) label() string {
	var name = inst.name
	if len(name) == 0 {
		name = "Table"
	}

	var keys = inst.pkName
	if len(inst.skName) > 0 {
		keys += ", " + inst.skName
	}
	return fmt.Sprintf("%s (%s)", name, keys)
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

// sortKeyFieldWidth fits the longest of the sortKeyChoices
const sortKeyFieldWidth = 11

// sortKeyChoices are the comparisons a query can make on the sort key
var sortKeyChoices = []choice{
	{"eq", "="},
	{"lt", "<"},
	{"lte", "≤"},
	{"gt", ">"},
	{"gte", "≥"},
	{"begins", "begins with"},
}

// sortKeyChoicesFor are the comparisons for a sort key of the type. Only a
// string can be compared by what it begins with.
func sortKeyChoicesFor(keyType types.ScalarAttributeType) []choice {
	if keyType == types.ScalarAttributeTypeN || keyType == types.ScalarAttributeTypeB {
		return slices.DeleteFunc(slices.Clone(sortKeyChoices), func(option choice) bool {
			return option.code == "begins"
		})
	}
	return sortKeyChoices
}

// parseKeyValue is the text as a value of the type of the key, as DynamoDB
// refuses a value of another type. Binary is entered as base64. A key whose
// type isn't known is taken as a string.
func parseKeyValue(name string, text string, keyType types.ScalarAttributeType) (any, error) {
	switch keyType {
	case types.ScalarAttributeTypeN:
		// Go also reads hex, NaN and infinity, which DynamoDB doesn't have
		var _, err = strconv.ParseFloat(text, 64)
		if err != nil || strings.ContainsAny(text, "xXnN_") {
			return nil, errors.NewDDBViewError(
				errors.InvalidOption, fmt.Sprintf("The key %s is a number, which %q is not", name, text),
			)
		}
		// Sent as it is entered, as a float64 can't hold all of its digits
		return attributevalue.Number(text), nil
	case types.ScalarAttributeTypeB:
		var data, err = base64.StdEncoding.DecodeString(text)
		if err != nil {
			return nil, errors.NewDDBViewError(
				errors.InvalidOption, fmt.Sprintf("The key %s is binary, so enter it as base64", name),
			)
		}
		return data, nil
	}
	return text, nil
}

// keySummary is the value of a key as a summary shows it, quoted unless it is
// a number
func keySummary(text string, keyType types.ScalarAttributeType) string {
	if keyType == types.ScalarAttributeTypeN {
		return text
	}
	return strconv.Quote(text)
}

// readChoices are how consistent a scan or query reads
var readChoices = []choice{
	{"eventual", "eventually consistent"},
	{"strong", "strongly consistent"},
}

// readFieldWidth fits the longest of the readChoices
const readFieldWidth = 21

// newReadDropDown chooses how consistent a read is, eventually by default as
// it takes half the capacity
func newReadDropDown(theme *core.AppTheme) *choiceDropDown {
	var dropDown = newChoiceDropDown(theme, "Read ", readFieldWidth)
	dropDown.SetChoices(readChoices, "eventual")
	return dropDown
}

// readOptions are the options to read the index with. A strongly consistent
// read of a GSI is an error, as DynamoDB doesn't have them.
func readOptions(index queryIndex, read *choiceDropDown) (awsapi.DynamoDBReadOptions, error) {
	var options = awsapi.DynamoDBReadOptions{
		IndexName:      index.name,
		ConsistentRead: read.Selected() == "strong",
	}
	if options.ConsistentRead && index.global {
		return awsapi.DynamoDBReadOptions{}, errors.NewDDBViewError(
			errors.InvalidOption,
			fmt.Sprintf("The global secondary index %s can't be read with strong consistency", index.name),
		)
	}
	return options, nil
}

// searchName is the name of the search in its summary, such as
// `Query byEmail (strongly consistent)`
func searchName(operation string, index queryIndex, read *choiceDropDown) string {
	var name = operation
	if len(index.name) > 0 {
		name += " " + index.name
	}
	if read.Selected() == "strong" {
		name += " (" + read.SelectedLabel() + ")"
	}
	return name
}

// runButtonWidth leaves a space on each side of the label
const runButtonWidth = 5

// indexRow puts the index, how it is read and the run button side by side
func indexRow(indexDropDown *core.DropDown, read *choiceDropDown, run *core.Button) *tview.Flex {
	return tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(indexDropDown, 0, 1, true).
		AddItem(tview.NewBox(), 1, 0, false).
		AddItem(read, tview.TaggedStringWidth(read.GetLabel())+readFieldWidth, 0, true).
		AddItem(tview.NewBox(), 1, 0, false).
		AddItem(run, runButtonWidth, 0, true)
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

type DynamoDBQueryInputView struct {
	*tview.Flex
	RunButton *core.Button

	appCtx        *core.AppContext
	filterView    *FilterInputView
	indexDropDown *core.DropDown
	pkInput       *core.InputField
	skInput       *core.InputField
	skComparator  *choiceDropDown
	skRow         *tview.Flex
	readDropDown  *choiceDropDown
	selectedIndex int
	tableName     string
	indexes       []queryIndex
	navigator     *core.ViewNavigation2D
}

func NewDynamoDBQueryInputView(appContext *core.AppContext) *DynamoDBQueryInputView {
	var indexDropDown = core.NewDropDown(appContext.Theme)
	var pkInput = core.NewInputField(appContext.Theme)
	var skInput = core.NewInputField(appContext.Theme)
	var skComparator = newChoiceDropDown(appContext.Theme, "SK ", sortKeyFieldWidth)
	var filterInputView = NewFilterInputView(appContext)
	var runButton = core.NewButton("Run", appContext.Theme)
	var readDropDown = newReadDropDown(appContext.Theme)

	indexDropDown.SetLabel("Index ")
	pkInput.SetLabel("PK ").SetFieldWidth(0)
	skInput.SetFieldWidth(0)
	skComparator.SetChoices(sortKeyChoices, "eq")

	var skRow = tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(skComparator, 0, 0, true).
		AddItem(tview.NewBox(), 1, 0, false).
		AddItem(skInput, 0, 1, true)

	var wrapper = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(indexRow(indexDropDown, readDropDown, runButton), 1, 0, true).
		AddItem(pkInput, 1, 0, true).
		AddItem(skRow, 1, 0, true).
		AddItem(filterInputView, 1, 0, true).
		AddItem(tview.NewBox(), 0, 1, false)
	wrapper.SetBorder(true).SetTitle("Query").SetTitleAlign(tview.AlignLeft)

	var navigator = core.NewViewNavigation2D(wrapper,
		[][]core.View{
			{indexDropDown, readDropDown, runButton},
			{pkInput},
			{skComparator, skInput},
			{filterInputView},
		},
		appContext.App,
	)
	// The partition key is what a query needs first
	navigator.SetFocusedRow(1)

	var view = &DynamoDBQueryInputView{
		Flex:      wrapper,
		RunButton: runButton,

		appCtx:        appContext,
		indexDropDown: indexDropDown,
		pkInput:       pkInput,
		skInput:       skInput,
		skComparator:  skComparator,
		skRow:         skRow,
		readDropDown:  readDropDown,
		filterView:    filterInputView,
		navigator:     navigator,
	}

	view.SetKeySchema(nil)

	return view
}

// selected returns the index the query runs against.
func (inst *DynamoDBQueryInputView) selected() queryIndex {
	if inst.selectedIndex < 0 || inst.selectedIndex >= len(inst.indexes) {
		return queryIndex{}
	}
	return inst.indexes[inst.selectedIndex]
}

func (inst *DynamoDBQueryInputView) selectIndex(idx int) {
	inst.selectedIndex = idx

	var index = inst.selected()
	inst.pkInput.SetLabel(keyLabel("PK", index.pkName))
	var skLabel = keyLabel("SK", index.skName)
	inst.skComparator.SetLabel(skLabel)
	inst.skComparator.SetChoices(sortKeyChoicesFor(index.skType), inst.skComparator.Selected())
	// The label is part of the drop down, so its width changes with the key
	inst.skRow.ResizeItem(inst.skComparator, tview.TaggedStringWidth(skLabel)+sortKeyFieldWidth, 0)
}

func keyLabel(prefix string, name string) string {
	if len(name) == 0 {
		return prefix + " "
	}
	return fmt.Sprintf("%s (%s) ", prefix, name)
}

// SetKeySchema lists the table, its GSIs and then its LSIs as the indexes that
// can be queried. The selected index is kept if the table still has it.
func (inst *DynamoDBQueryInputView) SetKeySchema(description *types.TableDescription) {
	var previous = inst.selected().name
	inst.indexes = tableIndexes(description)
	fillIndexDropDown(inst.indexDropDown, inst.indexes, previous, inst.selectIndex)
}

// tableIndexes are the table, its GSIs and then its LSIs. The table is always
// first, even when its key schema isn't known.
func tableIndexes(description *types.TableDescription) []queryIndex {
	var indexes = []queryIndex{{}}
	if description != nil {
		indexes[0] = newQueryIndex("", description.KeySchema, description.AttributeDefinitions)
		for _, gsi := range description.GlobalSecondaryIndexes {
			var index = newQueryIndex(aws.ToString(gsi.IndexName), gsi.KeySchema, description.AttributeDefinitions)
			index.global = true
			indexes = append(indexes, index)
		}
		for _, lsi := range description.LocalSecondaryIndexes {
			indexes = append(indexes, newQueryIndex(aws.ToString(lsi.IndexName), lsi.KeySchema, description.AttributeDefinitions))
		}
	}
	return indexes
}

// fillIndexDropDown lists the indexes in the drop down and selects the one
// named previous, or the table when there is no such index. onSelect is called
// with the position of each index that is selected. It returns the position of
// the selected index.
func fillIndexDropDown(
	dropDown *core.DropDown, indexes []queryIndex, previous string, onSelect func(int),
) int {
	var selectedIdx = 0
	dropDown.SetOptions(nil, nil)
	for i, index := range indexes {
		dropDown.AddOption(index.label(), func() { onSelect(i) })
		if len(previous) > 0 && index.name == previous {
			selectedIdx = i
		}
	}
	dropDown.SetCurrentOption(selectedIdx)
	return selectedIdx
}

// GetSelectedIndexName is the name of the index to query, empty for the table.
func (inst *DynamoDBQueryInputView) GetSelectedIndexName() string {
	return inst.selected().name
}

// ReadOptions are the index to query and how consistently
func (inst *DynamoDBQueryInputView) ReadOptions() (awsapi.DynamoDBReadOptions, error) {
	return readOptions(inst.selected(), inst.readDropDown)
}

// hasSortKey is true when the index has a sort key and there is a value for it
func (inst *DynamoDBQueryInputView) hasSortKey() bool {
	return len(strings.TrimSpace(inst.skInput.GetText())) > 0 && len(inst.selected().skName) > 0
}

// sortKeyCondition is the condition on the sort key, for when hasSortKey
func (inst *DynamoDBQueryInputView) sortKeyCondition() (expression.KeyConditionBuilder, error) {
	var sk = strings.TrimSpace(inst.skInput.GetText())
	var index = inst.selected()
	var parsed, err = parseKeyValue(index.skName, sk, index.skType)
	if err != nil {
		return expression.KeyConditionBuilder{}, err
	}

	var key = expression.Key(index.skName)
	var value = expression.Value(parsed)
	switch inst.skComparator.Selected() {
	case "lt":
		return key.LessThan(value), nil
	case "lte":
		return key.LessThanEqual(value), nil
	case "gt":
		return key.GreaterThan(value), nil
	case "gte":
		return key.GreaterThanEqual(value), nil
	case "begins":
		return key.BeginsWith(sk), nil
	default:
		return key.Equal(value), nil
	}
}

func (inst *DynamoDBQueryInputView) GenerateQueryExpression() (expression.Expression, error) {
	var pk = strings.TrimSpace(inst.pkInput.GetText())

	if len(pk) == 0 {
		return expression.Expression{}, errors.NewDDBViewError(
			errors.MissingRequiredInput,
			"Partition Key value not provided",
		)
	}

	var index = inst.selected()
	if len(index.pkName) == 0 {
		return expression.Expression{}, errors.NewDDBViewError(
			errors.MissingRequiredInput,
			"Partition Key name not known",
		)
	}

	var pkValue, pkErr = parseKeyValue(index.pkName, pk, index.pkType)
	if pkErr != nil {
		return expression.Expression{}, pkErr
	}
	var keyCond = expression.
		Key(index.pkName).Equal(expression.Value(pkValue))

	if inst.hasSortKey() {
		var skCond, err = inst.sortKeyCondition()
		if err != nil {
			return expression.Expression{}, err
		}
		keyCond = keyCond.And(skCond)
	}

	var exprBuilder = expression.NewBuilder()

	if !inst.filterView.IsEmpty() {
		var filterCond, err = inst.filterView.GenerateFilterCondition()
		if err != nil {
			return expression.Expression{}, fmt.Errorf("Filter: %w", err)
		}
		exprBuilder = exprBuilder.WithFilter(filterCond)
	}

	var expr, err = exprBuilder.
		WithKeyCondition(keyCond).
		Build()
	if err != nil {
		inst.appCtx.Logger.Printf("Failed to build expression for query: %v\n", err)
	}

	return expr, err
}

// Summary describes the query as it is entered, such as
// `Query byEmail: email = "a@b.c", filter: age > 18`
func (inst *DynamoDBQueryInputView) Summary() string {
	var index = inst.selected()
	var summary = searchName("Query", index, inst.readDropDown)

	summary += fmt.Sprintf(": %s = %s", index.pkName, keySummary(strings.TrimSpace(inst.pkInput.GetText()), index.pkType))
	if inst.hasSortKey() {
		summary += fmt.Sprintf(" and %s %s %s",
			index.skName, inst.skComparator.SelectedLabel(), keySummary(strings.TrimSpace(inst.skInput.GetText()), index.skType),
		)
	}

	if !inst.filterView.IsEmpty() {
		summary += ", filter: " + inst.filterView.Summary()
	}
	return summary
}

func (inst *DynamoDBQueryInputView) SetSelectedTable(tableName string) {
	inst.tableName = tableName
}

func (inst *DynamoDBQueryInputView) NavigateWithin(key tcell.Key) bool {
	return inst.navigator.NavigateWithin(key)
}

func (inst *DynamoDBQueryInputView) FocusFrom(key tcell.Key) {
	inst.navigator.FocusFrom(key)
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

	// valuesLine is the part of the line with the values
	valuesLine *tview.Flex
	spacer     *tview.Box
	navigator  *core.ViewNavigation2D
	appCtx     *core.AppContext
}

func NewFilterInputView(appContext *core.AppContext) *FilterInputView {
	var attrNameInput = core.NewInputField(appContext.Theme)
	var typeDropDown = newChoiceDropDown(appContext.Theme, "Type ", 6)
	var conditionDropDown = newChoiceDropDown(appContext.Theme, "Condition ", 11)
	var value1Input = core.NewInputField(appContext.Theme)
	var value2Input = core.NewInputField(appContext.Theme)

	attrNameInput.SetLabel("Filter ")
	value1Input.SetLabel("Value ")
	value2Input.SetLabel("and ")

	var spacerView = tview.NewBox()
	var valuesLine = tview.NewFlex().SetDirection(tview.FlexColumn)
	var wrapper = tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(attrNameInput, 0, 1, true).
		AddItem(spacerView, 1, 0, false).
		AddItem(typeDropDown, 11, 0, true).
		AddItem(spacerView, 1, 0, false).
		AddItem(conditionDropDown, 21, 0, true).
		AddItem(spacerView, 1, 0, false).
		AddItem(valuesLine, 0, 1, true)

	var view = &FilterInputView{
		Flex:               wrapper,
		AttributeNameInput: attrNameInput,
		TypeDropDown:       typeDropDown,
		ConditionDropDown:  conditionDropDown,
		Value1:             value1Input,
		Value2:             value2Input,

		valuesLine: valuesLine,
		spacer:     spacerView,
		navigator:  core.NewViewNavigation2D(wrapper, nil, appContext.App),
		appCtx:     appContext,
	}

	typeDropDown.onChange = func(string) { view.listConditions() }
	conditionDropDown.onChange = func(string) { view.showValueInputs() }
	typeDropDown.SetChoices(typeChoices, "string")

	return view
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
	var row = []core.View{inst.AttributeNameInput, inst.TypeDropDown, inst.ConditionDropDown}
	// Two values get twice the room of one
	var proportion = 1

	inst.valuesLine.Clear()
	var cond, _ = DynamoDBConditionFromString(inst.ConditionDropDown.Selected())
	switch cond {
	case Exists, NotExists:
		inst.valuesLine.AddItem(inst.spacer, 0, 1, false)
	case Between:
		inst.valuesLine.
			AddItem(inst.Value1, 0, 1, false).
			AddItem(inst.spacer, 1, 0, false).
			AddItem(inst.Value2, 0, 1, false)
		row = append(row, inst.Value1, inst.Value2)
		proportion = 2
	default:
		inst.valuesLine.AddItem(inst.Value1, 0, 1, false)
		row = append(row, inst.Value1)
	}
	inst.ResizeItem(inst.valuesLine, 0, proportion)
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

type DynamoDBScanInputView struct {
	*tview.Flex
	RunButton *core.Button

	appCtx                   *core.AppContext
	filterInputViews         [3]*FilterInputView
	projectedAttributesInput *core.InputField
	tableName                string
	indexDropDown            *core.DropDown
	readDropDown             *choiceDropDown
	indexes                  []queryIndex
	selectedIndex            int
	navigator                *core.ViewNavigation2D
}

func NewDynamoDBScanInputView(appContext *core.AppContext) *DynamoDBScanInputView {
	var filterInputViews = [3]*FilterInputView{
		NewFilterInputView(appContext),
		NewFilterInputView(appContext),
		NewFilterInputView(appContext),
	}

	var runButton = core.NewButton("Run", appContext.Theme)
	var indexDropDown = core.NewDropDown(appContext.Theme)
	indexDropDown.SetLabel("Index ")
	var readDropDown = newReadDropDown(appContext.Theme)
	var projAttrInput = core.NewInputField(appContext.Theme)
	projAttrInput.
		SetLabel("Attribute Projection ").
		SetPlaceholder("id,timestamp,name")

	var wrapper = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(indexRow(indexDropDown, readDropDown, runButton), 1, 0, false).
		AddItem(projAttrInput, 1, 0, false)

	for _, view := range filterInputViews {
		wrapper.AddItem(view, 1, 0, true)
	}

	wrapper.AddItem(tview.NewBox(), 0, 1, false)
	wrapper.SetBorder(true).SetTitle("Scan").SetTitleAlign(tview.AlignLeft)

	var navigator = core.NewViewNavigation2D(wrapper,
		[][]core.View{
			{indexDropDown, readDropDown, runButton},
			{projAttrInput},
			{filterInputViews[0]},
			{filterInputViews[1]},
			{filterInputViews[2]},
		},
		appContext.App,
	)
	// The first filter is what a scan needs first
	navigator.SetFocusedRow(2)

	var view = &DynamoDBScanInputView{
		Flex:      wrapper,
		RunButton: runButton,

		appCtx:                   appContext,
		filterInputViews:         filterInputViews,
		projectedAttributesInput: projAttrInput,
		tableName:                "",
		indexDropDown:            indexDropDown,
		readDropDown:             readDropDown,
		navigator:                navigator,
	}

	view.SetKeySchema(nil)

	return view
}

// SetKeySchema lists the table, its GSIs and then its LSIs as the indexes that
// can be scanned. The selected index is kept if the table still has it.
func (inst *DynamoDBScanInputView) SetKeySchema(description *types.TableDescription) {
	var previous = inst.GetSelectedIndexName()
	inst.indexes = tableIndexes(description)
	inst.selectedIndex = fillIndexDropDown(inst.indexDropDown, inst.indexes, previous, func(i int) {
		inst.selectedIndex = i
	})
}

// GetSelectedIndexName is the name of the index to scan, empty for the table.
func (inst *DynamoDBScanInputView) GetSelectedIndexName() string {
	return inst.selected().name
}

// selected returns the index the scan reads.
func (inst *DynamoDBScanInputView) selected() queryIndex {
	if inst.selectedIndex < 0 || inst.selectedIndex >= len(inst.indexes) {
		return queryIndex{}
	}
	return inst.indexes[inst.selectedIndex]
}

// ReadOptions are the index to scan and how consistently
func (inst *DynamoDBScanInputView) ReadOptions() (awsapi.DynamoDBReadOptions, error) {
	return readOptions(inst.selected(), inst.readDropDown)
}

// GenerateScanExpression joins the filters that are filled in with AND. A
// filter left empty is skipped, and one filled in wrongly is an error. With no
// filters and no projection, the scan reads every attribute of every item.
func (inst *DynamoDBScanInputView) GenerateScanExpression() (expression.Expression, error) {
	var filterCond expression.ConditionBuilder
	for i, filterView := range inst.filterInputViews {
		if filterView.IsEmpty() {
			continue
		}
		var cond, err = filterView.GenerateFilterCondition()
		if err != nil {
			return expression.Expression{}, fmt.Errorf("Filter %d: %w", i+1, err)
		}
		if filterCond.IsSet() {
			filterCond = filterCond.And(cond)
		} else {
			filterCond = cond
		}
	}

	var exprBuilder = expression.NewBuilder()
	var hasExpression = false

	if filterCond.IsSet() {
		exprBuilder = exprBuilder.WithFilter(filterCond)
		hasExpression = true
	}

	if names := inst.projectedAttributes(); len(names) > 0 {
		var nameBuilders = []expression.NameBuilder{}
		for _, attr := range names {
			nameBuilders = append(nameBuilders, expression.Name(attr))
		}
		var projection = expression.NamesList(nameBuilders[0], nameBuilders[1:]...)
		exprBuilder = exprBuilder.WithProjection(projection)
		hasExpression = true
	}

	if !hasExpression {
		return expression.Expression{}, nil
	}

	var expr, err = exprBuilder.Build()
	if err != nil {
		return expression.Expression{}, errors.WrapDynamoDBSearchError(
			err, errors.FailedToBuildExpression, "Failed to build Scan expression",
		)
	}

	return expr, nil
}

// projectedAttributes are the names of the attributes to read, none for all
func (inst *DynamoDBScanInputView) projectedAttributes() []string {
	var projectionText = strings.TrimSpace(inst.projectedAttributesInput.GetText())
	if len(projectionText) == 0 {
		return nil
	}
	var names = strings.Split(projectionText, ",")
	if len(names[0]) == 0 {
		return nil
	}
	return names
}

// Summary describes the scan as it is entered, such as
// `Scan byTeam: age > 18 and name exists, attributes: id,name`
func (inst *DynamoDBScanInputView) Summary() string {
	var summary = searchName("Scan", inst.selected(), inst.readDropDown)

	var parts []string
	var filters []string
	for _, filterView := range inst.filterInputViews {
		if !filterView.IsEmpty() {
			filters = append(filters, filterView.Summary())
		}
	}
	if len(filters) > 0 {
		parts = append(parts, strings.Join(filters, " and "))
	}
	if names := inst.projectedAttributes(); len(names) > 0 {
		parts = append(parts, "attributes: "+strings.Join(names, ","))
	}

	if len(parts) > 0 {
		summary += ": " + strings.Join(parts, ", ")
	}
	return summary
}

func (inst *DynamoDBScanInputView) SetSelectedTable(tableName string) {
	inst.tableName = tableName
}

func (inst *DynamoDBScanInputView) NavigateWithin(key tcell.Key) bool {
	return inst.navigator.NavigateWithin(key)
}

func (inst *DynamoDBScanInputView) FocusFrom(key tcell.Key) {
	inst.navigator.FocusFrom(key)
}
