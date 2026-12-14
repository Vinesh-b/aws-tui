package core

import (
	"strings"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
)

// textAreaVim is the state of the vim mode of a text area. Text areas start
// in normal mode, where keys move and edit as they do in vim, i and the like
// enter insert mode, where keys type, and Esc goes back. It is only used on
// the UI goroutine.
//
// The keys that have a binding, such as the moves and visual mode, take it
// from the bindings, as the text views do. The others are vim's: a A I o O to
// insert, x X D C s S, the operators d c y with a motion or doubled, p P, e
// the text objects iw and aw, and counts before any of them.
type textAreaVim struct {
	mode VimMode
	// count is the count typed before a command, or 0
	count int
	// operator is a pending d, c or y, waiting for its motion
	operator      rune
	operatorCount int
	// sequence is the keys typed so far of a sequence, such as the first g of
	// gg
	sequence []rune
	// object is the i or a typed of a text object such as iw, or 0
	object rune
	// anchor and cursor are the ends of the selection of visual mode, which
	// takes in the character under the cursor as vim's does, or the lines of
	// both when it selects whole lines
	anchor, cursor int
	register       vimRegister
}

// vimRegister is what was last yanked or deleted. Text deleted or yanked by
// whole lines is put in as whole lines.
type vimRegister struct {
	text     string
	linewise bool
	set      bool
}

func (inst *textAreaVim) resetPending() {
	inst.count = 0
	inst.operator = 0
	inst.operatorCount = 0
	inst.sequence = nil
	inst.object = 0
}

// takeCount is the count typed, which is 1 without one, and clears it
func (inst *textAreaVim) takeCount() int {
	var count = max(inst.count, 1)
	inst.count = 0
	return count
}

var vimModeLabels = map[VimMode]string{
	VimModeInsert:     "-- INSERT --",
	VimModeVisual:     "-- VISUAL --",
	VimModeVisualLine: "-- VISUAL LINE --",
}

// VimMode is the mode the text area is in
func (inst *TextArea) VimMode() VimMode {
	return inst.vim.mode
}

func (inst *TextArea) setVimMode(mode VimMode) {
	inst.vim.mode = mode
	inst.vim.resetPending()
}

// cursorPos is where the cursor is, as a position in the text
func (inst *TextArea) cursorPos() int {
	var _, start, end = inst.GetSelection()
	if start == end {
		return start
	}
	return end
}

func (inst *TextArea) moveCursor(pos int) {
	inst.Select(pos, pos)
	scrollTextAreaToCursor(inst.syntaxTextArea.TextArea)
}

// paintVimMode shows the mode on the bottom border, as vim shows it under the
// text. Normal mode is shown as nothing, as in vim.
func (inst *TextArea) paintVimMode(screen tcell.Screen) {
	var label, ok = vimModeLabels[inst.vim.mode]
	if !ok || !inst.HasFocus() {
		return
	}
	var x, y, width, height = inst.GetRect()
	var start = x + width - 2 - len(label)
	if start <= x || height < 2 {
		return
	}
	for i, r := range label {
		var _, style, _ = screen.Get(start+i, y+height-1)
		screen.Put(start+i, y+height-1, string(r), style.Foreground(inst.appTheme.TertiaryTextColour))
	}
}

// handleVimKey handles the key in the mode the text area is in. edit passes a
// key on to tview's editing.
func (inst *TextArea) handleVimKey(event *tcell.EventKey, edit func(event *tcell.EventKey)) {
	switch inst.vim.mode {
	case VimModeInsert:
		inst.handleInsertKey(event, edit)
	case VimModeVisual, VimModeVisualLine:
		inst.handleVisualKey(event, edit)
	default:
		inst.handleNormalKey(event, edit)
	}
}

func (inst *TextArea) handleInsertKey(event *tcell.EventKey, edit func(event *tcell.EventKey)) {
	var key = event.Key()
	switch {
	case key == APP_KEY_BINDINGS.Escape:
		// As in vim, the cursor goes back onto the last character typed
		var text, pos = inst.GetText(), inst.cursorPos()
		if pos > lineStart(text, pos) {
			inst.moveCursor(prevRunePos(text, pos))
		}
		inst.setVimMode(VimModeNormal)
		return
	case (key == tcell.KeyRight || key == tcell.KeyEnd) && event.Modifiers() == tcell.ModNone:
		if remainder, cursor := inst.suggestion(); len(remainder) > 0 {
			inst.Replace(cursor, cursor, remainder)
			return
		}
	}
	edit(event)
}

