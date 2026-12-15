package cloudwatchfake

import (
	"context"
	"slices"
	"sync"
	"time"

	"aws-tui/internal/awsapi"

	"github.com/aws/aws-sdk-go-v2/aws"
	cwTypes "github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
)

// DataRequest is what GetMetricData was asked for
type DataRequest struct {
	MetricName string
	Stat       string
	Period     int32
	Start      time.Time
	End        time.Time
}

// MetricsApi is an in-memory awsapi.CloudWatchMetricsApi
type MetricsApi struct {
	awsapi.CloudWatchMetricsApi

	mtx     sync.Mutex
	metrics []cwTypes.Metric
	err     error
	data    cwTypes.MetricDataResult
	dataErr error

	requests     []DataRequest
	listRequests []string
	dataHold     <-chan struct{}

	alarms        []cwTypes.MetricAlarm
	alarmsErr     error
	alarmRequests []string
}

type MetricsOption func(*MetricsApi)

// WithMetrics sets the metrics ListMetrics gives
func WithMetrics(metrics []cwTypes.Metric) MetricsOption {
	return func(f *MetricsApi) { f.metrics = metrics }
}

// WithMetricsErr makes ListMetrics fail
func WithMetricsErr(err error) MetricsOption { return func(f *MetricsApi) { f.err = err } }

// WithMetricData sets the data GetMetricData gives, for any metric
func WithMetricData(data cwTypes.MetricDataResult) MetricsOption {
	return func(f *MetricsApi) { f.data = data }
}

// WithAlarmsForMetric sets the alarms DescribeAlarmsForMetric picks from, by
// the namespace, name and dimensions of their metric
func WithAlarmsForMetric(alarms []cwTypes.MetricAlarm) MetricsOption {
	return func(f *MetricsApi) { f.alarms = alarms }
}

// WithAlarmsForMetricErr makes DescribeAlarmsForMetric fail
func WithAlarmsForMetricErr(err error) MetricsOption {
	return func(f *MetricsApi) { f.alarmsErr = err }
}

// WithMetricDataErr makes GetMetricData fail
func WithMetricDataErr(err error) MetricsOption { return func(f *MetricsApi) { f.dataErr = err } }

func NewMetrics(options ...MetricsOption) *MetricsApi {
	var f = &MetricsApi{}
	for _, option := range options {
		option(f)
	}
	return f
}

// SetMetrics replaces the metrics ListMetrics gives. Safe while background
// loads run.
func (f *MetricsApi) SetMetrics(metrics []cwTypes.Metric) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.metrics = slices.Clone(metrics)
}

// SetDataHold makes the next call of GetMetricData wait until release is
// closed, or its context ends, before it returns. Later calls do not wait.
func (f *MetricsApi) SetDataHold(release <-chan struct{}) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.dataHold = release
}

// SetDataErr makes every following call of GetMetricData fail. Safe while
// background loads run.
func (f *MetricsApi) SetDataErr(err error) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.dataErr = err
}

// DataRequests gives what GetMetricData was asked for, oldest first
func (f *MetricsApi) DataRequests() []DataRequest {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return slices.Clone(f.requests)
}

// ListRequests gives the namespaces ListMetrics was asked for, oldest first,
// with "" for every namespace
func (f *MetricsApi) ListRequests() []string {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return slices.Clone(f.listRequests)
}

// AlarmRequests gives the names of the metrics DescribeAlarmsForMetric was
// asked for, oldest first
func (f *MetricsApi) AlarmRequests() []string {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return slices.Clone(f.alarmRequests)
}

// Charted gives the names of the metrics whose data was asked for, oldest
// first
func (f *MetricsApi) Charted() []string {
	var names []string
	for _, request := range f.DataRequests() {
		names = append(names, request.MetricName)
	}
	return names
}

func (f *MetricsApi) GetMetricData(
	ctx context.Context, metric cwTypes.Metric, stat string, periodSeconds int32, start time.Time, end time.Time,
) (cwTypes.MetricDataResult, error) {
	f.mtx.Lock()
	f.requests = append(f.requests, DataRequest{
		MetricName: aws.ToString(metric.MetricName), Stat: stat, Period: periodSeconds, Start: start, End: end,
	})
	var hold = f.dataHold
	f.dataHold = nil
	f.mtx.Unlock()

	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
		}
	}

	f.mtx.Lock()
	defer f.mtx.Unlock()
	var data = f.data
	data.Timestamps = slices.Clone(data.Timestamps)
	data.Values = slices.Clone(data.Values)
	return data, f.dataErr
}

func (f *MetricsApi) ListMetrics(
	ctx context.Context, dims []cwTypes.DimensionFilter, namespace string, metricName string, force bool,
) ([]cwTypes.Metric, error) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.listRequests = append(f.listRequests, namespace)
	if namespace == "" {
		return slices.Clone(f.metrics), f.err
	}
	var result []cwTypes.Metric
	for _, metric := range f.metrics {
		if aws.ToString(metric.Namespace) == namespace {
			result = append(result, metric)
		}
	}
	return result, f.err
}

func (f *MetricsApi) DescribeAlarmsForMetric(
	ctx context.Context, metric cwTypes.Metric,
) ([]cwTypes.MetricAlarm, error) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.alarmRequests = append(f.alarmRequests, aws.ToString(metric.MetricName))
	if f.alarmsErr != nil {
		return nil, f.alarmsErr
	}

	var result []cwTypes.MetricAlarm
	for _, alarm := range f.alarms {
		if sameMetric(alarm, metric) {
			result = append(result, alarm)
		}
	}
	return result, nil
}

func sameMetric(alarm cwTypes.MetricAlarm, metric cwTypes.Metric) bool {
	if aws.ToString(alarm.Namespace) != aws.ToString(metric.Namespace) ||
		aws.ToString(alarm.MetricName) != aws.ToString(metric.MetricName) ||
		len(alarm.Dimensions) != len(metric.Dimensions) {
		return false
	}
	for i, dim := range alarm.Dimensions {
		if aws.ToString(dim.Name) != aws.ToString(metric.Dimensions[i].Name) ||
			aws.ToString(dim.Value) != aws.ToString(metric.Dimensions[i].Value) {
			return false
		}
	}
	return true
}
