package dynamodb

import (
	"encoding/json"
	"fmt"
	"strconv"
)

// dynamoDBJson is the value as DynamoDB JSON, which names the type of each
// value, such as {"S": "a1"}, as the AWS CLI takes them. The value is of the
// types items are decoded into, where a set is a []string, []float64 or
// [][]byte and a list is a []any, so each type is known.
func dynamoDBJson(value any) (any, error) {
	switch v := value.(type) {
	case nil:
		return map[string]any{"NULL": true}, nil
	case string:
		return map[string]any{"S": v}, nil
	case bool:
		return map[string]any{"BOOL": v}, nil
	case float64:
		return map[string]any{"N": formatNumber(v)}, nil
	case float32:
		return map[string]any{"N": strconv.FormatFloat(float64(v), 'f', -1, 32)}, nil
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return map[string]any{"N": fmt.Sprint(v)}, nil
	case json.Number:
		return map[string]any{"N": v.String()}, nil
	case []byte:
		// Written as base64, as the CLI takes it
		return map[string]any{"B": v}, nil
	case []string:
		return map[string]any{"SS": v}, nil
	case []float64:
		var numbers = make([]string, len(v))
		for i, number := range v {
			numbers[i] = formatNumber(number)
		}
		return map[string]any{"NS": numbers}, nil
	case [][]byte:
		return map[string]any{"BS": v}, nil
	case []any:
		var list = make([]any, len(v))
		for i, element := range v {
			var converted, err = dynamoDBJson(element)
			if err != nil {
				return nil, err
			}
			list[i] = converted
		}
		return map[string]any{"L": list}, nil
	case map[string]any:
		var converted, err = itemDynamoDBJson(v)
		if err != nil {
			return nil, err
		}
		return map[string]any{"M": converted}, nil
	}
	return nil, fmt.Errorf("A value of type %T can't be written as DynamoDB JSON", value)
}

// itemDynamoDBJson is each attribute of the item as DynamoDB JSON
func itemDynamoDBJson(item map[string]any) (map[string]any, error) {
	var converted = make(map[string]any, len(item))
	for name, value := range item {
		var attribute, err = dynamoDBJson(value)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		converted[name] = attribute
	}
	return converted, nil
}

// formatNumber writes the number in full, without an exponent, as DynamoDB
// numbers are written
func formatNumber(number float64) string {
	return strconv.FormatFloat(number, 'f', -1, 64)
}