func (inst *TextArea) halfPage() int {
	var _, _, _, height = inst.GetInnerRect()
	return halfPage(height)
}

func vimKey(key tcell.Key) *tcell.EventKey {
	return tcell.NewEventKey(key, 0, tcell.ModNone)
}

// repeatKey passes the key on to tview's editing count times
func repeatKey(edit func(event *tcell.EventKey), key tcell.Key, mod tcell.ModMask, count int) {
	for range count {
		edit(tcell.NewEventKey(key, 0, mod))
	}
}

// handleNormalKey moves and edits as vim's normal mode does. Keys that would
// type or edit as tview does are not passed on.
func (inst *TextArea) handleNormalKey(event *tcell.EventKey, edit func(event *tcell.EventKey)) {
	var vim = &inst.vim
	var keys = APP_KEY_BINDINGS

	if event.Key() != tcell.KeyRune {
		var count = vim.takeCount()
		var pendingOperator = vim.operator != 0
		vim.resetPending()
		if pendingOperator {
			return
		}
		switch event.Key() {
		case keys.TextViewPageUp:
			repeatKey(edit, tcell.KeyUp, tcell.ModNone, count*inst.halfPage())
		case keys.TextViewPageDown:
			repeatKey(edit, tcell.KeyDown, tcell.ModNone, count*inst.halfPage())
		case keys.TextViewRedo:
			repeatKey(edit, tcell.KeyCtrlY, tcell.ModNone, count)
		case tcell.KeyUp, tcell.KeyDown, tcell.KeyLeft, tcell.KeyRight,
			tcell.KeyHome, tcell.KeyEnd, tcell.KeyPgUp, tcell.KeyPgDn:
			if event.Modifiers()&tcell.ModShift == 0 {
				repeatKey(edit, event.Key(), event.Modifiers(), count)
			}
		case tcell.KeyBackspace, tcell.KeyBackspace2:
			inst.runNormalRune(keys.MoveLeftRune, count, edit)
		case tcell.KeyEnter:
			inst.runNormalRune(keys.MoveDownRune, count, edit)
		case tcell.KeyDelete:
			inst.runNormalRune('x', count, edit)
		case tcell.KeyCtrlQ:
			// Copies what is selected, such as with the mouse, and edits nothing
			edit(event)
		}
		return
	}
	if event.Modifiers()&(tcell.ModAlt|tcell.ModCtrl) != 0 {
		vim.resetPending()
		return
	}

	var r = event.Rune()
	if vim.object != 0 {
		// As in vim, the operator is dropped with a key that is no object
		var operator, around = vim.operator, vim.object == aroundObject
		var count = vim.takeCount() * max(vim.operatorCount, 1)
		vim.resetPending()
		if r == wordObjectKey {
			var start, end = wordObject(inst.GetText(), inst.cursorPos(), count, around)
			inst.applyCharwise(operator, start, end)
		}
		return
	}
	if len(vim.sequence) > 0 {
		var typed = append(vim.sequence, r)
		vim.sequence = nil
		var top = []rune(keys.MoveTopSequence)
		if string(typed) == string(top) {
			inst.runNormalRune(vimTopMotion, 0, edit)
			return
		}
		if len(typed) < len(top) && string(top[:len(typed)]) == string(typed) {
			vim.sequence = typed
			return
		}
		// A key that ends no sequence drops the keys before it
	}
	if (r >= '1' && r <= '9') || (r == '0' && vim.count > 0) {
		vim.count = vim.count*10 + int(r-'0')
		return
	}
	if top := []rune(keys.MoveTopSequence); len(top) > 1 && r == top[0] {
		vim.sequence = []rune{r}
		return
	}
	if vim.operator != 0 && startsObject(r) {
		vim.object = r
		return
	}
	inst.runNormalRune(r, 0, edit)
}

