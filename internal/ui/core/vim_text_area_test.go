package core

import (
	"slices"
	"strings"
	"testing"

	"aws-tui/internal/safetest"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// newVimArea is a text area with the text and the cursor at the position,
// laid out on a screen, whose copies are recorded rather than put on the
// clipboard
func newVimArea(t *testing.T, text string, cursor int) (*TextArea, *safetest.Recorder[string]) {
	t.Helper()
	var area = NewTextArea("Payload", newTestAppContext())
	var copied = &safetest.Recorder[string]{}
	area.copyText = copied.Record
	area.pasteText = func() string { return "clip" }
	area.SetText(text, false)
	area.Focus(func(p tview.Primitive) {})
	drawTextArea(t, area, 40, 10)
	area.Select(cursor, cursor)
	return area, copied
}

var vimKeyNames = map[string]tcell.Key{
	"Esc": tcell.KeyEscape, "C-r": tcell.KeyCtrlR, "Del": tcell.KeyDelete,
	"BS": tcell.KeyBackspace2, "CR": tcell.KeyEnter, "Right": tcell.KeyRight,
	"C-q": tcell.KeyCtrlQ,
}

// pressVim sends the keys, where <Esc> and the like name keys that are not
// runes
func pressVim(t *testing.T, area *TextArea, keys string) {
	t.Helper()
	var handler = area.InputHandler()
	for len(keys) > 0 {
		var event *tcell.EventKey
		if strings.HasPrefix(keys, "<") {
			var end = strings.Index(keys, ">")
			var key, ok = vimKeyNames[keys[1:end]]
			if !ok {
				t.Fatalf("unknown key %s", keys[:end+1])
			}
			event = tcell.NewEventKey(key, 0, tcell.ModNone)
			keys = keys[end+1:]
		} else {
			var r = []rune(keys)[0]
			event = tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone)
			keys = keys[len(string(r)):]
		}
		handler(event, func(p tview.Primitive) {})
	}
}

type vimCase struct {
	name       string
	text       string
	cursor     int
	keys       string
	wantText   string
	wantCursor int
	wantMode   VimMode
}

func runVimCases(t *testing.T, tests []vimCase) {
	t.Helper()
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var area, _ = newVimArea(t, test.text, test.cursor)

			pressVim(t, area, test.keys)

			if got := area.GetText(); got != test.wantText {
				t.Errorf("text = %q, want %q", got, test.wantText)
			}
			if got := area.cursorPos(); got != test.wantCursor {
				t.Errorf("cursor = %d, want %d", got, test.wantCursor)
			}
			if got := area.VimMode(); got != test.wantMode {
				t.Errorf("mode = %v, want %v", got, test.wantMode)
			}
		})
	}
}

func TestTextAreaVim__StartsInNormalModeWhereRunesDoNotType(t *testing.T) {
	var area, _ = newVimArea(t, "abc", 0)

	pressVim(t, area, "zqZ")

	if area.VimMode() != VimModeNormal {
		t.Errorf("mode = %v, want normal", area.VimMode())
	}
	if got := area.GetText(); got != "abc" {
		t.Errorf("text = %q, want it unchanged", got)
	}
}

func TestTextAreaVim__EnteringAndLeavingInsertMode(t *testing.T) {
	runVimCases(t, []vimCase{
		{"i types at the cursor", "abc", 1, "iXY", "aXYbc", 3, VimModeInsert},
		{"Esc goes back onto the last typed", "abc", 1, "iXY<Esc>", "aXYbc", 2, VimModeNormal},
		{"Esc at the line start stays", "abc", 0, "i<Esc>", "abc", 0, VimModeNormal},
		{"a types after the cursor", "abc", 1, "aX", "abXc", 3, VimModeInsert},
		{"A types at the line end", "abc\ndef", 0, "AX", "abcX\ndef", 4, VimModeInsert},
		{"I types at the first non blank", "  abc", 4, "IX", "  Xabc", 3, VimModeInsert},
		{"o opens a line below", "abc\ndef", 1, "oX", "abc\nX\ndef", 5, VimModeInsert},
		{"O opens a line above", "abc\ndef", 5, "OX", "abc\nX\ndef", 5, VimModeInsert},
		{"Enter in insert mode types a newline", "ab", 1, "i<CR>", "a\nb", 2, VimModeInsert},
	})
}

