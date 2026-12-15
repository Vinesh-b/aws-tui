package awsapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
)

func TestCloudWatchDescribeAlarmsForMetricNeedsAMetricName(t *testing.T) {
	var fake = useFakeAws(t, func(int, *http.Request, string) *http.Response {
		return jsonResponse(`{}`)
	})
	var api = NewCloudWatchMetricsApi(fake.clients, testLogger())

	var alarms, err = api.DescribeAlarmsForMetric(context.Background(), types.Metric{})

	if err == nil || alarms != nil || fake.calls() != 0 {
		t.Errorf("alarms = %v, err = %v, %d calls, want an error and no request", alarms, err, fake.calls())
	}
}
