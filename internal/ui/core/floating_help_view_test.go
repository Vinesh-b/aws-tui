package core

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

const longHelpText = "Add the table or column to the query"

// drawHelp draws the help in a pane on a screen of 80 by 24, and returns the
// rows of the screen
func drawHelp(t *testing.T, focused bool, x int, y int, width int, height int) []string {
	t.Helper()
	var screen = tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(80, 24)
	var help = NewFloatingHelpView(newTestAppContext())
	help.View.AddItem("Enter", longHelpText, nil).AddItem("Space", "last row", nil)
	if focused {
		help.Focus(func(p tview.Primitive) { p.Focus(func(p tview.Primitive) { p.Focus(nil) }) })
	}

	help.SetRect(x, y, width, height)
	help.Draw(screen)

	var rows []string
	for row := range 24 {
		var text strings.Builder
		for col := range 80 {
			var r, _, _, _ = screen.GetContent(col, row)
			text.WriteRune(r)
		}
		rows = append(rows, text.String())
	}
	return rows
}

func TestFloatingHelpView__IsShownInFullOverASmallPane(t *testing.T) {
	// In each corner of the screen, none of which may push it off the screen
	for _, pane := range [][4]int{{0, 0, 18, 4}, {62, 0, 18, 4}, {0, 20, 18, 4}, {62, 20, 18, 4}, {30, 10, 18, 4}} {
		var text = strings.Join(drawHelp(t, true, pane[0], pane[1], pane[2], pane[3]), "\n")
		for _, want := range []string{"Available actions", "Enter", longHelpText, "last row"} {
			if !strings.Contains(text, want) {
				t.Errorf("pane %v: the help does not show %q:\n%s", pane, want, text)
			}
		}
	}
}

// The panes around it would be drawn over it
func TestFloatingHelpView__StaysInItsPaneWithoutTheFocus(t *testing.T) {
	for idx, row := range drawHelp(t, false, 20, 5, 18, 4) {
		var outside = row
		if idx >= 5 && idx < 9 {
			outside = string([]rune(row)[:20]) + string([]rune(row)[38:])
		}
		if strings.TrimSpace(outside) != "" {
			t.Errorf("row %d is drawn outside the pane: %q", idx, row)
		}
	}
}
