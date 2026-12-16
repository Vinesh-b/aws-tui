package s3

import (
	"errors"
	"slices"
	"testing"

	"aws-tui/internal/ui/core"
	"aws-tui/internal/ui/s3/s3fake"
	"aws-tui/internal/ui/uitest"

	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/gdamore/tcell/v2"
)

// newDeletePage is the page with ../, old/, a.csv, b.csv and c.csv listed in
// reports/ of the bucket orders
func newDeletePage(t *testing.T, options ...s3fake.Option) *uploadPage {
	t.Helper()
	var page = newUploadPage(t, append([]s3fake.Option{
		s3fake.WithDirs([]types.CommonPrefix{newDir("reports/old/")}),
		s3fake.WithObjects([]types.Object{
			newObject("reports/a.csv", 1), newObject("reports/b.csv", 1), newObject("reports/c.csv", 1),
		}),
	}, options...)...)
	page.onUI(func() { page.view.objectsTable.RefreshObjects(true) })
	uitest.AwaitScreenText(t, page.ctx.App, page.screen, "c.csv")
	return page
}

func (p *uploadPage) selectRow(row int) {
	p.t.Helper()
	p.onUI(func() { p.view.objectsTable.Select(row, 0) })
}

// pressDelete sends the key as the terminal does, so the screen is drawn after it
func (p *uploadPage) pressDelete() {
	p.t.Helper()
	uitest.PressKeyEvent(p.t, p.ctx.App, tcell.NewEventKey(tcell.KeyRune, core.APP_KEY_BINDINGS.RemoveItem, tcell.ModNone))
}

// askToDelete presses the key on the row, and waits for the question
func (p *uploadPage) askToDelete(row int, question string) {
	p.t.Helper()
	p.selectRow(row)
	p.pressDelete()
	uitest.AwaitScreenText(p.t, p.ctx.App, p.screen, question)
}

func (p *uploadPage) confirm() {
	p.t.Helper()
	uitest.PressKey(p.t, p.ctx.App, core.APP_KEY_BINDINGS.ViewFocusRight)
	uitest.PressKey(p.t, p.ctx.App, tcell.KeyEnter)
}

// listed are the names in the list, and the key the cursor is on
func (p *uploadPage) listed() (names []string, selected string) {
	p.t.Helper()
	p.onUI(func() {
		var table = p.view.objectsTable
		for row := 1; row < table.GetTable().GetRowCount(); row++ {
			names = append(names, table.GetCellText(row, 0))
		}
		selected = table.GetSelectedPrefix()
	})
	return names, selected
}

func (p *uploadPage) awaitRowCount(want int) {
	p.t.Helper()
	uitest.Eventually(p.t, p.ctx.App, func() bool {
		return p.view.objectsTable.GetTable().GetRowCount() == want+1
	}, "the deleted object is off the list")
}

func TestDeleteObject__ConfirmingDeletesItAndKeepsThePlaceInTheList(t *testing.T) {
	for name, tt := range map[string]struct {
		row      int
		key      string
		selected string
	}{
		"in the middle": {4, "reports/b.csv", "reports/c.csv"},
		"the last":      {5, "reports/c.csv", "reports/b.csv"},
	} {
		t.Run(name, func(t *testing.T) {
			var page = newDeletePage(t)

			page.askToDelete(tt.row, "s3://orders/"+tt.key)
			page.confirm()
			page.awaitRowCount(4)

			if got := page.api.Deletes(); !slices.Equal(got, []s3fake.Delete{{Bucket: "orders", Key: tt.key}}) {
				t.Errorf("deletes = %v, want one of %s", got, tt.key)
			}
			if names, selected := page.listed(); selected != tt.selected {
				t.Errorf("the cursor is on %q of %v, want %q", selected, names, tt.selected)
			}
			if got := page.api.Listed(); len(got) != 1 {
				t.Errorf("listed %v, want the objects not listed again", got)
			}
			var focused bool
			page.onUI(func() { focused = page.view.objectsTable.HasFocus() })
			if !focused {
				t.Error("the list does not have the focus")
			}
		})
	}
}

