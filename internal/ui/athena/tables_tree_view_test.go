package athena

import (
	"errors"
	"slices"
	"testing"

	"aws-tui/internal/safetest"
	"aws-tui/internal/ui/athena/athenafake"
	"aws-tui/internal/ui/core"
	"aws-tui/internal/ui/uitest"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/athena/types"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func column(name string, columnType string) types.Column {
	return types.Column{Name: aws.String(name), Type: aws.String(columnType)}
}

// showTablesTree shows the tables customers and orders with the focus on them
func showTablesTree(t *testing.T) (*QueryPageView, *athenafake.Api, tcell.SimulationScreen) {
	t.Helper()
	var api = athenafake.New(sourceOptions(
		athenafake.WithTable("AwsDataCatalog", "sales", types.TableMetadata{
			Name:    aws.String("customers"),
			Columns: []types.Column{column("id", "bigint"), column("tags", "array<string>")},
		}),
		athenafake.WithTable("AwsDataCatalog", "sales", types.TableMetadata{
			Name:          aws.String("orders"),
			Columns:       []types.Column{column("total", "decimal(10,2)")},
			PartitionKeys: []types.Column{column("day", "date")},
		}),
	)...)
	var view, screen = showQueryPage(t, api)
	awaitTables(t, view, "events")
	pick(t, view, view.QueryView.DatabaseView, "sales")
	awaitTables(t, view, "customers", "orders")
	uitest.OnUI(t, view.serviceCtx.App, func() { view.serviceCtx.App.SetFocus(view.QueryView.TablesView) })
	return view, api, screen
}

// shownRows are the texts of the tables, and of what is below those expanded
func shownRows(view *QueryPageView) []string {
	var rows []string
	for _, table := range view.QueryView.TablesView.tree.GetRoot().GetChildren() {
		table.Walk(func(node, _ *tview.TreeNode) bool {
			rows = append(rows, node.GetText())
			return node.IsExpanded()
		})
	}
	return rows
}

func awaitShown(t *testing.T, view *QueryPageView, want ...string) {
	t.Helper()
	var last safetest.Value[[]string]
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("rows last shown = %q", last.Get())
		}
	})
	uitest.Eventually(t, view.serviceCtx.App, func() bool {
		var rows = shownRows(view)
		last.Set(rows)
		return slices.Equal(rows, want)
	}, "the rows are as wanted")
}

func pressSpace(t *testing.T, view *QueryPageView) {
	t.Helper()
	uitest.PressKeyEvent(t, view.serviceCtx.App, tcell.NewEventKey(tcell.KeyRune, ' ', tcell.ModNone))
}

func assertCurrent(t *testing.T, view *QueryPageView, want string) {
	t.Helper()
	uitest.OnUI(t, view.serviceCtx.App, func() {
		var node = view.QueryView.TablesView.tree.GetCurrentNode()
		if node == nil || node.GetText() != want {
			t.Errorf("cursor is on %v, want %q", node, want)
		}
	})
}

func TestTablesTree__SpaceShowsAndHidesTheColumnsOfATable(t *testing.T) {
	var view, api, screen = showTablesTree(t)
	var app = view.serviceCtx.App
	awaitShown(t, view, "▸ customers", "▸ orders")
	if got := api.TablesAsked(); len(got) != 0 {
		t.Errorf("tables asked for = %v, want none until one is expanded", got)
	}

	pressSpace(t, view)
	awaitShown(t, view, "▾ customers", "id  bigint", "tags  array<string>", "▸ orders")
	app.Draw()
	uitest.AwaitScreenText(t, app, screen, "id  bigint")

	// Each table is expanded on its own
	uitest.PressRune(t, app, core.APP_KEY_BINDINGS.MovePageBottomRune)
	pressSpace(t, view)
	awaitShown(t, view, "▾ customers", "id  bigint", "tags  array<string>",
		"▾ orders", "total  decimal(10,2)", "day  date (partition)")

	// From a column it is the table of the column that is collapsed
	uitest.PressRune(t, app, core.APP_KEY_BINDINGS.MovePageBottomRune)
	assertCurrent(t, view, "day  date (partition)")
	pressSpace(t, view)
	awaitShown(t, view, "▾ customers", "id  bigint", "tags  array<string>", "▸ orders")
	assertCurrent(t, view, "▸ orders")

	pressSpace(t, view)
	awaitShown(t, view, "▾ customers", "id  bigint", "tags  array<string>",
		"▾ orders", "total  decimal(10,2)", "day  date (partition)")
	if got := api.TablesAsked(); !slices.Equal(got, []string{"customers", "orders"}) {
		t.Errorf("tables asked for = %v, want each once", got)
	}
}

