package cloudwatch

import (
	"slices"
	"testing"

	"github.com/gdamore/tcell/v2"

	"aws-tui/internal/ui/cloudwatch/cloudwatchfake"
	"aws-tui/internal/ui/core"
	"aws-tui/internal/ui/uitest"

	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"

	cwTypes "github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
)

func TestAlarmsHomeView__ResetKeyLoadsAlarmsFromApi(t *testing.T) {
	var appCtx = uitest.NewAppContext()
	var api = cloudwatchfake.NewAlarms(cloudwatchfake.WithAlarms([]cwTypes.MetricAlarm{newAlarm("orders-alarm", cwTypes.StateValueOk)}))
	var screen = uitest.ShowPage(t, appCtx.App, NewAlarmsHomeView(appCtx, api))

	uitest.PressRune(t, appCtx.App, core.APP_KEY_BINDINGS.Reset)

	uitest.AwaitScreenText(t, appCtx.App, screen, "orders-alarm")
}

func TestMetricsHomeView__ResetKeyLoadsNamespacesFromApi(t *testing.T) {
	var appCtx = uitest.NewAppContext()
	var api = cloudwatchfake.NewMetrics(cloudwatchfake.WithMetrics([]cwTypes.Metric{newMetric("AWS/Lambda", "orders-invocations")}))
	var screen = uitest.ShowPage(t, appCtx.App, NewMetricsHomeView(appCtx, api))

	uitest.PressRune(t, appCtx.App, core.APP_KEY_BINDINGS.Reset)

	uitest.AwaitScreenText(t, appCtx.App, screen, "AWS/Lambda")
}

func TestLogsHomeView__ResetKeyLoadsLogGroupsFromApi(t *testing.T) {
	var appCtx = uitest.NewAppContext()
	var api = cloudwatchfake.New(cloudwatchfake.WithLogGroups([]types.LogGroup{newLogGroup("/aws/lambda/orders")}...))
	var screen = uitest.ShowPage(t, appCtx.App, NewLogsHomeView(appCtx, api))

	uitest.PressRune(t, appCtx.App, core.APP_KEY_BINDINGS.Reset)

	uitest.AwaitScreenText(t, appCtx.App, screen, "/aws/lambda/orders")
}

// sendRune sends the key through the app as it would be pressed, which runs
// the key handlers of the pages and redraws the screen
func sendRune(t *testing.T, appCtx *core.AppContext, r rune, mod tcell.ModMask) {
	t.Helper()
	uitest.PressKeyEvent(t, appCtx.App, tcell.NewEventKey(tcell.KeyRune, r, mod))
}

// showLogGroups shows the logs on the groups page with the groups loaded
func showLogGroups(t *testing.T, appCtx *core.AppContext, names ...string) (tcell.SimulationScreen, core.ServicePage) {
	t.Helper()
	var groups []types.LogGroup
	for _, name := range names {
		groups = append(groups, newLogGroup(name))
	}
	var page = NewLogsHomeView(appCtx, cloudwatchfake.New(cloudwatchfake.WithLogGroups(groups...)))
	var screen = uitest.ShowPage(t, appCtx.App, page)
	uitest.PressRune(t, appCtx.App, core.APP_KEY_BINDINGS.Reset)
	uitest.AwaitScreenText(t, appCtx.App, screen, names[0])
	return screen, page
}

func TestLogsHomeView__MarkKeyMarksTheLogGroup(t *testing.T) {
	var appCtx = uitest.NewAppContext()
	var screen, _ = showLogGroups(t, appCtx, "/aws/lambda/orders")

	sendRune(t, appCtx, core.APP_KEY_BINDINGS.Mark, tcell.ModNone)

	uitest.AwaitScreenText(t, appCtx.App, screen, "❬1 marked❭")
	uitest.AwaitScreenText(t, appCtx.App, screen, logGroupMarker+" /aws/lambda/orders")
}

func TestLogsHomeView__QueryKeyWithoutMarksQueriesTheGroupItIsOn(t *testing.T) {
	var appCtx = uitest.NewAppContext()
	var screen, page = showLogGroups(t, appCtx, "/aws/lambda/orders")

	sendRune(t, appCtx, core.APP_KEY_BINDINGS.TableQuery, tcell.ModNone)

	uitest.AwaitScreenText(t, appCtx.App, screen, "Saved Queries")
	// The groups page is the next one after Insights
	uitest.OnUI(t, appCtx.App, func() { page.(core.PagedServicePage).MoveServicePage(1) })
	appCtx.App.QueueUpdateDraw(func() {})
	uitest.AwaitScreenText(t, appCtx.App, screen, "❬1 marked❭")
}

func TestLogsHomeView__GroupsOfTheGroupsPageAreMarkedAndQueriedOnTheInsightsPage(t *testing.T) {
	var appCtx = uitest.NewAppContext()
	var api = cloudwatchfake.New(
		cloudwatchfake.WithLogGroups(newLogGroup("/aws/lambda/orders"), newLogGroup("/ecs/carts")),
	)
	var page = NewLogsHomeView(appCtx, api)
	var screen = uitest.ShowPage(t, appCtx.App, page)
	var root = page.(*logsRootView)
	uitest.PressRune(t, appCtx.App, core.APP_KEY_BINDINGS.Reset)
	uitest.AwaitScreenText(t, appCtx.App, screen, "/ecs/carts")

	// Running without marks stays on the page, in the tab to mark them in
	uitest.OnUI(t, appCtx.App, func() {
		root.ChangePage(logsPageInsights, nil)
		root.insightsView.RunQuery()
	})
	uitest.PressKey(t, appCtx.App, core.APP_KEY_BINDINGS.Escape)
	sendRune(t, appCtx, core.APP_KEY_BINDINGS.MoveDownRune, tcell.ModNone)
	sendRune(t, appCtx, core.APP_KEY_BINDINGS.Mark, tcell.ModNone)
	uitest.AwaitScreenText(t, appCtx.App, screen, logGroupMarker+" /ecs/carts")
	uitest.PressKey(t, appCtx.App, core.APP_KEY_BINDINGS.RunQuery)

	uitest.Eventually(t, appCtx.App, func() bool { return len(api.QueryLogGroups()) == 1 }, "the query to start")
	if got := api.QueryLogGroups()[0]; !slices.Equal(got, []string{"/ecs/carts"}) {
		t.Errorf("log groups = %v, want the one marked", got)
	}
}
