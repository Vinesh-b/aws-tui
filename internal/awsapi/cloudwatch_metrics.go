package awsapi

import (
	"context"
	"log"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
)

type CloudWatchMetricsApi interface {
	ListMetrics(
		ctx context.Context,
		dims []types.DimensionFilter,
		namespace string,
		metricName string,
		force bool,
	) ([]types.Metric, error)
	GetMetricData(
		ctx context.Context,
		metric types.Metric,
		stat string,
		periodSeconds int32,
		start time.Time,
		end time.Time,
	) (types.MetricDataResult, error)
	DescribeAlarmsForMetric(ctx context.Context, metric types.Metric) ([]types.MetricAlarm, error)
}

type cloudWatchMetricsApi struct {
	baseApi
	metricsPaginator *cloudwatch.ListMetricsPaginator
}

func NewCloudWatchMetricsApi(
	clients *AwsApiClients,
	logger *log.Logger,
) CloudWatchMetricsApi {
	return &cloudWatchMetricsApi{
		baseApi:          baseApi{clients: clients, logger: logger},
		metricsPaginator: nil,
	}
}

func (inst *cloudWatchMetricsApi) ListMetrics(
	ctx context.Context,
	dims []types.DimensionFilter,
	namespace string,
	metricName string,
	force bool,
) ([]types.Metric, error) {
	var queryNamespace = &namespace
	if namespace == "" {
		queryNamespace = nil
	}

	var queryMetricName = &metricName
	if metricName == "" {
		queryMetricName = nil
	}

	inst.metricsPaginator = cloudwatch.NewListMetricsPaginator(
		inst.clients.cloudwatch,
		&cloudwatch.ListMetricsInput{
			Dimensions: dims,
			MetricName: queryMetricName,
			Namespace:  queryNamespace,
		},
	)

	var result, err = collectPaginator(inst.metricsPaginator.HasMorePages, func() ([]types.Metric, error) {
		var output, err = inst.metricsPaginator.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		return output.Metrics, nil
	})

	sortByKey(result, func(m types.Metric) *string { return m.MetricName })

	return result, inst.logErr(err)
}

// GetMetricData returns the datapoints of one metric in ascending time order.
func (inst *cloudWatchMetricsApi) GetMetricData(
	ctx context.Context,
	metric types.Metric,
	stat string,
	periodSeconds int32,
	start time.Time,
	end time.Time,
) (types.MetricDataResult, error) {
	var result = types.MetricDataResult{}

	if err := requireArg("metric name", aws.ToString(metric.MetricName)); err != nil {
		return result, err
	}

	var paginator = cloudwatch.NewGetMetricDataPaginator(
		inst.clients.cloudwatch,
		&cloudwatch.GetMetricDataInput{
			StartTime: &start,
			EndTime:   &end,
			ScanBy:    types.ScanByTimestampAscending,
			MetricDataQueries: []types.MetricDataQuery{{
				Id:         aws.String("m1"),
				ReturnData: aws.Bool(true),
				MetricStat: &types.MetricStat{
					Metric: &metric,
					Period: aws.Int32(periodSeconds),
					Stat:   aws.String(stat),
				},
			}},
		},
	)

	for paginator.HasMorePages() {
		var output, err = paginator.NextPage(ctx)
		if err != nil {
			return types.MetricDataResult{}, inst.logErr(err)
		}
		for _, series := range output.MetricDataResults {
			result.Timestamps = append(result.Timestamps, series.Timestamps...)
			result.Values = append(result.Values, series.Values...)
		}
	}

	return result, nil
}

// DescribeAlarmsForMetric returns the alarms on the metric with exactly its
// dimensions, of any statistic and period, sorted by name.
func (inst *cloudWatchMetricsApi) DescribeAlarmsForMetric(
	ctx context.Context,
	metric types.Metric,
) ([]types.MetricAlarm, error) {
	if err := requireArg("metric name", aws.ToString(metric.MetricName)); err != nil {
		return nil, err
	}

	var output, err = inst.clients.cloudwatch.DescribeAlarmsForMetric(ctx, &cloudwatch.DescribeAlarmsForMetricInput{
		MetricName: metric.MetricName,
		Namespace:  metric.Namespace,
		Dimensions: metric.Dimensions,
	})
	if err != nil {
		return nil, inst.logErr(err)
	}

	var result = output.MetricAlarms
	sortByKey(result, func(a types.MetricAlarm) *string { return a.AlarmName })
	return result, nil
}
