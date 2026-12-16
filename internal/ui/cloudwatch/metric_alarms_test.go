package cloudwatch

import (
	"errors"
	"slices"
	"testing"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/cloudwatch/cloudwatchfake"
	"aws-tui/internal/ui/core"
	"aws-tui/internal/ui/uitest"

	"github.com/aws/aws-sdk-go-v2/aws"
	cwTypes "github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
	"github.com/gdamore/tcell/v2"
)

type alarmOption func(*cwTypes.MetricAlarm)

func newMetricAlarm(name string, metric cwTypes.Metric, options ...alarmOption) cwTypes.MetricAlarm {
	var alarm = cwTypes.MetricAlarm{
		AlarmName:          aws.String(name),
		Namespace:          metric.Namespace,
		MetricName:         metric.MetricName,
		Dimensions:         metric.Dimensions,
		StateValue:         cwTypes.StateValueOk,
		Statistic:          cwTypes.StatisticAverage,
		ComparisonOperator: cwTypes.ComparisonOperatorGreaterThanOrEqualToThreshold,
		Threshold:          aws.Float64(2000),
		EvaluationPeriods:  aws.Int32(3),
		Period:             aws.Int32(60),
	}
	for _, option := range options {
		option(&alarm)
	}
	return alarm
}

func withPercentile(p string) alarmOption {
	return func(a *cwTypes.MetricAlarm) { a.Statistic = ""; a.ExtendedStatistic = aws.String(p) }
}

func withStatistic(stat cwTypes.Statistic) alarmOption {
	return func(a *cwTypes.MetricAlarm) { a.Statistic = stat }
}

func withPeriod(seconds int32) alarmOption {
	return func(a *cwTypes.MetricAlarm) { a.Period = aws.Int32(seconds) }
}

func withThreshold(value float64) alarmOption {
	return func(a *cwTypes.MetricAlarm) { a.Threshold = aws.Float64(value) }
}

func TestAlarmCondition__DescribesWhenTheAlarmGoesOff(t *testing.T) {
	var metric = newMetric("AWS/Lambda", "Duration")
	var tests = map[string]struct {
		alarm cwTypes.MetricAlarm
		want  string
	}{
		"percentile": {newMetricAlarm("a", metric, withPercentile("p99")), "p99 ≥ 2000 for 3 of 3 × 1m"},
		"datapoints": {
			newMetricAlarm("a", metric, func(a *cwTypes.MetricAlarm) {
				a.DatapointsToAlarm = aws.Int32(2)
				a.ComparisonOperator = cwTypes.ComparisonOperatorLessThanThreshold
				a.Threshold = aws.Float64(0.5)
				a.Period = aws.Int32(300)
			}),
			"Average < 0.5 for 2 of 3 × 5m",
		},
		"anomaly band": {
			newMetricAlarm("a", metric, func(a *cwTypes.MetricAlarm) {
				a.ComparisonOperator = cwTypes.ComparisonOperatorGreaterThanUpperThreshold
				a.Threshold = nil
				a.EvaluationPeriods = nil
			}),
			"Average GreaterThanUpperThreshold",
		},
	}
	for name, test := range tests {
		if got := alarmCondition(test.alarm); got != test.want {
			t.Errorf("%s: condition = %q, want %q", name, got, test.want)
		}
	}
}

func newMetricDetailsTableFor(metric cwTypes.Metric) *MetricDetailsTable {
	var table = NewMetricDetailsTable(uitest.NewServiceContext[awsapi.CloudWatchMetricsApi]())
	table.data = metric
	return table
}

func TestMetricDetailsTable__ListsTheAlarmsWithTheirStateAndCondition(t *testing.T) {
	var metric = newMetric("AWS/Lambda", "Duration")
	var table = newMetricDetailsTableFor(metric)

	table.SetAlarms(metric, []cwTypes.MetricAlarm{
		newMetricAlarm("orders-latency", metric, withPercentile("p99"), func(a *cwTypes.MetricAlarm) {
			a.StateValue = cwTypes.StateValueAlarm
		}),
	}, true)

	uitest.AssertDetailsRows(t, table.DetailsTable, []core.TableRow{
		{"Namespace", "AWS/Lambda"},
		{"Metric Name", "Duration"},
		{"Dimensions"},
		{"Alarms"},
		{"orders-latency", "ALARM             p99 ≥ 2000 for 3 of 3 × 1m"},
	})
}