func TestTextAreaVim__Motions(t *testing.T) {
	const text = "one two.three\n  four five\nsix"
	runVimCases(t, []vimCase{
		{"l", text, 0, "l", text, 1, VimModeNormal},
		{"l stops on the last character", text, 11, "5l", text, 12, VimModeNormal},
		{"h stops at the line start", text, 16, "9h", text, 14, VimModeNormal},
		{"w to the next word", text, 0, "w", text, 4, VimModeNormal},
		{"w stops at punctuation", text, 4, "w", text, 7, VimModeNormal},
		{"w with a count goes across lines", text, 4, "3w", text, 16, VimModeNormal},
		{"b back to the word start", text, 10, "b", text, 8, VimModeNormal},
		{"e to the word end", text, 0, "e", text, 2, VimModeNormal},
		{"0 to the line start", text, 20, "0", text, 14, VimModeNormal},
		{"^ to the first non blank", text, 20, "^", text, 16, VimModeNormal},
		{"$ to the last character", text, 14, "$", text, 24, VimModeNormal},
		{"j down a line", text, 1, "j", text, 15, VimModeNormal},
		{"k up a line", text, 27, "k", text, 15, VimModeNormal},
		{"G to the last line", text, 0, "G", text, 26, VimModeNormal},
		{"gg to the first line", text, 27, "gg", text, 0, VimModeNormal},
		{"count G to that line", text, 0, "2G", text, 16, VimModeNormal},
		{"Backspace moves left", text, 2, "<BS>", text, 1, VimModeNormal},
		{"Enter moves down", text, 0, "<CR>", text, 14, VimModeNormal},
	})
}

func TestTextAreaVim__Deleting(t *testing.T) {
	runVimCases(t, []vimCase{
		{"x", "abc", 1, "x", "ac", 1, VimModeNormal},
		{"x with a count", "abcdef", 1, "3x", "aef", 1, VimModeNormal},
		{"x at the line end stays on the line", "abc\nd", 2, "x", "ab\nd", 1, VimModeNormal},
		{"X", "abc", 2, "X", "ac", 1, VimModeNormal},
		{"Delete", "abc", 0, "<Del>", "bc", 0, VimModeNormal},
		{"D", "abc def\nx", 2, "D", "ab\nx", 1, VimModeNormal},
		{"dd", "one\ntwo\nthree", 5, "dd", "one\nthree", 4, VimModeNormal},
		{"dd with a count", "one\ntwo\nthree\nfour", 0, "2dd", "three\nfour", 0, VimModeNormal},
		{"count before d", "one\ntwo\nthree\nfour", 0, "d2d", "three\nfour", 0, VimModeNormal},
		{"dd of the last line", "one\ntwo", 5, "dd", "one", 0, VimModeNormal},
		{"dd of the only line", "one", 1, "dd", "", 0, VimModeNormal},
		{"dw", "one two three", 0, "dw", "two three", 0, VimModeNormal},
		{"dw of the last word stops at the line end", "one two\nthree", 4, "dw", "one \nthree", 3, VimModeNormal},
		{"de", "one two", 0, "de", " two", 0, VimModeNormal},
		{"db", "one two", 4, "db", "two", 0, VimModeNormal},
		{"d$", "one two\nx", 4, "d$", "one \nx", 3, VimModeNormal},
		{"d0", "one two", 4, "d0", "two", 0, VimModeNormal},
		{"dj", "one\ntwo\nthree", 0, "dj", "three", 0, VimModeNormal},
		{"dk", "one\ntwo\nthree", 5, "dk", "three", 0, VimModeNormal},
		{"dG", "one\ntwo\nthree", 5, "dG", "one", 0, VimModeNormal},
		{"dgg", "one\ntwo\nthree", 5, "dgg", "three", 0, VimModeNormal},
		{"an operator is cancelled by Esc", "one", 0, "d<Esc>x", "ne", 0, VimModeNormal},
	})
}

