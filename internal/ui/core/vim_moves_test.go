package core

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// newTallTable is a table of 40 rows and 3 columns that shows 10 of the rows,
// where every tenth row from the 5th has a match for "hit"
func newTallTable(t *testing.T) *SelectableTable[string] {
	t.Helper()
	var table = NewSelectableTable[string]("test", TableRow{"a", "b", "c"}, newTestAppContext())
	table.HighlightSearch = true
	var rows []TableRow
	for i := range 40 {
		var text = strconv.Itoa(i + 1)
		if i%10 == 4 {
			text = "hit"
		}
		rows = append(rows, TableRow{text, "x", "y"})
	}
	if err := table.SetData(rows, nil, 0); err != nil {
		t.Fatal(err)
	}
	table.table.SetRect(0, 0, 40, 11)
	return table
}

func assertCell(t *testing.T, table *tview.Table, wantRow int, wantCol int, when string) {
	t.Helper()
	if row, col := table.GetSelection(); row != wantRow || col != wantCol {
		t.Errorf("%s the cursor is at (%d, %d), want (%d, %d)", when, row, col, wantRow, wantCol)
	}
}

func TestSelectableTable__HalfPageKeysMoveHalfTheRowsShown(t *testing.T) {
	var table = newTallTable(t)
	table.Select(1, 1)

	pressTableKey(table, tcell.KeyCtrlD, 0)
	assertCell(t, table.table, 6, 1, "after Ctrl+D")
	pressTableKey(table, tcell.KeyCtrlU, 0)
	assertCell(t, table.table, 1, 1, "after Ctrl+U")
	pressTableKey(table, tcell.KeyCtrlU, 0)
	assertCell(t, table.table, 1, 1, "after Ctrl+U on the first row")

	table.Select(39, 1)
	pressTableKey(table, tcell.KeyCtrlD, 0)
	assertCell(t, table.table, 40, 1, "after Ctrl+D near the last row")
}

func TestSelectableTable__HalfPageDownFromTheLastRowLoadsMore(t *testing.T) {
	var table, loads = newPagedTable(t)
	table.Select(3, 0)

	pressTableKey(table, tcell.KeyCtrlD, 0)

	if *loads != 1 {
		t.Errorf("loads = %d, want 1", *loads)
	}
}

func TestSelectableTable__ColumnKeysGoToTheFirstAndLastColumn(t *testing.T) {
	var table = newTallTable(t)
	table.Select(3, 1)

	pressTableKey(table, tcell.KeyRune, '$')
	assertCell(t, table.table, 3, 2, "after $")
	pressTableKey(table, tcell.KeyRune, '0')
	assertCell(t, table.table, 3, 0, "after 0")
	table.Select(3, 2)
	pressTableKey(table, tcell.KeyRune, '^')
	assertCell(t, table.table, 3, 0, "after ^")
}

func TestSelectableTable__MatchesAreFoundFromTheCursor(t *testing.T) {
	var table = newTallTable(t)
	table.SetSearchText("hit")
	assertCell(t, table.table, 5, 0, "after the search")

	table.Select(20, 1)
	pressTableKey(table, tcell.KeyRune, 'n')
	assertCell(t, table.table, 25, 0, "after n from row 20")
	table.Select(20, 1)
	pressTableKey(table, tcell.KeyRune, 'N')
	assertCell(t, table.table, 15, 0, "after N from row 20")

	table.Select(40, 0)
	pressTableKey(table, tcell.KeyRune, 'n')
	assertCell(t, table.table, 5, 0, "after n past the last match")
	table.Select(1, 0)
	pressTableKey(table, tcell.KeyRune, 'N')
	assertCell(t, table.table, 35, 0, "after N before the first match")
}

func TestSelectableTable__ANewSearchStartsAtItsFirstMatch(t *testing.T) {
	var table = newTallTable(t)
	table.SetSearchText("hit")
	pressTableKey(table, tcell.KeyRune, 'n')
	pressTableKey(table, tcell.KeyRune, 'n')

	table.SetSearchText("hit")

	if table.currentSearchIdx != 0 {
		t.Errorf("the match counted as current is %d, want the first", table.currentSearchIdx)
	}
	pressTableKey(table, tcell.KeyRune, 'n')
	assertCell(t, table.table, 15, 0, "after n")
}

