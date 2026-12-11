package cloudwatch

import (
	"strings"
	"unicode"
)

// insightsSystemFields are the fields Logs Insights finds in every log group,
// and those it finds in Lambda logs
var insightsSystemFields = []string{
	"@timestamp", "@message", "@logStream", "@log", "@ingestionTime", "@ptr",
	"@requestId", "@type", "@duration", "@billedDuration", "@initDuration",
	"@maxMemoryUsed", "@memorySize", "@xrayTraceId",
}

var insightsStatsFunctions = []string{
	"count", "count_distinct", "avg", "sum", "min", "max", "pct", "stddev",
	"earliest", "latest", "sortsFirst", "sortsLast",
}

var insightsFunctions = []string{
	"bin", "ispresent", "isempty", "isblank", "concat", "ltrim", "rtrim",
	"trim", "strlen", "toupper", "tolower", "substr", "replace", "strcontains",
	"abs", "ceil", "floor", "greatest", "least", "log", "sqrt", "datefloor",
	"dateceil", "fromMillis", "toMillis", "coalesce", "isValidIp",
	"isValidIpV4", "isValidIpV6", "isIpInSubnet", "isIpv4InSubnet",
	"isIpv6InSubnet",
}

// completeInsights is what to add to the word being typed at the end of
// before, the query up to the cursor, or nothing. After a pipe it suggests
// commands, after @ fields, in stats its functions first, and elsewhere the
// fields, keywords and functions. fields are those of the results, which are
// suggested along with the system fields. Nothing is suggested in a string,
// regex or comment, or for a word that is already complete.
func completeInsights(before string, fields []string) string {
	var runes = []rune(before)
	var start = len(runes)
	for start > 0 && isInsightsWordRune(runes[start-1]) {
		start--
	}
	if start > 0 && runes[start-1] == '@' {
		start--
	}
	var word = string(runes[start:])
	if len(word) == 0 || unicode.IsDigit(runes[start]) {
		return ""
	}

	var lineStart = strings.LastIndex(before, "\n") + 1
	var line = []rune(before[lineStart:])
	var wordStartInLine = len(line) - (len(runes) - start)
	for _, span := range lexInsightsLine(line) {
		switch span.kind {
		case insightsString, insightsRegex, insightsComment, insightsField:
			if span.start < wordStartInLine && span.end == len(line) {
				return ""
			}
		}
	}

	var stage = string(runes[:start])
	if pipe := strings.LastIndex(stage, "|"); pipe >= 0 {
		stage = stage[pipe+1:]
	}
	var command, _, _ = strings.Cut(strings.TrimSpace(stage), " ")

	var candidates [][]string
	switch {
	case len(strings.TrimSpace(stage)) == 0:
		candidates = [][]string{insightsCommands}
	case strings.HasPrefix(word, "@"):
		candidates = [][]string{insightsSystemFields, fields}
	case command == "stats":
		candidates = [][]string{insightsStatsFunctions, insightsKeywords, fields, insightsFunctions}
	default:
		candidates = [][]string{fields, insightsKeywords, insightsFunctions}
	}

	var match = ""
	for _, list := range candidates {
		for _, candidate := range list {
			if candidate == word {
				return ""
			}
			if len(match) == 0 && strings.HasPrefix(candidate, word) {
				match = candidate
			}
		}
	}
	return strings.TrimPrefix(match, word)
}
