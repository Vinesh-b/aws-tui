package cloudwatch

import (
	"context"
	"fmt"
	"strings"
	"time"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/core"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"

	"github.com/gdamore/tcell/v2"
)

type chartRange struct {
	label    string
	duration time.Duration
	// periods are the periods in seconds the range can be charted with, from
	// the shortest, and defaultPeriod is the index of the one it starts with
	periods       []int32
	defaultPeriod int
}

// The periods of each range keep the number of datapoints at 1440 at most,
// and the default ones at a few hundred.
var chartRanges = []chartRange{
	{"1h", time.Hour, []int32{60, 300}, 0},
	{"3h", 3 * time.Hour, []int32{60, 300, 900}, 0},
	{"12h", 12 * time.Hour, []int32{60, 300, 900, 3600}, 1},
	{"1d", 24 * time.Hour, []int32{60, 300, 900, 3600}, 1},
	{"3d", 72 * time.Hour, []int32{300, 900, 3600}, 1},
	{"1w", 7 * 24 * time.Hour, []int32{900, 3600, 21600}, 1},
}

var chartStatistics = []string{"Average", "Sum", "Minimum", "Maximum", "SampleCount", "p50", "p90", "p99"}

const (
	defaultChartRangeIdx = 1
	chartStatKey         = 's'
	chartRangeKey        = 't'
	chartPeriodKey       = 'p'
)

type MetricChartView struct {
	*core.TimeSeriesChart
	ErrorMessageCallback func(text string, a ...any)
	serviceCtx           *core.ServiceContext[awsapi.CloudWatchMetricsApi]
	metric               types.Metric
	alarms               []types.MetricAlarm
	statIdx              int
	rangeIdx             int
	periodIdx            int
	loadedFor            string
	visible              bool
	now                  func() time.Time
}

func NewMetricChartView(
	serviceCtx *core.ServiceContext[awsapi.CloudWatchMetricsApi],
) *MetricChartView {
	var view = &MetricChartView{
		TimeSeriesChart:      core.NewTimeSeriesChart("Metric Chart", serviceCtx.AppContext),
		ErrorMessageCallback: func(text string, a ...any) {},
		serviceCtx:           serviceCtx,
		rangeIdx:             defaultChartRangeIdx,
		periodIdx:            chartRanges[defaultChartRangeIdx].defaultPeriod,
		now:                  time.Now,
	}

	view.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Rune() {
		case chartStatKey:
			view.statIdx = (view.statIdx + 1) % len(chartStatistics)
			view.reload()
			return nil
		case chartRangeKey:
			view.rangeIdx = (view.rangeIdx + 1) % len(chartRanges)
			view.periodIdx = chartRanges[view.rangeIdx].defaultPeriod
			view.reload()
			return nil
		case chartPeriodKey:
			view.periodIdx = (view.periodIdx + 1) % len(chartRanges[view.rangeIdx].periods)
			view.reload()
			return nil
		case core.APP_KEY_BINDINGS.Reset:
			view.reload()
			return nil
		}
		return event
	})

	view.showMessage("Select a metric")

	return view
}

func (inst *MetricChartView) title(summary string) string {
	var title = fmt.Sprintf(
		"Metric Chart: %s [%s, %s @ %s]",
		metricDisplayName(inst.metric),
		chartStatistics[inst.statIdx],
		chartRanges[inst.rangeIdx].label,
		formatPeriod(inst.periodSeconds()),
	)
	if len(summary) > 0 {
		title += " " + summary
	}
	return title
}

func (inst *MetricChartView) periodSeconds() int32 {
	return chartRanges[inst.rangeIdx].periods[inst.periodIdx]
}

// formatPeriod writes a period in seconds in its largest whole unit, such as
// 5m for 300.
func formatPeriod(seconds int32) string {
	switch {
	case seconds%3600 == 0:
		return fmt.Sprintf("%dh", seconds/3600)
	case seconds%60 == 0:
		return fmt.Sprintf("%dm", seconds/60)
	}
	return fmt.Sprintf("%ds", seconds)
}

func (inst *MetricChartView) showMessage(message string) {
	inst.SetMessage(message)
	inst.SetTitle(inst.title(""))
}

func metricIdentity(metric types.Metric) string {
	var parts = []string{aws.ToString(metric.Namespace), aws.ToString(metric.MetricName)}
	for _, dim := range metric.Dimensions {
		parts = append(parts, aws.ToString(dim.Name)+"="+aws.ToString(dim.Value))
	}
	return strings.Join(parts, "/")
}

// SetMetric selects the metric to chart. Nothing is requested until the chart
// is visible.
func (inst *MetricChartView) SetMetric(metric types.Metric) {
	if metricIdentity(metric) != metricIdentity(inst.metric) {
		inst.alarms = nil
		inst.SetThresholds(nil)
	}
	inst.metric = metric
	inst.loadedFor = ""

	if inst.visible {
		inst.load()
		return
	}
	if len(aws.ToString(metric.MetricName)) == 0 {
		inst.showMessage("Select a metric")
		return
	}
	inst.showMessage("The chart loads when this tab is opened")
}