func TestDetailsTable__HalfPageKeysSkipHeadings(t *testing.T) {
	var details = NewDetailsTable("Details", newTestAppContext())
	var data = []TableRow{{"First"}, {"a", "1"}, {"b", "2"}, {"Second"}, {"c", "3"}}
	if err := details.SetData(data); err != nil {
		t.Fatal(err)
	}
	details.table.SetRect(0, 0, 40, 4)
	var press = func(key tcell.Key) {
		details.table.InputHandler()(tcell.NewEventKey(key, 0, tcell.ModNone), func(tview.Primitive) {})
	}
	details.Select(1, 0)

	press(tcell.KeyCtrlD)
	assertCell(t, details.table, 4, 0, "after Ctrl+D onto a heading")
	press(tcell.KeyCtrlU)
	assertCell(t, details.table, 2, 0, "after Ctrl+U")
	press(tcell.KeyCtrlU)
	assertCell(t, details.table, 1, 0, "after Ctrl+U to the heading at the top")
}

// newMovesTextView is a text view of indented lines that shows 10 of them
func newMovesTextView(t *testing.T, text string) (*SearchableTextView, func(key tcell.Key, r rune)) {
	t.Helper()
	var view = NewSearchableTextView("Text", newTestAppContext())
	view.SetText(text, false)
	drawPrimitive(t, view, 42, 12)
	return view, func(key tcell.Key, r rune) {
		view.textArea.InputHandler()(tcell.NewEventKey(key, r, tcell.ModNone), func(tview.Primitive) {})
	}
}

func assertTextCursor(t *testing.T, view *SearchableTextView, wantRow int, wantCol int, when string) {
	t.Helper()
	if _, _, row, col := view.textArea.GetCursor(); row != wantRow || col != wantCol {
		t.Errorf("%s the cursor is at (%d, %d), want (%d, %d)", when, row, col, wantRow, wantCol)
	}
}

func TestSearchableTextView__HalfPageKeysMoveHalfTheLinesShown(t *testing.T) {
	var view, press = newMovesTextView(t, strings.Repeat("    line\n", 40))

	press(tcell.KeyCtrlD, 0)
	assertTextCursor(t, view, 5, 0, "after Ctrl+D")
	press(tcell.KeyCtrlD, 0)
	press(tcell.KeyCtrlU, 0)
	assertTextCursor(t, view, 5, 0, "after Ctrl+D and Ctrl+U")
	if got := view.GetText(); got != strings.Repeat("    line\n", 40) {
		t.Error("the keys changed the text")
	}
}

func TestSearchableTextView__HalfPageKeyCanBeAnArrow(t *testing.T) {
	keepBindings(t)
	APP_KEY_BINDINGS.TextViewPageDown = tcell.KeyDown
	var view, press = newMovesTextView(t, strings.Repeat("line\n", 40))

	press(tcell.KeyDown, 0)

	assertTextCursor(t, view, 5, 0, "after Down")
}

func TestSearchableTextView__HalfPageKeyExtendsTheSelectionInVisualMode(t *testing.T) {
	var view, press = newMovesTextView(t, strings.Repeat("line\n", 40))

	press(tcell.KeyRune, 'v')
	press(tcell.KeyCtrlD, 0)

	if selected, _, _ := view.textArea.GetSelection(); selected != strings.Repeat("line\n", 5) {
		t.Errorf("selected %q, want 5 lines", selected)
	}
}

func TestSearchableTextView__LineKeysTellTheStartFromTheFirstCharacter(t *testing.T) {
	var view, press = newMovesTextView(t, "    one two\n")

	press(tcell.KeyRune, '$')
	assertTextCursor(t, view, 0, 11, "after $")
	press(tcell.KeyRune, '^')
	assertTextCursor(t, view, 0, 4, "after ^")
	press(tcell.KeyRune, '0')
	assertTextCursor(t, view, 0, 0, "after 0")
	press(tcell.KeyRune, '^')
	assertTextCursor(t, view, 0, 4, "after ^ from the start")
}

