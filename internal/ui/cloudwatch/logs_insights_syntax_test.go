package cloudwatch

import (
	"slices"
	"testing"

	"aws-tui/internal/ui/uitest"

	"github.com/gdamore/tcell/v2"
)

func insightsTokens(line string) map[string]insightsTokenKind {
	var runes = []rune(line)
	var kinds = map[string]insightsTokenKind{}
	for _, span := range lexInsightsLine(runes) {
		kinds[string(runes[span.start:span.end])] = span.kind
	}
	return kinds
}

func TestLexInsightsLine__ClassifiesTokens(t *testing.T) {
	var tests = []struct {
		line string
		want map[string]insightsTokenKind
	}{
		{"fields @timestamp, @message", map[string]insightsTokenKind{
			"fields": insightsCommand, "@timestamp": insightsField, "@message": insightsField,
		}},
		{"| sort @timestamp desc", map[string]insightsTokenKind{
			"|": insightsCommand, "sort": insightsCommand, "@timestamp": insightsField, "desc": insightsKeyword,
		}},
		{"| filter level = 'ERROR' and status >= 500", map[string]insightsTokenKind{
			"|": insightsCommand, "filter": insightsCommand, "'ERROR'": insightsString,
			"and": insightsKeyword, "500": insightsNumber,
		}},
		{"| stats count(*) as errors by bin(5m)", map[string]insightsTokenKind{
			"|": insightsCommand, "stats": insightsCommand, "count": insightsFunction,
			"as": insightsKeyword, "by": insightsKeyword, "bin": insightsFunction, "5m": insightsNumber,
		}},
		{`filter @message like /time(d)? out/i`, map[string]insightsTokenKind{
			"filter": insightsCommand, "@message": insightsField, "like": insightsKeyword,
			"/time(d)? out/i": insightsRegex,
		}},
		{"display `request id`, \"say \\\"hi\\\"\"", map[string]insightsTokenKind{
			"display": insightsCommand, "`request id`": insightsField, `"say \"hi\""`: insightsString,
		}},
		{"limit 20 # the last ones | sort", map[string]insightsTokenKind{
			"limit": insightsCommand, "20": insightsNumber, "# the last ones | sort": insightsComment,
		}},
		{"| filter msg = '# not a comment'", map[string]insightsTokenKind{
			"|": insightsCommand, "filter": insightsCommand, "'# not a comment'": insightsString,
		}},
	}

	for _, test := range tests {
		var got = insightsTokens(test.line)
		for text, kind := range test.want {
			if gotKind, ok := got[text]; !ok || gotKind != kind {
				t.Errorf("%s: token %s = %v (found %v), want %v", test.line, text, gotKind, ok, kind)
			}
		}
		if len(got) != len(test.want) {
			t.Errorf("%s: got %d tokens %v, want %d", test.line, len(got), got, len(test.want))
		}
	}
}

func TestLexInsightsLine__CommandNamesAreOnlyCommandsAtTheStartOfAStage(t *testing.T) {
	var got = insightsTokens("fields limit, sort")

	if got["fields"] != insightsCommand {
		t.Errorf("fields = %v, want a command", got["fields"])
	}
	for _, field := range []string{"limit", "sort"} {
		if kind, ok := got[field]; ok {
			t.Errorf("the field %s was coloured as %v", field, kind)
		}
	}
}

func TestLexInsightsLine__SlashAfterAValueDivides(t *testing.T) {
	var got = insightsTokens("| stats sum(bytes) / count(*) as average, total / 2")

	for text, kind := range got {
		if kind == insightsRegex {
			t.Errorf("%q was coloured as a regex", text)
		}
	}
	if got["2"] != insightsNumber {
		t.Errorf("2 = %v, want a number", got["2"])
	}
}

func TestLexInsightsLine__UnterminatedTokensDoNotPanic(t *testing.T) {
	for _, line := range []string{`'open`, `"ends with slash\`, "`field", "/regex", "@", "|", "", "  "} {
		lexInsightsLine([]rune(line))
	}
}

// queryForeground draws the query view and returns the colour the text at the
// start of the row of the query is drawn in
func queryForeground(t *testing.T, view *InsightsQueryInputView, row int, text string) tcell.Color {
	t.Helper()
	var screen = tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(screen.Fini)
	screen.SetSize(80, 12)
	view.SetRect(0, 0, 80, 12)
	view.Draw(screen)
	screen.Show()

	var cells, width, _ = screen.GetContents()
	// The query is inside the border, from the second row and column
	var y = row + 1
	// Cells are compared one by one, as the border runes are wider in bytes
	var line = make([]rune, width)
	for col := 0; col < width; col++ {
		line[col] = ' '
		if runes := cells[y*width+col].Runes; len(runes) > 0 {
			line[col] = runes[0]
		}
	}
	var idx = -1
	var want = []rune(text)
	for i := 0; i+len(want) <= width; i++ {
		if slices.Equal(line[i:i+len(want)], want) {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatalf("%q is not on row %d: %q", text, y, string(line))
	}
	var fg, _, _ = cells[y*width+idx].Style.Decompose()
	return fg
}

func TestInsightsQueryView__HighlightsTheQuery(t *testing.T) {
	var view = NewInsightsQueryInputView(uitest.NewAppContext())
	view.queryTextArea.SetText("fields @message\n| filter level = 'ERROR'\n| stats count(*) by bin(5m)", false)

	var tests = []struct {
		row  int
		text string
		want insightsTokenKind
	}{
		{0, "fields", insightsCommand},
		{0, "@message", insightsField},
		{1, "filter", insightsCommand},
		{1, "'ERROR'", insightsString},
		{2, "count", insightsFunction},
		{2, "by", insightsKeyword},
		{2, "5m", insightsNumber},
	}
	for _, test := range tests {
		if got := queryForeground(t, view, test.row, test.text); got != insightsTokenColours[test.want] {
			t.Errorf("%s colour = %v, want %v", test.text, got, insightsTokenColours[test.want])
		}
	}
}

func TestInsightsQueryView__HighlightingFollowsEdits(t *testing.T) {
	var view = NewInsightsQueryInputView(uitest.NewAppContext())
	view.queryTextArea.SetText("", false)

	view.queryTextArea.Replace(0, 0, "limit 5")

	if got := queryForeground(t, view, 0, "limit"); got != insightsTokenColours[insightsCommand] {
		t.Errorf("typed command colour = %v, want %v", got, insightsTokenColours[insightsCommand])
	}
}