func TestMetricDetailsTable__SaysWhenThereAreNoAlarmsOrTheyFailed(t *testing.T) {
	var metric = newMetric("AWS/Lambda", "Duration")
	var table = newMetricDetailsTableFor(metric)

	table.SetAlarms(metric, nil, true)
	uitest.AssertDetailsRows(t, table.DetailsTable, []core.TableRow{
		{"Namespace", "AWS/Lambda"}, {"Metric Name", "Duration"}, {"Dimensions"}, {"Alarms"}, {"None"},
	})

	table.SetAlarms(metric, nil, false)
	uitest.AssertDetailsRows(t, table.DetailsTable, []core.TableRow{
		{"Namespace", "AWS/Lambda"}, {"Metric Name", "Duration"}, {"Dimensions"}, {"Alarms"}, {"Could not be loaded"},
	})
}

func TestMetricDetailsTable__IgnoresTheAlarmsOfAnotherMetric(t *testing.T) {
	var metric = newMetric("AWS/Lambda", "Duration")
	var other = newMetric("AWS/Lambda", "Errors")
	var table = newMetricDetailsTableFor(metric)

	table.SetAlarms(other, []cwTypes.MetricAlarm{newMetricAlarm("errors-alarm", other)}, true)

	if len(table.alarms) != 0 || table.alarmsState != metricAlarmsLoading {
		t.Errorf("alarms = %v, state = %v, want the alarms of Errors ignored", table.alarms, table.alarmsState)
	}
}

// chartThresholdLabels sets the alarms on a chart of Duration and gives the
// labels of the thresholds it draws
func chartThresholdLabels(t *testing.T, stat string, alarms ...cwTypes.MetricAlarm) []string {
	t.Helper()
	var view = newChartView(t, cloudwatchfake.NewMetrics())
	var labels []string
	onChartUI(t, view, func() {
		var metric = newMetric("AWS/Lambda", "Duration")
		view.SetStatistic(stat)
		view.SetMetric(metric)
		view.SetAlarms(metric, alarms)
		for _, threshold := range view.GetThresholds() {
			labels = append(labels, threshold.Label)
		}
	})
	return labels
}

func TestMetricChartView__DrawsTheThresholdsOfAlarmsOfTheStatisticCharted(t *testing.T) {
	var metric = newMetric("AWS/Lambda", "Duration")

	var labels = chartThresholdLabels(t, "p99",
		newMetricAlarm("average-alarm", metric),
		newMetricAlarm("p99-alarm", metric, withPercentile("p99"), withThreshold(1500)),
		newMetricAlarm("band-alarm", metric, withPercentile("p99"), func(a *cwTypes.MetricAlarm) { a.Threshold = nil }),
	)

	if !slices.Equal(labels, []string{"p99-alarm ≥ 1.5k"}) {
		t.Errorf("thresholds = %q, want only the p99 alarm with a threshold", labels)
	}
}

func TestMetricChartView__SumAlarmsMustBeOfThePeriodCharted(t *testing.T) {
	var metric = newMetric("AWS/Lambda", "Duration")

	// The default range charts 1m periods
	var labels = chartThresholdLabels(t, "Sum",
		newMetricAlarm("sum-1m", metric, withStatistic(cwTypes.StatisticSum)),
		newMetricAlarm("sum-5m", metric, withStatistic(cwTypes.StatisticSum), withPeriod(300)),
	)

	if !slices.Equal(labels, []string{"sum-1m ≥ 2.0k"}) {
		t.Errorf("thresholds = %q, want only the sum over 1m", labels)
	}
}

func TestMetricChartView__ThresholdsFollowTheStatisticAndTheMetric(t *testing.T) {
	var metric = newMetric("AWS/Lambda", "Duration")
	var view = newChartView(t, cloudwatchfake.NewMetrics())
	onChartUI(t, view, func() {
		view.SetMetric(metric)
		view.SetAlarms(metric, []cwTypes.MetricAlarm{newMetricAlarm("average-alarm", metric)})
	})

	pressChartKey(t, view, chartStatKey)
	onChartUI(t, view, func() {
		if got := len(view.GetThresholds()); got != 0 {
			t.Errorf("thresholds for Sum = %d, want none from the Average alarm", got)
		}
	})

	onChartUI(t, view, func() {
		view.SetAlarms(newMetric("AWS/Lambda", "Errors"), []cwTypes.MetricAlarm{newMetricAlarm("x", metric)})
		view.SetMetric(newMetric("AWS/Lambda", "Errors"))
		view.SetStatistic("Average")
		view.SetVisible(true)
	})
	onChartUI(t, view, func() {
		if got := len(view.GetThresholds()); got != 0 {
			t.Errorf("thresholds after changing metric = %d, want none", got)
		}
	})
}

