package core

import (
	"slices"

	"github.com/gdamore/tcell/v2"
)

// The text objects of vim that are supported: iw is the word the cursor is on
// and aw the word with the blanks after it, or before it when there are none
// after. On blanks, iw is the blanks and aw the blanks with the word after.
// They stay on the line of the cursor.
const (
	innerObject   rune = 'i'
	aroundObject  rune = 'a'
	wordObjectKey rune = 'w'
)

// startsObject is whether the key is the first of a text object after an
// operator or in visual mode. A key that was bound to something used there
// does that instead.
func startsObject(r rune) bool {
	var keys = APP_KEY_BINDINGS
	return (r == innerObject || r == aroundObject) &&
		!slices.Contains([]rune{keys.TextCopy, keys.TextViewVisualMode, keys.TextViewVisualLine}, r) &&
		!movesTextCursor(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
}

// runStart is the start of the run of characters of one class pos is in, on
// its line
func runStart(text string, pos int) int {
	var start = lineStart(text, pos)
	for pos > start {
		var prev = prevRunePos(text, pos)
		if classAt(text, prev) != classAt(text, pos) {
			break
		}
		pos = prev
	}
	return pos
}

// runEnd is the end, exclusive, of the run of characters of one class pos is
// in, on its line
func runEnd(text string, pos int) int {
	var end = lineEnd(text, pos)
	if pos >= end {
		return end
	}
	var class = classAt(text, pos)
	for pos < end && classAt(text, pos) == class {
		pos = nextRunePos(text, pos)
	}
	return pos
}

func isBlankAt(text string, pos int) bool {
	return classAt(text, pos) == blankClass
}

// objectEnd is the end, exclusive, of count objects that start at pos
func objectEnd(text string, pos int, count int, around bool) int {
	var line = lineEnd(text, pos)
	for range count {
		if pos >= line {
			break
		}
		var blank = isBlankAt(text, pos)
		pos = runEnd(text, pos)
		if around && pos < line && isBlankAt(text, pos) != blank {
			pos = runEnd(text, pos)
		}
	}
	return pos
}

// objectStart is the start of count objects that end at pos, exclusive
func objectStart(text string, pos int, count int, around bool) int {
	var line = lineStart(text, pos)
	for range count {
		if pos <= line {
			break
		}
		pos = runStart(text, prevRunePos(text, pos))
		if around && pos > line && isBlankAt(text, prevRunePos(text, pos)) != isBlankAt(text, pos) {
			pos = runStart(text, prevRunePos(text, pos))
		}
	}
	return pos
}

// wordObject is the start and end, exclusive, of count objects from the one
// pos is in. They are the same on an empty line.
func wordObject(text string, pos int, count int, around bool) (int, int) {
	if pos >= lineEnd(text, pos) {
		return pos, pos
	}
	var start = runStart(text, pos)
	var end = objectEnd(text, start, count, around)
	if around && !isBlankAt(text, start) && !isBlankAt(text, prevRunePos(text, end)) &&
		start > lineStart(text, start) && isBlankAt(text, prevRunePos(text, start)) {
		start = runStart(text, prevRunePos(text, start))
	}
	return start, end
}