// vimTopMotion stands for the sequence that moves to the top, gg
const vimTopMotion rune = -1

// runNormalRune runs a command or motion of normal mode. count is the count
// for keys that are not runes, or 0 to take the one typed.
func (inst *TextArea) runNormalRune(r rune, count int, edit func(event *tcell.EventKey)) {
	var vim = &inst.vim
	var keys = APP_KEY_BINDINGS
	var explicitCount = vim.count > 0 || count > 0
	if count == 0 {
		count = vim.takeCount()
	}
	var text, pos = inst.GetText(), inst.cursorPos()

	if vim.operator != 0 {
		var operator = vim.operator
		var total = count * max(vim.operatorCount, 1)
		explicitCount = explicitCount || vim.operatorCount > 0
		vim.resetPending()

		if r == operator || (operator == 'y' && r == keys.TextCopy) {
			var first = lineNumber(text, pos)
			inst.applyLinewise(operator, first, first+total-1)
			return
		}
		// As in vim, cw on a word changes to its end, as ce does
		if operator == 'c' && r == keys.TextViewWordRight && pos < len(text) && classAt(text, pos) != blankClass {
			r = 'e'
		}
		var motion, ok = inst.vimMotion(r, total, explicitCount, text, pos, true, edit)
		if !ok {
			return
		}
		if motion.linewise {
			inst.applyLinewise(operator, lineNumber(text, pos), lineNumber(text, motion.target))
			return
		}
		var start, end = min(pos, motion.target), max(pos, motion.target)
		if motion.inclusive {
			end = nextRunePos(text, end)
		}
		inst.applyCharwise(operator, start, end)
		return
	}

	switch r {
	case keys.TextViewInsertMode:
		inst.setVimMode(VimModeInsert)
	case 'a':
		if pos < lineEnd(text, pos) {
			inst.moveCursor(nextRunePos(text, pos))
		}
		inst.setVimMode(VimModeInsert)
	case 'A':
		inst.moveCursor(lineEnd(text, pos))
		inst.setVimMode(VimModeInsert)
	case 'I':
		inst.moveCursor(firstNonBlank(text, pos))
		inst.setVimMode(VimModeInsert)
	case 'o':
		var end = lineEnd(text, pos)
		inst.Replace(end, end, "\n")
		inst.setVimMode(VimModeInsert)
	case 'O':
		var start = lineStart(text, pos)
		inst.Replace(start, start, "\n")
		inst.moveCursor(start)
		inst.setVimMode(VimModeInsert)
	case keys.TextViewVisualMode, keys.TextViewVisualLine:
		vim.anchor, vim.cursor = pos, pos
		inst.setVimMode(visualModeOf(r))
		inst.showVisualSelection()
	case keys.TextViewUndo:
		repeatKey(edit, tcell.KeyCtrlZ, tcell.ModNone, count)
	case 'x', 'X', 'D', 'C', 's', 'S':
		var shorthand = map[rune][2]rune{
			'x': {'d', 'l'}, 'X': {'d', 'h'}, 'D': {'d', '$'},
			'C': {'c', '$'}, 's': {'c', 'l'}, 'S': {'c', 'c'},
		}[r]
		vim.operator, vim.operatorCount = shorthand[0], count
		inst.runNormalRune(shorthand[1], 1, edit)
	case 'd', 'c', keys.TextCopy:
		vim.operator, vim.operatorCount = r, 0
		if explicitCount {
			vim.operatorCount = count
		}
		if r == keys.TextCopy {
			vim.operator = 'y'
		}
	case 'p', 'P':
		inst.vimPaste(r == 'p', count)
	default:
		if motion, ok := inst.vimMotion(r, count, explicitCount, text, pos, false, edit); ok && motion.moved {
			inst.moveCursor(motion.target)
		}
	}
}

// vimMotionResult is where a motion goes. moved is false for motions that
// moved the cursor themselves, through tview.
type vimMotionResult struct {
	target    int
	linewise  bool
	inclusive bool
	moved     bool
}