func TestSearchableTextView__LineKeysGoToTheStartOfAWrappedLine(t *testing.T) {
	var view, press = newMovesTextView(t, "first\n  "+strings.Repeat("word ", 30)+"\nlast")
	var end = len(view.GetText()) - len("\nlast")

	view.textArea.Select(end, end)
	press(tcell.KeyRune, '0')
	assertTextCursor(t, view, 1, 0, "after 0")

	view.textArea.Select(end, end)
	press(tcell.KeyRune, '^')
	assertTextCursor(t, view, 1, 2, "after ^")
}

func TestSearchableTextView__LineKeysMoveTheCursorEndInVisualMode(t *testing.T) {
	var view, press = newMovesTextView(t, "    one two")
	view.textArea.Select(8, 8)

	press(tcell.KeyRune, 'v')
	var steps = []struct {
		key  rune
		want string
	}{{'^', "one "}, {'0', "    one "}, {'^', "one "}, {'$', "two"}}
	for _, step := range steps {
		press(tcell.KeyRune, step.key)
		if selected, _, _ := view.textArea.GetSelection(); selected != step.want {
			t.Errorf("after %c selected %q, want %q", step.key, selected, step.want)
		}
	}
}

func TestTextAreaVim__HalfPageKeys(t *testing.T) {
	var text = strings.Repeat("line\n", 40)
	var area, _ = newVimArea(t, text, 0)
	var _, _, _, height = area.GetInnerRect()
	var press = func(key tcell.Key) {
		area.InputHandler()(tcell.NewEventKey(key, 0, tcell.ModNone), func(tview.Primitive) {})
	}
	var line = func() int { return lineNumber(text, area.cursorPos()) }

	press(tcell.KeyCtrlD)
	press(tcell.KeyCtrlD)
	press(tcell.KeyCtrlU)
	if line() != height/2 {
		t.Errorf("line = %d, want %d", line(), height/2)
	}

	pressVim(t, area, "v")
	press(tcell.KeyCtrlD)
	if got := lineNumber(text, area.vim.cursor); got != height/2*2 {
		t.Errorf("in visual mode the line = %d, want %d", got, height/2*2)
	}
}

func TestLists__TopAndBottomKeysGoToTheFirstAndLastItem(t *testing.T) {
	var filterable = newTestFilterableList()

	var root = NewServiceRootView("service", newTestAppContext())
	var tabs = NewTabView(newTestAppContext())
	for _, name := range []string{"One", "Two", "Three"} {
		root.pageList.AddItem(name, "", 0, nil)
		tabs.AddTab(name, tview.NewBox(), 0, 1, true)
	}

	for name, list := range map[string]*tview.List{
		"filterable list": filterable.list, "pages": root.pageList, "tabs": tabs.list,
	} {
		t.Run(name, func(t *testing.T) {
			var last = list.GetItemCount() - 1
			var press = func(r rune) {
				list.InputHandler()(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone), func(tview.Primitive) {})
			}

			press(APP_KEY_BINDINGS.MovePageBottomRune)
			if got := list.GetCurrentItem(); got != last {
				t.Errorf("the bottom key went to %d, want %d", got, last)
			}
			press(APP_KEY_BINDINGS.MovePageTopRune)
			if got := list.GetCurrentItem(); got != 0 {
				t.Errorf("the top key went to %d, want 0", got)
			}
		})
	}
}

func TestSearchableTextView__PageKeysMoveTheLinesShown(t *testing.T) {
	var view, press = newMovesTextView(t, strings.Repeat("one two\n", 40))

	press(tcell.KeyCtrlF, 0)
	assertTextCursor(t, view, 10, 0, "after Ctrl+F")
	press(tcell.KeyCtrlF, 0)
	press(tcell.KeyCtrlB, 0)
	assertTextCursor(t, view, 10, 0, "after Ctrl+F and Ctrl+B")

	press(tcell.KeyRune, 'v')
	press(tcell.KeyCtrlF, 0)
	if selected, _, _ := view.textArea.GetSelection(); selected != strings.Repeat("one two\n", 10) {
		t.Errorf("in visual mode selected %q, want 10 lines", selected)
	}
}

