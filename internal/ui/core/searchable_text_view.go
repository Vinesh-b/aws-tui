package core

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type VimMode = int

const (
	VimModeNormal VimMode = iota
	VimModeVisual
	VimModeInsert
	// VimModeVisualLine is visual mode that selects whole lines
	VimModeVisualLine
)

type SearchableTextView struct {
	*SearchableView
	ErrorMessageCallback func(text string, a ...any)
	HelpView             *FloatingHelpView
	textArea             *tview.TextArea
	syntaxArea           *syntaxTextArea
	lineCount            int
	searchPositions      [][]int
	searchLines          []int
	nextSearchPosition   int
	title                string
	vimMode              VimMode
	readOnly             bool
	// visualAnchor is the end of the selection of visual mode that stays, as
	// the text area does not tell which end the cursor is
	visualAnchor int
	// lineCursor is where the cursor is while whole lines are selected, as the
	// text area has its own at the end of them
	lineCursor int
	// pendingObject is the keys typed of a text object to copy or select, such
	// as yi of yiw
	pendingObject string
}

func NewSearchableTextView(title string, appContext *AppContext) *SearchableTextView {
	var syntaxArea = newSyntaxTextArea()
	var textArea = syntaxArea.TextArea
	var searchableView = NewSearchableView(syntaxArea, appContext)

	var view = &SearchableTextView{
		SearchableView:       searchableView,
		ErrorMessageCallback: func(text string, a ...any) {},
		HelpView:             NewFloatingHelpView(appContext),
		textArea:             textArea,
		syntaxArea:           syntaxArea,
		lineCount:            0,
		searchPositions:      nil,
		searchLines:          nil,
		nextSearchPosition:   0,
		title:                title,
		vimMode:              VimModeNormal,
		readOnly:             true,
	}

	view.textArea.
		SetClipboard(appContext.CopyText, appContext.PasteText).
		SetSelectedStyle(
			tcell.Style{}.Background(appContext.Theme.MoreContrastBackgroundColor),
		)

	view.SearchableView.
		SetTitle(title).
		SetTitleAlign(tview.AlignLeft).
		SetBorder(true)

	view.textArea.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		event = view.baseKeyInuptHandler(event)
		if view.handleObjectKey(event) {
			return nil
		}
		if view.vimMode == VimModeVisualLine {
			view.handleVisualLineKey(event)
			return nil
		}
		event = view.normalModeInputHandler(event)
		event = view.visualModeInputHandler(event)
		if !view.readOnly {
			event = view.insertModeInputHandler(event)
		}
		return event
	})

	view.SearchableView.SetSearchDoneFunc(func(key tcell.Key) {
		switch key {
		case APP_KEY_BINDINGS.Done:
			view.searchPositions = nil
			view.searchLines = nil
			view.nextSearchPosition = 0
			var search = searchableView.GetSearchText()
			var text = textArea.GetText()
			if len(search) == 0 || len(text) == 0 {
				view.SearchableView.SetTitle(view.title)
				return
			}
			if expr, err := regexp.Compile(search); err == nil {
				view.searchPositions = expr.FindAllStringIndex(text, -1)
				view.searchLines = matchLines(text, view.searchPositions)
				view.updateSearchPosition()
			}
		}
	})

	view.AddRuneToggleOverlay("HELP", view.HelpView, APP_KEY_BINDINGS.Help, true)
	view.HelpView.View.
		AddRune(APP_KEY_BINDINGS.Find, "Search text").
		AddRune(APP_KEY_BINDINGS.NextSearch, "Jump to next search result").
		AddRune(APP_KEY_BINDINGS.PrevSearch, "Jump to previous search result").
		AddItem(strings.Join([]string{
			FormatRune(APP_KEY_BINDINGS.MoveUpRune),
			FormatRune(APP_KEY_BINDINGS.MoveDownRune),
			FormatRune(APP_KEY_BINDINGS.MoveLeftRune),
			FormatRune(APP_KEY_BINDINGS.MoveRightRune),
		}, ","), "Move Up, Down, Left, Right", nil).
		AddRune(APP_KEY_BINDINGS.MoveFirstColumn, "Move to start of line").
		AddRune(APP_KEY_BINDINGS.MoveLineStartRune, "Move to first character that is not blank").
		AddRune(APP_KEY_BINDINGS.MoveLineEndRune, "Move to end of line").
		AddRune(APP_KEY_BINDINGS.TextViewWordRight, "Move forward one word").
		AddRune(APP_KEY_BINDINGS.TextViewWordLeft, "Move back one word").
		AddKey(APP_KEY_BINDINGS.TextViewPageUp, "Move half a page up").
		AddKey(APP_KEY_BINDINGS.TextViewPageDown, "Move half a page down").
		AddItem(FormatSequenceOr(APP_KEY_BINDINGS.MoveTopSequence, FormatRune(APP_KEY_BINDINGS.MovePageTopRune)), "Move to top", nil).
		AddRune(APP_KEY_BINDINGS.MovePageBottomRune, "Move to bottom").
		AddRune(APP_KEY_BINDINGS.TextViewVisualMode, "Visual mode to select Text").
		AddRune(APP_KEY_BINDINGS.TextViewVisualLine, "Visual mode to select whole lines").
		AddRune(APP_KEY_BINDINGS.TextCopy, "Copy selected text in visual mode").
		AddItem(FormatRune(APP_KEY_BINDINGS.TextCopy)+"iw, "+FormatRune(APP_KEY_BINDINGS.TextCopy)+"aw", "Copy the word, or with the blanks around it", nil).
		AddItem("iw, aw", "Select the word in visual mode, or with the blanks around it", nil)

	return view
}

