package cloudwatch

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/cloudwatch/cloudwatchfake"
	"aws-tui/internal/ui/core"
	"aws-tui/internal/ui/uitest"

	cwTypes "github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

var chartNow = time.Date(2024, 1, 2, 12, 0, 0, 0, time.UTC)

func newMetricData(values ...float64) cwTypes.MetricDataResult {
	var result cwTypes.MetricDataResult
	for i, v := range values {
		result.Timestamps = append(result.Timestamps, chartNow.Add(time.Duration(i-len(values))*time.Minute))
		result.Values = append(result.Values, v)
	}
	return result
}

func newChartView(t *testing.T, api *cloudwatchfake.MetricsApi) *MetricChartView {
	var serviceCtx = uitest.NewServiceContextWith[awsapi.CloudWatchMetricsApi](api)
	var view = NewMetricChartView(serviceCtx)
	view.now = func() time.Time { return chartNow }
	uitest.RunApp(t, serviceCtx.App)
	return view
}

func onChartUI(t *testing.T, view *MetricChartView, fn func()) {
	t.Helper()
	uitest.OnUI(t, view.serviceCtx.App, fn)
}

func awaitChartState(t *testing.T, view *MetricChartView, condition func() bool) {
	t.Helper()
	uitest.Eventually(t, view.serviceCtx.App, condition)
}

func pressChartKey(t *testing.T, view *MetricChartView, r rune) {
	t.Helper()
	onChartUI(t, view, func() {
		view.InputHandler()(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone), func(tview.Primitive) {})
	})
}

func TestMetricChartView__HiddenChartRequestsNothing(t *testing.T) {
	var api = cloudwatchfake.NewMetrics(cloudwatchfake.WithMetricData(newMetricData(1, 2)))
	var view = newChartView(t, api)

	onChartUI(t, view, func() { view.SetMetric(newMetric("AWS/Lambda", "Invocations")) })

	if got := len(api.DataRequests()); got != 0 {
		t.Errorf("requests while hidden = %d, want 0", got)
	}
	onChartUI(t, view, func() {
		if !strings.Contains(view.GetMessage(), "opened") {
			t.Errorf("message = %q", view.GetMessage())
		}
	})
}

func TestMetricChartView__ShowingChartRequestsTheSelectedMetric(t *testing.T) {
	var api = cloudwatchfake.NewMetrics(cloudwatchfake.WithMetricData(newMetricData(1, 5, 3)))
	var view = newChartView(t, api)
	onChartUI(t, view, func() { view.SetMetric(newMetric("AWS/Lambda", "Invocations")) })

	onChartUI(t, view, func() { view.SetVisible(true) })

	awaitChartState(t, view, func() bool { return len(view.GetPoints()) == 3 })
	var requests = api.DataRequests()
	if len(requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(requests))
	}
	var want = cloudwatchfake.DataRequest{
		MetricName: "Invocations", Stat: "Average", Period: 60, Start: chartNow.Add(-3 * time.Hour), End: chartNow,
	}
	if requests[0] != want {
		t.Errorf("request = %+v, want %+v", requests[0], want)
	}
	onChartUI(t, view, func() {
		var title = view.GetTitle()
		if !strings.Contains(title, "Invocations [Average, 3h @ 1m]") || !strings.Contains(title, "max 5") {
			t.Errorf("title = %q", title)
		}
	})
}

func TestMetricChartView__ChartCoversTheRequestedWindow(t *testing.T) {
	var api = cloudwatchfake.NewMetrics(cloudwatchfake.WithMetricData(newMetricData(1, 5, 3)))
	var view = newChartView(t, api)

	onChartUI(t, view, func() {
		view.SetMetric(newMetric("AWS/Lambda", "Invocations"))
		view.SetVisible(true)
	})

	awaitChartState(t, view, func() bool { return len(view.GetPoints()) == 3 })
	onChartUI(t, view, func() {
		var want = core.ChartWindow{Start: chartNow.Add(-3 * time.Hour), End: chartNow, Period: time.Minute}
		if got := view.GetWindow(); got != want {
			t.Errorf("window = %+v, want %+v", got, want)
		}
	})
}

