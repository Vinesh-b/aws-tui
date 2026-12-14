package core

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// The motions of the vim mode of text areas. Positions are byte offsets into
// the text, as tview's TextArea takes them, and always fall on the start of a
// rune.

func lineStart(text string, pos int) int {
	return strings.LastIndexByte(text[:pos], '\n') + 1
}

// lineEnd is the position of the newline that ends the line, or the end of
// the text
func lineEnd(text string, pos int) int {
	if idx := strings.IndexByte(text[pos:], '\n'); idx >= 0 {
		return pos + idx
	}
	return len(text)
}

// wholeLines is the start of the line start is on and the end of the line end
// is on, with its newline. Both are taken to be in the text, which can have
// changed since they were.
func wholeLines(text string, start int, end int) (int, int) {
	start, end = min(start, len(text)), min(end, len(text))
	return lineStart(text, start), min(lineEnd(text, end)+1, len(text))
}

func nextRunePos(text string, pos int) int {
	if pos >= len(text) {
		return len(text)
	}
	var _, size = utf8.DecodeRuneInString(text[pos:])
	return pos + size
}

func prevRunePos(text string, pos int) int {
	if pos <= 0 {
		return 0
	}
	var _, size = utf8.DecodeLastRuneInString(text[:pos])
	return pos - size
}

// lastCharOfLine is where the cursor of normal mode goes at the end of the
// line: on its last character, or at its start when it is empty
func lastCharOfLine(text string, pos int) int {
	var start, end = lineStart(text, pos), lineEnd(text, pos)
	if end == start {
		return start
	}
	return prevRunePos(text, end)
}

func firstNonBlank(text string, pos int) int {
	var end = lineEnd(text, pos)
	var i = lineStart(text, pos)
	for i < end && (text[i] == ' ' || text[i] == '\t') {
		i++
	}
	return i
}

// lineNumber is the index of the line the position is on
func lineNumber(text string, pos int) int {
	return strings.Count(text[:pos], "\n")
}

func lineCount(text string) int {
	return strings.Count(text, "\n") + 1
}

// startOfLine is where the line with the index starts, for an index that is
// clamped to the lines there are
func startOfLine(text string, line int) int {
	var pos = 0
	for ; line > 0; line-- {
		var idx = strings.IndexByte(text[pos:], '\n')
		if idx < 0 {
			break
		}
		pos += idx + 1
	}
	return pos
}

type runeClass int

const (
	blankClass runeClass = iota
	wordClass
	punctuationClass
)

func classOf(r rune) runeClass {
	switch {
	case unicode.IsSpace(r):
		return blankClass
	case r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r):
		return wordClass
	}
	return punctuationClass
}

func classAt(text string, pos int) runeClass {
	var r, _ = utf8.DecodeRuneInString(text[pos:])
	return classOf(r)
}

// wordForward is the start of the next word, as w moves to. A word is a run
// of letters, digits and underscores, or of other characters that are not
// blank.
func wordForward(text string, pos int) int {
	if pos >= len(text) {
		return len(text)
	}
	var class = classAt(text, pos)
	if class != blankClass {
		for pos < len(text) && classAt(text, pos) == class {
			pos = nextRunePos(text, pos)
		}
	}
	for pos < len(text) && classAt(text, pos) == blankClass {
		pos = nextRunePos(text, pos)
	}
	return pos
}

// wordBackward is the start of the word before, or of the one the position
// is inside, as b moves to
func wordBackward(text string, pos int) int {
	pos = prevRunePos(text, pos)
	for pos > 0 && classAt(text, pos) == blankClass {
		pos = prevRunePos(text, pos)
	}
	if pos == 0 || classAt(text, pos) == blankClass {
		return pos
	}
	var class = classAt(text, pos)
	for pos > 0 {
		var prev = prevRunePos(text, pos)
		if classAt(text, prev) != class {
			break
		}
		pos = prev
	}
	return pos
}

// wordEnd is the last character of the word after the position, or of the
// one it is inside, as e moves to
func wordEnd(text string, pos int) int {
	if pos >= len(text) {
		return len(text)
	}
	pos = nextRunePos(text, pos)
	for pos < len(text) && classAt(text, pos) == blankClass {
		pos = nextRunePos(text, pos)
	}
	if pos >= len(text) {
		return prevRunePos(text, len(text))
	}
	var class = classAt(text, pos)
	for {
		var next = nextRunePos(text, pos)
		if next >= len(text) || classAt(text, next) != class {
			return pos
		}
		pos = next
	}
}