// Rename changes the title, also the one the matches of a search are added to,
// which SetTitle does not
func (inst *SearchableTextView) Rename(title string) {
	inst.title = title
	inst.SetTitle(title)
}

func countRune(s string, r rune, limit int) int {
	var count = 0
	for _, c := range s {
		if limit == 0 {
			break
		}
		limit--

		if c == r {
			count++
		}
	}
	return count
}

// matchLines returns countRune(text, '\n', pos[0]) for every match, computed in
// a single pass while the text is at hand. This avoids copying the whole text
// out of the text area each time the search jumps to the next match.
func matchLines(text string, positions [][]int) []int {
	var lines = make([]int, len(positions))
	var next, count, runeIdx = 0, 0, 0

	for next < len(positions) && positions[next][0] == 0 {
		next++
	}
	for _, c := range text {
		if next >= len(positions) {
			break
		}
		if c == '\n' {
			count++
		}
		runeIdx++
		for next < len(positions) && positions[next][0] == runeIdx {
			lines[next] = count
			next++
		}
	}
	// Matches whose offset is past the rune count behave like countRune and
	// see every newline in the text.
	for ; next < len(positions); next++ {
		lines[next] = count
	}

	return lines
}

func (inst *SearchableTextView) middleTextOffset(currentRow int) int {
	var _, _, _, height = inst.textArea.GetInnerRect()
	var halfVisible = height / 2

	if inst.lineCount-currentRow <= halfVisible {
		return max(inst.lineCount-height+1, 0)
	} else {
		return max(currentRow-(halfVisible-1), 0)
	}
}

func (inst *SearchableTextView) updateSearchPosition() {
	if len(inst.searchPositions) == 0 {
		return
	}

	inst.SearchableView.SetTitle(fmt.Sprintf(
		"%s [%s: %d/%d]",
		inst.title,
		inst.GetSearchText(),
		inst.nextSearchPosition+1,
		len(inst.searchPositions),
	))

	var pos = inst.searchPositions[inst.nextSearchPosition]
	inst.textArea.Select(pos[0], pos[1])
	var selectedLine = inst.searchLines[inst.nextSearchPosition] - 1
	var scrollOffset = inst.middleTextOffset(selectedLine)
	inst.textArea.SetOffset(scrollOffset, 0)
}

// scrollToCursor moves the scroll offsets the minimum needed to show the
// cursor, because TextArea.Select leaves the offsets unchanged.
func (inst *SearchableTextView) scrollToCursor() {
	scrollTextAreaToCursor(inst.textArea)
}

