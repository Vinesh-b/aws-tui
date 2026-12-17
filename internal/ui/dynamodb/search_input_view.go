package dynamodb

import (
	"aws-tui/internal/awsapi"
	"aws-tui/internal/errors"
	"aws-tui/internal/ui/core"
	"fmt"
	"slices"
	"strings"

	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/expression"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// The widths of the columns of the form: the label, the attribute, how it is
// compared, the values, which take the room left, and the type
const (
	formLabelWidth      = 9
	attributeFieldWidth = 19
	conditionFieldWidth = 11
	typeFieldWidth      = 6
)

// saveButtonWidth leaves a space on each side of the label
const saveButtonWidth = 6

// orderFieldWidth fits the longest of the orderChoices
const orderFieldWidth = 10

// orderChoices are the orders of the sort key a query can read in
var orderChoices = []choice{
	{"asc", "ascending"},
	{"desc", "descending"},
}

// formLine is a line of the form with a view in each column
func formLine(attribute, condition, values, valueType tview.Primitive) *tview.Flex {
	return tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(attribute, formLabelWidth+attributeFieldWidth, 0, true).
		AddItem(tview.NewBox(), 1, 0, false).
		AddItem(condition, conditionFieldWidth, 0, true).
		AddItem(tview.NewBox(), 1, 0, false).
		AddItem(values, 0, 1, true).
		AddItem(tview.NewBox(), 1, 0, false).
		AddItem(valueType, typeFieldWidth, 0, true)
}

// keyLabel is the label of a key and its name, which take the columns of the
// label and the attribute
func keyLabel(prefix string, name string) string {
	if runes := []rune(name); len(runes) > attributeFieldWidth {
		name = string(runes[:attributeFieldWidth-1]) + "…"
	}
	return tview.Escape(fmt.Sprintf("%-*s%-*s", formLabelWidth, prefix, attributeFieldWidth, name))
}

// keyTypeName is the type of a key as the types of filters are named
func keyTypeName(keyType types.ScalarAttributeType) string {
	switch keyType {
	case types.ScalarAttributeTypeS:
		return "string"
	case types.ScalarAttributeTypeN:
		return "number"
	case types.ScalarAttributeTypeB:
		return "binary"
	}
	return ""
}

// valueInputs are the inputs of the values a condition takes, side by side
type valueInputs struct {
	*tview.Flex
	first  *core.InputField
	second *core.InputField
}

func newValueInputs(theme *core.AppTheme) *valueInputs {
	var view = &valueInputs{
		Flex:   tview.NewFlex().SetDirection(tview.FlexColumn),
		first:  core.NewInputField(theme),
		second: core.NewInputField(theme),
	}
	view.first.SetPlaceholder("value")
	view.second.SetLabel("and ").SetPlaceholder("value")
	return view
}

// Show shows as many inputs as there are values, and returns them
func (inst *valueInputs) Show(count int) []*core.InputField {
	inst.Clear()
	switch count {
	case 0:
		inst.AddItem(tview.NewBox(), 0, 1, false)
		return nil
	case 1:
		inst.AddItem(inst.first, 0, 1, true)
		return []*core.InputField{inst.first}
	}
	inst.
		AddItem(inst.first, 0, 1, true).
		AddItem(tview.NewBox(), 1, 0, false).
		AddItem(inst.second, 0, 1, true)
	return []*core.InputField{inst.first, inst.second}
}

// searchRow is a line of the form, with the views in it that can be focused
type searchRow struct {
	line  tview.Primitive
	views []core.View
}

// DynamoDBSearchInputView is the form of a search. With a value for the
// partition key it is a query, and without one a scan, which its border names.
// There is always an empty filter at the end to fill in, and the lines scroll
// when they don't fit.
type DynamoDBSearchInputView struct {
	*tview.Flex

	appCtx        *core.AppContext
	indexDropDown *core.DropDown
	readDropDown  *choiceDropDown
	orderDropDown *choiceDropDown
	indexLine     *tview.Flex
	pkInput       *core.InputField
	pkType        *tview.TextView
	pkLine        *tview.Flex
	skComparator  *choiceDropDown
	skValues      *valueInputs
	skInput       *core.InputField
	skType        *tview.TextView
	skLine        *tview.Flex
	filters       []*FilterInputView
	// projectedAttributesInput are the attributes to read, all when empty
	projectedAttributesInput *core.InputField
	// nameInput is the name to save the search as
	nameInput  *core.InputField
	saveButton *core.Button
	saveLine   *tview.Flex

	indexes       []queryIndex
	selectedIndex int
	guessType     func(attribute string) (code string, ok bool)
	rows          []searchRow
	// firstRow is the first row in view when they don't all fit
	firstRow  int
	navigator *core.ViewNavigation2D
}

func NewDynamoDBSearchInputView(appContext *core.AppContext) *DynamoDBSearchInputView {
	var theme = appContext.Theme
	var wrapper = tview.NewFlex().SetDirection(tview.FlexRow)
	wrapper.SetBorder(true).SetTitle("Search").SetTitleAlign(tview.AlignLeft)

	var newTypeView = func() *tview.TextView {
		return tview.NewTextView().SetTextColor(theme.PlaceholderTextColour)
	}
	var skValues = newValueInputs(theme)

	var view = &DynamoDBSearchInputView{
		Flex: wrapper,

		appCtx:                   appContext,
		indexDropDown:            core.NewDropDown(theme),
		readDropDown:             newReadDropDown(theme),
		orderDropDown:            newChoiceDropDown(theme, "Order ", orderFieldWidth),
		indexLine:                tview.NewFlex().SetDirection(tview.FlexColumn),
		pkInput:                  core.NewInputField(theme),
		pkType:                   newTypeView(),
		skComparator:             newChoiceDropDown(theme, "", conditionFieldWidth),
		skValues:                 skValues,
		skInput:                  skValues.first,
		skType:                   newTypeView(),
		projectedAttributesInput: core.NewInputField(theme),
		nameInput:                core.NewInputField(theme),
		saveButton:               core.NewButton("Save", theme),
		guessType:                func(string) (string, bool) { return "", false },
		navigator:                core.NewViewNavigation2D(wrapper, nil, appContext.App),
	}

	view.indexDropDown.SetLabel("Index").SetLabelWidth(formLabelWidth)
	view.orderDropDown.SetChoices(orderChoices, "asc")
	view.projectedAttributesInput.SetLabel("Show").SetLabelWidth(formLabelWidth)
	view.projectedAttributesInput.SetPlaceholder("all attributes, or names such as id,name")

	view.nameInput.SetLabel("Save as").SetLabelWidth(formLabelWidth)
	view.nameInput.SetPlaceholder("name")
	view.saveLine = tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(view.nameInput, 0, 1, true).
		AddItem(tview.NewBox(), 1, 0, false).
		AddItem(view.saveButton, saveButtonWidth, 0, true)

	// The = is in the column of the conditions, as the only one a key can have
	view.pkInput.SetLabelWidth(formLabelWidth + attributeFieldWidth + conditionFieldWidth + 2)
	view.pkInput.SetPlaceholder("value, or empty to scan")
	view.pkLine = tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(view.pkInput, 0, 1, true).
		AddItem(tview.NewBox(), 1, 0, false).
		AddItem(view.pkType, typeFieldWidth, 0, false)

	view.skComparator.SetLabelWidth(formLabelWidth + attributeFieldWidth + 1)
	view.skLine = tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(view.skComparator, formLabelWidth+attributeFieldWidth+1+conditionFieldWidth, 0, true).
		AddItem(tview.NewBox(), 1, 0, false).
		AddItem(skValues, 0, 1, true).
		AddItem(tview.NewBox(), 1, 0, false).
		AddItem(view.skType, typeFieldWidth, 0, false)

	view.skComparator.onChange = func(string) { view.arrange() }
	view.pkInput.SetChangedFunc(func(string) { view.arrange() })
	view.filters = []*FilterInputView{view.newFilter()}
	view.SetKeySchema(nil)
	// The partition key is first, as it makes the search a query
	view.navigator.SetFocusedRow(view.rowOf(view.pkInput))

	return view
}

// SetGuessTypeFunc sets how the type of an attribute is found, to select it
// for the filters on the attribute
func (inst *DynamoDBSearchInputView) SetGuessTypeFunc(guess func(attribute string) (code string, ok bool)) {
	inst.guessType = guess
}

func (inst *DynamoDBSearchInputView) newFilter() *FilterInputView {
	var filter = NewFilterInputView(inst.appCtx)
	if len(inst.filters) > 0 {
		filter.AttributeNameInput.SetLabel("  and")
	}
	filter.guessType = func(attribute string) (string, bool) { return inst.guessType(attribute) }
	filter.onChange = inst.keepOneEmptyFilter
	return filter
}

// keepOneEmptyFilter keeps a single empty filter after the ones filled in. The
// one the focus is in is not taken away.
func (inst *DynamoDBSearchInputView) keepOneEmptyFilter() {
	for len(inst.filters) > 1 {
		var last = inst.filters[len(inst.filters)-1]
		if !last.IsEmpty() || last.HasFocus() || !inst.filters[len(inst.filters)-2].IsEmpty() {
			break
		}
		inst.filters = inst.filters[:len(inst.filters)-1]
	}
	if !inst.filters[len(inst.filters)-1].IsEmpty() {
		inst.filters = append(inst.filters, inst.newFilter())
	}
	inst.arrange()
}

// arrange lists the lines of the form that the search has, and the views in
// them to move through. The order is only for a query on an index with a sort
// key, and an index without one has no line for it.
func (inst *DynamoDBSearchInputView) arrange() {
	var index = inst.selected()
	var indexViews = []core.View{inst.indexDropDown, inst.readDropDown}

	inst.indexLine.Clear().
		AddItem(inst.indexDropDown, 0, 1, true).
		AddItem(tview.NewBox(), 1, 0, false).
		AddItem(inst.readDropDown, tview.TaggedStringWidth(inst.readDropDown.GetLabel())+readFieldWidth, 0, true)
	if inst.isOrdered() {
		indexViews = append(indexViews, inst.orderDropDown)
		inst.indexLine.
			AddItem(tview.NewBox(), 1, 0, false).
			AddItem(inst.orderDropDown, tview.TaggedStringWidth(inst.orderDropDown.GetLabel())+orderFieldWidth, 0, true)
	}

	var rows = []searchRow{
		{inst.indexLine, indexViews},
		{inst.pkLine, []core.View{inst.pkInput}},
	}
	if len(index.skName) > 0 {
		var skViews = []core.View{inst.skComparator}
		for _, input := range inst.skValues.Show(inst.sortKeyValueCount()) {
			skViews = append(skViews, input)
		}
		rows = append(rows, searchRow{inst.skLine, skViews})
	}
	for _, filter := range inst.filters {
		rows = append(rows, searchRow{filter, []core.View{filter}})
	}
	rows = append(rows,
		searchRow{inst.projectedAttributesInput, []core.View{inst.projectedAttributesInput}},
		searchRow{inst.saveLine, []core.View{inst.nameInput, inst.saveButton}},
	)

	inst.setRows(rows)
}

// setRows shows the rows, with the one that had the focus last still the one
// to focus first
func (inst *DynamoDBSearchInputView) setRows(rows []searchRow) {
	var changed = !slices.EqualFunc(inst.rows, rows, func(a, b searchRow) bool {
		return a.line == b.line && slices.Equal(a.views, b.views)
	})
	if !changed {
		return
	}

	var lastFocused = inst.navigator.GetLastFocusedView()
	inst.rows = rows
	inst.showRows(0, len(rows))

	var ordered = make([][]core.View, len(rows))
	for i, row := range rows {
		ordered[i] = row.views
	}
	inst.navigator.UpdateOrderedViews(ordered, 0)

	var focusedRow = inst.rowOf(lastFocused)
	if focusedRow < 0 {
		focusedRow = inst.rowOf(inst.pkInput)
	}
	inst.navigator.SetFocusedRow(focusedRow)
}

// rowOf is the row the view is in, or -1
func (inst *DynamoDBSearchInputView) rowOf(view tview.Primitive) int {
	return slices.IndexFunc(inst.rows, func(row searchRow) bool {
		return slices.ContainsFunc(row.views, func(other core.View) bool { return other == view })
	})
}

func (inst *DynamoDBSearchInputView) showRows(from int, to int) {
	inst.Clear()
	for _, row := range inst.rows[from:to] {
		inst.AddItem(row.line, 1, 0, true)
	}
	inst.AddItem(tview.NewBox(), 0, 1, false)
}

// Draw scrolls the rows to keep the focused one in view, and names the search
// and the key that runs it on the border
func (inst *DynamoDBSearchInputView) Draw(screen tcell.Screen) {
	var _, _, _, height = inst.GetInnerRect()
	var count = min(max(height, 0), len(inst.rows))
	var focused = slices.IndexFunc(inst.rows, func(row searchRow) bool { return row.line.HasFocus() })
	if focused >= 0 && count > 0 {
		inst.firstRow = min(inst.firstRow, focused)
		inst.firstRow = max(inst.firstRow, focused-count+1)
	}
	inst.firstRow = min(inst.firstRow, len(inst.rows)-count)
	if count > 0 {
		inst.showRows(inst.firstRow, inst.firstRow+count)
	}

	var title = "Search"
	if inst.firstRow > 0 {
		title += " ⇡"
	}
	if inst.firstRow+count < len(inst.rows) {
		title += " ⇣"
	}
	inst.SetTitle(title)
	inst.Flex.Draw(screen)

	var x, y, width, _ = inst.GetRect()
	var room = width - tview.TaggedStringWidth(title) - 3
	if room > 0 {
		var hint = tview.Escape(inst.operationHint())
		tview.Print(screen, hint, x+width-1-room, y, room, tview.AlignRight, inst.appCtx.Theme.TitleColour)
	}
}

// operationHint is such as `Scan, as id is empty · Ctrl+G runs`
func (inst *DynamoDBSearchInputView) operationHint() string {
	var operation = "Query"
	if inst.Operation() == DDBTableScan {
		operation = "Scan"
		if name := inst.selected().pkName; len(name) > 0 {
			operation += ", as " + name + " is empty"
		}
	}
	return operation + " · " + core.FormatKey(core.APP_KEY_BINDINGS.RunQuery) + " runs"
}

// Operation is a query when there is a value for the partition key
func (inst *DynamoDBSearchInputView) Operation() DDBTableOp {
	if len(strings.TrimSpace(inst.pkInput.GetText())) > 0 {
		return DDBTableQuery
	}
	return DDBTableScan
}

// isOrdered is true when the items are read in order of a sort key
func (inst *DynamoDBSearchInputView) isOrdered() bool {
	return inst.Operation() == DDBTableQuery && len(inst.selected().skName) > 0
}

// EnterKey makes the partition key the view to focus first
func (inst *DynamoDBSearchInputView) EnterKey() {
	inst.navigator.SetFocusedRow(inst.rowOf(inst.pkInput))
}

// EnterFilters makes the first filter the view to focus first, and clears the
// keys so that the search is a scan
func (inst *DynamoDBSearchInputView) EnterFilters() {
	inst.clearKeys()
	inst.filters[0].navigator.SetFocusedRow(0)
	inst.navigator.SetFocusedRow(inst.rowOf(inst.filters[0]))
}

func (inst *DynamoDBSearchInputView) clearKeys() {
	inst.pkInput.SetText("")
	inst.skValues.first.SetText("")
	inst.skValues.second.SetText("")
}

// selected returns the index the search reads.
func (inst *DynamoDBSearchInputView) selected() queryIndex {
	if inst.selectedIndex < 0 || inst.selectedIndex >= len(inst.indexes) {
		return queryIndex{}
	}
	return inst.indexes[inst.selectedIndex]
}

func (inst *DynamoDBSearchInputView) selectIndex(idx int) {
	inst.selectedIndex = idx

	var index = inst.selected()
	inst.pkInput.SetLabel(keyLabel("Key", index.pkName) + " =")
	inst.pkType.SetText(keyTypeName(index.pkType))
	inst.skComparator.SetLabel(keyLabel("Sort key", index.skName))
	inst.skComparator.SetChoices(sortKeyChoicesFor(index.skType), inst.skComparator.Selected())
	inst.skType.SetText(keyTypeName(index.skType))
	inst.arrange()
}

// SetKeySchema lists the table, its GSIs and then its LSIs as the indexes that
// can be searched. The selected index is kept if the table still has it.
func (inst *DynamoDBSearchInputView) SetKeySchema(description *types.TableDescription) {
	var previous = inst.selected().name
	inst.indexes = tableIndexes(description)
	fillIndexDropDown(inst.indexDropDown, inst.indexes, previous, inst.selectIndex)
}

// GetSelectedIndexName is the name of the index to search, empty for the table.
func (inst *DynamoDBSearchInputView) GetSelectedIndexName() string {
	return inst.selected().name
}

// ReadOptions are the index to search, and how it is read
func (inst *DynamoDBSearchInputView) ReadOptions() (awsapi.DynamoDBReadOptions, error) {
	var options, err = readOptions(inst.selected(), inst.readDropDown)
	if err != nil {
		return options, err
	}
	options.Descending = inst.isDescending()
	return options, nil
}

func (inst *DynamoDBSearchInputView) isDescending() bool {
	return inst.isOrdered() && inst.orderDropDown.Selected() == "desc"
}

// sortKeyValueCount is how many values the comparison of the sort key takes
func (inst *DynamoDBSearchInputView) sortKeyValueCount() int {
	if inst.skComparator.Selected() == "between" {
		return 2
	}
	return 1
}

// sortKeyValues are the values entered for the sort key, as many as its
// comparison takes
func (inst *DynamoDBSearchInputView) sortKeyValues() []string {
	var values = []string{
		strings.TrimSpace(inst.skValues.first.GetText()),
		strings.TrimSpace(inst.skValues.second.GetText()),
	}
	return values[:inst.sortKeyValueCount()]
}

// hasSortKey is true when the index has a sort key and there is a value for it
func (inst *DynamoDBSearchInputView) hasSortKey() bool {
	return len(inst.selected().skName) > 0 && len(strings.Join(inst.sortKeyValues(), "")) > 0
}

// sortKeyCondition is the condition on the sort key, for when hasSortKey
func (inst *DynamoDBSearchInputView) sortKeyCondition() (expression.KeyConditionBuilder, error) {
	var index = inst.selected()
	var texts = inst.sortKeyValues()
	var values []expression.ValueBuilder
	for _, text := range texts {
		if len(text) == 0 {
			return expression.KeyConditionBuilder{}, errors.NewDDBViewError(
				errors.MissingRequiredInput,
				fmt.Sprintf("The sort key %s needs two values for between", index.skName),
			)
		}
		var parsed, err = parseKeyValue(index.skName, text, index.skType)
		if err != nil {
			return expression.KeyConditionBuilder{}, err
		}
		values = append(values, expression.Value(parsed))
	}

	var key = expression.Key(index.skName)
	switch inst.skComparator.Selected() {
	case "lt":
		return key.LessThan(values[0]), nil
	case "lte":
		return key.LessThanEqual(values[0]), nil
	case "gt":
		return key.GreaterThan(values[0]), nil
	case "gte":
		return key.GreaterThanEqual(values[0]), nil
	case "begins":
		return key.BeginsWith(texts[0]), nil
	case "between":
		return key.Between(values[0], values[1]), nil
	default:
		return key.Equal(values[0]), nil
	}
}

// keyCondition is the condition of a query on the keys of the index
func (inst *DynamoDBSearchInputView) keyCondition() (expression.KeyConditionBuilder, error) {
	var index = inst.selected()
	if len(index.pkName) == 0 {
		return expression.KeyConditionBuilder{}, errors.NewDDBViewError(
			errors.MissingRequiredInput,
			"Partition Key name not known",
		)
	}

	var value, err = parseKeyValue(index.pkName, strings.TrimSpace(inst.pkInput.GetText()), index.pkType)
	if err != nil {
		return expression.KeyConditionBuilder{}, err
	}
	var condition = expression.Key(index.pkName).Equal(expression.Value(value))

	if inst.hasSortKey() {
		var skCond, err = inst.sortKeyCondition()
		if err != nil {
			return expression.KeyConditionBuilder{}, err
		}
		condition = condition.And(skCond)
	}
	return condition, nil
}

// filterCondition joins the filters that are filled in with AND. It isn't set
// when none are. One filled in wrongly is an error.
func (inst *DynamoDBSearchInputView) filterCondition() (expression.ConditionBuilder, error) {
	var joined expression.ConditionBuilder
	for i, filter := range inst.filters {
		if filter.IsEmpty() {
			continue
		}
		var cond, err = filter.GenerateFilterCondition()
		if err != nil {
			return joined, fmt.Errorf("Filter %d: %w", i+1, err)
		}

		var name = strings.TrimSpace(filter.AttributeNameInput.GetText())
		if inst.isQueryKey(name) {
			return joined, fmt.Errorf("Filter %d: %w", i+1, errors.NewDDBViewError(
				errors.InvalidFilterCondition,
				fmt.Sprintf("%s is a key of the query, which can't be filtered on", name),
			))
		}

		if joined.IsSet() {
			joined = joined.And(cond)
		} else {
			joined = cond
		}
	}
	return joined, nil
}

// GenerateExpression is the expression of the query or scan. A scan without
// filters or attributes to show reads every attribute of every item.
func (inst *DynamoDBSearchInputView) GenerateExpression() (expression.Expression, error) {
	var none = expression.Expression{}
	var builder = expression.NewBuilder()
	var hasExpression = false

	if inst.Operation() == DDBTableQuery {
		var condition, err = inst.keyCondition()
		if err != nil {
			return none, err
		}
		builder = builder.WithKeyCondition(condition)
		hasExpression = true
	} else if inst.hasSortKey() {
		return none, errors.NewDDBViewError(
			errors.MissingRequiredInput,
			fmt.Sprintf("A value for the sort key %s needs one for the key %s too",
				inst.selected().skName, inst.selected().pkName),
		)
	}

	var filter, err = inst.filterCondition()
	if err != nil {
		return none, err
	}
	if filter.IsSet() {
		builder = builder.WithFilter(filter)
		hasExpression = true
	}

	if names := inst.projectedAttributes(); len(names) > 0 {
		var projection expression.ProjectionBuilder
		for _, name := range names {
			projection = projection.AddNames(expression.Name(name))
		}
		builder = builder.WithProjection(projection)
		hasExpression = true
	}

	if !hasExpression {
		return none, nil
	}

	var expr, buildErr = builder.Build()
	if buildErr != nil {
		return none, errors.WrapDynamoDBSearchError(
			buildErr, errors.FailedToBuildExpression, "Failed to build the search expression",
		)
	}
	return expr, nil
}

// projectedAttributes are the names of the attributes to read, none for all
func (inst *DynamoDBSearchInputView) projectedAttributes() []string {
	var names []string
	for _, name := range strings.Split(inst.projectedAttributesInput.GetText(), ",") {
		if name = strings.TrimSpace(name); len(name) > 0 {
			names = append(names, name)
		}
	}
	return names
}

// Summary describes the search as it is entered, such as
// `Query byEmail: email = "a@b.c", filter: age > 18` or
// `Scan byTeam: age > 18 and name exists, attributes: id,name`
func (inst *DynamoDBSearchInputView) Summary() string {
	var index = inst.selected()
	var isQuery = inst.Operation() == DDBTableQuery
	var parts []string

	if isQuery {
		var keys = fmt.Sprintf("%s = %s", index.pkName,
			keySummary(strings.TrimSpace(inst.pkInput.GetText()), index.pkType))
		if inst.hasSortKey() {
			var values []string
			for _, value := range inst.sortKeyValues() {
				values = append(values, keySummary(value, index.skType))
			}
			keys += fmt.Sprintf(" and %s %s %s",
				index.skName, inst.skComparator.SelectedLabel(), strings.Join(values, " and "))
		}
		parts = append(parts, keys)
	}

	var filters []string
	for _, filter := range inst.filters {
		if !filter.IsEmpty() {
			filters = append(filters, filter.Summary())
		}
	}
	if len(filters) > 0 {
		var text = strings.Join(filters, " and ")
		if isQuery {
			text = "filter: " + text
		}
		parts = append(parts, text)
	}

	if names := inst.projectedAttributes(); len(names) > 0 {
		parts = append(parts, "attributes: "+strings.Join(names, ","))
	}
	if inst.isDescending() {
		parts = append(parts, "descending")
	}

	var operation = "Scan"
	if isQuery {
		operation = "Query"
	}
	var summary = searchName(operation, index, inst.readDropDown)
	if len(parts) > 0 {
		summary += ": " + strings.Join(parts, ", ")
	}
	return summary
}

func (inst *DynamoDBSearchInputView) NavigateWithin(key tcell.Key) bool {
	return inst.navigator.NavigateWithin(key)
}

func (inst *DynamoDBSearchInputView) FocusFrom(key tcell.Key) {
	inst.navigator.FocusFrom(key)
}
