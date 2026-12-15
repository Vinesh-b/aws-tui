package dynamodb

import (
	"aws-tui/internal/errors"
	"aws-tui/internal/ui/core"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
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
}

func newQueryIndex(name string, keySchema []types.KeySchemaElement) queryIndex {
	var index = queryIndex{name: name}
	for _, attr := range keySchema {
		switch attr.KeyType {
		case types.KeyTypeHash:
			index.pkName = aws.ToString(attr.AttributeName)
		case types.KeyTypeRange:
			index.skName = aws.ToString(attr.AttributeName)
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

type DynamoDBQueryInputView struct {
	*tview.Flex
	QueryDoneButton   *core.Button
	QueryCancelButton *core.Button

	appCtx            *core.AppContext
	filterView        *FilterInputView
	indexDropDown     *core.DropDown
	pkInput           *core.InputField
	skInput           *core.InputField
	skComparatorInput *core.InputField
	selectedIndex     int
	tableName         string
	indexes           []queryIndex
	navigator         *core.ViewNavigation2D
}

func NewDynamoDBQueryInputView(appContext *core.AppContext) *DynamoDBQueryInputView {
	var indexDropDown = core.NewDropDown(appContext.Theme)
	var pkInput = core.NewInputField(appContext.Theme)
	var skInput = core.NewInputField(appContext.Theme)
	var skComparitorInput = core.NewInputField(appContext.Theme)
	var filterInputView = NewFilterInputView(appContext)
	var doneButton = core.NewButton("Done", appContext.Theme)
	var cancelButton = core.NewButton("Cancel", appContext.Theme)

	indexDropDown.SetLabel("Index ")
	pkInput.SetLabel("PK ").SetFieldWidth(0)
	skInput.SetLabel("SK ").SetFieldWidth(0)
	skComparitorInput.SetLabel("Comparator ").SetFieldWidth(8)

	var wrapper = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(indexDropDown, 1, 0, true).
		AddItem(tview.NewBox(), 1, 0, true).
		AddItem(pkInput, 1, 0, true).
		AddItem(tview.NewBox(), 1, 0, true).
		AddItem(
			tview.NewFlex().SetDirection(tview.FlexColumn).
				AddItem(skComparitorInput, 19, 0, true).
				AddItem(tview.NewBox(), 1, 0, true).
				AddItem(skInput, 0, 1, true),
			0, 1, true,
		).
		AddItem(filterInputView, 2, 0, true).
		AddItem(
			tview.NewFlex().SetDirection(tview.FlexColumn).
				AddItem(doneButton, 0, 1, true).
				AddItem(tview.NewBox(), 1, 0, true).
				AddItem(cancelButton, 0, 1, true),
			1, 0, true,
		)

	var navigator = core.NewViewNavigation2D(wrapper,
		[][]core.View{
			{indexDropDown},
			{pkInput},
			{skComparitorInput, skInput},
			{filterInputView},
			{doneButton, cancelButton},
		},
		appContext.App,
	)

	var view = &DynamoDBQueryInputView{
		Flex:              wrapper,
		QueryDoneButton:   doneButton,
		QueryCancelButton: cancelButton,

		appCtx:            appContext,
		indexDropDown:     indexDropDown,
		pkInput:           pkInput,
		skInput:           skInput,
		skComparatorInput: skComparitorInput,
		filterView:        filterInputView,
		navigator:         navigator,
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
	inst.skInput.SetLabel(keyLabel("SK", index.skName))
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
		indexes[0] = newQueryIndex("", description.KeySchema)
		for _, gsi := range description.GlobalSecondaryIndexes {
			indexes = append(indexes, newQueryIndex(aws.ToString(gsi.IndexName), gsi.KeySchema))
		}
		for _, lsi := range description.LocalSecondaryIndexes {
			indexes = append(indexes, newQueryIndex(aws.ToString(lsi.IndexName), lsi.KeySchema))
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

func (inst *DynamoDBQueryInputView) GenerateQueryExpression() (expression.Expression, error) {
	var pk = strings.TrimSpace(inst.pkInput.GetText())
	var sk = strings.TrimSpace(inst.skInput.GetText())
	var comp = strings.TrimSpace(strings.ToLower(inst.skComparatorInput.GetText()))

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

	var keyCond = expression.
		Key(index.pkName).Equal(expression.Value(pk))

	if len(sk) > 0 && len(index.skName) > 0 && len(comp) > 0 {
		switch comp {
		case "eq":
			keyCond = keyCond.And(expression.
				Key(index.skName).
				Equal(expression.Value(sk)),
			)
		case "lt":
			keyCond = keyCond.And(expression.
				Key(index.skName).
				LessThan(expression.Value(sk)),
			)
		case "gt":
			keyCond = keyCond.And(expression.
				Key(index.skName).
				GreaterThan(expression.Value(sk)),
			)
		case "lte":
			keyCond = keyCond.And(expression.
				Key(index.skName).
				LessThanEqual(expression.Value(sk)),
			)
		case "gte":
			keyCond = keyCond.And(expression.
				Key(index.skName).
				GreaterThanEqual(expression.Value(sk)),
			)
		case "begins":
			keyCond = keyCond.And(expression.
				Key(index.skName).
				BeginsWith(sk),
			)
		default:
			return expression.Expression{}, errors.NewDDBViewError(
				errors.InvalidOption,
				"Invalid condition",
			)
		}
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

func (inst *DynamoDBQueryInputView) SetSelectedTable(tableName string) {
	inst.tableName = tableName
}

type FloatingDDBQueryInputView struct {
	*tview.Flex
	Input *DynamoDBQueryInputView
}

func NewFloatingDDBQueryInputView(appContext *core.AppContext) *FloatingDDBQueryInputView {
	var queryView = NewDynamoDBQueryInputView(appContext)
	return &FloatingDDBQueryInputView{
		Flex:  core.FloatingView("Query", queryView, 70, 12),
		Input: queryView,
	}
}

func (inst *FloatingDDBQueryInputView) GetLastFocusedView() tview.Primitive {
	return inst.Input.navigator.GetLastFocusedView()
}

type FilterInput struct {
	AttributeName string
	AttributeType DynamoDBDataType
	Condition     DynamoDBCondition
	Value1        any
	Value2        any
}

type FilterInputView struct {
	*tview.Flex
	AttributeNameInput *core.InputField
	AttributeTypeInput *core.InputField
	Condition          *core.InputField
	Value1             *core.InputField
	Value2             *core.InputField

	navigator *core.ViewNavigation2D
	appCtx    *core.AppContext
}

func NewFilterInputView(appContext *core.AppContext) *FilterInputView {
	var attrNameInput = core.NewInputField(appContext.Theme)
	var attrTypeInput = core.NewInputField(appContext.Theme)
	var conditionInput = core.NewInputField(appContext.Theme)
	var value1Input = core.NewInputField(appContext.Theme)
	var value2Input = core.NewInputField(appContext.Theme)

	attrNameInput.SetLabel("Attribute ")
	attrTypeInput.SetLabel("Type ")
	conditionInput.SetLabel("Condition ")
	value1Input.SetLabel("Value ")
	value2Input.SetLabel("Value ")

	var spacerView = tview.NewBox()
	var line2View = tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(spacerView, 0, 1, false)
	var line1View = tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(attrNameInput, 0, 1, true).
		AddItem(spacerView, 1, 0, false).
		AddItem(attrTypeInput, 13, 0, true).
		AddItem(spacerView, 1, 0, false).
		AddItem(conditionInput, 18, 0, true)

	var wrapper = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(line1View, 1, 0, true).
		AddItem(line2View, 1, 0, true)

	var navigator = core.NewViewNavigation2D(wrapper,
		[][]core.View{
			{attrNameInput, attrTypeInput, conditionInput},
		},
		appContext.App,
	)

	conditionInput.SetDoneFunc(func(key tcell.Key) {
		var condValue = conditionInput.GetText()
		line2View.Clear()
		var firstRow = []core.View{attrNameInput, attrTypeInput, conditionInput}

		// Read the same way as when the filter is parsed
		var cond, _ = DynamoDBConditionFromString(strings.TrimSpace(strings.ToLower(condValue)))

		switch cond {
		case Exists, NotExists:
			navigator.UpdateOrderedViews([][]core.View{firstRow}, 0)
			line2View.AddItem(spacerView, 0, 1, false)
		case Between:
			line2View.
				AddItem(value1Input, 0, 1, false).
				AddItem(spacerView, 1, 0, false).
				AddItem(value2Input, 0, 1, false)
			navigator.UpdateOrderedViews([][]core.View{firstRow, {value1Input, value2Input}}, 0)
		default:
			navigator.UpdateOrderedViews([][]core.View{firstRow, {value1Input}}, 0)
			line2View.AddItem(value1Input, 0, 1, false)
		}
		navigator.SetFocusedRow(0)
	})

	return &FilterInputView{
		Flex:               wrapper,
		AttributeNameInput: attrNameInput,
		AttributeTypeInput: attrTypeInput,
		Condition:          conditionInput,
		Value1:             value1Input,
		Value2:             value2Input,

		appCtx:    appContext,
		navigator: navigator,
	}
}

func (inst *FilterInputView) NavigateWithin(key tcell.Key) bool {
	return inst.navigator.NavigateWithin(key)
}

func (inst *FilterInputView) FocusFrom(key tcell.Key) {
	inst.navigator.FocusFrom(key)
}

// IsEmpty is true when none of the fields of the filter are filled in, so
// there is no filter to apply.
func (inst *FilterInputView) IsEmpty() bool {
	for _, input := range []*core.InputField{
		inst.AttributeNameInput, inst.AttributeTypeInput, inst.Condition, inst.Value1, inst.Value2,
	} {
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
	var attrType = strings.ToLower(inst.AttributeTypeInput.GetText())
	var attrValue1 = strings.TrimSpace(inst.Value1.GetText())
	var attrValue2 = strings.TrimSpace(inst.Value2.GetText())
	var cond = strings.TrimSpace(strings.ToLower(inst.Condition.GetText()))

	var err error = nil
	var filterInput = FilterInput{}

	if filterInput.AttributeName = attrName; len(attrName) == 0 {
		return filterInput, errors.NewDDBViewError(
			errors.MissingRequiredInput,
			"Attribute name not set",
		)
	}

	if filterInput.AttributeType, err = DynamoDBDataTypeString(attrType); err != nil {
		return filterInput, err
	}

	if filterInput.Condition, err = DynamoDBConditionFromString(cond); err != nil {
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

type DynamoDBScanInputView struct {
	*tview.Flex
	ScanDoneButton   *core.Button
	ScanCancelButton *core.Button

	appCtx                   *core.AppContext
	filterInputViews         [3]*FilterInputView
	projectedAttributesInput *core.InputField
	projectedAttributes      []string
	tableName                string
	indexDropDown            *core.DropDown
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

	var separater = tview.NewBox()
	var doneButton = core.NewButton("Done", appContext.Theme)
	var cancelButton = core.NewButton("Cancel", appContext.Theme)
	var indexDropDown = core.NewDropDown(appContext.Theme)
	indexDropDown.SetLabel("Index ")
	var projAttrInput = core.NewInputField(appContext.Theme)
	projAttrInput.
		SetLabel("Attribute Projection ").
		SetPlaceholder("id,timestamp,name")

	var wrapper = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(indexDropDown, 1, 0, false).
		AddItem(separater, 0, 1, false).
		AddItem(projAttrInput, 1, 0, false).
		AddItem(separater, 0, 1, false)

	for _, view := range filterInputViews {
		wrapper.
			AddItem(view, 2, 0, true).
			AddItem(separater, 0, 1, false)
	}

	wrapper.AddItem(
		tview.NewFlex().SetDirection(tview.FlexColumn).
			AddItem(doneButton, 0, 1, true).
			AddItem(separater, 1, 0, false).
			AddItem(cancelButton, 0, 1, true),
		1, 0, true,
	)

	var navigator = core.NewViewNavigation2D(wrapper,
		[][]core.View{
			{indexDropDown},
			{projAttrInput},
			{filterInputViews[0]},
			{filterInputViews[1]},
			{filterInputViews[2]},
			{doneButton, cancelButton},
		},
		appContext.App,
	)

	var view = &DynamoDBScanInputView{
		Flex:             wrapper,
		ScanDoneButton:   doneButton,
		ScanCancelButton: cancelButton,

		appCtx:                   appContext,
		filterInputViews:         filterInputViews,
		projectedAttributesInput: projAttrInput,
		projectedAttributes:      nil,
		tableName:                "",
		indexDropDown:            indexDropDown,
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
	if inst.selectedIndex < 0 || inst.selectedIndex >= len(inst.indexes) {
		return ""
	}
	return inst.indexes[inst.selectedIndex].name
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

	var projectionText = strings.TrimSpace(inst.projectedAttributesInput.GetText())
	if atterStrings := strings.Split(projectionText, ","); len(atterStrings[0]) > 0 {
		var names = []expression.NameBuilder{}
		for _, attr := range atterStrings {
			names = append(names, expression.Name(attr))
		}
		var projection = expression.NamesList(names[0], names[1:]...)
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

func (inst *DynamoDBScanInputView) SetSelectedTable(tableName string) {
	inst.tableName = tableName
}

type FloatingDDBScanInputView struct {
	*tview.Flex
	Input *DynamoDBScanInputView
}

func NewFloatingDDBScanInputView(appContext *core.AppContext) *FloatingDDBScanInputView {
	var scanView = NewDynamoDBScanInputView(appContext)
	return &FloatingDDBScanInputView{
		Flex:  core.FloatingView("Scan", scanView, 70, 13),
		Input: scanView,
	}
}

func (inst *FloatingDDBScanInputView) GetLastFocusedView() tview.Primitive {
	return inst.Input.navigator.GetLastFocusedView()
}

func (inst *FloatingDDBQueryInputView) NavigateWithin(key tcell.Key) bool {
	return inst.Input.navigator.NavigateWithin(key)
}

func (inst *FloatingDDBQueryInputView) FocusFrom(key tcell.Key) {
	inst.Input.navigator.FocusFrom(key)
}

func (inst *FloatingDDBScanInputView) NavigateWithin(key tcell.Key) bool {
	return inst.Input.navigator.NavigateWithin(key)
}

func (inst *FloatingDDBScanInputView) FocusFrom(key tcell.Key) {
	inst.Input.navigator.FocusFrom(key)
}
