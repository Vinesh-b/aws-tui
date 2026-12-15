package cloudwatch

import (
	"context"
	"fmt"
	"strconv"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/core"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
)

// alarmStatistic is the standard statistic of the alarm, or the percentile it
// uses
func alarmStatistic(alarm types.MetricAlarm) string {
	if len(alarm.Statistic) > 0 {
		return string(alarm.Statistic)
	}
	return aws.ToString(alarm.ExtendedStatistic)
}

var comparisonSymbols = map[types.ComparisonOperator]string{
	types.ComparisonOperatorGreaterThanOrEqualToThreshold: "≥",
	types.ComparisonOperatorGreaterThanThreshold:          ">",
	types.ComparisonOperatorLessThanThreshold:             "<",
	types.ComparisonOperatorLessThanOrEqualToThreshold:    "≤",
}

// comparisonSymbol writes the comparisons with a fixed threshold as a symbol,
// and the others, such as those with anomaly detection bands, as they are
func comparisonSymbol(op types.ComparisonOperator) string {
	if symbol, ok := comparisonSymbols[op]; ok {
		return symbol
	}
	return string(op)
}

// alarmCondition describes when the alarm goes off, such as
// "p99 ≥ 2000 for 3 of 3 × 1m"
func alarmCondition(alarm types.MetricAlarm) string {
	var condition = alarmStatistic(alarm) + " " + comparisonSymbol(alarm.ComparisonOperator)
	if alarm.Threshold != nil {
		condition += " " + strconv.FormatFloat(*alarm.Threshold, 'f', -1, 64)
	}

	if alarm.EvaluationPeriods != nil {
		var periods = *alarm.EvaluationPeriods
		var datapoints = periods
		if alarm.DatapointsToAlarm != nil {
			datapoints = *alarm.DatapointsToAlarm
		}
		condition += fmt.Sprintf(" for %d of %d", datapoints, periods)
		if alarm.Period != nil {
			condition += " × " + formatPeriod(*alarm.Period)
		}
	}
	return condition
}

// LoadMetricAlarms loads the alarms on the metric in the background, showing
// the view as loading, and then gives them to done on the UI goroutine.
// loaded is false when they could not be loaded. Nothing is loaded for a
// metric without a name.
func LoadMetricAlarms(
	serviceCtx *core.ServiceContext[awsapi.CloudWatchMetricsApi],
	view core.View,
	metric types.Metric,
	errorCallback func(text string, a ...any),
	done func(alarms []types.MetricAlarm, loaded bool),
) {
	if len(aws.ToString(metric.MetricName)) == 0 {
		return
	}

	var dataLoader = core.NewUiDataLoader(serviceCtx.AppContext, 10)
	var alarms []types.MetricAlarm
	var loaded = true

	dataLoader.AsyncLoadData(func(ctx context.Context) {
		var err error
		alarms, err = serviceCtx.Api.DescribeAlarmsForMetric(ctx, metric)
		if err != nil {
			loaded = false
			errorCallback("%s", err.Error())
		}
	})

	dataLoader.AsyncUpdateView(view, func() {
		done(alarms, loaded)
	})
}
