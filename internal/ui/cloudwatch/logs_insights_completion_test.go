package cloudwatch

import (
	"testing"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/cloudwatch/cloudwatchfake"
	"aws-tui/internal/ui/core"
	"aws-tui/internal/ui/uitest"

	"github.com/gdamore/tcell/v2"
)

func TestCompleteInsights__SuggestsWhatFitsWhereTheWordIs(t *testing.T) {
	var fields = []string{"level", "@custom", "latency"}
	var tests = []struct {
		name   string
		before string
		want   string
	}{
		{"command at the start", "fi", "elds"},
		{"command after a pipe", "fields @message\n| so", "rt"},
		{"command after a pipe on the same line", "fields @message | li", "mit"},
		{"system field", "fields @time", "stamp"},
		{"system field before result fields", "fields @", "timestamp"},
		{"result field after @", "fields @cu", "stom"},
		{"result field", "| filter lev", "el"},
		{"result field before a keyword", "| sort la", "tency"},
		{"keyword", "| sort @timestamp de", "sc"},
		{"function", "| filter isp", "resent"},
		{"stats function first", "| stats co", "unt"},
		{"keyword in stats", "| stats count(*) b", "y"},
		{"function in stats", "| stats count(*) by bi", "n"},
		{"no word", "fields @message, ", ""},
		{"complete word", "| stats count", ""},
		{"complete command", "| sort", ""},
		{"no match", "| filter zz", ""},
		{"number", "| limit 1", ""},
		{"in a string", "| filter msg = 'lev", ""},
		{"in a regex", "| filter @message like /lev", ""},
		{"in a comment", "# fi", ""},
		{"in a quoted field", "| display `lev", ""},
		{"after a closed string", "| filter msg = 'x' an", "d"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := completeInsights(test.before, fields); got != test.want {
				t.Errorf("completeInsights(%q) = %q, want %q", test.before, got, test.want)
			}
		})
	}
}

func TestInsightsPageView__TypedQueryIsCompletedWithRightOrEndInInsertMode(t *testing.T) {
	var view, screen = runInsightsPageView(t, cloudwatchfake.New())
	var app = view.serviceCtx.App
	uitest.OnUI(t, app, func() {
		view.QueryView.queryTextArea.SetText("fields @message\n", true)
		app.SetRoot(view, true)
		app.SetFocus(view.QueryView.queryTextArea)
	})

	for _, r := range "i| so" {
		uitest.PressKeyEvent(t, app, tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	uitest.AwaitScreenText(t, app, screen, "| sort")
	uitest.PressKey(t, app, tcell.KeyRight)
	for _, r := range " @time" {
		uitest.PressKeyEvent(t, app, tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	uitest.PressKey(t, app, tcell.KeyEnd)

	uitest.OnUI(t, app, func() {
		var want = "fields @message\n| sort @timestamp"
		if got := view.QueryView.queryTextArea.GetText(); got != want {
			t.Errorf("query = %q, want %q", got, want)
		}
	})
}

func TestInsightsPageView__FieldsOfTheResultsAreSuggested(t *testing.T) {
	var api = cloudwatchfake.New(cloudwatchfake.WithInsightsResults(
		[]awsapi.InsightsQueryResults{completeWith(resultRow("@timestamp", "t", "statusCode", "500"))}...,
	))
	var view = newInsightsPageView(t, api)
	var app = view.serviceCtx.App
	runQuery(t, view)
	uitest.Eventually(t, app, func() bool { return view.ResultsTable.GetCellText(1, 1) == "500" }, "the results are shown")

	uitest.OnUI(t, app, func() {
		app.SetRoot(view, true)
		view.QueryView.queryTextArea.SetText("| filter stat", true)
		app.SetFocus(view.QueryView.queryTextArea)
	})
	uitest.PressRune(t, app, core.APP_KEY_BINDINGS.TextViewInsertMode)
	uitest.PressKey(t, app, tcell.KeyRight)

	uitest.OnUI(t, app, func() {
		if got := view.QueryView.queryTextArea.GetText(); got != "| filter statusCode" {
			t.Errorf("query = %q, want %q", got, "| filter statusCode")
		}
	})
}