func TestMetricsHomeView__ChartShowsTheAlarmOfTheMetric(t *testing.T) {
	var metric = newMetric("AWS/Lambda", "orders-duration")
	var api = cloudwatchfake.NewMetrics(
		cloudwatchfake.WithMetrics([]cwTypes.Metric{newMetric("AWS/Billing", "billing-estimate"), metric}),
		cloudwatchfake.WithMetricData(newMetricData(500, 900)),
		cloudwatchfake.WithAlarmsForMetric([]cwTypes.MetricAlarm{newMetricAlarm("orders-slow-alarm", metric)}),
	)
	var appCtx, screen = showMetricNamespaces(t, api)

	uitest.PressRune(t, appCtx.App, core.APP_KEY_BINDINGS.MoveDownRune)
	uitest.PressKey(t, appCtx.App, tcell.KeyEnter)

	uitest.AwaitScreenText(t, appCtx.App, screen, "orders-slow-alarm ≥ 2.0k")
	// A second request would come once the selection has settled
	uitest.Consistently(t, appCtx.App, 2*core.SelectionLoadDelay, func() bool {
		return slices.Equal(api.AlarmRequests(), []string{"orders-duration"})
	}, "the alarms of orders-duration are requested once")
}

func TestMetricsDetailsView__FailingAlarmsAreReported(t *testing.T) {
	var metric = newMetric("AWS/Lambda", "Duration")
	var api = cloudwatchfake.NewMetrics(
		cloudwatchfake.WithMetrics([]cwTypes.Metric{metric}),
		cloudwatchfake.WithAlarmsForMetricErr(errors.New("not allowed to describe alarms")),
	)
	var serviceCtx = uitest.NewServiceContextWith[awsapi.CloudWatchMetricsApi](api)
	var view = NewMetricsDetailsView(
		NewMetricsTable(serviceCtx), NewMetricDetailsTable(serviceCtx), NewMetricChartView(serviceCtx), serviceCtx,
	)
	view.InitInputCapture()
	var callback, received = uitest.CaptureErrors()
	view.MetricDetailsTable.ErrorMessageCallback = callback
	uitest.RunApp(t, serviceCtx.App)

	uitest.OnUI(t, serviceCtx.App, func() { view.MetricListTable.SetNamespace("AWS/Lambda", []cwTypes.Metric{metric}) })

	if got := uitest.AwaitError(t, received); got != "not allowed to describe alarms" {
		t.Errorf("message = %q", got)
	}
	uitest.Eventually(t, serviceCtx.App, func() bool { return view.MetricDetailsTable.alarmsState == metricAlarmsFailed })
}

func TestMetricsDetailsView__MovingThroughMetricsLoadsOnlyTheAlarmsWhereItStops(t *testing.T) {
	uitest.RunInBubble(t, func(t *testing.T) {
		var api = cloudwatchfake.NewMetrics(cloudwatchfake.WithMetrics([]cwTypes.Metric{
			newMetric("AWS/Lambda", "Duration"), newMetric("AWS/Lambda", "Errors"),
			newMetric("AWS/Lambda", "Invocations"), newMetric("AWS/Lambda", "Throttles"),
		}))
		var serviceCtx = uitest.NewServiceContextWith[awsapi.CloudWatchMetricsApi](api)
		var view = NewMetricsDetailsView(
			NewMetricsTable(serviceCtx), NewMetricDetailsTable(serviceCtx), NewMetricChartView(serviceCtx), serviceCtx,
		)
		view.InitInputCapture()
		uitest.RunApp(t, serviceCtx.App)
		view.MetricListTable.RefreshMetrics(true)
		uitest.Eventually(t, serviceCtx.App, func() bool { return view.MetricListTable.GetTable().GetRowCount() == 5 })

		uitest.AssertMovingThroughLoadsOnlyWhereItStops(t, serviceCtx.App, uitest.MoveThrough[string]{
			Table: view.MetricListTable, Passed: "Invocations", StopsOn: "Throttles", Loaded: api.AlarmRequests,
		})
	})
}
