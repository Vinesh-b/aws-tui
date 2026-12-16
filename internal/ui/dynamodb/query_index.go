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
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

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
	{"between", "between"},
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
	{"eventual", "eventual"},
	{"strong", "strong"},
}

// readFieldWidth fits the longest of the readChoices
const readFieldWidth = 8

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
		name += " (strongly consistent)"
	}
	return name
}