func TestTextAreaVim__Changing(t *testing.T) {
	runVimCases(t, []vimCase{
		{"cw", "one two", 0, "cwX", "X two", 1, VimModeInsert},
		{"ce", "one two", 0, "ceX", "X two", 1, VimModeInsert},
		{"cc keeps the line", "one\ntwo\nthree", 5, "ccX", "one\nX\nthree", 5, VimModeInsert},
		{"S", "one\ntwo", 0, "SX", "X\ntwo", 1, VimModeInsert},
		{"s", "abc", 1, "sX", "aXc", 2, VimModeInsert},
		{"C", "one two", 4, "CX", "one X", 5, VimModeInsert},
	})
}

func TestTextAreaVim__YankingAndPutting(t *testing.T) {
	runVimCases(t, []vimCase{
		{"yy p puts the line below", "one\ntwo", 1, "yyp", "one\none\ntwo", 4, VimModeNormal},
		{"yy P puts the line above", "one\ntwo", 5, "yyP", "one\ntwo\ntwo", 4, VimModeNormal},
		{"yy p on the last line", "one\ntwo", 5, "yyp", "one\ntwo\ntwo", 8, VimModeNormal},
		{"dd p moves a line down", "one\ntwo\nthree", 0, "ddp", "two\none\nthree", 4, VimModeNormal},
		{"yw p puts after the cursor", "ab cd", 0, "ywp", "aab b cd", 3, VimModeNormal},
		{"yw P puts before the cursor", "ab cd", 0, "ywP", "ab ab cd", 2, VimModeNormal},
		{"x p swaps characters", "ab", 0, "xp", "ba", 1, VimModeNormal},
		{"p with a count", "a", 0, "yl3p", "aaaa", 3, VimModeNormal},
		{"p without a register puts the clipboard", "ab", 0, "p", "aclipb", 4, VimModeNormal},
	})
}

func TestTextAreaVim__YankingCopiesToTheClipboard(t *testing.T) {
	var area, copied = newVimArea(t, "one\ntwo", 0)

	pressVim(t, area, "yy")

	if got := copied.Calls(); len(got) != 1 || got[0] != "one\n" {
		t.Errorf("copied %q, want the line", got)
	}
}

func TestTextAreaVim__UndoAndRedo(t *testing.T) {
	runVimCases(t, []vimCase{
		// tview's undo leaves the cursor after the text it puts back
		{"u undoes", "one\ntwo", 0, "ddu", "one\ntwo", 4, VimModeNormal},
		{"Ctrl-R redoes", "one\ntwo", 0, "ddu<C-r>", "two", 0, VimModeNormal},
	})
}

func TestTextAreaVim__VisualMode(t *testing.T) {
	runVimCases(t, []vimCase{
		{"d takes in the character under the cursor", "abcdef", 1, "vlld", "aef", 1, VimModeNormal},
		{"x deletes", "abcdef", 0, "vex", "", 0, VimModeNormal},
		{"backwards", "abcdef", 3, "vhhd", "aef", 1, VimModeNormal},
		{"o swaps the ends", "abcdef", 2, "vlohd", "aef", 1, VimModeNormal},
		{"c changes", "abc def", 0, "vecX", "X def", 1, VimModeInsert},
		{"$ takes in the last character", "abc\nd", 1, "v$d", "a\nd", 0, VimModeNormal},
		{"j goes down", "abc\ndef", 1, "vjd", "af", 1, VimModeNormal},
		{"Esc leaves at the cursor", "abcdef", 0, "vll<Esc>", "abcdef", 2, VimModeNormal},
		{"v leaves", "abcdef", 0, "vlv", "abcdef", 1, VimModeNormal},
	})
}

