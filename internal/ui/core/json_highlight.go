package core

import (
	"strings"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"github.com/rivo/uniseg"
)

type jsonTokenKind int

const (
	jsonKey jsonTokenKind = iota
	jsonString
	jsonNumber
	jsonLiteral
)

var jsonTokenColours = map[jsonTokenKind]tcell.Color{
	jsonKey:     SyntaxBlue,
	jsonString:  SyntaxGreen,
	jsonNumber:  SyntaxOrange,
	jsonLiteral: SyntaxPurple,
}

// jsonSpan covers the runes [start, end) of a line.
type jsonSpan struct {
	start, end int
	kind       jsonTokenKind
}

// lexJsonLine tokenises one line of pretty printed json. Strings cannot span
// lines in json, so each line can be lexed on its own.
func lexJsonLine(line []rune) []jsonSpan {
	var spans []jsonSpan
	var length = len(line)

	for i := 0; i < length; {
		var c = line[i]
		switch {
		case c == '"':
			var end = i + 1
			for end < length && line[end] != '"' {
				if line[end] == '\\' {
					end++
				}
				end++
			}
			end = min(end+1, length)

			var kind = jsonString
			var next = end
			for next < length && (line[next] == ' ' || line[next] == '\t') {
				next++
			}
			if next < length && line[next] == ':' {
				kind = jsonKey
			}
			spans = append(spans, jsonSpan{i, end, kind})
			i = end
		case c == '-' || (c >= '0' && c <= '9'):
			var end = i + 1
			for end < length && strings.ContainsRune("0123456789.eE+-", line[end]) {
				end++
			}
			spans = append(spans, jsonSpan{i, end, jsonNumber})
			i = end
		case c >= 'a' && c <= 'z':
			var end = i + 1
			for end < length && line[end] >= 'a' && line[end] <= 'z' {
				end++
			}
			switch string(line[i:end]) {
			case "true", "false", "null":
				spans = append(spans, jsonSpan{i, end, jsonLiteral})
			}
			i = end
		default:
			i++
		}
	}

	return spans
}

func runeDisplayWidth(r rune) int {
	if r < 0x7F {
		if r < 0x20 {
			return 0
		}
		return 1
	}
	return uniseg.StringWidth(string(r))
}

// SyntaxSpan colours the runes [Start, End) of a line
type SyntaxSpan struct {
	Start, End int
	Colour     tcell.Color
}

// SyntaxLexer finds the spans to colour in one line of text. Each line is
// lexed on its own, so tokens cannot span lines.
type SyntaxLexer func(line []rune) []SyntaxSpan

func lexJsonSpans(line []rune) []SyntaxSpan {
	var tokens = lexJsonLine(line)
	var spans = make([]SyntaxSpan, 0, len(tokens))
	for _, token := range tokens {
		spans = append(spans, SyntaxSpan{token.start, token.end, jsonTokenColours[token.kind]})
	}
	return spans
}

// syntaxTextArea recolours the cells of a text area after it has drawn them.
// Only the visible lines are lexed, and nothing is done unless there is a
// lexer. Rows map directly to lines, so highlighting turns line wrapping off.
type syntaxTextArea struct {
	*tview.TextArea
	lexer            SyntaxLexer
	jsonHighlighting bool
	lines            []string
}

func newSyntaxTextArea() *syntaxTextArea {
	return &syntaxTextArea{TextArea: tview.NewTextArea()}
}

// setLexer colours the text with the lexer, or not at all when it is nil
func (inst *syntaxTextArea) setLexer(lexer SyntaxLexer) {
	inst.lexer = lexer
	inst.jsonHighlighting = false
	if lexer != nil {
		inst.TextArea.SetWrap(false)
		inst.lines = strings.Split(inst.TextArea.GetText(), "\n")
	} else {
		inst.TextArea.SetWrap(true)
		inst.lines = nil
	}
}

func (inst *syntaxTextArea) setJsonHighlighting(enabled bool) {
	if enabled {
		inst.setLexer(lexJsonSpans)
	} else {
		inst.setLexer(nil)
	}
	inst.jsonHighlighting = enabled
}

// refreshLines lexes the current text, for text that is edited
func (inst *syntaxTextArea) refreshLines() {
	if inst.lexer != nil {
		inst.lines = strings.Split(inst.TextArea.GetText(), "\n")
	}
}

func (inst *syntaxTextArea) setText(text string, cursorAtTheEnd bool) {
	inst.TextArea.SetText(text, cursorAtTheEnd)
	if inst.lexer != nil {
		inst.lines = strings.Split(text, "\n")
	}
}

func (inst *syntaxTextArea) Draw(screen tcell.Screen) {
	inst.TextArea.Draw(screen)
	if inst.lexer != nil {
		inst.paintSyntax(screen)
	}
}

func (inst *syntaxTextArea) paintSyntax(screen tcell.Screen) {
	var x, y, width, height = inst.GetInnerRect()
	var rowOffset, colOffset = inst.GetOffset()

	for row := 0; row < height && rowOffset+row < len(inst.lines); row++ {
		var line = inst.lines[rowOffset+row]
		var spans = inst.lexer([]rune(line))
		var col, idx, state = x - colOffset, 0, -1

		// The text area draws whole grapheme clusters, and tabs as TabSize
		// columns, so the columns are counted in the same way
		for len(line) > 0 && len(spans) > 0 && col < x+width {
			var cluster string
			var boundaries int
			cluster, line, boundaries, state = uniseg.StepString(line, state)

			var clusterWidth = boundaries >> uniseg.ShiftWidth
			if cluster == "\t" {
				clusterWidth = tview.TabSize
			}
			for len(spans) > 0 && spans[0].End <= idx {
				spans = spans[1:]
			}
			if len(spans) > 0 && spans[0].Start <= idx &&
				clusterWidth > 0 && col >= x && col+clusterWidth <= x+width {
				var str, style, _ = screen.Get(col, y+row)
				screen.Put(col, y+row, str, style.Foreground(spans[0].Colour))
			}
			col += clusterWidth
			idx += utf8.RuneCountInString(cluster)
		}
	}
}
