package athena

import (
	"errors"
	"slices"
	"strings"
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

func TestTablesTree__EnterOnAColumnAddsItsNameToTheQuery(t *testing.T) {
	var tests = []struct {
		name   string
		column string
		want   string
	}{
		{"plain name", "id", "SELECT id"},
		{"name that needs quotes", "order day", `SELECT "order day"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var api = athenafake.New(sourceOptions(athenafake.WithTable("AwsDataCatalog", "default", types.TableMetadata{
				Name: aws.String("events"), Columns: []types.Column{column(tt.column, "string")},
			}))...)
			var view, _ = showQueryPage(t, api)
			var app = view.serviceCtx.App
			awaitTables(t, view, "events")
			uitest.OnUI(t, app, func() {
				view.QueryView.queryTextArea.SetText("SELECT ", true)
				app.SetFocus(view.QueryView.TablesView)
			})
			pressSpace(t, view)
			awaitShown(t, view, "▾ events", tt.column+"  string")

			uitest.PressRune(t, app, 'j')
			uitest.PressKey(t, app, tcell.KeyEnter)

			assertQuery(t, view, tt.want)
			uitest.OnUI(t, app, func() {
				if !view.QueryView.queryTextArea.HasFocus() {
					t.Error("the query does not have the focus")
				}
			})
		})
	}
}

func TestTablesTree__ASelectedRowThatIsCutOffIsShownInFull(t *testing.T) {
	const longType = "struct<sku:string,quantity:int,discounts:array<string>>"
	var api = athenafake.New(sourceOptions(athenafake.WithTable("AwsDataCatalog", "default", types.TableMetadata{
		Name: aws.String("events"), Columns: []types.Column{column("id", "int"), column("item", longType)},
	}))...)
	var view, screen = showQueryPage(t, api)
	var app = view.serviceCtx.App
	uitest.OnUI(t, app, func() { screen.SetSize(130, 40) })
	awaitTables(t, view, "events")
	uitest.OnUI(t, app, func() { app.SetFocus(view.QueryView.TablesView) })
	pressSpace(t, view)
	awaitShown(t, view, "▾ events", "id  int", "item  "+longType)

	var shown = func() string {
		var text string
		app.Draw()
		uitest.OnUI(t, app, func() {
			var x, y, width, height = view.QueryView.TablesView.fullRow.GetRect()
			for row := y; row < y+height; row++ {
				for col := x; col < x+width; col++ {
					var r, _, _, _ = screen.GetContent(col, row)
					text += string(r)
				}
			}
		})
		return strings.TrimSpace(text)
	}

	if got := shown(); got != "" {
		t.Errorf("shown below the tree = %q, want nothing for a table that fits", got)
	}
	uitest.PressRune(t, app, core.APP_KEY_BINDINGS.MovePageBottomRune)
	if got := shown(); got != "item  "+longType {
		t.Errorf("shown below the tree = %q, want the column with its whole type", got)
	}
	uitest.OnUI(t, app, func() { app.SetFocus(view.QueryView.queryTextArea) })
	if got := shown(); got != "" {
		t.Errorf("shown below the tree = %q, want nothing without the focus", got)
	}
	uitest.OnUI(t, app, func() { app.SetFocus(view.QueryView.TablesView) })
	uitest.PressRune(t, app, 'k')
	if got := shown(); got != "" {
		t.Errorf("shown below the tree = %q, want nothing for a column that fits", got)
	}
}
