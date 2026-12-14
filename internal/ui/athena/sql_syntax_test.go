package athena

import (
	"slices"
	"testing"

	"aws-tui/internal/ui/athena/athenafake"
	"aws-tui/internal/ui/uitest"

	"github.com/gdamore/tcell/v2"
)

// lexed is the text and kind of each token of the line
type lexed struct {
	text string
	kind sqlTokenKind
}

func TestLexSqlLine__ClassifiesTokens(t *testing.T) {
	var tests = []struct {
		name string
		line string
		want []lexed
	}{
		{"keywords in any case", "SELECT id from t", []lexed{{"SELECT", sqlKeyword}, {"from", sqlKeyword}}},
		{"function", "count(*), my_udf (x)", []lexed{{"count", sqlFunction}, {"my_udf", sqlFunction}}},
		{"keyword before a bracket", "id IN (1)", []lexed{{"IN", sqlKeyword}, {"1", sqlNumber}}},
		{"function named as a keyword", "date(x) > DATE '2024-01-01'", []lexed{
			{"date", sqlFunction}, {"DATE", sqlKeyword}, {"'2024-01-01'", sqlString},
		}},
		{"column named as a keyword", "t.date", nil},
		{"escaped quote", "'it''s' x", []lexed{{"'it''s'", sqlString}}},
		{"quoted names", "\"my table\" `other`", []lexed{{`"my table"`, sqlQuotedName}, {"`other`", sqlQuotedName}}},
		{"keyword in a string", "'select'", []lexed{{"'select'", sqlString}}},
		{"number", "1.5 + 2e3", []lexed{{"1.5", sqlNumber}, {"2e3", sqlNumber}}},
		{"digits in a name", "orders_2024", nil},
		{"line comment", "1 -- select", []lexed{{"1", sqlNumber}, {"-- select", sqlComment}}},
		{"block comment", "/* a */ 1", []lexed{{"/* a */", sqlComment}, {"1", sqlNumber}}},
		{"operators are not comments", "a - b / c", nil},
		{"wide runes", "'日本' AND", []lexed{{"'日本'", sqlString}, {"AND", sqlKeyword}}},
		{"string that is not closed", "'abc", []lexed{{"'abc", sqlString}}},
		{"quote at the end", "x '", []lexed{{"'", sqlString}}},
		{"comment that is not closed", "/* abc", []lexed{{"/* abc", sqlComment}}},
		{"empty", "", nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var line = []rune(tt.line)
			var got []lexed
			for _, span := range lexSqlLine(line) {
				got = append(got, lexed{string(line[span.start:span.end]), span.kind})
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("tokens = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestQueryView__TheQueryIsColoured(t *testing.T) {
	var view, screen = showQueryPage(t, athenafake.New())
	var app = view.serviceCtx.App

	uitest.OnUI(t, app, func() { view.QueryView.queryTextArea.SetText("SELECT 'a'", false) })
	app.Draw()

	uitest.OnUI(t, app, func() {
		var x, y, _, _ = view.QueryView.queryTextArea.GetInnerRect()
		for col, want := range map[int]tcell.Color{0: sqlTokenColours[sqlKeyword], 7: sqlTokenColours[sqlString]} {
			var _, style, _ = screen.Get(x+col, y)
			if got, _, _ := style.Decompose(); got != want {
				t.Errorf("colour of column %d = %v, want %v", col, got, want)
			}
		}
	})
}