// vimMotion works out where the motion goes from pos. forOperator is set when
// it is the motion of an operator, which may reach past the last character of
// a line.
func (inst *TextArea) vimMotion(
	r rune, count int, explicitCount bool, text string, pos int, forOperator bool, edit func(event *tcell.EventKey),
) (vimMotionResult, bool) {
	var keys = APP_KEY_BINDINGS
	var start, end = lineStart(text, pos), lineEnd(text, pos)
	var target = pos

	switch r {
	case keys.MoveLeftRune:
		for range count {
			if target > start {
				target = prevRunePos(text, target)
			}
		}
	case keys.MoveRightRune:
		var last = lastCharOfLine(text, pos)
		if forOperator {
			last = end
		}
		for range count {
			if target < last {
				target = nextRunePos(text, target)
			}
		}
	case keys.MoveFirstColumn:
		target = start
	case keys.MoveLineStartRune:
		target = firstNonBlank(text, pos)
	case keys.MoveLineEndRune:
		var line = startOfLine(text, lineNumber(text, pos)+count-1)
		target = lastCharOfLine(text, line)
		if forOperator {
			return vimMotionResult{target: lineEnd(text, line), moved: true}, true
		}
	case keys.TextViewWordRight:
		for range count {
			target = wordForward(text, target)
		}
		// As in vim, an operator on the last word of a line stops at its end
		if forOperator && count == 1 && target > end && pos < end {
			target = end
		}
	case keys.TextViewWordLeft:
		for range count {
			target = wordBackward(text, target)
		}
	case 'e':
		for range count {
			target = wordEnd(text, target)
		}
		return vimMotionResult{target: target, inclusive: true, moved: true}, true
	case keys.MoveUpRune, keys.MoveDownRune:
		var line = lineNumber(text, pos)
		if r == keys.MoveUpRune {
			line = max(line-count, 0)
		} else {
			line = min(line+count, lineCount(text)-1)
		}
		if forOperator {
			return vimMotionResult{target: startOfLine(text, line), linewise: true, moved: true}, true
		}
		// tview keeps the column the cursor was in across short lines
		var key = tcell.KeyDown
		if r == keys.MoveUpRune {
			key = tcell.KeyUp
		}
		repeatKey(edit, key, tcell.ModNone, count)
		return vimMotionResult{}, true
	case keys.MovePageBottomRune, vimTopMotion:
		var line = lineCount(text) - 1
		if r == vimTopMotion {
			line = 0
		}
		if explicitCount {
			line = min(count, lineCount(text)) - 1
		}
		target = firstNonBlank(text, startOfLine(text, line))
		return vimMotionResult{target: target, linewise: true, moved: true}, true
	default:
		return vimMotionResult{}, false
	}
	return vimMotionResult{target: target, moved: true}, true
}

// copyToRegister keeps the text for p and puts it on the clipboard, as the
// text views' copy does
func (inst *TextArea) copyToRegister(text string, linewise bool) {
	inst.vim.register = vimRegister{text: text, linewise: linewise, set: true}
	if inst.copyText != nil {
		inst.copyText(text)
	}
}

// applyCharwise runs the operator on the text from start to end
func (inst *TextArea) applyCharwise(operator rune, start, end int) {
	var text = inst.GetText()
	if start >= end {
		if operator == 'c' {
			inst.setVimMode(VimModeInsert)
		}
		return
	}
	inst.copyToRegister(text[start:end], false)
	switch operator {
	case 'y':
		inst.moveCursor(start)
	case 'd':
		inst.Replace(start, end, "")
		var after = inst.GetText()
		inst.moveCursor(min(start, lastCharOfLine(after, min(start, len(after)))))
	case 'c':
		inst.Replace(start, end, "")
		inst.setVimMode(VimModeInsert)
	}
}