// SetAlarms gives the alarms on the metric, whose thresholds are drawn when
// they are of the statistic charted. Alarms of another metric than the one
// charted are ignored.
func (inst *MetricChartView) SetAlarms(metric types.Metric, alarms []types.MetricAlarm) {
	if metricIdentity(metric) != metricIdentity(inst.metric) {
		return
	}
	inst.alarms = alarms
	inst.applyThresholds()
}

// applyThresholds draws the thresholds of the alarms of the statistic charted.
// A sum or a count depends on its period, so their alarms must also be of
// the period charted.
func (inst *MetricChartView) applyThresholds() {
	var stat = chartStatistics[inst.statIdx]
	var thresholds []core.ChartThreshold
	for _, alarm := range inst.alarms {
		if alarm.Threshold == nil || alarmStatistic(alarm) != stat {
			continue
		}
		if isCountStatistic(stat) && aws.ToInt32(alarm.Period) != inst.periodSeconds() {
			continue
		}
		thresholds = append(thresholds, core.ChartThreshold{
			Value: *alarm.Threshold,
			Label: fmt.Sprintf(
				"%s %s %s",
				aws.ToString(alarm.AlarmName),
				comparisonSymbol(alarm.ComparisonOperator),
				inst.FormatValue(*alarm.Threshold),
			),
		})
	}
	inst.SetThresholds(thresholds)
}

// SetStatistic picks the statistic used for the next load. Unknown statistics
// are ignored.
func (inst *MetricChartView) SetStatistic(stat string) {
	for i, s := range chartStatistics {
		if s == stat {
			inst.statIdx = i
			return
		}
	}
}

func (inst *MetricChartView) SetVisible(visible bool) {
	inst.visible = visible
	if visible {
		inst.load()
	}
}

func (inst *MetricChartView) reload() {
	inst.loadedFor = ""
	inst.applyThresholds()
	if inst.visible {
		inst.load()
		return
	}
	inst.SetTitle(inst.title(""))
}

func (inst *MetricChartView) load() {
	if len(aws.ToString(inst.metric.MetricName)) == 0 {
		inst.showMessage("Select a metric")
		return
	}

	var stat = chartStatistics[inst.statIdx]
	var window = chartRanges[inst.rangeIdx]
	var period = inst.periodSeconds()
	var target = fmt.Sprintf("%s|%s|%s|%d", metricIdentity(inst.metric), stat, window.label, period)
	if inst.loadedFor == target {
		return
	}
	inst.loadedFor = target
	inst.showMessage("Loading...")
	inst.applyThresholds()

	var metric = inst.metric
	var end = inst.now()
	var chartWindow = core.ChartWindow{
		Start:  end.Add(-window.duration),
		End:    end,
		Period: time.Duration(period) * time.Second,
	}
	var dataLoader = core.NewUiDataLoader(inst.serviceCtx.AppContext, 30)
	var result types.MetricDataResult
	var loadFailed = false

	dataLoader.AsyncLoadData(func(ctx context.Context) {
		var err error
		result, err = inst.serviceCtx.Api.GetMetricData(
			ctx, metric, stat, period, chartWindow.Start, chartWindow.End,
		)
		if err != nil {
			loadFailed = true
			inst.ErrorMessageCallback("%s", err.Error())
		}
	})

	dataLoader.AsyncUpdateView(inst.Box, func() {
		if inst.loadedFor != target {
			// The loader of a load that was replaced puts back the title it
			// started with, which can be of other options
			inst.SetTitle(inst.title(core.ChartSummary(inst.GetPoints(), inst.FormatValue)))
			return
		}

		var points = chartPoints(result)
		switch {
		case loadFailed:
			inst.loadedFor = ""
			inst.showMessage("Failed to load the metric data")
		case len(points) == 0:
			inst.showMessage("No datapoints in the selected time range")
		default:
			inst.SetZeroBased(isCountStatistic(stat))
			inst.SetData(points, chartWindow)
			inst.SetTitle(inst.title(core.ChartSummary(points, inst.FormatValue)))
		}
	})
}

// isCountStatistic reports whether the statistic counts or adds up values, which
// read best on an axis from zero. Others, such as an average latency, are
// charted on an axis fitted to the data.
func isCountStatistic(stat string) bool {
	return stat == "Sum" || stat == "SampleCount"
}

func chartPoints(result types.MetricDataResult) []core.ChartPoint {
	var count = min(len(result.Timestamps), len(result.Values))
	var points = make([]core.ChartPoint, 0, count)
	for i := range count {
		points = append(points, core.ChartPoint{Time: result.Timestamps[i], Value: result.Values[i]})
	}
	return points
}