func TestSearchableTextView__LettersWithCtrlAreNotTakenAsTheLetter(t *testing.T) {
	var view, press = newMovesTextView(t, "one two three")

	// w, e, a, l and v alone would move, or the text area would select or edit
	for _, key := range []tcell.Key{tcell.KeyCtrlW, tcell.KeyCtrlE, tcell.KeyCtrlL, tcell.KeyCtrlV, tcell.KeyCtrlN} {
		press(key, 0)
	}

	assertTextCursor(t, view, 0, 0, "after the keys")
	if selected, _, _ := view.textArea.GetSelection(); selected != "" || view.vimMode != VimModeNormal {
		t.Errorf("selected %q in mode %v, want nothing in normal mode", selected, view.vimMode)
	}
	if got := view.GetText(); got != "one two three" {
		t.Errorf("the text changed to %q", got)
	}
}

func TestSearchableTextView__MatchesAreFoundFromTheCursor(t *testing.T) {
	// The matches start at 0, 8, 16 and 24
	var text = strings.Repeat("hit abc\n", 4)
	var view, press = newMovesTextView(t, text)
	view.SetSearchText("hit")
	var assertMatch = func(want int, when string) {
		t.Helper()
		if selected, start, _ := view.textArea.GetSelection(); selected != "hit" || start != want {
			t.Errorf("%s %q at %d is selected, want the match at %d", when, selected, start, want)
		}
	}
	assertMatch(0, "after the search")

	press(tcell.KeyRune, 'n')
	assertMatch(8, "after n")
	press(tcell.KeyRune, 'N')
	assertMatch(0, "after N")

	view.textArea.Select(20, 20)
	press(tcell.KeyRune, 'n')
	assertMatch(24, "after n from the third line")
	press(tcell.KeyRune, 'n')
	assertMatch(0, "after n on the last match")
	press(tcell.KeyRune, 'N')
	assertMatch(24, "after N on the first match")

	view.textArea.Select(13, 13)
	press(tcell.KeyRune, 'N')
	assertMatch(8, "after N from the second line")
}

