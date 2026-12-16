package cloudwatch

import (
	"context"
	"strings"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/core"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"

	"github.com/gdamore/tcell/v2"
)

type MetricListTable struct {
	*core.SelectableTable[types.Metric]
	selectedMetric types.Metric
	currentSearch  string
	namespace      string
	data           []types.Metric
	serviceCtx     *core.ServiceContext[awsapi.CloudWatchMetricsApi]
}

func NewMetricsTable(
	serviceViewCtx *core.ServiceContext[awsapi.CloudWatchMetricsApi],
) *MetricListTable {
	var view = &MetricListTable{
		SelectableTable: core.NewSelectableTable[types.Metric](
			"Metrics",
			core.TableRow{
				"Name",
				"Namespace",
			},
			serviceViewCtx.AppContext,
		).SetColumnExpansion(0, 1).SetFilterColumns(0, 1),
		selectedMetric: types.Metric{},
		currentSearch:  "",
		namespace:      "",
		data:           nil,
		serviceCtx:     serviceViewCtx,
	}

	view.populateMetricsTable(view.data)
	view.SetSelectionChangedFunc(func(row, column int) {})
	view.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey { return event })

	return view
}

// metricDisplayName adds the dimensions to the metric name, as the same name is
// usually reported once per resource.
func metricDisplayName(metric types.Metric) string {
	var name = aws.ToString(metric.MetricName)
	if len(metric.Dimensions) == 0 {
		return name
	}

	var dimensions = make([]string, 0, len(metric.Dimensions))
	for _, dim := range metric.Dimensions {
		dimensions = append(dimensions, aws.ToString(dim.Name)+"="+aws.ToString(dim.Value))
	}
	return name + " (" + strings.Join(dimensions, ", ") + ")"
}

func (inst *MetricListTable) populateMetricsTable(data []types.Metric) {
	var tableData []core.TableRow
	for _, row := range data {
		tableData = append(tableData, core.TableRow{
			metricDisplayName(row),
			aws.ToString(row.Namespace),
		})
	}

	// This selects the first row. Selecting it again would load its alarms twice.
	inst.SetData(tableData, data, 0)
}

// SetNamespace shows the metrics of a namespace, which are already known from
// listing the namespaces. Refreshing lists the metrics of that namespace
// again.
func (inst *MetricListTable) SetNamespace(namespace string, metrics []types.Metric) {
	inst.namespace = namespace
	inst.data = metrics
	inst.SetTitleExtra(namespace)
	inst.populateMetricsTable(inst.data)
}

// RefreshMetrics lists the metrics of the namespace that is shown, or every
// metric when none is.
func (inst *MetricListTable) RefreshMetrics(reset bool) {
	var dataLoader = core.NewUiDataLoader(inst.serviceCtx.AppContext, 10)
	var namespace = inst.namespace
	var data []types.Metric

	dataLoader.AsyncLoadData(func(ctx context.Context) {
		var err error
		data, err = inst.serviceCtx.Api.ListMetrics(ctx, nil, namespace, "", reset)
		if err != nil {
			inst.ErrorMessageCallback("%s", err.Error())
		}
	})

	dataLoader.AsyncUpdateView(inst.Box, func() {
		// Another namespace was opened while this one loaded
		if inst.namespace != namespace {
			return
		}
		if !reset {
			inst.data = append(inst.data, data...)
		} else {
			inst.data = data
		}
		inst.populateMetricsTable(inst.data)
	})
}

func (inst *MetricListTable) GetNamespace() string {
	return inst.namespace
}

func (inst *MetricListTable) SetInputCapture(capture func(event *tcell.EventKey) *tcell.EventKey) {
	inst.SelectableTable.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Rune() {
		case core.APP_KEY_BINDINGS.Reset:
			inst.RefreshMetrics(true)
			return nil
		}

		return capture(event)
	})
}

func (inst *MetricListTable) SetSelectionChangedFunc(handler func(row int, column int)) {
	inst.SelectableTable.SetSelectionChangedFunc(func(row, column int) {
		if row < 1 {
			return
		}
		inst.selectedMetric = inst.GetPrivateData(row, 0)

		handler(row, column)
	})
}

func (inst *MetricListTable) GetSelectedMetric() types.Metric {
	return inst.selectedMetric
}
