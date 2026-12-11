package core

import (
	"context"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

var suggestionColour = tcell.NewHexColor(0x717171)

// newSuggestingTextArea suggests "sort" after a line that ends in "so"
func newSuggestingTextArea(text string) *TextArea {
	var appCtx = NewAppContext(context.Background(), tview.NewApplication(), nil, nil, &AppTheme{
		PrimaryTextColour:     tcell.ColorWhite,
		PlaceholderTextColour: suggestionColour,
	})
	var area = NewTextArea("Query", appCtx)
	area.SetSuggestionFunc(func(textBeforeCursor string) string {
		if strings.HasSuffix(textBeforeCursor, "so") {
			return "rt"
		}
		return ""
	})
	area.SetText(text, true)
	area.Focus(func(p tview.Primitive) {})
	area.setVimMode(VimModeInsert)
	return area
}

// firstRow is the text drawn on the first row
func firstRow(screen tcell.SimulationScreen) string {
	var line strings.Builder
	for x := 0; x < 30; x++ {
		var str, _, _ = screen.Get(x, 0)
		line.WriteString(str)
	}
	return strings.TrimRight(line.String(), " ")
}

func pressTextAreaKey(area *TextArea, key tcell.Key) {
	area.InputHandler()(tcell.NewEventKey(key, 0, tcell.ModNone), func(p tview.Primitive) {})
}

func TestTextArea__SuggestionIsDrawnDimmedAfterTheCursor(t *testing.T) {
	var area = newSuggestingTextArea("| so")

	var screen = drawTextArea(t, area, 30, 5)

	if got := firstRow(screen); got != "| sort" {
		t.Errorf("row = %q, want %q", got, "| sort")
	}
	for _, x := range []int{4, 5} {
		if got := foregroundAt(screen, x, 0); got != suggestionColour {
			t.Errorf("suggestion colour at %d = %v, want %v", x, got, suggestionColour)
		}
	}
	if got := foregroundAt(screen, 3, 0); got == suggestionColour {
		t.Error("the typed text was dimmed")
	}
	if area.GetText() != "| so" {
		t.Errorf("text = %q, the suggestion should only be drawn", area.GetText())
	}
}

func TestTextArea__RightOrEndPutsTheSuggestionIn(t *testing.T) {
	for _, key := range []tcell.Key{tcell.KeyRight, tcell.KeyEnd} {
		var area = newSuggestingTextArea("| so")
		drawTextArea(t, area, 30, 5)

		pressTextAreaKey(area, key)

		if got := area.GetText(); got != "| sort" {
			t.Errorf("%v: text = %q, want %q", tcell.KeyNames[key], got, "| sort")
		}
		var _, start, end = area.GetSelection()
		if start != len("| sort") || end != start {
			t.Errorf("%v: cursor = %d-%d, want at the end", tcell.KeyNames[key], start, end)
		}
	}
}

func TestTextArea__NoSuggestionWhereTextWouldBeDrawnOver(t *testing.T) {
	var tests = []struct {
		name  string
		setup func(area *TextArea)
	}{
		{"text after the cursor", func(area *TextArea) { area.Select(len("| so"), len("| so")) }},
		{"selected text", func(area *TextArea) { area.Select(2, 4) }},
		{"no focus", func(area *TextArea) { area.Blur() }},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var area = newSuggestingTextArea("| so x")
			if test.name != "text after the cursor" {
				area.SetText("| so", true)
			}
			drawTextArea(t, area, 30, 5)
			test.setup(area)

			var screen = drawTextArea(t, area, 30, 5)

			if got := firstRow(screen); strings.Contains(got, "rt") {
				t.Errorf("row = %q, want no suggestion", got)
			}
		})
	}
}

func TestTextArea__RightWithoutASuggestionMovesTheCursor(t *testing.T) {
	var area = newSuggestingTextArea("| sx")
	drawTextArea(t, area, 30, 5)
	area.Select(0, 0)

	pressTextAreaKey(area, tcell.KeyRight)

	if got := area.GetText(); got != "| sx" {
		t.Errorf("text = %q, want it unchanged", got)
	}
	if _, start, _ := area.GetSelection(); start != 1 {
		t.Errorf("cursor = %d, want 1", start)
	}
}

func TestTextArea__NoSuggestionFuncSuggestsNothing(t *testing.T) {
	var area = newSuggestingTextArea("| so")
	area.SetSuggestionFunc(nil)
	drawTextArea(t, area, 30, 5)

	pressTextAreaKey(area, tcell.KeyEnd)

	if got := area.GetText(); got != "| so" {
		t.Errorf("text = %q, want it unchanged", got)
	}
}
