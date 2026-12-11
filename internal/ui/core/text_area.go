package core

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type TextArea struct {
	*syntaxTextArea
	ErrorMessageCallback func(text string, a ...any)
	appTheme             *AppTheme
	lineCount            int
	title                string
	titleExtra           string
	suggest              func(textBeforeCursor string) string
}

func NewTextArea(title string, appCtx *AppContext) *TextArea {
	var appTheme = appCtx.Theme
	var t = newSyntaxTextArea()
	var view = &TextArea{
		syntaxTextArea:       t,
		ErrorMessageCallback: func(text string, a ...any) {},
		appTheme:             appTheme,
		lineCount:            0,
		title:                title,
		titleExtra:           "",
	}

	view.
		SetClipboard(appCtx.CopyText, appCtx.PasteText).
		SetSelectedStyle(
			tcell.Style{}.Background(appTheme.MoreContrastBackgroundColor),
		)

	view.
		SetTitle(title).
		SetTitleAlign(tview.AlignLeft).
		SetBorder(true)

	return view
}

// SetJsonHighlighting colours json keys, strings, numbers and literals as the
// text is typed. It turns line wrapping off.
func (inst *TextArea) SetJsonHighlighting(enabled bool) {
	inst.syntaxTextArea.setJsonHighlighting(enabled)
	if enabled {
		inst.syntaxTextArea.TextArea.SetChangedFunc(inst.syntaxTextArea.refreshLines)
	} else {
		inst.syntaxTextArea.TextArea.SetChangedFunc(nil)
	}
}

// SetSyntaxHighlighting colours the spans the lexer finds as the text is
// typed, or turns highlighting off when it is nil. It turns line wrapping off.
func (inst *TextArea) SetSyntaxHighlighting(lexer SyntaxLexer) {
	inst.syntaxTextArea.setLexer(lexer)
	if lexer != nil {
		inst.syntaxTextArea.TextArea.SetChangedFunc(inst.syntaxTextArea.refreshLines)
	} else {
		inst.syntaxTextArea.TextArea.SetChangedFunc(nil)
	}
}

// SetSuggestionFunc shows what suggest returns after the cursor, dimmed, when
// the cursor is at the end of a line, and Right or End puts it in. suggest is
// given the text before the cursor, and returns what to add to it, or nothing.
func (inst *TextArea) SetSuggestionFunc(suggest func(textBeforeCursor string) string) {
	inst.suggest = suggest
}

// suggestion is what would be added at the cursor, and where the cursor is.
// There is none while text is selected or there is text after the cursor on
// its line, which the suggestion would be drawn over.
func (inst *TextArea) suggestion() (string, int) {
	if inst.suggest == nil {
		return "", 0
	}
	var _, start, end = inst.GetSelection()
	if start != end {
		return "", 0
	}
	var text = inst.GetText()
	if end < len(text) && text[end] != '\n' {
		return "", 0
	}
	// Only a suggestion's first line is shown, so only it is put in
	var remainder, _, _ = strings.Cut(inst.suggest(text[:end]), "\n")
	return remainder, end
}

func (inst *TextArea) Draw(screen tcell.Screen) {
	inst.syntaxTextArea.Draw(screen)
	if inst.HasFocus() {
		inst.paintSuggestion(screen)
	}
}

func (inst *TextArea) paintSuggestion(screen tcell.Screen) {
	var remainder, _ = inst.suggestion()
	if len(remainder) == 0 {
		return
	}
	var x, y, width, height = inst.GetInnerRect()
	var rowOffset, colOffset = inst.GetOffset()
	var _, _, row, col = inst.GetCursor()
	var screenRow = y + row - rowOffset
	if screenRow < y || screenRow >= y+height {
		return
	}

	var screenCol = x + col - colOffset
	for _, r := range remainder {
		var runeWidth = runeDisplayWidth(r)
		if screenCol+runeWidth > x+width {
			break
		}
		if runeWidth > 0 && screenCol >= x {
			var _, style, _ = screen.Get(screenCol, screenRow)
			screen.Put(screenCol, screenRow, string(r), style.Foreground(inst.appTheme.PlaceholderTextColour))
		}
		screenCol += runeWidth
	}
}

// InputHandler puts the suggestion in on Right or End, and otherwise edits
// the text
func (inst *TextArea) InputHandler() func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
	var edit = inst.syntaxTextArea.InputHandler()
	return func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
		var key = event.Key()
		if (key == tcell.KeyRight || key == tcell.KeyEnd) && event.Modifiers() == tcell.ModNone {
			if remainder, cursor := inst.suggestion(); len(remainder) > 0 {
				inst.Replace(cursor, cursor, remainder)
				return
			}
		}
		edit(event, setFocus)
	}
}

func (inst *TextArea) JsonHighlighting() bool {
	return inst.syntaxTextArea.jsonHighlighting
}

// SetText replaces the text, keeping the highlighting up to date.
func (inst *TextArea) SetText(text string, cursorAtTheEnd bool) *tview.TextArea {
	inst.syntaxTextArea.setText(text, cursorAtTheEnd)
	return inst.syntaxTextArea.TextArea
}

func (inst *TextArea) SetTitleExtra(text string) {
	inst.titleExtra = text
	inst.SetTitle(fmt.Sprintf("%s ❬%s❭", inst.title, inst.titleExtra))
}

func (inst *TextArea) FormatAsJson() {
	var payload = make(map[string]any)
	if err := json.Unmarshal([]byte(inst.GetText()), &payload); err != nil {
		inst.ErrorMessageCallback("%s", err.Error())
		return
	}

	var jsonPayload, err = json.MarshalIndent(payload, "", "  ")
	if err != nil {
		inst.ErrorMessageCallback("%s", err.Error())
	}

	inst.SetText(string(jsonPayload), false)
}