// scrollTextAreaToCursor moves the scroll offsets of the text area the
// minimum needed to show the cursor
func scrollTextAreaToCursor(area *tview.TextArea) {
	var _, _, width, height = area.GetInnerRect()
	var _, _, row, column = area.GetCursor()
	var rowOffset, columnOffset = area.GetOffset()

	if row < rowOffset {
		rowOffset = row
	} else if height > 0 && row >= rowOffset+height {
		rowOffset = row - height + 1
	}
	if column < columnOffset {
		columnOffset = column
	} else if width > 0 && column >= columnOffset+width {
		columnOffset = column - width + 1
	}
	area.SetOffset(rowOffset, columnOffset)
}

func (inst *SearchableTextView) GetText() string {
	return inst.textArea.GetText()
}

// SetJsonHighlighting colours json keys, strings, numbers and literals. It is
// drawn per frame for the visible lines only, but it turns line wrapping off
// and can be disabled where that cost matters.
func (inst *SearchableTextView) SetJsonHighlighting(enabled bool) {
	inst.syntaxArea.setJsonHighlighting(enabled)
}

func (inst *SearchableTextView) JsonHighlighting() bool {
	return inst.syntaxArea.jsonHighlighting
}

func (inst *SearchableTextView) SetText(text string, cursorAtTheEnd bool) {
	inst.lineCount = countRune(text, '\n', -1)
	inst.syntaxArea.setText(text, cursorAtTheEnd)
}

// isCtrlLetter is whether the key is a letter pressed with Ctrl, whose rune is
// the letter although it is not typed
func isCtrlLetter(event *tcell.EventKey) bool {
	return event.Key() >= tcell.KeyCtrlA && event.Key() <= tcell.KeyCtrlZ
}

// ctrlLetterKey is the event of the text area for a letter pressed with Ctrl:
// Ctrl+F and Ctrl+B move a page, as in vim, and Ctrl+Q copies. The others do
// nothing, as the text area would edit or select with some of them.
func ctrlLetterKey(event *tcell.EventKey, mod tcell.ModMask) *tcell.EventKey {
	switch event.Key() {
	case tcell.KeyCtrlF:
		return tcell.NewEventKey(tcell.KeyPgDn, 0, mod)
	case tcell.KeyCtrlB:
		return tcell.NewEventKey(tcell.KeyPgUp, 0, mod)
	case tcell.KeyCtrlQ:
		return event
	}
	return nil
}

// nextMatch is the index of the first match that starts after the cursor, or
// the first of all when there is none. The match a search went to is selected,
// and the cursor counts as at its start.
func (inst *SearchableTextView) nextMatch() int {
	var _, cursor, _ = inst.textArea.GetSelection()
	for i, pos := range inst.searchPositions {
		if pos[0] > cursor {
			return i
		}
	}
	return 0
}

// prevMatch is the index of the last match that starts before the cursor, or
// the last of all when there is none
func (inst *SearchableTextView) prevMatch() int {
	var _, cursor, _ = inst.textArea.GetSelection()
	for i, pos := range slices.Backward(inst.searchPositions) {
		if pos[0] < cursor {
			return i
		}
	}
	return len(inst.searchPositions) - 1
}

// cursorPos is where the cursor is, as a position in the text
func (inst *SearchableTextView) cursorPos() int {
	var _, start, end = inst.textArea.GetSelection()
	if inst.vimMode == VimModeVisual && end == inst.visualAnchor {
		return start
	}
	return end
}

// pressKey gives the key to the text area count times, past the keys of this
// view. With Shift it moves the cursor end of the selection.
func (inst *SearchableTextView) pressKey(key tcell.Key, mod tcell.ModMask, count int) {
	var capture = inst.textArea.GetInputCapture()
	inst.textArea.SetInputCapture(nil)
	defer inst.textArea.SetInputCapture(capture)

	var handler = inst.textArea.InputHandler()
	for range count {
		handler(tcell.NewEventKey(key, 0, mod), func(tview.Primitive) {})
	}
}