func TestSearchableTextView__VisualLineModeSelectsWholeLines(t *testing.T) {
	var text = "one\n  two\nthree\nfour"
	var tests = []struct {
		name   string
		cursor int
		keys   string
		want   string
	}{
		{"the line of the cursor", 6, "V", "  two\n"},
		{"down", 6, "Vj", "  two\nthree\n"},
		{"up", 6, "Vk", "one\n  two\n"},
		{"up and back down past the line", 6, "Vkjj", "  two\nthree\n"},
		{"to the bottom", 6, "VG", "  two\nthree\nfour"},
		{"to the top", 6, "Vg", "one\n  two\n"},
		{"moves in the line", 6, "V$0^", "  two\n"},
		{"from characters", 1, "vjV", "one\n  two\n"},
		{"back to characters", 4, "Vjv", "  two\n"},
		{"search keys leave it", 6, "Vn", "  two\n"},
		{"V again leaves", 6, "VjV", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var view, press = newMovesTextView(t, text)
			view.textArea.Select(tt.cursor, tt.cursor)

			for _, r := range tt.keys {
				press(tcell.KeyRune, r)
			}

			if got, _, _ := view.textArea.GetSelection(); got != tt.want {
				t.Errorf("selected %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSearchableTextView__VisualLineModeMovesByPages(t *testing.T) {
	var view, press = newMovesTextView(t, strings.Repeat("line\n", 40))

	press(tcell.KeyRune, 'V')
	press(tcell.KeyCtrlD, 0)
	press(tcell.KeyCtrlF, 0)
	press(tcell.KeyCtrlU, 0)

	if got, _, _ := view.textArea.GetSelection(); got != strings.Repeat("line\n", 11) {
		t.Errorf("selected %d lines, want 11", strings.Count(got, "\n"))
	}
}

func TestSearchableTextView__VisualLineModeCopiesTheLinesAndLeaves(t *testing.T) {
	var appCtx, _, copied = newClipboardTest(t)
	var view = NewSearchableTextView("Text", appCtx)
	view.SetText("one\ntwo\nthree", false)
	drawPrimitive(t, view, 42, 12)

	for _, r := range "Vjy" {
		view.textArea.InputHandler()(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone), func(tview.Primitive) {})
	}

	if got := copied.Calls(); len(got) != 1 || got[0] != "one\ntwo\n" {
		t.Errorf("copied %q, want the two lines", got)
	}
	if view.vimMode != VimModeNormal {
		t.Errorf("mode = %v, want normal", view.vimMode)
	}
	assertTextCursor(t, view, 0, 0, "after y")
}

func TestSearchableTextView__EscLeavesVisualLineModeAtTheCursor(t *testing.T) {
	var view, press = newMovesTextView(t, "one\ntwo\nthree")

	press(tcell.KeyRune, 'V')
	press(tcell.KeyRune, 'j')
	press(tcell.KeyEscape, 0)

	if view.vimMode != VimModeNormal {
		t.Errorf("mode = %v, want normal", view.vimMode)
	}
	assertTextCursor(t, view, 1, 0, "after Esc")
}

func TestSearchableTextView__VisualLineModeTakesTextSetWhileItIsOn(t *testing.T) {
	var view, press = newMovesTextView(t, "one\ntwo\nthree")
	press(tcell.KeyRune, 'G')
	press(tcell.KeyRune, 'V')

	view.SetText("ab", false)
	press(tcell.KeyRune, 'k')

	if got, _, _ := view.textArea.GetSelection(); got != "ab" {
		t.Errorf("selected %q, want the line", got)
	}
}

func TestSearchableTextView__WordObjectsAreCopied(t *testing.T) {
	var text = "one \"two\" three"
	var tests = []struct {
		name       string
		cursor     int
		keys       string
		want       []string
		wantCursor int
	}{
		{"iw", 6, "yiw", []string{"two"}, 5},
		{"aw", 1, "yaw", []string{"one "}, 0},
		{"aw on the last word", 12, "yaw", []string{" three"}, 9},
		{"y typed twice", 6, "yyiw", []string{"two"}, 5},
		{"other keys drop the ones before", 6, "ylw", nil, 8},
		{"iw alone", 5, "iw", nil, 8},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var appCtx, _, copied = newClipboardTest(t)
			var view = NewSearchableTextView("Text", appCtx)
			view.SetText(text, false)
			drawPrimitive(t, view, 42, 12)
			view.textArea.Select(tt.cursor, tt.cursor)

			for _, r := range tt.keys {
				view.textArea.InputHandler()(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone), func(tview.Primitive) {})
			}

			if got := copied.Calls(); !slices.Equal(got, tt.want) {
				t.Errorf("copied %q, want %q", got, tt.want)
			}
			if tt.want != nil {
				assertTextCursor(t, view, 0, tt.wantCursor, "after the keys")
			}
			if selected, _, _ := view.textArea.GetSelection(); selected != "" {
				t.Errorf("%q is still selected", selected)
			}
		})
	}
}

func TestSearchableTextView__WordObjectsAreSelected(t *testing.T) {
	var tests = []struct {
		name   string
		cursor int
		keys   string
		want   string
	}{
		{"iw", 5, "viw", "two"},
		{"aw", 5, "vaw", "two "},
		{"iw again takes in the blanks", 5, "viwiw", "two "},
		{"aw again takes in the next word", 1, "vawaw", "one two "},
		{"backwards", 7, "vhhiw", "two"},
		{"backwards twice", 7, "vhhiwiw", " two"},
		{"backwards with aw", 4, "vhaw", "one "},
		{"from whole lines", 5, "Viw", "two"},
		{"another key drops the i", 5, "vil", "w"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var view, press = newMovesTextView(t, "one two three\nend")
			view.textArea.Select(tt.cursor, tt.cursor)

			for _, r := range tt.keys {
				press(tcell.KeyRune, r)
			}

			if got, _, _ := view.textArea.GetSelection(); got != tt.want {
				t.Errorf("selected %q, want %q", got, tt.want)
			}
			if view.vimMode != VimModeVisual {
				t.Errorf("mode = %v, want visual", view.vimMode)
			}
		})
	}
}