func TestTextAreaVim__WordObjectsAreCopied(t *testing.T) {
	var text = "one  two, x\n\n  end"
	var tests = []struct {
		name       string
		cursor     int
		keys       string
		want       []string
		wantCursor int
	}{
		{"iw from inside the word", 6, "yiw", []string{"two"}, 5},
		{"iw on blanks", 4, "yiw", []string{"  "}, 3},
		{"iw on punctuation", 8, "yiw", []string{","}, 8},
		{"aw takes the blanks after", 1, "yaw", []string{"one  "}, 0},
		{"aw without blanks after takes those before", 6, "yaw", []string{"  two"}, 3},
		{"aw on the last word", 10, "yaw", []string{" x"}, 9},
		{"aw on blanks takes the word after", 4, "yaw", []string{"  two"}, 3},
		{"iw counts the blanks", 0, "y3iw", []string{"one  two"}, 0},
		{"aw with a count", 0, "2yaw", []string{"one  two"}, 0},
		{"counts stop at the end of the line", 10, "y9iw", []string{"x"}, 10},
		{"nothing on an empty line", 12, "yiw", nil, 12},
		{"a key that is no object drops the operator", 6, "yizw", nil, 8},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var area, copied = newVimArea(t, text, tt.cursor)

			pressVim(t, area, tt.keys)

			if got := copied.Calls(); !slices.Equal(got, tt.want) {
				t.Errorf("copied %q, want %q", got, tt.want)
			}
			if got := area.cursorPos(); got != tt.wantCursor {
				t.Errorf("cursor = %d, want %d", got, tt.wantCursor)
			}
			if got := area.GetText(); got != text || area.VimMode() != VimModeNormal {
				t.Errorf("text = %q in mode %v, want it unchanged in normal mode", got, area.VimMode())
			}
		})
	}
}

func TestTextAreaVim__WordObjectsWithTheOtherOperators(t *testing.T) {
	runVimCases(t, []vimCase{
		{"diw", "one two three", 5, "diw", "one  three", 4, VimModeNormal},
		{"daw", "one two three", 5, "daw", "one three", 4, VimModeNormal},
		{"ciw", "one two three", 5, "ciwX", "one X three", 5, VimModeInsert},
		{"i still inserts", "one", 0, "iw", "wone", 1, VimModeInsert},
		{"a still appends", "one", 0, "aw", "owne", 2, VimModeInsert},
	})
}

func TestTextAreaVim__WordObjectsAreSelected(t *testing.T) {
	var tests = []struct {
		name   string
		cursor int
		keys   string
		want   string
	}{
		{"iw", 5, "viw", "two"},
		{"aw", 5, "vaw", "two "},
		{"aw on the last word", 9, "vaw", " three"},
		{"iw again takes in the blanks", 5, "viwiw", "two "},
		{"aw again takes in the next word", 1, "vawaw", "one two "},
		{"aw after iw", 1, "viwaw", "one two"},
		{"with a count", 0, "v3iw", "one two"},
		{"backwards takes in the rest of the word", 6, "vhiw", "two"},
		{"backwards twice", 6, "vhiwiw", " two"},
		{"backwards with aw", 6, "vhhaw", "one two"},
		{"from whole lines", 5, "Viw", "two"},
		{"moves go on from the end", 5, "viwl", "two "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var area, _ = newVimArea(t, "one two three\nend", tt.cursor)

			pressVim(t, area, tt.keys)

			if got, _, _ := area.GetSelection(); got != tt.want {
				t.Errorf("selected %q, want %q", got, tt.want)
			}
			if area.VimMode() != VimModeVisual {
				t.Errorf("mode = %v, want visual", area.VimMode())
			}
		})
	}
}