func (inst *SearchableTextView) moveHalfPage(key tcell.Key, mod tcell.ModMask) {
	var _, _, _, height = inst.textArea.GetInnerRect()
	inst.pressKey(key, mod, halfPage(height))
}

// moveToLineStart moves to the start of the line of the text, which can be
// some rows up when it is wrapped
func (inst *SearchableTextView) moveToLineStart(mod tcell.ModMask) {
	var start = lineStart(inst.textArea.GetText(), inst.cursorPos())
	inst.pressKey(tcell.KeyHome, mod, 1)
	for pos := inst.cursorPos(); pos > start; {
		inst.pressKey(tcell.KeyLeft, mod, 1)
		inst.pressKey(tcell.KeyHome, mod, 1)
		var moved = inst.cursorPos()
		if moved >= pos {
			return
		}
		pos = moved
	}
}

func (inst *SearchableTextView) moveToFirstNonBlank(mod tcell.ModMask) {
	var text, pos = inst.textArea.GetText(), inst.cursorPos()
	var indent = firstNonBlank(text, pos) - lineStart(text, pos)
	inst.moveToLineStart(mod)
	inst.pressKey(tcell.KeyRight, mod, indent)
}

func (inst *SearchableTextView) baseKeyInuptHandler(event *tcell.EventKey) *tcell.EventKey {
	if event == nil {
		return nil
	}

	switch event.Key() {
	case APP_KEY_BINDINGS.TextViewPageUp, APP_KEY_BINDINGS.TextViewPageDown:
		// These can be keys the text area edits with, but only move here
		if inst.vimMode == VimModeInsert {
			return nil
		}
		return event
	case // Disable text area default edititing key events
		tcell.KeyCtrlY, tcell.KeyCtrlZ, tcell.KeyCtrlX, tcell.KeyCtrlV,
		tcell.KeyCtrlH, tcell.KeyCtrlD, tcell.KeyCtrlK, tcell.KeyCtrlW,
		tcell.KeyCtrlU, tcell.KeyBackspace2, tcell.KeyDelete, tcell.KeyTab,
		tcell.KeyEnter:
		return nil
	case APP_KEY_BINDINGS.Escape:
		if inst.vimMode == VimModeVisualLine {
			inst.leaveVisualLine(inst.lineCursor)
			return nil
		}
		inst.vimMode = VimModeNormal
		var _, _, end_pos = inst.textArea.GetSelection()
		inst.textArea.Select(end_pos, end_pos)
		return nil
	}
	return event
}

