package dynamodb

import (
	"testing"

	"aws-tui/internal/ui/uitest"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// newTypedDescription is a table with the key id and the sort key ts, of the
// types
func newTypedDescription(pkType types.ScalarAttributeType, skType types.ScalarAttributeType) *types.TableDescription {
	var description = newTableDescription("users", hashKey("id"), rangeKey("ts"))
	description.AttributeDefinitions = []types.AttributeDefinition{
		{AttributeName: aws.String("id"), AttributeType: pkType},
		{AttributeName: aws.String("ts"), AttributeType: skType},
	}
	return description
}

func newTypedQueryView(
	pkType types.ScalarAttributeType, skType types.ScalarAttributeType, pk string, sk string,
) *DynamoDBSearchInputView {
	var view = NewDynamoDBSearchInputView(uitest.NewAppContext())
	view.SetKeySchema(newTypedDescription(pkType, skType))
	view.pkInput.SetText(pk)
	view.skInput.SetText(sk)
	return view
}

func TestSearchInputView__QueryKeysAreSentAsTheirType(t *testing.T) {
	// More digits than a float64 holds
	const longNumber = "12345678901234567890"
	var view = newTypedQueryView(types.ScalarAttributeTypeN, types.ScalarAttributeTypeB, longNumber, "aGk=")

	var expr, err = view.GenerateExpression()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got, ok := expr.Values()[":0"].(*types.AttributeValueMemberN); !ok || got.Value != longNumber {
		t.Errorf("partition key = %#v, want the number %s", expr.Values()[":0"], longNumber)
	}
	if got, ok := expr.Values()[":1"].(*types.AttributeValueMemberB); !ok || string(got.Value) != "hi" {
		t.Errorf("sort key = %#v, want the binary hi", expr.Values()[":1"])
	}
}

func TestSearchInputView__QueryStringKeyOfDigitsStaysAString(t *testing.T) {
	var view = newTypedQueryView(types.ScalarAttributeTypeS, types.ScalarAttributeTypeS, "42", "")

	var expr, err = view.GenerateExpression()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got, ok := expr.Values()[":0"].(*types.AttributeValueMemberS); !ok || got.Value != "42" {
		t.Errorf("partition key = %#v, want the string 42", expr.Values()[":0"])
	}
}

func TestSearchInputView__QueryKeyOfTheWrongTypeIsAnError(t *testing.T) {
	const number, binary = types.ScalarAttributeTypeN, types.ScalarAttributeTypeB
	var tests = []struct {
		name   string
		view   *DynamoDBSearchInputView
		wanted string
	}{
		{"text", newTypedQueryView(number, number, "u1", ""), `INVALID_OPTION: The key id is a number, which "u1" is not`},
		{"nan", newTypedQueryView(number, number, "NaN", ""), `INVALID_OPTION: The key id is a number, which "NaN" is not`},
		{"hex", newTypedQueryView(number, number, "0x1p4", ""), `INVALID_OPTION: The key id is a number, which "0x1p4" is not`},
		{"sort key", newTypedQueryView(number, number, "1", "soon"), `INVALID_OPTION: The key ts is a number, which "soon" is not`},
		{"binary", newTypedQueryView(binary, number, "!", ""), `INVALID_OPTION: The key id is binary, so enter it as base64`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var _, err = tt.view.GenerateExpression()
			if err == nil || err.Error() != tt.wanted {
				t.Errorf("error = %v, want %q", err, tt.wanted)
			}
		})
	}
}

func TestSearchInputView__QueryOnlyStringSortKeysOfferBeginsWith(t *testing.T) {
	var tests = []struct {
		skType types.ScalarAttributeType
		want   bool
	}{
		{types.ScalarAttributeTypeS, true},
		{types.ScalarAttributeTypeN, false},
		{types.ScalarAttributeTypeB, false},
	}
	for _, tt := range tests {
		t.Run(string(tt.skType), func(t *testing.T) {
			var view = newTypedQueryView(types.ScalarAttributeTypeS, tt.skType, "u1", "")
			if got := view.skComparator.Select("begins"); got != tt.want {
				t.Errorf("begins with offered = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSearchInputView__QuerySummaryDoesNotQuoteNumbers(t *testing.T) {
	var view = newTypedQueryView(types.ScalarAttributeTypeN, types.ScalarAttributeTypeS, "42", "a")

	if got, want := view.Summary(), `Query: id = 42 and ts = "a"`; got != want {
		t.Errorf("summary = %q, want %q", got, want)
	}
}