func TestMetricChartView__OnlyCountStatisticsStartTheAxisAtZero(t *testing.T) {
	var tests = map[string]bool{"Sum": true, "SampleCount": true, "Average": false, "Maximum": false}
	for stat, zeroBased := range tests {
		t.Run(stat, func(t *testing.T) {
			var api = cloudwatchfake.NewMetrics(cloudwatchfake.WithMetricData(newMetricData(480, 520)))
			var view = newChartView(t, api)

			onChartUI(t, view, func() {
				view.SetStatistic(stat)
				view.SetMetric(newMetric("AWS/Lambda", "Duration"))
				view.SetVisible(true)
			})

			awaitChartState(t, view, func() bool { return len(view.GetPoints()) == 2 })
			onChartUI(t, view, func() {
				if got := view.IsZeroBased(); got != zeroBased {
					t.Errorf("zero based = %v, want %v", got, zeroBased)
				}
			})
		})
	}
}

func TestMetricChartView__SelectingMetricWhileVisibleLoadsImmediately(t *testing.T) {
	var api = cloudwatchfake.NewMetrics(cloudwatchfake.WithMetricData(newMetricData(1)))
	var view = newChartView(t, api)
	onChartUI(t, view, func() { view.SetVisible(true) })

	onChartUI(t, view, func() { view.SetMetric(newMetric("AWS/Lambda", "Invocations")) })

	awaitChartState(t, view, func() bool { return len(view.GetPoints()) == 1 })
}

func TestMetricChartView__ReopeningChartDoesNotRequestAgain(t *testing.T) {
	var api = cloudwatchfake.NewMetrics(cloudwatchfake.WithMetricData(newMetricData(1)))
	var view = newChartView(t, api)
	onChartUI(t, view, func() {
		view.SetMetric(newMetric("AWS/Lambda", "Invocations"))
		view.SetVisible(true)
	})
	awaitChartState(t, view, func() bool { return len(view.GetPoints()) == 1 })

	onChartUI(t, view, func() {
		view.SetVisible(false)
		view.SetVisible(true)
	})

	if got := len(api.DataRequests()); got != 1 {
		t.Errorf("requests = %d, want 1", got)
	}
}

func TestMetricChartView__StatisticKeyCyclesAndReloads(t *testing.T) {
	var api = cloudwatchfake.NewMetrics(cloudwatchfake.WithMetricData(newMetricData(1)))
	var view = newChartView(t, api)
	onChartUI(t, view, func() {
		view.SetMetric(newMetric("AWS/Lambda", "Invocations"))
		view.SetVisible(true)
	})
	awaitChartState(t, view, func() bool { return len(api.DataRequests()) == 1 })

	pressChartKey(t, view, chartStatKey)

	awaitChartState(t, view, func() bool { return len(api.DataRequests()) == 2 })
	if got := api.DataRequests()[1].Stat; got != "Sum" {
		t.Errorf("statistic = %q, want Sum", got)
	}
}

func TestMetricChartView__RangeKeyCyclesWindowAndPeriod(t *testing.T) {
	var api = cloudwatchfake.NewMetrics(cloudwatchfake.WithMetricData(newMetricData(1)))
	var view = newChartView(t, api)
	onChartUI(t, view, func() {
		view.SetMetric(newMetric("AWS/Lambda", "Invocations"))
		view.SetVisible(true)
	})
	awaitChartState(t, view, func() bool { return len(api.DataRequests()) == 1 })

	pressChartKey(t, view, chartRangeKey)

	awaitChartState(t, view, func() bool { return len(api.DataRequests()) == 2 })
	var request = api.DataRequests()[1]
	if request.Period != 300 || !request.Start.Equal(chartNow.Add(-12*time.Hour)) {
		t.Errorf("request = %+v, want a 12h window with a 300s period", request)
	}
}