func TestDeleteObject__TheCursorStaysOnTheObjectItMovedTo(t *testing.T) {
	var page = newDeletePage(t)
	page.selectRow(4)

	page.onUI(func() { page.view.objectsTable.removeObject("orders", "reports/a.csv") })

	var names, selected = page.listed()
	if selected != "reports/b.csv" || !slices.Equal(names, []string{"../", "old/", "b.csv", "c.csv"}) {
		t.Errorf("the cursor is on %q of %v, want b.csv", selected, names)
	}
}

func TestDeleteObject__DeletesTheSelectedRowOfAFilteredList(t *testing.T) {
	var page = newDeletePage(t)
	page.onUI(func() { page.view.objectsTable.SetSearchText("c.csv") })

	page.askToDelete(2, "s3://orders/reports/c.csv")
	page.confirm()
	page.awaitRowCount(1)

	if got := page.api.Deletes(); len(got) != 1 || got[0].Key != "reports/c.csv" {
		t.Errorf("deletes = %v, want one of c.csv", got)
	}
}

func TestDeleteObject__CancellingDeletesNothing(t *testing.T) {
	for name, key := range map[string]tcell.Key{
		// The focus starts on cancel
		"enter":  tcell.KeyEnter,
		"escape": core.APP_KEY_BINDINGS.Escape,
	} {
		t.Run(name, func(t *testing.T) {
			var page = newDeletePage(t)
			page.askToDelete(3, "s3://orders/reports/a.csv")

			uitest.PressKey(t, page.ctx.App, key)

			var names, _ = page.listed()
			if got := page.api.Deletes(); len(got) != 0 || len(names) != 5 {
				t.Errorf("deletes = %v with %v listed, want nothing deleted", got, names)
			}
		})
	}
}

func TestDeleteObject__RefusesFolders(t *testing.T) {
	for name, row := range map[string]int{"parent": 1, "folder": 2} {
		t.Run(name, func(t *testing.T) {
			var page = newDeletePage(t)
			page.selectRow(row)

			page.pressDelete()

			uitest.AwaitScreenText(t, page.ctx.App, page.screen, "folders can't be deleted")
			if got := page.api.Deletes(); len(got) != 0 {
				t.Errorf("deletes = %v, want none", got)
			}
		})
	}
}

func TestDeleteObject__AFailureIsShownAndKeepsTheObject(t *testing.T) {
	var page = newDeletePage(t, s3fake.WithDeleteErr(errors.New("access denied")))

	page.askToDelete(3, "s3://orders/reports/a.csv")
	page.confirm()

	uitest.AwaitScreenText(t, page.ctx.App, page.screen, "access denied")
	if names, _ := page.listed(); !slices.Contains(names, "a.csv") {
		t.Errorf("listed %v, want a.csv kept", names)
	}
}

// The objects of the last bucket stay listed if the next one fails to load
func TestDeleteObject__DeletesFromTheBucketThatIsListed(t *testing.T) {
	var page = newDeletePage(t)
	page.api.SetErr(errors.New("not allowed to list"))
	page.onUI(func() {
		page.view.objectsTable.SetSelectedBucket("other")
		page.view.objectsTable.RefreshObjects(true)
	})
	uitest.AwaitScreenText(t, page.ctx.App, page.screen, "not allowed to list")
	uitest.PressKey(t, page.ctx.App, tcell.KeyEnter)
	page.onUI(func() { page.ctx.App.SetFocus(page.view.objectsTable) })

	page.askToDelete(3, "s3://orders/reports/a.csv")
	page.confirm()
	page.awaitRowCount(4)

	if got := page.api.Deletes(); len(got) != 1 || got[0].Bucket != "orders" {
		t.Errorf("deletes = %v, want one from orders", got)
	}
}
