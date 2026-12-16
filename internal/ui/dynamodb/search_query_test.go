package dynamodb

import (
	"slices"
	"strings"
	"testing"

	"aws-tui/internal/ui/uitest"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

type queryFields struct {
	pk, sk, comparator string
	filter             filterFields
}

func newQueryView(fields queryFields) *DynamoDBSearchInputView {
	var view = NewDynamoDBSearchInputView(uitest.NewAppContext())
	view.SetKeySchema(newTableDescription("users", hashKey("id"), rangeKey("ts")))
	view.pkInput.SetText(fields.pk)
	view.skInput.SetText(fields.sk)
	selectChoice(view.skComparator, fields.comparator)
	setFormFilter(view, 0, fields.filter)
	return view
}

func TestSearchInputView__QueryPartitionKeyOnly(t *testing.T) {
	var view = newQueryView(queryFields{pk: "user-1"})

	var expr, err = view.GenerateExpression()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := *expr.KeyCondition(); got != "#0 = :0" {
		t.Errorf("key condition = %q, want %q", got, "#0 = :0")
	}
	if expr.Filter() != nil {
		t.Errorf("unexpected filter %q", *expr.Filter())
	}
}

func TestSearchInputView__QuerySortKeyComparators(t *testing.T) {
	var tests = []struct {
		comparator string
		want       string
	}{
		{"eq", "(#0 = :0) AND (#1 = :1)"},
		{"lt", "(#0 = :0) AND (#1 < :1)"},
		{"gt", "(#0 = :0) AND (#1 > :1)"},
		{"lte", "(#0 = :0) AND (#1 <= :1)"},
		{"gte", "(#0 = :0) AND (#1 >= :1)"},
		{"begins", "(#0 = :0) AND (begins_with (#1, :1))"},
	}

	for _, tt := range tests {
		t.Run(tt.comparator, func(t *testing.T) {
			var view = newQueryView(queryFields{pk: "user-1", sk: "2024", comparator: tt.comparator})

			var expr, err = view.GenerateExpression()

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := *expr.KeyCondition(); got != tt.want {
				t.Errorf("key condition = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSearchInputView__QuerySortKeyIgnoredWhenIncomplete(t *testing.T) {
	var tests = []struct {
		name   string
		fields queryFields
	}{
		{"no sort key value", queryFields{pk: "u", comparator: "eq"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var expr, err = newQueryView(tt.fields).GenerateExpression()

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := *expr.KeyCondition(); got != "#0 = :0" {
				t.Errorf("key condition = %q, want %q", got, "#0 = :0")
			}
		})
	}
}

func TestSearchInputView__QueryErrors(t *testing.T) {
	var tests = []struct {
		name    string
		fields  queryFields
		wantErr string
	}{
		{
			"sort key without partition key",
			queryFields{pk: "  ", sk: "2024"},
			"MISSING_REQUIRED_INPUT: A value for the sort key ts needs one for the key id too",
		},
		{
			"between with one value",
			queryFields{pk: "u1", sk: "2024", comparator: "between"},
			"MISSING_REQUIRED_INPUT: The sort key ts needs two values for between",
		},
		{
			"filter on a key",
			queryFields{pk: "u1", filter: filterFields{"ts", "string", "eq", "x", ""}},
			"Filter 1: INVALID_FILTER_CONDITION: ts is a key of the query, which can't be filtered on",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var _, err = newQueryView(tt.fields).GenerateExpression()

			if err == nil || err.Error() != tt.wantErr {
				t.Errorf("error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestSearchInputView__QueryAppliesFilterWhenValid(t *testing.T) {
	var view = newQueryView(queryFields{
		pk:     "user-1",
		filter: filterFields{"age", "number", "gt", "18", ""},
	})

	var expr, err = view.GenerateExpression()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if expr.Filter() == nil || *expr.Filter() != "#0 > :0" {
		t.Errorf("filter = %v, want %q", expr.Filter(), "#0 > :0")
	}
	if !slices.Contains(mapValues(expr.Names()), "age") {
		t.Errorf("names %v do not include the filter attribute", expr.Names())
	}
}

func TestSearchInputView__QueryInvalidFilterIsAnError(t *testing.T) {
	var view = newQueryView(queryFields{
		pk:     "user-1",
		filter: filterFields{"age", "number", "gt", "not-a-number", ""},
	})

	var _, err = view.GenerateExpression()

	if err == nil || !strings.HasPrefix(err.Error(), "Filter 1: INVALID_OPTION: Value 1 conversion failed") {
		t.Errorf("error = %v, want the value of the filter to be invalid", err)
	}
}

func TestSearchInputView__QueryEmptyFilterIsSkipped(t *testing.T) {
	var expr, err = newQueryView(queryFields{pk: "user-1"}).GenerateExpression()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if expr.Filter() != nil {
		t.Errorf("unexpected filter %q", *expr.Filter())
	}
}

func mapValues(m map[string]string) []string {
	var values []string
	for _, v := range m {
		values = append(values, v)
	}
	return values
}

func newDescriptionWithGsi() *types.TableDescription {
	var description = newTableDescription("users", hashKey("id"), rangeKey("ts"))
	description.GlobalSecondaryIndexes = []types.GlobalSecondaryIndexDescription{
		{IndexName: aws.String("byEmail"), KeySchema: []types.KeySchemaElement{hashKey("email")}},
		{IndexName: aws.String("byTeam"), KeySchema: []types.KeySchemaElement{hashKey("team"), rangeKey("joined")}},
	}
	return description
}

func dropDownOptions(view *DynamoDBSearchInputView) []string {
	var options []string
	for _, index := range view.indexes {
		options = append(options, index.label())
	}
	return options
}

func TestSearchInputView__QueryListsTableAndGsis(t *testing.T) {
	var view = NewDynamoDBSearchInputView(uitest.NewAppContext())

	view.SetKeySchema(newDescriptionWithGsi())

	var want = []string{"Table (id, ts)", "byEmail (email)", "byTeam (team, joined)"}
	if got := dropDownOptions(view); !slices.Equal(got, want) {
		t.Errorf("options = %v, want %v", got, want)
	}
	if got := view.GetSelectedIndexName(); got != "" {
		t.Errorf("selected index = %q, want the table", got)
	}
}

func TestSearchInputView__QueryGsiKeysAreUsedInKeyCondition(t *testing.T) {
	var view = newQueryView(queryFields{pk: "dev", sk: "2024", comparator: "gte"})
	view.SetKeySchema(newDescriptionWithGsi())

	view.indexDropDown.SetCurrentOption(2)
	var expr, err = view.GenerateExpression()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := view.GetSelectedIndexName(); got != "byTeam" {
		t.Errorf("selected index = %q, want byTeam", got)
	}
	if got := *expr.KeyCondition(); got != "(#0 = :0) AND (#1 >= :1)" {
		t.Errorf("key condition = %q", got)
	}
	var names = mapValues(expr.Names())
	if !slices.Contains(names, "team") || !slices.Contains(names, "joined") {
		t.Errorf("names = %v, want team and joined", names)
	}
	if got := strings.Fields(view.pkInput.GetLabel()); !slices.Equal(got, []string{"Key", "team", "="}) {
		t.Errorf("pk label = %q, want the key team", got)
	}
}

func TestSearchInputView__QueryGsiWithoutSortKeyIgnoresSortKeyInput(t *testing.T) {
	var view = newQueryView(queryFields{pk: "a@b.c", sk: "2024", comparator: "eq"})
	view.SetKeySchema(newDescriptionWithGsi())

	view.indexDropDown.SetCurrentOption(1)
	var expr, err = view.GenerateExpression()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := *expr.KeyCondition(); got != "#0 = :0" {
		t.Errorf("key condition = %q, want %q", got, "#0 = :0")
	}
}

func TestSearchInputView__QuerySelectedGsiIsKeptWhenSchemaReloads(t *testing.T) {
	var view = NewDynamoDBSearchInputView(uitest.NewAppContext())
	view.SetKeySchema(newDescriptionWithGsi())
	view.indexDropDown.SetCurrentOption(1)

	view.SetKeySchema(newDescriptionWithGsi())

	if got := view.GetSelectedIndexName(); got != "byEmail" {
		t.Errorf("selected index = %q, want byEmail", got)
	}
}

func TestSearchInputView__QueryMissingGsiFallsBackToTable(t *testing.T) {
	var view = NewDynamoDBSearchInputView(uitest.NewAppContext())
	view.SetKeySchema(newDescriptionWithGsi())
	view.indexDropDown.SetCurrentOption(1)

	view.SetKeySchema(newTableDescription("orders", hashKey("orderId")))

	if got := view.GetSelectedIndexName(); got != "" {
		t.Errorf("selected index = %q, want the table", got)
	}
	if got := strings.Fields(view.pkInput.GetLabel()); !slices.Equal(got, []string{"Key", "orderId", "="}) {
		t.Errorf("pk label = %q, want the key orderId", got)
	}
}

func TestSearchInputView__QueryUnknownKeySchemaIsAnError(t *testing.T) {
	var view = NewDynamoDBSearchInputView(uitest.NewAppContext())
	view.pkInput.SetText("u1")

	var _, err = view.GenerateExpression()

	if err == nil || err.Error() != "MISSING_REQUIRED_INPUT: Partition Key name not known" {
		t.Errorf("error = %v", err)
	}
}

func TestSearchInputView__QueryListsLsisAfterGsis(t *testing.T) {
	var view = NewDynamoDBSearchInputView(uitest.NewAppContext())
	var description = newDescriptionWithGsi()
	description.LocalSecondaryIndexes = []types.LocalSecondaryIndexDescription{
		{IndexName: aws.String("byScore"), KeySchema: []types.KeySchemaElement{hashKey("id"), rangeKey("score")}},
	}

	view.SetKeySchema(description)

	var want = []string{"Table (id, ts)", "byEmail (email)", "byTeam (team, joined)", "byScore (id, score)"}
	if got := dropDownOptions(view); !slices.Equal(got, want) {
		t.Errorf("options = %v, want %v", got, want)
	}
}

func TestSearchInputView__QueryLsiSortKeyIsUsedInKeyCondition(t *testing.T) {
	var view = newQueryView(queryFields{pk: "user-1", sk: "90", comparator: "gt"})
	var description = newTableDescription("users", hashKey("id"), rangeKey("ts"))
	description.LocalSecondaryIndexes = []types.LocalSecondaryIndexDescription{
		{IndexName: aws.String("byScore"), KeySchema: []types.KeySchemaElement{hashKey("id"), rangeKey("score")}},
	}
	view.SetKeySchema(description)

	view.indexDropDown.SetCurrentOption(1)
	var expr, err = view.GenerateExpression()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := view.GetSelectedIndexName(); got != "byScore" {
		t.Errorf("selected index = %q, want byScore", got)
	}
	var names = mapValues(expr.Names())
	if !slices.Contains(names, "id") || !slices.Contains(names, "score") || slices.Contains(names, "ts") {
		t.Errorf("names = %v, want id and score only", names)
	}
	if got := strings.Fields(view.skComparator.GetLabel()); !slices.Equal(got, []string{"Sort", "key", "score"}) {
		t.Errorf("sk label = %q, want the sort key score", got)
	}
}

func TestSearchInputView__QuerySummary(t *testing.T) {
	var tests = []struct {
		name   string
		fields queryFields
		want   string
	}{
		{"partition key", queryFields{pk: "u1"}, `Query: id = "u1"`},
		{"sort key", queryFields{pk: "u1", sk: "2024", comparator: "begins"}, `Query: id = "u1" and ts begins with "2024"`},
		{
			"filter",
			queryFields{pk: "u1", filter: filterFields{"age", "number", "gte", "18", ""}},
			`Query: id = "u1", filter: age ≥ 18`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := newQueryView(tt.fields).Summary(); got != tt.want {
				t.Errorf("summary = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSearchInputView__QuerySummaryNamesTheIndex(t *testing.T) {
	var view = NewDynamoDBSearchInputView(uitest.NewAppContext())
	view.SetKeySchema(newDescriptionWithGsi())
	view.indexDropDown.SetCurrentOption(2)
	view.pkInput.SetText("dev")
	view.skInput.SetText("2024")
	selectChoice(view.skComparator, "gt")

	if got, want := view.Summary(), `Query byTeam: team = "dev" and joined > "2024"`; got != want {
		t.Errorf("summary = %q, want %q", got, want)
	}
}