func TestMetricChartView__ChangingOptionsWhileHiddenDoesNotRequest(t *testing.T) {
	var api = cloudwatchfake.NewMetrics(cloudwatchfake.WithMetricData(newMetricData(1)))
	var view = newChartView(t, api)
	onChartUI(t, view, func() { view.SetMetric(newMetric("AWS/Lambda", "Invocations")) })

	pressChartKey(t, view, chartStatKey)

	if got := len(api.DataRequests()); got != 0 {
		t.Errorf("requests while hidden = %d, want 0", got)
	}
	onChartUI(t, view, func() {
		if !strings.Contains(view.GetTitle(), "Sum") {
			t.Errorf("title = %q, want the new statistic", view.GetTitle())
		}
	})
}

func TestMetricChartView__NoMetricSelectedRequestsNothing(t *testing.T) {
	var api = cloudwatchfake.NewMetrics()
	var view = newChartView(t, api)

	onChartUI(t, view, func() { view.SetVisible(true) })

	if got := len(api.DataRequests()); got != 0 {
		t.Errorf("requests = %d, want 0", got)
	}
}

func TestMetricChartView__EmptyResultShowsMessage(t *testing.T) {
	var view = newChartView(t, cloudwatchfake.NewMetrics())

	onChartUI(t, view, func() {
		view.SetMetric(newMetric("AWS/Lambda", "Invocations"))
		view.SetVisible(true)
	})

	awaitChartState(t, view, func() bool { return strings.Contains(view.GetMessage(), "No datapoints") })
}

func TestMetricChartView__ErrorIsReportedAndRetriedOnReopen(t *testing.T) {
	var api = cloudwatchfake.NewMetrics(cloudwatchfake.WithMetricDataErr(errors.New("access denied")))
	var view = newChartView(t, api)
	var callback, received = uitest.CaptureErrors()
	view.ErrorMessageCallback = callback

	onChartUI(t, view, func() {
		view.SetMetric(newMetric("AWS/Lambda", "Invocations"))
		view.SetVisible(true)
	})

	if got := uitest.AwaitError(t, received); got != "access denied" {
		t.Errorf("message = %q, want %q", got, "access denied")
	}
	awaitChartState(t, view, func() bool { return strings.Contains(view.GetMessage(), "Failed") })
	onChartUI(t, view, func() {
		view.SetVisible(false)
		view.SetVisible(true)
	})
	awaitChartState(t, view, func() bool { return len(api.DataRequests()) == 2 })
}

func TestMetricsDetailsView__ChartIsTheFirstTabAndOnlyLoadsWhileShown(t *testing.T) {
	var api = cloudwatchfake.NewMetrics(cloudwatchfake.WithMetricData(newMetricData(1, 2)))
	var serviceCtx = uitest.NewServiceContextWith[awsapi.CloudWatchMetricsApi](api)
	var view = NewMetricsDetailsView(
		NewMetricsTable(serviceCtx),
		NewMetricDetailsTable(serviceCtx),
		NewMetricChartView(serviceCtx),
		serviceCtx,
	)
	uitest.ShowPage(t, serviceCtx.App, view)
	uitest.OnUI(t, serviceCtx.App, func() {
		view.MetricChartView.SetMetric(newMetric("AWS/Lambda", "Invocations"))
		serviceCtx.App.SetFocus(view.MetricChartView)
	})
	uitest.Eventually(t, serviceCtx.App, func() bool { return len(view.MetricChartView.GetPoints()) == 2 })

	// To the details, where the chart is hidden
	uitest.PressKey(t, serviceCtx.App, tcell.KeyTab)
	uitest.OnUI(t, serviceCtx.App, func() { view.MetricChartView.SetMetric(newMetric("AWS/Lambda", "Errors")) })
	if got := api.Charted(); !slices.Equal(got, []string{"Invocations"}) {
		t.Fatalf("charted while hidden = %v, want [Invocations]", got)
	}

	uitest.PressKey(t, serviceCtx.App, tcell.KeyTab)

	uitest.Eventually(t, serviceCtx.App, func() bool { return slices.Equal(api.Charted(), []string{"Invocations", "Errors"}) })
}