func TestTablesTree__ClickingATableShowsItsColumnsAndLeavesTheQuery(t *testing.T) {
	var view, _, _ = showTablesTree(t)
	var app = view.serviceCtx.App
	app.Draw()

	uitest.OnUI(t, app, func() {
		var tree = view.QueryView.TablesView.tree
		var x, y, _, _ = tree.GetInnerRect()
		tree.MouseHandler()(tview.MouseLeftClick,
			tcell.NewEventMouse(x+2, y, tcell.Button1, tcell.ModNone), func(tview.Primitive) {})
	})

	awaitShown(t, view, "▾ customers", "id  bigint", "tags  array<string>", "▸ orders")
	assertQuery(t, view, "")
}

func TestTablesTree__ColumnsThatFailToLoadAreAskedForAgain(t *testing.T) {
	var view, api, _ = showTablesTree(t)
	var received = captureErrors(t, view)
	api.SetTableErr(errors.New("access denied to glue"))

	pressSpace(t, view)
	if got := uitest.AwaitError(t, received); got != "access denied to glue" {
		t.Errorf("message = %q", got)
	}
	awaitShown(t, view, "▾ customers", columnsFailedMessage, "▸ orders")

	api.SetTableErr(nil)
	pressSpace(t, view)
	pressSpace(t, view)
	awaitShown(t, view, "▾ customers", "id  bigint", "tags  array<string>", "▸ orders")
}

// The columns are those suggested as well, so they are only loaded once
func TestTablesTree__ColumnsLoadedForTheQueryAreNotLoadedAgain(t *testing.T) {
	var view, api, _ = showTablesTree(t)
	uitest.OnUI(t, view.serviceCtx.App, func() {
		view.QueryView.columns.InQuery("SELECT * FROM customers")
	})

	pressSpace(t, view)

	awaitShown(t, view, "▾ customers", "id  bigint", "tags  array<string>", "▸ orders")
	if got := api.TablesAsked(); !slices.Equal(got, []string{"customers"}) {
		t.Errorf("tables asked for = %v, want customers once", got)
	}
}

func TestTablesTree__TheFilterKeepsTheTablesExpanded(t *testing.T) {
	var view, _, _ = showTablesTree(t)
	var app = view.serviceCtx.App
	pressSpace(t, view)
	awaitShown(t, view, "▾ customers", "id  bigint", "tags  array<string>", "▸ orders")

	for _, r := range string(core.APP_KEY_BINDINGS.Find) + "ord" {
		uitest.PressKeyEvent(t, app, tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	awaitShown(t, view, "▸ orders")
	assertCurrent(t, view, "▸ orders")
	uitest.OnUI(t, app, func() {
		if got := view.QueryView.TablesView.GetTitle(); got != "Tables ❬1❭ ❬sales❭ ❬filter: ord of 2❭" {
			t.Errorf("title = %q", got)
		}
		view.QueryView.TablesView.SetSearchText("")
	})

	awaitShown(t, view, "▾ customers", "id  bigint", "tags  array<string>", "▸ orders")
}

func TestTablesTree__CopiesTheNameOfTheTableOrColumn(t *testing.T) {
	var view, _, _ = showTablesTree(t)
	var app = view.serviceCtx.App
	var copied safetest.Recorder[string]
	uitest.OnUI(t, app, func() {
		view.serviceCtx.SetSystemClipboard(func(text string) error { copied.Record(text); return nil })
	})

	uitest.PressRune(t, app, core.APP_KEY_BINDINGS.TextCopy)
	pressSpace(t, view)
	awaitShown(t, view, "▾ customers", "id  bigint", "tags  array<string>", "▸ orders")
	uitest.PressRune(t, app, 'j')
	uitest.PressRune(t, app, core.APP_KEY_BINDINGS.TextCopy)

	if got := copied.Calls(); !slices.Equal(got, []string{"customers", "id"}) {
		t.Errorf("copied = %q, want the names without the types", got)
	}
}
