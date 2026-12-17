package dynamodb

import (
	"encoding/base64"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"

	"aws-tui/internal/ui/core"
)

// The keys that search by the selected cell
const (
	// filterByCellKey narrows the search shown to the items with the value
	filterByCellKey = '='
	// queryByCellKey queries the items whose partition key is the value
	queryByCellKey = 'Q'
)

// maxExactDigits is how many digits of a decimal number a float64 always keeps
const maxExactDigits = 15

// maxExactInteger is the integer up to which a float64 holds each one
const maxExactInteger = 1 << 53

// selectedAttribute is the name of the attribute of the selected cell, and its
// item. A name with the characters of a path is an error, as expressions would
// look inside another attribute for it.
func (inst *DynamoDBGenericTable) selectedAttribute() (string, map[string]any, bool) {
	var item, ok = inst.GetSelectedItem()
	if !ok {
		return "", nil, false
	}
	var _, column = inst.table.GetSelection()
	for name, position := range inst.attributeIdxMap {
		if position == column {
			if strings.ContainsAny(name, ".[]") {
				inst.ErrorMessageCallback("%s can't be searched by, as its name would be read as a path", name)
				return "", nil, false
			}
			return name, item, true
		}
	}
	return "", nil, false
}

// searchText is the value as it is entered in the search form, and its type as
// the form names it. Values that can't be entered exactly are an error, as the
// search would quietly miss the item they are from.
func searchText(name string, value any) (text string, typeName string, err error) {
	switch v := value.(type) {
	case string:
		if len(v) == 0 {
			return "", "", fmt.Errorf("%s is an empty string, which can't be searched for", name)
		}
		if strings.TrimSpace(v) != v || strings.ContainsFunc(v, unicode.IsControl) {
			return "", "", fmt.Errorf(
				"The value of %s has line breaks, or spaces around it, which the search form can't hold", name)
		}
		return v, "string", nil
	case float64:
		text = formatNumber(v)
		var digits = len(strings.Trim(strings.NewReplacer("-", "", ".", "").Replace(text), "0"))
		var isExactInteger = v == math.Trunc(v) && math.Abs(v) < maxExactInteger
		if !isExactInteger && (digits > maxExactDigits || math.Abs(v) >= maxExactInteger) {
			return "", "", fmt.Errorf("%s has more digits than are shown, so its exact value isn't known", name)
		}
		return text, "number", nil
	case bool:
		return fmt.Sprint(v), "bool", nil
	case []byte:
		return base64.StdEncoding.EncodeToString(v), "binary", nil
	case nil:
		return "", "", fmt.Errorf("%s is null, which can't be searched for", name)
	}
	return "", "", fmt.Errorf("%s is a list, map or set, which can't be searched for by its value", name)
}

// FilterByCell narrows the search shown to the items that have the value of the
// selected cell, or that don't have the attribute when the item doesn't
func (inst *DynamoDBGenericTable) FilterByCell() {
	var name, item, ok = inst.selectedAttribute()
	if !ok {
		return
	}

	var value, found = item[name]
	var condition, text, typeName = "nexists", "", "string"
	if found {
		var err error
		if text, typeName, err = searchText(name, value); err != nil {
			inst.ErrorMessageCallback("%s", err.Error())
			return
		}
		condition = "eq"
	}

	var form = inst.searchInputView
	// With the whole table shown, what the form has is from an earlier search
	var isNewSearch = len(inst.searchSummary) == 0
	if !isNewSearch && form.isQueryKey(name) && found {
		form.setQueryKey(name, text)
	} else if typeName == "binary" {
		inst.ErrorMessageCallback("%s is binary, which can't be filtered on", name)
		return
	} else {
		if isNewSearch {
			form.Reset()
		}
		form.AddFilter(filterValue{name: name, typeName: typeName, condition: condition, text: text})
	}
	inst.RunSearch()
}

// QueryByCell starts a new search, for the items whose partition key is the
// value of the selected cell. It reads the table if the attribute is its
// partition key, or else the first index it is the partition key of.
func (inst *DynamoDBGenericTable) QueryByCell() {
	var name, item, ok = inst.selectedAttribute()
	if !ok {
		return
	}

	var form = inst.searchInputView
	var position = slices.IndexFunc(form.indexes, func(index queryIndex) bool { return index.pkName == name })
	if position < 0 {
		inst.ErrorMessageCallback(
			"%s isn't the partition key of the table or of an index, so it can't be queried. Filter by it with %s",
			name, core.FormatRune(filterByCellKey),
		)
		return
	}

	var value, found = item[name]
	if !found {
		inst.ErrorMessageCallback("The item has no %s to query by", name)
		return
	}
	var text, typeName, err = searchText(name, value)
	if err != nil {
		inst.ErrorMessageCallback("%s", err.Error())
		return
	}
	if keyType := keyTypeName(form.indexes[position].pkType); len(keyType) > 0 && keyType != typeName {
		inst.ErrorMessageCallback("%s is a %s here, but the index only has items where it is a %s", name, typeName, keyType)
		return
	}

	form.Reset()
	form.indexDropDown.SetCurrentOption(position)
	form.pkInput.SetText(text)
	inst.RunSearch()
}

// filterValue is a filter to enter in the form. The type and condition are the
// codes of their choices.
type filterValue struct {
	name      string
	typeName  string
	condition string
	text      string
}

// Reset empties the form, to search the table itself
func (inst *DynamoDBSearchInputView) Reset() {
	inst.clearKeys()
	inst.skComparator.Select("eq")
	inst.readDropDown.Select("eventual")
	inst.orderDropDown.Select("asc")
	inst.projectedAttributesInput.SetText("")
	inst.nameInput.SetText("")
	inst.filters = nil
	inst.filters = []*FilterInputView{inst.newFilter()}
	inst.indexDropDown.SetCurrentOption(0)
	inst.arrange()
}

// AddFilter enters the filter in the empty one at the end, or in place of one
// with the same condition on the same attribute
func (inst *DynamoDBSearchInputView) AddFilter(value filterValue) {
	var target = inst.filters[len(inst.filters)-1]
	for _, filter := range inst.filters {
		if strings.TrimSpace(filter.AttributeNameInput.GetText()) == value.name &&
			filter.ConditionDropDown.Selected() == value.condition {
			target = filter
			break
		}
	}
	target.AttributeNameInput.SetText(value.name)
	target.TypeDropDown.Select(value.typeName)
	target.ConditionDropDown.Select(value.condition)
	target.Value1.SetText(value.text)
}

// isQueryKey is true for a key of the index when the search is a query, which
// DynamoDB can't filter on
func (inst *DynamoDBSearchInputView) isQueryKey(name string) bool {
	var index = inst.selected()
	return inst.Operation() == DDBTableQuery && (name == index.pkName || name == index.skName)
}

// setQueryKey makes the query read only the items with the value for the key
func (inst *DynamoDBSearchInputView) setQueryKey(name string, text string) {
	if name == inst.selected().pkName {
		inst.pkInput.SetText(text)
		return
	}
	inst.skComparator.Select("eq")
	inst.skInput.SetText(text)
}