// applyLinewise runs the operator on the lines from first to last, in either
// order, which are clamped to the lines there are
func (inst *TextArea) applyLinewise(operator rune, first, last int) {
	var text = inst.GetText()
	first, last = min(first, last), max(first, last)
	last = min(last, lineCount(text)-1)
	var start = startOfLine(text, first)
	var contentEnd = lineEnd(text, startOfLine(text, last))
	var end = min(contentEnd+1, len(text))

	var lines = text[start:contentEnd] + "\n"
	inst.copyToRegister(lines, true)

	switch operator {
	case 'y':
	case 'd':
		// The last line has no newline after it, so the one before goes
		if end == len(text) && contentEnd == len(text) && start > 0 {
			start--
		}
		inst.Replace(start, end, "")
		var after = inst.GetText()
		inst.moveCursor(firstNonBlank(after, startOfLine(after, min(first, lineCount(after)-1))))
	case 'c':
		inst.Replace(start, contentEnd, "")
		inst.moveCursor(start)
		inst.setVimMode(VimModeInsert)
	}
}

// vimPaste puts the register in after the cursor, or before it, count times.
// Lines go below or above the line of the cursor. Without a register the
// clipboard is put in.
func (inst *TextArea) vimPaste(after bool, count int) {
	var register = inst.vim.register
	if !register.set && inst.pasteText != nil {
		register = vimRegister{text: inst.pasteText(), set: true}
	}
	if len(register.text) == 0 {
		return
	}

	var text, pos = inst.GetText(), inst.cursorPos()
	var paste = strings.Repeat(register.text, count)

	if register.linewise {
		var at = lineStart(text, pos)
		if after {
			var end = lineEnd(text, pos)
			if end == len(text) {
				// The text does not end in a newline to put the lines after
				inst.Replace(end, end, "\n"+strings.TrimSuffix(paste, "\n"))
				inst.moveCursor(firstNonBlank(inst.GetText(), end+1))
				return
			}
			at = end + 1
		}
		inst.Replace(at, at, paste)
		inst.moveCursor(firstNonBlank(inst.GetText(), at))
		return
	}

	var at = pos
	if after && pos < lineEnd(text, pos) {
		at = nextRunePos(text, pos)
	}
	inst.Replace(at, at, paste)
	// The cursor goes on the last character put in
	var _, size = utf8.DecodeLastRuneInString(paste)
	inst.moveCursor(at + len(paste) - size)
}

// visualModeOf is the visual mode the key selects in
func visualModeOf(r rune) VimMode {
	if r == APP_KEY_BINDINGS.TextViewVisualLine {
		return VimModeVisualLine
	}
	return VimModeVisual
}

// showVisualSelection selects from the anchor to the cursor, taking in the
// character at whichever end is last, or the whole of the lines
func (inst *TextArea) showVisualSelection() {
	// The text area has its cursor at the end of what is selected, so it is
	// scrolled to the cursor of the selection before
	inst.moveCursor(inst.vim.cursor)
	var start, end = inst.visualRange(inst.GetText())
	inst.Select(start, end)
}

func (inst *TextArea) visualRange(text string) (int, int) {
	var start, end = min(inst.vim.anchor, inst.vim.cursor), max(inst.vim.anchor, inst.vim.cursor)
	if inst.vim.mode == VimModeVisualLine {
		return wholeLines(text, start, end)
	}
	return start, nextRunePos(text, end)
}