func TestTextAreaVim__AMoveBoundToIIsNotAnObject(t *testing.T) {
	keepBindings(t)
	APP_KEY_BINDINGS.MoveUpRune = 'i'
	APP_KEY_BINDINGS.TextViewInsertMode = 'h'
	var area, _ = newVimArea(t, "one\ntwo", 4)

	pressVim(t, area, "vi")

	if got, _, _ := area.GetSelection(); got != "one\nt" {
		t.Errorf("selected %q, want up to the line above", got)
	}
}

func TestTextAreaVim__VisualLineMode(t *testing.T) {
	var text = "one\n  two\nthree"
	runVimCases(t, []vimCase{
		{"d takes out the line", text, 1, "Vd", "  two\nthree", 2, VimModeNormal},
		{"j takes in the next line", text, 1, "Vjd", "three", 0, VimModeNormal},
		{"k takes in the line above", text, 7, "Vkd", "three", 0, VimModeNormal},
		{"G takes in the last line", text, 6, "VGx", "one", 0, VimModeNormal},
		{"gg takes in the first line", text, 6, "Vggd", "three", 0, VimModeNormal},
		{"count", text, 0, "V2jd", "", 0, VimModeNormal},
		{"moving in the line keeps it whole", text, 0, "Vld", "  two\nthree", 2, VimModeNormal},
		{"c empties the lines", text, 1, "VjcX", "X\nthree", 1, VimModeInsert},
		{"o swaps the ends", text, 6, "Vokd", "three", 0, VimModeNormal},
		{"y and p put whole lines in", "one\ntwo", 1, "Vyp", "one\none\ntwo", 4, VimModeNormal},
		{"y goes to the first line", text, 1, "Vjy", text, 1, VimModeNormal},
		{"Esc leaves at the cursor", text, 1, "Vj<Esc>", text, 5, VimModeNormal},
		{"V leaves", text, 1, "VjV", text, 5, VimModeNormal},
		{"v changes to characters", text, 0, "Vlvd", "e\n  two\nthree", 0, VimModeNormal},
		{"V changes to lines", text, 1, "vVd", "  two\nthree", 2, VimModeNormal},
		{"V in insert mode types", "a", 0, "iV", "Va", 1, VimModeInsert},
	})
}

func TestTextAreaVim__VisualLineYankCopiesAndShowsWholeLines(t *testing.T) {
	var area, copied = newVimArea(t, "one\ntwo\nthree", 5)

	pressVim(t, area, "V")
	if got, _, _ := area.GetSelection(); got != "two\n" {
		t.Errorf("selected %q, want the line", got)
	}
	pressVim(t, area, "y")

	if got := copied.Calls(); len(got) != 1 || got[0] != "two\n" {
		t.Errorf("copied %q, want the line", got)
	}
	if _, start, end := area.GetSelection(); start != end {
		t.Errorf("selection %d-%d remains", start, end)
	}
}

func TestTextAreaVim__VisualModeScrollsToItsCursor(t *testing.T) {
	var area, _ = newVimArea(t, strings.Repeat("line\n", 40), 5*30)

	pressVim(t, area, "Vgg")

	if row, _ := area.GetOffset(); row != 0 {
		t.Errorf("the first row shown is %d, want the top where the cursor is", row)
	}
}

func TestTextAreaVim__VisualLineModeTakesTextSetWhileItIsOn(t *testing.T) {
	var area, _ = newVimArea(t, "one\ntwo\nthree", 10)

	pressVim(t, area, "V")
	area.SetText("ab", false)
	pressVim(t, area, "d")

	if got := area.GetText(); got != "" {
		t.Errorf("text = %q, want the line deleted", got)
	}
}

func TestTextAreaVim__VisualYankCopiesTheSelection(t *testing.T) {
	var area, copied = newVimArea(t, "abc def", 0)

	pressVim(t, area, "vey")

	if got := copied.Calls(); len(got) != 1 || got[0] != "abc" {
		t.Errorf("copied %q, want abc", got)
	}
	if area.VimMode() != VimModeNormal {
		t.Errorf("mode = %v, want normal", area.VimMode())
	}
	if _, start, end := area.GetSelection(); start != end {
		t.Errorf("selection %d-%d remains", start, end)
	}
}

