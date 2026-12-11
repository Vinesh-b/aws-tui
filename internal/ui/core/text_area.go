package core

import (
	"encoding/json"
	"fmt"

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
