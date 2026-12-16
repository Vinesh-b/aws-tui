package dynamodb

import (
	"context"
	"errors"
	"strings"
	"testing"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/safetest"
	"aws-tui/internal/ui/dynamodb/dynamodbfake"
	"aws-tui/internal/ui/uitest"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/expression"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// copiedText runs the copy key on the first item and returns what was copied
func copiedText(t *testing.T, key rune, item map[string]any) string {
	t.Helper()
	var f = newSearchTabsFixture(t, item)
	var copied safetest.Recorder[string]
	uitest.OnUI(t, f.app, func() {
		f.page.serviceCtx.SetSystemClipboard(func(text string) error {
			copied.Record(text)
			return nil
		})
	})

	f.pressRune(t, key)

	var calls = copied.Calls()
	if len(calls) != 1 {
		t.Fatalf("copied %d times, want once", len(calls))
	}
	return calls[0]
}

var itemToCopy = map[string]any{"id": "u1", "ts": 5.0, "tags": []string{"a", "b"}}

func TestItemsTable__CopiesTheItemAsJson(t *testing.T) {
	var want = `{
  "id": "u1",
  "tags": [
    "a",
    "b"
  ],
  "ts": 5
}`
	if got := copiedText(t, copyItemKey, itemToCopy); got != want {
		t.Errorf("copied %s, want %s", got, want)
	}
}

func TestItemsTable__CopiesTheItemAsDynamoDBJson(t *testing.T) {
	var want = `{
  "id": {
    "S": "u1"
  },
  "tags": {
    "SS": [
      "a",
      "b"
    ]
  },
  "ts": {
    "N": "5"
  }
}`
	if got := copiedText(t, copyTypedItemKey, itemToCopy); got != want {
		t.Errorf("copied %s, want %s", got, want)
	}
}

func TestItemsTable__CopiesTheKeyOfTheItemOnOneLine(t *testing.T) {
	var want = `{"id":{"S":"u1"},"ts":{"N":"5"}}`
	if got := copiedText(t, copyKeyKey, itemToCopy); got != want {
		t.Errorf("copied %s, want %s", got, want)
	}
}

func TestItemsTable__TitleAddsUpWhatThePagesRead(t *testing.T) {
	var f = newSearchTabsFixtureWith(t, []dynamodbfake.Option{dynamodbfake.WithPageStats(7, 1.5)}, map[string]any{"id": "u1"})
	if want := "users · 7 scanned · 1.5 RCU"; !strings.Contains(f.title(t), want) {
		t.Fatalf("title = %q, want it to have %q", f.title(t), want)
	}

	uitest.OnUI(t, f.app, func() {
		f.page.ItemsTable.ExecuteSearch(f.page.ItemsTable.lastTableOp, f.page.ItemsTable.lastSearchExpr, false)
	})
	// The check of Eventually runs on the UI goroutine, so reads the title itself
	uitest.Eventually(t, f.app, func() bool {
		return strings.Contains(f.page.ItemsTable.GetTitle(), "14 scanned · 3 RCU")
	}, "the next page is added")

	uitest.OnUI(t, f.app, func() { f.page.ItemsTable.ClearSearch() })
	uitest.Eventually(t, f.app, func() bool {
		return strings.Contains(f.page.ItemsTable.GetTitle(), "users · 7 scanned · 1.5 RCU")
	}, "a new search starts again")
}

func TestItemsTable__TitleLeavesOutCapacityThatIsNotKnown(t *testing.T) {
	var f = newSearchTabsFixture(t, map[string]any{"id": "u1"}, map[string]any{"id": "u2"})

	if got := f.title(t); !strings.Contains(got, "users · 2 scanned") || strings.Contains(got, "RCU") {
		t.Errorf("title = %q, want 2 scanned and no capacity", got)
	}
}

func TestItemsTable__FailedPageIsNotCounted(t *testing.T) {
	var failQuery = dynamodbfake.WithQueryFunc(func(context.Context, int) ([]map[string]any, error) {
		return nil, errors.New("throttled")
	})
	var f = newSearchTabsFixtureWith(t,
		[]dynamodbfake.Option{dynamodbfake.WithPageStats(7, 1.5), failQuery}, map[string]any{"id": "u1"},
	)
	var callback, received = uitest.CaptureErrors()
	uitest.OnUI(t, f.app, func() {
		f.page.ItemsTable.ErrorMessageCallback = callback
		f.page.ItemsTable.searchSummary = `Query: id = "u9"`
		f.page.ItemsTable.ExecuteSearch(DDBTableQuery, expression.Expression{}, true)
	})

	if got := uitest.AwaitError(t, received); got != "throttled" {
		t.Errorf("error = %q, want throttled", got)
	}
	uitest.Eventually(t, f.app, func() bool {
		return strings.Contains(f.page.ItemsTable.GetTitle(), `Query: id = "u9"`)
	}, "the query is shown")
	if got := f.title(t); strings.Contains(got, "scanned") {
		t.Errorf("title = %q, want nothing read for the failed query", got)
	}
}

func TestSearchInputView__QueryReadsEventuallyConsistentByDefault(t *testing.T) {
	var view = newQueryView(queryFields{pk: "u1"})

	var options, err = view.ReadOptions()

	if err != nil || options != (awsapi.DynamoDBReadOptions{}) {
		t.Errorf("options = %+v, %v, want the table read eventually consistent", options, err)
	}
	if got := view.Summary(); got != `Query: id = "u1"` {
		t.Errorf("summary = %q, want no consistency named", got)
	}
}

func TestSearchInputView__QueryReadsTheTableStronglyConsistent(t *testing.T) {
	var view = newQueryView(queryFields{pk: "u1"})
	selectChoice(view.readDropDown, "strong")

	var options, err = view.ReadOptions()

	if err != nil || !options.ConsistentRead {
		t.Errorf("options = %+v, %v, want a consistent read", options, err)
	}
	if want := `Query (strongly consistent): id = "u1"`; view.Summary() != want {
		t.Errorf("summary = %q, want %q", view.Summary(), want)
	}
}

func newDescriptionWithIndexes() *types.TableDescription {
	var description = newDescriptionWithGsi()
	description.LocalSecondaryIndexes = []types.LocalSecondaryIndexDescription{
		{IndexName: aws.String("byScore"), KeySchema: []types.KeySchemaElement{hashKey("id"), rangeKey("score")}},
	}
	return description
}

func TestSearchInputView__ScanStrongConsistencyIsOnlyForTheTableAndLsis(t *testing.T) {
	var tests = []struct {
		index   int
		name    string
		wantErr string
	}{
		{0, "", ""},
		{1, "byEmail", "INVALID_OPTION: The global secondary index byEmail can't be read with strong consistency"},
		{3, "byScore", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var view = newScanView("")
			view.SetKeySchema(newDescriptionWithIndexes())
			view.indexDropDown.SetCurrentOption(tt.index)
			selectChoice(view.readDropDown, "strong")

			var options, err = view.ReadOptions()

			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr {
					t.Errorf("error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || options != (awsapi.DynamoDBReadOptions{IndexName: tt.name, ConsistentRead: true}) {
				t.Errorf("options = %+v, %v, want %s read consistently", options, err, tt.name)
			}
		})
	}
}

func TestItemsPage__RunsTheQueryStronglyConsistent(t *testing.T) {
	var f = newSearchTabsFixture(t, map[string]any{"id": "u1"})
	uitest.OnUI(t, f.app, func() {
		var form = f.page.ItemsTable.searchInputView
		form.pkInput.SetText("u1")
		selectChoice(form.readDropDown, "strong")
		f.page.ItemsTable.RunSearch()
	})

	uitest.Eventually(t, f.app, func() bool { return len(f.api.Queries()) == 1 }, "the query is made")
	if got := f.api.Queries()[0]; got != (awsapi.DynamoDBReadOptions{ConsistentRead: true}) {
		t.Errorf("query options = %+v, want the table read consistently", got)
	}
	uitest.Eventually(t, f.app, func() bool {
		return strings.Contains(f.page.ItemsTable.GetTitle(), `Query (strongly consistent): id = "u1"`)
	}, "the title names the consistency")
}

func TestItemsPage__StrongReadOfAGsiIsNotRun(t *testing.T) {
	var f = newSearchTabsFixture(t, map[string]any{"id": "u1"})
	var callback, received = uitest.CaptureErrors()
	uitest.OnUI(t, f.app, func() {
		f.page.ItemsTable.ErrorMessageCallback = callback
		var form = f.page.ItemsTable.searchInputView
		form.indexDropDown.SetCurrentOption(1)
		selectChoice(form.readDropDown, "strong")
		f.page.ItemsTable.RunSearch()
	})

	if got := uitest.AwaitError(t, received); !strings.Contains(got, "can't be read with strong consistency") {
		t.Errorf("error = %q, want the GSI to be refused", got)
	}
	if got := len(f.api.Scans()); got != 1 {
		t.Errorf("scans = %d, want only the first", got)
	}
}
