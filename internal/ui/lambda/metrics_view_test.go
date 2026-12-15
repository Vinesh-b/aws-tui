package lambda

import (
	"testing"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/cloudwatch/cloudwatchfake"
	"aws-tui/internal/ui/core"
	"aws-tui/internal/ui/uitest"

	"github.com/aws/aws-sdk-go-v2/aws"
	cwTypes "github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
)

func TestMetricsTable__ListsStandardMetrics(t *testing.T) {
	var view = NewLambdaMetricsTable(uitest.NewAppContext())

	uitest.AssertTableRows(t, view, []core.TableRow{
		{"Name", "Description"},
		{"Invocations", "Times the function was invoked"},
		{"Errors", "Invocations that resulted in a function error"},
		{"Throttles", "Invocation requests that were throttled"},
		{"Duration", "Time spent processing an event (ms)"},
		{"Duration (p99)", "Slowest 1% of invocations (ms)"},
		{"ConcurrentExecutions", "Instances processing events at once"},
		{"IteratorAge", "Age of the last stream record processed (ms)"},
		{"DeadLetterErrors", "Failures sending events to the dead-letter queue"},
		{"AsyncEventAge", "Time async events waited before invocation (ms)"},
		{"AsyncEventsDropped", "Async events dropped without running"},
	})
}

func TestMetricsTable__LabelledRowChartsItsMetricWithItsStatistic(t *testing.T) {
	var view = NewLambdaMetricsTable(uitest.NewAppContext())
	view.SetSelectedLambda("orders-handler")
	view.Select(5, 0)

	var metric, stat = view.GetSelectedMetric()

	if aws.ToString(metric.MetricName) != "Duration" || stat != "p99" {
		t.Errorf("metric = %s %s, want Duration p99", aws.ToString(metric.MetricName), stat)
	}
}

func TestMetricsTable__SelectedMetricIsScopedToLambda(t *testing.T) {
	var view = NewLambdaMetricsTable(uitest.NewAppContext())
	view.SetSelectedLambda("orders-handler")
	view.Select(4, 0)

	var metric, stat = view.GetSelectedMetric()

	if aws.ToString(metric.Namespace) != "AWS/Lambda" || aws.ToString(metric.MetricName) != "Duration" {
		t.Errorf("metric = %s/%s, want AWS/Lambda/Duration", aws.ToString(metric.Namespace), aws.ToString(metric.MetricName))
	}
	if len(metric.Dimensions) != 1 ||
		aws.ToString(metric.Dimensions[0].Name) != "FunctionName" ||
		aws.ToString(metric.Dimensions[0].Value) != "orders-handler" {
		t.Errorf("dimensions = %+v, want FunctionName=orders-handler", metric.Dimensions)
	}
	if stat != "Average" {
		t.Errorf("stat = %q, want Average", stat)
	}
}

func TestMetricsTable__NoMetricWithoutLambda(t *testing.T) {
	var view = NewLambdaMetricsTable(uitest.NewAppContext())

	var metric, _ = view.GetSelectedMetric()

	if metric.MetricName != nil {
		t.Errorf("metric = %q, want none", aws.ToString(metric.MetricName))
	}
}

func TestMetricsView__SelectingLambdaDoesNotLoadChart(t *testing.T) {
	var api = cloudwatchfake.NewMetrics()
	var serviceCtx = uitest.NewServiceContextWith[awsapi.CloudWatchMetricsApi](api)
	var view = NewLambdaMetricsPageView(serviceCtx)
	var app = serviceCtx.App
	uitest.RunApp(t, app)

	uitest.OnUI(t, app, func() {
		view.SetVisible(true)
		view.SetSelectedLambda("orders-handler")
	})

	uitest.OnUI(t, app, func() {})
	if got := len(api.DataRequests()); got != 0 {
		t.Errorf("requests after selecting a lambda = %d, want 0", got)
	}
}

func TestMetricsView__RowSelectionChangeLoadsMetricWithItsStatistic(t *testing.T) {
	var api = cloudwatchfake.NewMetrics()
	var serviceCtx = uitest.NewServiceContextWith[awsapi.CloudWatchMetricsApi](api)
	var view = NewLambdaMetricsPageView(serviceCtx)
	var app = serviceCtx.App
	uitest.RunApp(t, app)

	uitest.OnUI(t, app, func() {
		view.SetVisible(true)
		view.SetSelectedLambda("orders-handler")
		view.MetricsTable.Select(2, 0)
	})

	uitest.Eventually(t, app, func() bool { return len(api.DataRequests()) == 1 })
	var req = api.DataRequests()[0]
	if req.MetricName != "Errors" || req.Stat != "Sum" {
		t.Errorf("request = %s %s, want Errors Sum", req.MetricName, req.Stat)
	}
}

func TestMetricsView__ChartShowsTheAlarmsOfTheFunctionMetric(t *testing.T) {
	var errorsMetric = cwTypes.Metric{
		Namespace:  aws.String("AWS/Lambda"),
		MetricName: aws.String("Errors"),
		Dimensions: []cwTypes.Dimension{{Name: aws.String("FunctionName"), Value: aws.String("orders-handler")}},
	}
	var api = cloudwatchfake.NewMetrics(cloudwatchfake.WithAlarmsForMetric([]cwTypes.MetricAlarm{{
		AlarmName:          aws.String("orders-errors-alarm"),
		Namespace:          errorsMetric.Namespace,
		MetricName:         errorsMetric.MetricName,
		Dimensions:         errorsMetric.Dimensions,
		Statistic:          cwTypes.StatisticSum,
		Period:             aws.Int32(60),
		ComparisonOperator: cwTypes.ComparisonOperatorGreaterThanThreshold,
		Threshold:          aws.Float64(5),
	}}))
	var serviceCtx = uitest.NewServiceContextWith[awsapi.CloudWatchMetricsApi](api)
	var view = NewLambdaMetricsPageView(serviceCtx)
	var app = serviceCtx.App
	uitest.RunApp(t, app)

	uitest.OnUI(t, app, func() {
		view.SetVisible(true)
		view.SetSelectedLambda("orders-handler")
		view.MetricsTable.Select(2, 0)
	})

	uitest.Eventually(t, app, func() bool {
		var thresholds = view.MetricChartView.GetThresholds()
		return len(thresholds) == 1 && thresholds[0].Label == "orders-errors-alarm > 5"
	})
}
