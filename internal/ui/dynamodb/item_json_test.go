package dynamodb

import (
	"encoding/json"
	"testing"
)

func TestDynamoDBJson__NamesTheTypeOfEachValue(t *testing.T) {
	var tests = []struct {
		name  string
		value any
		want  string
	}{
		{"null", nil, `{"NULL":true}`},
		{"string", "a1", `{"S":"a1"}`},
		{"bool", true, `{"BOOL":true}`},
		{"whole number", 5.0, `{"N":"5"}`},
		{"fraction", 1.25, `{"N":"1.25"}`},
		{"large number has no exponent", 1e21, `{"N":"1000000000000000000000"}`},
		{"int", 7, `{"N":"7"}`},
		{"json number", json.Number("12.50"), `{"N":"12.50"}`},
		{"binary", []byte("hi"), `{"B":"aGk="}`},
		{"string set", []string{"a", "b"}, `{"SS":["a","b"]}`},
		{"number set", []float64{1, 2.5}, `{"NS":["1","2.5"]}`},
		{"binary set", [][]byte{[]byte("hi")}, `{"BS":["aGk="]}`},
		{"list", []any{"a", 1.0, []string{"x"}}, `{"L":[{"S":"a"},{"N":"1"},{"SS":["x"]}]}`},
		{"map", map[string]any{"n": 1.0, "s": "x"}, `{"M":{"n":{"N":"1"},"s":{"S":"x"}}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var converted, err = dynamoDBJson(tt.value)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got, _ := json.Marshal(converted); string(got) != tt.want {
				t.Errorf("json = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestDynamoDBJson__UnknownTypeIsAnErrorNamingTheAttribute(t *testing.T) {
	var _, err = itemDynamoDBJson(map[string]any{"odd": struct{}{}})

	if err == nil || err.Error() != "odd: A value of type struct {} can't be written as DynamoDB JSON" {
		t.Errorf("error = %v, want one naming the attribute and the type", err)
	}
}
