package cloudwatch

import (
	"slices"
	"strings"
	"testing"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/cloudwatch/cloudwatchfake"
	"aws-tui/internal/ui/core"
	"aws-tui/internal/ui/uitest"

	"github.com/aws/aws-sdk-go-v2/aws"
	cwTypes "github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
	"github.com/gdamore/tcell/v2"
)

func TestGroupByNamespace__SortsNamespacesAndKeepsMetricOrder(t *testing.T) {
	var groups = groupByNamespace([]cwTypes.Metric{
		newMetric("AWS/Lambda", "Duration"),
		newMetric("AWS/EC2", "CPUUtilization"),
		newMetric("AWS/Lambda", "Errors"),
	})

	if len(groups) != 2 || groups[0].Name != "AWS/EC2" || groups[1].Name != "AWS/Lambda" {
		t.Fatalf("groups = %+v, want AWS/EC2 then AWS/Lambda", groups)
	}
	var names []string
	for _, metric := range groups[1].Metrics {
		names = append(names, aws.ToString(metric.MetricName))
	}
	if !slices.Equal(names, []string{"Duration", "Errors"}) {
		t.Errorf("AWS/Lambda metrics = %v, want [Duration Errors]", names)
	}
}

func TestMetricNamespaceTable__ShowsEachNamespaceWithItsMetricCount(t *testing.T) {
	var table = NewMetricNamespaceTable(uitest.NewServiceContext[awsapi.CloudWatchMetricsApi]())

	table.populateNamespaceTable(groupByNamespace([]cwTypes.Metric{
		newMetric("AWS/Lambda", "Duration"),
		newMetric("AWS/EC2", "CPUUtilization"),
		newMetric("AWS/Lambda", "Errors"),
	}))

	uitest.AssertTableRows(t, table, []core.TableRow{
		{"Namespace", "Metrics"},
		{"AWS/EC2", "1"},
		{"AWS/Lambda", "2"},
	})
}

// showMetricNamespaces shows the metrics home view with the namespaces loaded
func showMetricNamespaces(
	t *testing.T, api *cloudwatchfake.MetricsApi,
) (*core.AppContext, tcell.SimulationScreen) {
	t.Helper()
	var appCtx = uitest.NewAppContext()
	var screen = uitest.ShowPage(t, appCtx.App, NewMetricsHomeView(appCtx, api))
	uitest.PressRune(t, appCtx.App, core.APP_KEY_BINDINGS.Reset)
	uitest.AwaitScreenText(t, appCtx.App, screen, "AWS/Billing")
	return appCtx, screen
}

func TestMetricsHomeView__OpeningANamespaceShowsOnlyItsMetrics(t *testing.T) {
	var api = cloudwatchfake.NewMetrics(cloudwatchfake.WithMetrics([]cwTypes.Metric{
		newMetric("AWS/Billing", "billing-estimate"),
		newMetric("AWS/Lambda", "orders-invocations"),
	}))
	var appCtx, screen = showMetricNamespaces(t, api)

	// AWS/Billing sorts first, so it is the namespace selected
	uitest.PressKey(t, appCtx.App, tcell.KeyEnter)

	uitest.AwaitScreenText(t, appCtx.App, screen, "billing-estimate")
	uitest.OnUI(t, appCtx.App, func() {
		if strings.Contains(uitest.ScreenText(screen), "orders-invocations") {
			t.Error("a metric of another namespace is shown")
		}
	})
	if got := api.ListRequests(); !slices.Equal(got, []string{""}) {
		t.Errorf("list requests = %q, want only the listing of the namespaces", got)
	}
}

func TestMetricsHomeView__ResetOnTheMetricsListsOnlyTheOpenNamespace(t *testing.T) {
	var api = cloudwatchfake.NewMetrics(cloudwatchfake.WithMetrics([]cwTypes.Metric{
		newMetric("AWS/Billing", "billing-estimate"),
		newMetric("AWS/Lambda", "orders-invocations"),
	}))
	var appCtx, screen = showMetricNamespaces(t, api)
	uitest.PressKey(t, appCtx.App, tcell.KeyEnter)
	uitest.AwaitScreenText(t, appCtx.App, screen, "billing-estimate")
	api.SetMetrics([]cwTypes.Metric{
		newMetric("AWS/Billing", "billing-estimate"),
		newMetric("AWS/Billing", "billing-forecast"),
		newMetric("AWS/Lambda", "orders-invocations"),
	})

	uitest.PressRune(t, appCtx.App, core.APP_KEY_BINDINGS.Reset)

	uitest.AwaitScreenText(t, appCtx.App, screen, "billing-forecast")
	if got := api.ListRequests(); !slices.Equal(got, []string{"", "AWS/Billing"}) {
		t.Errorf("list requests = %q, want the namespaces, then AWS/Billing", got)
	}
}

func TestMetricListTable__FilterMatchesTheNamespace(t *testing.T) {
	var table = newPopulatedMetricListTable(
		newMetric("AWS/EC2", "CPUUtilization"),
		newMetric("AWS/S3", "BucketSizeBytes"),
	)

	table.SetSearchText("AWS/S3")

	uitest.AssertTableRows(t, table, []core.TableRow{
		{"Name", "Namespace"},
		{"BucketSizeBytes", "AWS/S3"},
	})
}