func (inst *SearchableTextView) normalModeInputHandler(event *tcell.EventKey) *tcell.EventKey {

	if event == nil {
		return nil
	}

	if inst.vimMode != VimModeNormal {
		return event
	}

	switch event.Key() {
	case APP_KEY_BINDINGS.TextViewPageUp:
		inst.moveHalfPage(tcell.KeyUp, tcell.ModNone)
		return nil
	case APP_KEY_BINDINGS.TextViewPageDown:
		inst.moveHalfPage(tcell.KeyDown, tcell.ModNone)
		return nil
	case APP_KEY_BINDINGS.TextViewRedo:
		return tcell.NewEventKey(tcell.KeyCtrlY, 0, 0)
	}

	if isCtrlLetter(event) {
		return ctrlLetterKey(event, tcell.ModNone)
	}
	if unicode.IsControl(event.Rune()) {
		return event
	}

	var updateSearch = false

	switch event.Rune() {
	case APP_KEY_BINDINGS.TextViewVisualMode:
		inst.vimMode = VimModeVisual
		_, inst.visualAnchor, _ = inst.textArea.GetSelection()
		return nil
	case APP_KEY_BINDINGS.TextViewVisualLine:
		// The cursor counts as at the start of a match that is selected
		_, inst.visualAnchor, _ = inst.textArea.GetSelection()
		inst.startVisualLine(inst.visualAnchor)
		return nil
	case APP_KEY_BINDINGS.TextViewInsertMode:
		if !inst.readOnly {
			inst.vimMode = VimModeInsert
		}
		return nil
	case APP_KEY_BINDINGS.MoveUpRune:
		return tcell.NewEventKey(tcell.KeyUp, 0, 0)
	case APP_KEY_BINDINGS.MoveDownRune:
		return tcell.NewEventKey(tcell.KeyDown, 0, 0)
	case APP_KEY_BINDINGS.MoveLeftRune:
		return tcell.NewEventKey(tcell.KeyLeft, 0, 0)
	case APP_KEY_BINDINGS.MoveRightRune:
		return tcell.NewEventKey(tcell.KeyRight, 0, 0)
	case APP_KEY_BINDINGS.MoveFirstColumn:
		inst.moveToLineStart(tcell.ModNone)
		return nil
	case APP_KEY_BINDINGS.MoveLineStartRune:
		inst.moveToFirstNonBlank(tcell.ModNone)
		return nil
	case APP_KEY_BINDINGS.MoveLineEndRune:
		return tcell.NewEventKey(tcell.KeyCtrlE, 0, 0)
	case APP_KEY_BINDINGS.MovePageTopRune:
		inst.textArea.Select(0, 0)
		inst.scrollToCursor()
		return nil
	case APP_KEY_BINDINGS.MovePageBottomRune:
		var l = inst.textArea.GetTextLength()
		inst.textArea.Select(l, l)
		inst.scrollToCursor()
		return nil
	case APP_KEY_BINDINGS.TextViewWordRight:
		return tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModCtrl)
	case APP_KEY_BINDINGS.TextViewWordLeft:
		return tcell.NewEventKey(tcell.KeyLeft, 0, tcell.ModCtrl)
	case APP_KEY_BINDINGS.NextSearch:
		if len(inst.searchPositions) > 0 {
			updateSearch = true
			inst.nextSearchPosition = inst.nextMatch()
		}
	case APP_KEY_BINDINGS.PrevSearch:
		if len(inst.searchPositions) > 0 {
			updateSearch = true
			inst.nextSearchPosition = inst.prevMatch()
		}
	case APP_KEY_BINDINGS.TextViewUndo:
		return tcell.NewEventKey(tcell.KeyCtrlZ, 0, 0)
	}

	if updateSearch {
		inst.updateSearchPosition()
	}
	return nil
}

func (inst *SearchableTextView) visualModeInputHandler(event *tcell.EventKey) *tcell.EventKey {
	if event == nil {
		return nil
	}

	if inst.vimMode != VimModeVisual {
		return event
	}

	switch event.Key() {
	case APP_KEY_BINDINGS.TextViewPageUp:
		inst.moveHalfPage(tcell.KeyUp, tcell.ModShift)
		return nil
	case APP_KEY_BINDINGS.TextViewPageDown:
		inst.moveHalfPage(tcell.KeyDown, tcell.ModShift)
		return nil
	case APP_KEY_BINDINGS.TextViewRedo:
		return tcell.NewEventKey(tcell.KeyCtrlY, 0, 0)
	}

	if isCtrlLetter(event) {
		return ctrlLetterKey(event, tcell.ModShift)
	}
	if unicode.IsControl(event.Rune()) {
		return event
	}

	switch event.Rune() {
	case APP_KEY_BINDINGS.TextViewVisualMode:
		inst.vimMode = VimModeNormal
		return nil
	case APP_KEY_BINDINGS.TextViewVisualLine:
		inst.startVisualLine(inst.cursorPos())
		return nil
	case APP_KEY_BINDINGS.TextCopy:
		return tcell.NewEventKey(tcell.KeyCtrlQ, 0, 0)
	case APP_KEY_BINDINGS.MoveUpRune:
		return tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModShift)
	case APP_KEY_BINDINGS.MoveDownRune:
		return tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModShift)
	case APP_KEY_BINDINGS.MoveLeftRune:
		return tcell.NewEventKey(tcell.KeyLeft, 0, tcell.ModShift)
	case APP_KEY_BINDINGS.MoveRightRune:
		return tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModShift)
	case APP_KEY_BINDINGS.MoveFirstColumn:
		inst.moveToLineStart(tcell.ModShift)
		return nil
	case APP_KEY_BINDINGS.MoveLineStartRune:
		inst.moveToFirstNonBlank(tcell.ModShift)
		return nil
	case APP_KEY_BINDINGS.MoveLineEndRune:
		return tcell.NewEventKey(tcell.KeyCtrlE, 0, tcell.ModShift)
	case APP_KEY_BINDINGS.MovePageTopRune:
		var _, _, end = inst.textArea.GetSelection()
		// Select always places the cursor at the end of selection, workaround TBD
		inst.textArea.Select(end, 0)
		inst.visualAnchor = 0
		// The cursor stays at the end of the selection, so show the top directly
		inst.textArea.SetOffset(0, 0)
		return nil
	case APP_KEY_BINDINGS.MovePageBottomRune:
		var _, start, _ = inst.textArea.GetSelection()
		inst.textArea.Select(start, inst.textArea.GetTextLength())
		inst.visualAnchor = start
		inst.scrollToCursor()
		return nil
	case APP_KEY_BINDINGS.TextViewWordRight:
		return tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModCtrl|tcell.ModShift)
	case APP_KEY_BINDINGS.TextViewWordLeft:
		return tcell.NewEventKey(tcell.KeyLeft, 0, tcell.ModCtrl|tcell.ModShift)
	}
	return nil
}

