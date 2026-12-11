package cloudwatch

import (
	"slices"
	"strings"
	"unicode"

	"aws-tui/internal/ui/core"

	"github.com/gdamore/tcell/v2"
)

type insightsTokenKind int

const (
	insightsCommand insightsTokenKind = iota
	insightsKeyword
	insightsFunction
	insightsField
	insightsString
	insightsRegex
	insightsNumber
	insightsComment
)

var insightsTokenColours = map[insightsTokenKind]tcell.Color{
	insightsCommand:  tcell.NewHexColor(0xC678DD),
	insightsKeyword:  tcell.NewHexColor(0xE06C75),
	insightsFunction: tcell.NewHexColor(0x61AFEF),
	insightsField:    tcell.NewHexColor(0xE5C07B),
	insightsString:   tcell.NewHexColor(0x98C379),
	insightsRegex:    tcell.NewHexColor(0x56B6C2),
	insightsNumber:   tcell.NewHexColor(0xD19A66),
	insightsComment:  tcell.NewHexColor(0x7F848E),
}

// insightsCommands start each stage of a query, after a pipe
var insightsCommands = []string{
	"fields", "filter", "stats", "sort", "limit", "parse", "display", "dedup",
	"pattern", "diff", "unmask", "anomaly", "unnest", "filterIndex",
}

var insightsKeywords = []string{
	"by", "as", "and", "or", "not", "like", "in", "asc", "desc",
}

// insightsSpan covers the runes [start, end) of a line
type insightsSpan struct {
	start, end int
	kind       insightsTokenKind
}

func isInsightsWordStart(c rune) bool {
	return c == '_' || unicode.IsLetter(c)
}

func isInsightsWordRune(c rune) bool {
	return c == '_' || c == '.' || unicode.IsLetter(c) || unicode.IsDigit(c)
}

// lexInsightsLine tokenises one line of a Logs Insights query. A command is
// only one at the start of a line or after a pipe, so a field with the name of
// a command is not coloured as one elsewhere. A slash starts a regex unless it
// follows a value, where it divides.
func lexInsightsLine(line []rune) []insightsSpan {
	var spans []insightsSpan
	var length = len(line)
	var commandPosition = true
	var afterValue = false

	var scanQuoted = func(start int, quote rune) int {
		var end = start + 1
		for end < length && line[end] != quote {
			if line[end] == '\\' {
				end++
			}
			end++
		}
		return min(end+1, length)
	}

	for i := 0; i < length; {
		var c = line[i]
		switch {
		case unicode.IsSpace(c):
			i++
			continue
		case c == '#':
			spans = append(spans, insightsSpan{i, length, insightsComment})
			return spans
		case c == '|':
			spans = append(spans, insightsSpan{i, i + 1, insightsCommand})
			i++
			commandPosition, afterValue = true, false
			continue
		case c == '"' || c == '\'':
			var end = scanQuoted(i, c)
			spans = append(spans, insightsSpan{i, end, insightsString})
			i, afterValue = end, true
		case c == '`':
			var end = scanQuoted(i, c)
			spans = append(spans, insightsSpan{i, end, insightsField})
			i, afterValue = end, true
		case c == '/' && !afterValue:
			var end = scanQuoted(i, c)
			// Flags such as /error/i
			for end < length && unicode.IsLetter(line[end]) {
				end++
			}
			spans = append(spans, insightsSpan{i, end, insightsRegex})
			i, afterValue = end, true
		case c == '@':
			var end = i + 1
			for end < length && isInsightsWordRune(line[end]) {
				end++
			}
			spans = append(spans, insightsSpan{i, end, insightsField})
			i, afterValue = end, true
		case unicode.IsDigit(c):
			// Numbers and durations such as 5m
			var end = i + 1
			for end < length && (unicode.IsDigit(line[end]) || line[end] == '.' || unicode.IsLetter(line[end])) {
				end++
			}
			spans = append(spans, insightsSpan{i, end, insightsNumber})
			i, afterValue = end, true
		case isInsightsWordStart(c):
			var end = i + 1
			for end < length && isInsightsWordRune(line[end]) {
				end++
			}
			var word = string(line[i:end])
			var next = end
			for next < length && line[next] == ' ' {
				next++
			}

			switch {
			case commandPosition && slices.Contains(insightsCommands, word):
				spans = append(spans, insightsSpan{i, end, insightsCommand})
				afterValue = false
			case next < length && line[next] == '(':
				spans = append(spans, insightsSpan{i, end, insightsFunction})
				afterValue = false
			case slices.Contains(insightsKeywords, strings.ToLower(word)):
				spans = append(spans, insightsSpan{i, end, insightsKeyword})
				afterValue = false
			default:
				afterValue = true
			}
			i = end
		default:
			// Operators and punctuation; a closing bracket ends a value
			afterValue = c == ')'
			i++
		}
		commandPosition = false
	}

	return spans
}

// lexInsightsSpans colours a line of a Logs Insights query
func lexInsightsSpans(line []rune) []core.SyntaxSpan {
	var tokens = lexInsightsLine(line)
	var spans = make([]core.SyntaxSpan, 0, len(tokens))
	for _, token := range tokens {
		spans = append(spans, core.SyntaxSpan{Start: token.start, End: token.end, Colour: insightsTokenColours[token.kind]})
	}
	return spans
}