func TestChartPoints__PairsTimestampsWithValues(t *testing.T) {
	var points = chartPoints(newMetricData(4, 7))

	if len(points) != 2 || points[0].Value != 4 || points[1].Value != 7 || !points[0].Time.Before(points[1].Time) {
		t.Errorf("points = %+v", points)
	}
	var uneven = cwTypes.MetricDataResult{Timestamps: []time.Time{chartNow, chartNow}, Values: []float64{1}}
	if got := len(chartPoints(uneven)); got != 1 {
		t.Errorf("uneven result gave %d points, want 1", got)
	}
}

func TestMetricChartView__SetStatisticChangesRequestedStatistic(t *testing.T) {
	var api = cloudwatchfake.NewMetrics(cloudwatchfake.WithMetricData(newMetricData(1)))
	var view = newChartView(t, api)

	onChartUI(t, view, func() {
		view.SetStatistic("Maximum")
		view.SetStatistic("NotAStatistic")
		view.SetMetric(newMetric("AWS/Lambda", "ConcurrentExecutions"))
		view.SetVisible(true)
	})

	awaitChartState(t, view, func() bool { return len(api.DataRequests()) == 1 })
	if got := api.DataRequests()[0].Stat; got != "Maximum" {
		t.Errorf("stat = %q, want Maximum", got)
	}
}

// loadedChartView is a visible chart that has loaded Invocations once
func loadedChartView(t *testing.T) (*MetricChartView, *cloudwatchfake.MetricsApi) {
	t.Helper()
	var api = cloudwatchfake.NewMetrics(cloudwatchfake.WithMetricData(newMetricData(1)))
	var view = newChartView(t, api)
	onChartUI(t, view, func() {
		view.SetMetric(newMetric("AWS/Lambda", "Invocations"))
		view.SetVisible(true)
	})
	awaitChartState(t, view, func() bool { return len(api.DataRequests()) == 1 })
	return view, api
}

// pressChartKeyAndAwaitLoad presses the key and waits for the request it makes,
// so the requests are recorded in the order of the presses
func pressChartKeyAndAwaitLoad(t *testing.T, view *MetricChartView, api *cloudwatchfake.MetricsApi, r rune) {
	t.Helper()
	var want = len(api.DataRequests()) + 1
	pressChartKey(t, view, r)
	awaitChartState(t, view, func() bool { return len(api.DataRequests()) == want })
}

func TestMetricChartView__PeriodKeyChangesThePeriodButNotTheRange(t *testing.T) {
	var view, api = loadedChartView(t)

	pressChartKey(t, view, chartPeriodKey)

	awaitChartState(t, view, func() bool { return len(api.DataRequests()) == 2 })
	var request = api.DataRequests()[1]
	if request.Period != 300 || !request.Start.Equal(chartNow.Add(-3*time.Hour)) {
		t.Errorf("request = %+v, want a 3h window with a 300s period", request)
	}
	awaitChartState(t, view, func() bool { return view.GetWindow().Period == 5*time.Minute })
	var want = "Metric Chart: Invocations [Average, 3h @ 5m] last 1, min 1, max 1"
	awaitChartState(t, view, func() bool { return view.GetTitle() == want })
}

func TestMetricChartView__PeriodKeyGoesRoundThePeriodsOfTheRange(t *testing.T) {
	var view, api = loadedChartView(t)

	for range chartRanges[defaultChartRangeIdx].periods {
		pressChartKeyAndAwaitLoad(t, view, api, chartPeriodKey)
	}

	var requests = api.DataRequests()
	if got := requests[len(requests)-1].Period; got != 60 {
		t.Errorf("period = %d, want 60 after going round", got)
	}
}