// startVisualLine selects the whole lines from the anchor to the cursor
func (inst *SearchableTextView) startVisualLine(cursor int) {
	inst.vimMode = VimModeVisualLine
	inst.lineCursor = cursor
	inst.selectLines()
}

func (inst *SearchableTextView) selectLines() {
	inst.textArea.Select(wholeLines(
		inst.textArea.GetText(),
		min(inst.visualAnchor, inst.lineCursor), max(inst.visualAnchor, inst.lineCursor),
	))
}

func (inst *SearchableTextView) leaveVisualLine(cursor int) {
	inst.vimMode = VimModeNormal
	inst.textArea.Select(cursor, cursor)
	inst.scrollToCursor()
}

// selectCharsOfLines goes from selecting whole lines to the characters between
// the anchor and the cursor
func (inst *SearchableTextView) selectCharsOfLines() {
	inst.vimMode = VimModeVisual
	// The text area has its cursor at the end of what it selects
	var start, end = min(inst.visualAnchor, inst.lineCursor), max(inst.visualAnchor, inst.lineCursor)
	inst.textArea.Select(start, end)
	inst.visualAnchor = start
	inst.scrollToCursor()
}

// handleObjectKey takes the keys of the text objects iw and aw, which are
// copied after the copy key in normal mode and selected in visual mode. It
// returns whether the key is one of them. Other keys drop the ones before, and
// do what they do on their own.
func (inst *SearchableTextView) handleObjectKey(event *tcell.EventKey) bool {
	var pending = inst.pendingObject
	inst.pendingObject = ""
	if event == nil || event.Key() != tcell.KeyRune || inst.vimMode == VimModeInsert {
		return false
	}

	// The copy key is kept as y whatever it is bound to
	const copyOperator = "y"
	var r = event.Rune()
	var normal = inst.vimMode == VimModeNormal
	switch {
	case r == wordObjectKey && len(pending) > 0 && pending != copyOperator:
		var around = strings.HasSuffix(pending, string(aroundObject))
		if normal {
			inst.copyWordObject(around)
		} else {
			inst.selectWordObject(around)
		}
	case startsObject(r) && (!normal || pending == copyOperator):
		inst.pendingObject = pending + string(r)
		if !normal {
			inst.pendingObject = string(r)
		}
	case normal && r == APP_KEY_BINDINGS.TextCopy:
		inst.pendingObject = copyOperator
	default:
		return false
	}
	return true
}