func TestTextAreaVim__VisualSelectionIsShown(t *testing.T) {
	var area, _ = newVimArea(t, "abcdef", 1)

	pressVim(t, area, "vl")

	if got, _, _ := area.GetSelection(); got != "bc" {
		t.Errorf("selected %q, want bc", got)
	}
}

func TestTextAreaVim__CtrlQCopiesTheSelectionInNormalMode(t *testing.T) {
	var appCtx, screen, _ = newClipboardTest(t)
	var area = NewTextArea("Payload", appCtx)
	area.SetText("abcdef", false)
	drawTextArea(t, area, 40, 10)
	area.Select(1, 3)

	pressVim(t, area, "<C-q>")

	if got := string(screen.GetClipboardData()); got != "bc" {
		t.Errorf("copied %q, want bc", got)
	}
}

func TestTextAreaVim__ModeIsShownOnTheBorderWhileFocused(t *testing.T) {
	var tests = []struct {
		keys  string
		focus bool
		want  string
	}{
		{"", true, ""},
		{"i", true, "-- INSERT --"},
		{"v", true, "-- VISUAL --"},
		{"V", true, "-- VISUAL LINE --"},
		{"i", false, ""},
	}
	for _, test := range tests {
		var area, _ = newVimArea(t, "abc", 0)
		area.SetBorder(true)
		pressVim(t, area, test.keys)
		if !test.focus {
			area.Blur()
		}

		var screen = tcell.NewSimulationScreen("UTF-8")
		if err := screen.Init(); err != nil {
			t.Fatal(err)
		}
		screen.SetSize(30, 4)
		area.SetRect(0, 0, 30, 4)
		area.Draw(screen)
		var border strings.Builder
		for x := range 30 {
			var str, _, _ = screen.Get(x, 3)
			border.WriteString(str)
		}
		screen.Fini()

		for _, label := range vimModeLabels {
			var shown = strings.Contains(border.String(), label)
			if shown != (label == test.want) {
				t.Errorf("keys %q, focus %v: border %q, want %q", test.keys, test.focus, border.String(), test.want)
			}
		}
	}
}

func TestTextAreaVim__SuggestionIsOnlyShownAndPutInInInsertMode(t *testing.T) {
	var area, _ = newVimArea(t, "| so", 4)
	area.SetSuggestionFunc(func(string) string { return "rt" })

	if got := firstRow(drawTextArea(t, area, 30, 5)); got != "| so" {
		t.Errorf("row = %q, want no suggestion in normal mode", got)
	}
	pressVim(t, area, "<Right>")

	if got := area.GetText(); got != "| so" {
		t.Errorf("text = %q, Right in normal mode should not put the suggestion in", got)
	}
}

func TestTextAreaVim__CommandsOnEdgeTextsDoNotPanic(t *testing.T) {
	var commands = []string{
		"h", "l", "w", "b", "e", "0", "^", "$", "j", "k", "G", "gg", "x", "X",
		"D", "C<Esc>", "s<Esc>", "S<Esc>", "dd", "dw", "db", "de", "d$", "d0",
		"dj", "dk", "dG", "dgg", "cw<Esc>", "yy", "yyp", "yyP", "ylp", "a<Esc>",
		"A<Esc>", "I<Esc>", "o<Esc>", "O<Esc>", "vd", "vy", "vjd", "v$x", "vgg<Esc>",
		"vGd", "u", "<C-r>", "<BS>", "<CR>", "<Del>", "9w", "9dd", "9x",
	}
	for _, text := range []string{"", "a", "\n", "ä€😀\n\nü", "  \n x"} {
		for _, keys := range commands {
			for _, cursor := range []int{0, len(text)} {
				var area, _ = newVimArea(t, text, cursor)
				pressVim(t, area, keys)
			}
		}
	}
}
