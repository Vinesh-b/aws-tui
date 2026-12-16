package dynamodb

import (
	"fmt"
	"testing"

	"aws-tui/internal/ui/uitest"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type filterFields struct {
	name, dataType, condition, value1, value2 string
}

func newFilterView(fields filterFields) *FilterInputView {
	var view = NewFilterInputView(uitest.NewAppContext())
	setFilterFields(view, fields)
	return view
}

// setFilterFields fills in the filter. The type and the condition are chosen
// by code, and left as they are when empty.
func setFilterFields(view *FilterInputView, fields filterFields) {
	view.AttributeNameInput.SetText(fields.name)
	selectChoice(view.TypeDropDown, fields.dataType)
	selectChoice(view.ConditionDropDown, fields.condition)
	view.Value1.SetText(fields.value1)
	view.Value2.SetText(fields.value2)
}

// selectChoice chooses the code in the drop down, which must have it
func selectChoice(dropDown *choiceDropDown, code string) {
	if len(code) > 0 && !dropDown.Select(code) {
		panic(fmt.Sprintf("no choice %q in the drop down", code))
	}
}

// setFormFilter fills in the filter of the form at the position, adding those
// before it that aren't there yet
func setFormFilter(form *DynamoDBSearchInputView, position int, fields filterFields) {
	for len(form.filters) <= position {
		form.filters = append(form.filters, form.newFilter())
	}
	setFilterFields(form.filters[position], fields)
}

func newTableDescription(name string, keySchema ...types.KeySchemaElement) *types.TableDescription {
	return &types.TableDescription{TableName: aws.String(name), KeySchema: keySchema}
}

func hashKey(name string) types.KeySchemaElement {
	return types.KeySchemaElement{AttributeName: aws.String(name), KeyType: types.KeyTypeHash}
}

func rangeKey(name string) types.KeySchemaElement {
	return types.KeySchemaElement{AttributeName: aws.String(name), KeyType: types.KeyTypeRange}
}

// newDrawnScreen draws the view on a screen of the size
func newDrawnScreen(t *testing.T, view tview.Primitive, width int, height int) tcell.SimulationScreen {
	t.Helper()
	var screen = tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatalf("failed to init screen: %v", err)
	}
	screen.SetSize(width, height)
	view.SetRect(0, 0, width, height)
	view.Draw(screen)
	return screen
}
