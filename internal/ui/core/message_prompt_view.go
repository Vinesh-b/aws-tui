package core

import (
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type MessagePromptView struct {
	*tview.Flex
	textView *tview.TextView
	button   *tview.Button
}

func NewMessagePromptView(app *tview.Application) *MessagePromptView {
	var flex = tview.NewFlex().SetDirection(tview.FlexRow)
	var textView = tview.NewTextView()
	var button = tview.NewButton("OK").
		SetSelectedFunc(func() {

		})

	var view = &MessagePromptView{
		Flex:     flex,
		textView: textView,
		button:   button,
	}

	view.
		AddItem(textView, 0, 1, false).
		AddItem(button, 1, 0, true)

	return view
}

func (inst *MessagePromptView) SetText(text string) {
	inst.textView.SetText(text)
}

// SetSelectedFunc sets what closes the message, with the button or escape
func (inst *MessagePromptView) SetSelectedFunc(handler func()) {
	inst.button.SetSelectedFunc(handler)
	inst.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == APP_KEY_BINDINGS.Escape {
			handler()
			return nil
		}
		return event
	})
}
