package cloudwatch

import (
	"fmt"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/core"
	"context"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
)

type metricAlarmsState int

const (
	metricAlarmsLoading metricAlarmsState = iota
	metricAlarmsLoaded
	metricAlarmsFailed
)

type MetricDetailsTable struct {
	*core.DetailsTable
	data        types.Metric
	alarms      []types.MetricAlarm
	alarmsState metricAlarmsState
	serviceCtx  *core.ServiceContext[awsapi.CloudWatchMetricsApi]
}

func NewMetricDetailsTable(
	serviceContext *core.ServiceContext[awsapi.CloudWatchMetricsApi],
) *MetricDetailsTable {
	var view = &MetricDetailsTable{
		DetailsTable: core.NewDetailsTable("Metric Details", serviceContext.AppContext),
		data:         types.Metric{},
		serviceCtx:   serviceContext,
	}

	return view
}

func (inst *MetricDetailsTable) populateMetricDetailsTable() {
	var tableData []core.TableRow
	tableData = []core.TableRow{
		{"Namespace", aws.ToString(inst.data.Namespace)},
		{"Metric Name", aws.ToString(inst.data.MetricName)},
		{"Dimensions"},
	}
	for _, dim := range inst.data.Dimensions {
		tableData = append(tableData,
			core.TableRow{
				aws.ToString(dim.Name),
				aws.ToString(dim.Value),
			},
		)
	}

	tableData = append(tableData, core.TableRow{"Alarms"})
	switch {
	case inst.alarmsState == metricAlarmsLoading:
		tableData = append(tableData, core.TableRow{"Loading..."})
	case inst.alarmsState == metricAlarmsFailed:
		tableData = append(tableData, core.TableRow{"Could not be loaded"})
	case len(inst.alarms) == 0:
		tableData = append(tableData, core.TableRow{"None"})
	}
	for _, alarm := range inst.alarms {
		tableData = append(tableData, core.TableRow{
			aws.ToString(alarm.AlarmName),
			fmt.Sprintf("%-17s %s", alarm.StateValue, alarmCondition(alarm)),
		})
	}

	inst.SetRawData(inst.data)
	inst.SetData(tableData)
	inst.Select(0, 0)
	inst.ScrollToBeginning()
}

func (inst *MetricDetailsTable) RefreshDetails(metric types.Metric, reset bool) {
	if metricIdentity(metric) != metricIdentity(inst.data) {
		inst.alarms = nil
		inst.alarmsState = metricAlarmsLoading
	}
	inst.data = metric
	var dataLoader = core.NewUiDataLoader(inst.serviceCtx.AppContext, 10)

	dataLoader.AsyncLoadData(func(context.Context) {})

	dataLoader.AsyncUpdateView(inst.Box, func() {
		inst.populateMetricDetailsTable()
	})
}

// SetAlarms shows the alarms on the metric. Alarms of another metric than
// the one shown are ignored.
func (inst *MetricDetailsTable) SetAlarms(metric types.Metric, alarms []types.MetricAlarm, loaded bool) {
	if metricIdentity(metric) != metricIdentity(inst.data) {
		return
	}
	inst.alarms = alarms
	inst.alarmsState = metricAlarmsLoaded
	if !loaded {
		inst.alarmsState = metricAlarmsFailed
	}
	inst.populateMetricDetailsTable()
}