func (inst *TextArea) handleVisualKey(event *tcell.EventKey, edit func(event *tcell.EventKey)) {
	var vim = &inst.vim
	var keys = APP_KEY_BINDINGS
	// The text can have been set since the last key
	var length = inst.GetTextLength()
	vim.anchor, vim.cursor = min(vim.anchor, length), min(vim.cursor, length)

	var leave = func() {
		inst.setVimMode(VimModeNormal)
		inst.moveCursor(vim.cursor)
	}

	var object = vim.object
	vim.object = 0
	if event.Key() != tcell.KeyRune {
		switch event.Key() {
		case keys.Escape:
			leave()
		case keys.TextViewPageUp:
			vim.count = vim.takeCount() * inst.halfPage()
			inst.moveVisual(keys.MoveUpRune, edit)
		case keys.TextViewPageDown:
			vim.count = vim.takeCount() * inst.halfPage()
			inst.moveVisual(keys.MoveDownRune, edit)
		case tcell.KeyLeft:
			inst.moveVisual(keys.MoveLeftRune, edit)
		case tcell.KeyRight:
			inst.moveVisual(keys.MoveRightRune, edit)
		case tcell.KeyUp:
			inst.moveVisual(keys.MoveUpRune, edit)
		case tcell.KeyDown:
			inst.moveVisual(keys.MoveDownRune, edit)
		}
		return
	}

	var r = event.Rune()
	if object != 0 {
		var count = vim.takeCount()
		if r == wordObjectKey {
			inst.selectWordObject(count, object == aroundObject)
		}
		return
	}
	if len(vim.sequence) > 0 {
		var typed = append(vim.sequence, r)
		vim.sequence = nil
		if string(typed) == keys.MoveTopSequence {
			inst.moveVisual(vimTopMotion, edit)
			return
		}
	}
	if (r >= '1' && r <= '9') || (r == '0' && vim.count > 0) {
		vim.count = vim.count*10 + int(r-'0')
		return
	}
	if top := []rune(keys.MoveTopSequence); len(top) > 1 && r == top[0] {
		vim.sequence = []rune{r}
		return
	}

	if startsObject(r) {
		vim.object = r
		return
	}

	var text = inst.GetText()
	switch r {
	case keys.TextViewVisualMode, keys.TextViewVisualLine:
		// The key of the other visual mode keeps what is selected
		if mode := visualModeOf(r); mode != vim.mode {
			inst.setVimMode(mode)
			inst.showVisualSelection()
			return
		}
		leave()
	case 'o':
		vim.anchor, vim.cursor = vim.cursor, vim.anchor
		inst.showVisualSelection()
	case keys.TextCopy, 'd', 'x', 'c', 's':
		var start, end = inst.visualRange(text)
		var operator = map[rune]rune{keys.TextCopy: 'y', 'd': 'd', 'x': 'd', 'c': 'c', 's': 'c'}[r]
		var linewise = vim.mode == VimModeVisualLine
		inst.setVimMode(VimModeNormal)
		if linewise {
			inst.moveCursor(min(vim.anchor, vim.cursor))
			inst.applyLinewise(operator, lineNumber(text, vim.anchor), lineNumber(text, vim.cursor))
			return
		}
		inst.applyCharwise(operator, start, end)
	default:
		inst.moveVisual(r, edit)
	}
}

// selectWordObject selects the word objects at the cursor when one character is
// selected, and otherwise takes in the next ones in the direction of the
// cursor. As in vim, it selects characters even when whole lines were.
func (inst *TextArea) selectWordObject(count int, around bool) {
	var vim = &inst.vim
	var text = inst.GetText()
	switch {
	case vim.anchor == vim.cursor:
		if start, end := wordObject(text, vim.cursor, count, around); end > start {
			vim.anchor, vim.cursor = start, prevRunePos(text, end)
		}
	case vim.anchor < vim.cursor:
		var next = min(nextRunePos(text, vim.cursor), lineEnd(text, vim.cursor))
		if end := objectEnd(text, next, count, around); end > next {
			vim.cursor = prevRunePos(text, end)
		}
	default:
		vim.cursor = objectStart(text, vim.cursor, count, around)
	}
	inst.setVimMode(VimModeVisual)
	inst.showVisualSelection()
}

// moveVisual moves the cursor end of the visual selection by the motion
func (inst *TextArea) moveVisual(r rune, edit func(event *tcell.EventKey)) {
	var vim = &inst.vim
	var explicitCount = vim.count > 0
	var count = vim.takeCount()
	var text = inst.GetText()

	// Up and down go through tview, from the cursor on its own, so that it
	// keeps its column
	if r == APP_KEY_BINDINGS.MoveUpRune || r == APP_KEY_BINDINGS.MoveDownRune {
		inst.Select(vim.cursor, vim.cursor)
	}
	var motion, ok = inst.vimMotion(r, count, explicitCount, text, vim.cursor, false, edit)
	if !ok {
		inst.showVisualSelection()
		return
	}
	if motion.moved {
		vim.cursor = motion.target
	} else {
		vim.cursor = inst.cursorPos()
	}
	if vim.cursor >= len(text) && len(text) > 0 {
		vim.cursor = prevRunePos(text, len(text))
	}
	inst.showVisualSelection()
}