// copyWordObject copies the word object at the cursor, which goes to its start
func (inst *SearchableTextView) copyWordObject(around bool) {
	// The cursor counts as at the start of a match that is selected
	var _, cursor, _ = inst.textArea.GetSelection()
	var start, end = wordObject(inst.textArea.GetText(), cursor, 1, around)
	if start == end {
		return
	}
	inst.textArea.Select(start, end)
	inst.pressKey(tcell.KeyCtrlQ, tcell.ModNone, 1)
	inst.textArea.Select(start, start)
	inst.scrollToCursor()
}

// selectWordObject selects the word object at the cursor when nothing is
// selected yet, and otherwise takes in the next one in the direction of the
// cursor
func (inst *SearchableTextView) selectWordObject(around bool) {
	if inst.vimMode == VimModeVisualLine {
		inst.selectCharsOfLines()
	}

	var text, pos = inst.textArea.GetText(), inst.cursorPos()
	var _, start, end = inst.textArea.GetSelection()
	switch {
	case start == end:
		var objectStart, objectEnd = wordObject(text, pos, 1, around)
		inst.textArea.Select(objectStart, objectEnd)
		inst.visualAnchor = objectStart
		inst.scrollToCursor()
	case pos == end:
		inst.textArea.Select(start, objectEnd(text, pos, 1, around))
		inst.scrollToCursor()
	default:
		// The text area only has its cursor at the start of what is selected
		// when it is moved there
		for target := objectStart(text, pos, 1, around); pos > target; {
			inst.pressKey(tcell.KeyLeft, tcell.ModShift, 1)
			var moved = inst.cursorPos()
			if moved >= pos {
				return
			}
			pos = moved
		}
	}
}

// handleVisualLineKey handles the keys while whole lines are selected. The
// moves are those of normal mode, from the cursor.
func (inst *SearchableTextView) handleVisualLineKey(event *tcell.EventKey) {
	if event == nil {
		return
	}

	if event.Key() == tcell.KeyRune {
		switch event.Rune() {
		case APP_KEY_BINDINGS.TextViewVisualLine:
			inst.leaveVisualLine(inst.lineCursor)
			return
		case APP_KEY_BINDINGS.TextViewVisualMode:
			inst.selectCharsOfLines()
			return
		case APP_KEY_BINDINGS.TextCopy:
			inst.pressKey(tcell.KeyCtrlQ, tcell.ModNone, 1)
			inst.leaveVisualLine(min(inst.visualAnchor, inst.lineCursor))
			return
		}
	}
	if !movesTextCursor(event) {
		return
	}

	inst.vimMode = VimModeNormal
	inst.textArea.Select(inst.lineCursor, inst.lineCursor)
	if move := inst.normalModeInputHandler(event); move != nil {
		inst.pressKey(move.Key(), move.Modifiers()&^tcell.ModShift, 1)
	}
	inst.startVisualLine(inst.cursorPos())
}

// movesTextCursor is whether the key only moves the cursor in normal mode
func movesTextCursor(event *tcell.EventKey) bool {
	var keys = APP_KEY_BINDINGS
	if event.Key() == tcell.KeyRune {
		return slices.Contains([]rune{
			keys.MoveUpRune, keys.MoveDownRune, keys.MoveLeftRune, keys.MoveRightRune,
			keys.MoveFirstColumn, keys.MoveLineStartRune, keys.MoveLineEndRune,
			keys.MovePageTopRune, keys.MovePageBottomRune,
			keys.TextViewWordRight, keys.TextViewWordLeft,
		}, event.Rune())
	}
	return slices.Contains([]tcell.Key{
		keys.TextViewPageUp, keys.TextViewPageDown, tcell.KeyCtrlF, tcell.KeyCtrlB,
		tcell.KeyUp, tcell.KeyDown, tcell.KeyLeft, tcell.KeyRight,
		tcell.KeyHome, tcell.KeyEnd, tcell.KeyPgUp, tcell.KeyPgDn,
	}, event.Key())
}

func (inst *SearchableTextView) insertModeInputHandler(event *tcell.EventKey) *tcell.EventKey {
	if event == nil {
		return nil
	}
	if unicode.IsControl(event.Rune()) || inst.vimMode != VimModeInsert {
		return event
	}

	return event
}