func TestMetricChartView__ChangingTheRangeStartsAtItsDefaultPeriod(t *testing.T) {
	var view, api = loadedChartView(t)
	pressChartKeyAndAwaitLoad(t, view, api, chartPeriodKey)
	pressChartKeyAndAwaitLoad(t, view, api, chartPeriodKey)
	if got := api.DataRequests()[2].Period; got != 900 {
		t.Fatalf("period = %d, want 900 before changing the range", got)
	}

	pressChartKeyAndAwaitLoad(t, view, api, chartRangeKey)

	if got := api.DataRequests()[3].Period; got != 300 {
		t.Errorf("period = %d, want the 300s default of 12h", got)
	}
}

func TestMetricChartView__PercentilesAreRequestedAndChartedOnAFittedAxis(t *testing.T) {
	var api = cloudwatchfake.NewMetrics(cloudwatchfake.WithMetricData(newMetricData(480, 520)))
	var view = newChartView(t, api)

	onChartUI(t, view, func() {
		view.SetStatistic("p99")
		view.SetMetric(newMetric("AWS/Lambda", "Duration"))
		view.SetVisible(true)
	})

	awaitChartState(t, view, func() bool { return len(view.GetPoints()) == 2 })
	if got := api.DataRequests()[0].Stat; got != "p99" {
		t.Errorf("stat = %q, want p99", got)
	}
	onChartUI(t, view, func() {
		if view.IsZeroBased() {
			t.Error("a percentile should be charted on a fitted axis")
		}
	})
}

func TestChartRanges__PeriodsKeepTheDatapointsInBounds(t *testing.T) {
	for _, r := range chartRanges {
		if r.defaultPeriod < 0 || r.defaultPeriod >= len(r.periods) {
			t.Errorf("%s: default period %d is not one of its %d periods", r.label, r.defaultPeriod, len(r.periods))
		}
		for _, period := range r.periods {
			if points := int(r.duration.Seconds()) / int(period); points > 1440 {
				t.Errorf("%s @ %ds gives %d datapoints, want 1440 at most", r.label, period, points)
			}
		}
	}
}

func TestFormatPeriod__UsesTheLargestWholeUnit(t *testing.T) {
	var tests = map[int32]string{30: "30s", 60: "1m", 300: "5m", 900: "15m", 3600: "1h", 21600: "6h", 5400: "90m"}
	for seconds, want := range tests {
		if got := formatPeriod(seconds); got != want {
			t.Errorf("formatPeriod(%d) = %q, want %q", seconds, got, want)
		}
	}
}

func TestMetricChartView__LoadThatWasReplacedLeavesTheTitleOfTheNewOne(t *testing.T) {
	var api = cloudwatchfake.NewMetrics(cloudwatchfake.WithMetricData(newMetricData(1)))
	var release = make(chan struct{})
	api.SetDataHold(release)
	var view = newChartView(t, api)
	onChartUI(t, view, func() {
		view.SetMetric(newMetric("AWS/Lambda", "Invocations"))
		view.SetVisible(true)
	})
	// The loading symbol shows the held Average load has taken its title
	awaitChartState(t, view, func() bool {
		var title = view.GetTitle()
		return !strings.HasPrefix(title, "Metric Chart") && strings.Contains(title, "[Average")
	})

	// The Sum load ends while the Average one is held, whose loading symbol
	// then shows the old title again
	pressChartKey(t, view, chartStatKey)
	awaitChartState(t, view, func() bool { return len(view.GetPoints()) == 1 })
	awaitChartState(t, view, func() bool { return strings.Contains(view.GetTitle(), "[Average") })
	close(release)

	var want = "Metric Chart: Invocations [Sum, 3h @ 1m] last 1, min 1, max 1"
	awaitChartState(t, view, func() bool { return view.GetTitle() == want })
}
