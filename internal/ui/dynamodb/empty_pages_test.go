package dynamodb

import (
	"slices"
	"strings"
	"testing"

	"aws-tui/internal/ui/core"
	"aws-tui/internal/ui/dynamodb/dynamodbfake"
	"aws-tui/internal/ui/uitest"
)

const noMatchesYet = "no matches yet, j reads on"

func TestItemsTable__MovingDownReadsOnFromPagesWithoutMatches(t *testing.T) {
	var f = newSearchTabsFixtureWith(t, []dynamodbfake.Option{
		dynamodbfake.WithMorePages(), dynamodbfake.WithPageStats(100, 1),
	})
	uitest.Eventually(t, f.app, func() bool {
		return strings.Contains(f.page.ItemsTable.GetTitle(), noMatchesYet)
	}, "the title says how to read on")

	f.api.SetItems([]map[string]any{{"id": "u1"}})
	f.api.SetMorePages(false)
	f.pressRune(t, core.APP_KEY_BINDINGS.MoveDownRune)

	uitest.Eventually(t, f.app, func() bool { return f.page.ItemsTable.GetTable().GetRowCount() == 2 }, "the match shows")
	if got := f.api.ScanForces(); !slices.Equal(got, []bool{true, false}) {
		t.Errorf("scans that start again = %v, want only the first", got)
	}
	if got := f.title(t); !strings.Contains(got, "200 scanned") || strings.Contains(got, noMatchesYet) {
		t.Errorf("title = %q, want both pages counted and no hint", got)
	}
}

func TestItemsTable__MovingDownReadsNothingOnceAllPagesAreRead(t *testing.T) {
	var f = newSearchTabsFixture(t)

	f.pressRune(t, core.APP_KEY_BINDINGS.MoveDownRune)

	uitest.OnUI(t, f.app, func() {
		if f.page.ItemsTable.searching {
			t.Error("expected no search to be started")
		}
	})
	if got := f.title(t); strings.Contains(got, noMatchesYet) {
		t.Errorf("title = %q, want no hint", got)
	}
}
