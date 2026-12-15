package cloudwatch

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/core"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"

	"github.com/gdamore/tcell/v2"
)

// MetricNamespace is a namespace and its metrics, as found by one listing of
// all the metrics.
type MetricNamespace struct {
	Name    string
	Metrics []types.Metric
}

type MetricNamespaceTable struct {
	*core.SelectableTable[string]
	data              []MetricNamespace
	selectedNamespace string
	serviceCtx        *core.ServiceContext[awsapi.CloudWatchMetricsApi]
}

func NewMetricNamespaceTable(
	serviceCtx *core.ServiceContext[awsapi.CloudWatchMetricsApi],
) *MetricNamespaceTable {
	var view = &MetricNamespaceTable{
		SelectableTable: core.NewSelectableTable[string](
			"Namespaces",
			core.TableRow{
				"Namespace",
				"Metrics",
			},
			serviceCtx.AppContext,
		).SetColumnExpansion(0, 1).SetFilterColumns(0),
		data:              nil,
		selectedNamespace: "",
		serviceCtx:        serviceCtx,
	}

	view.populateNamespaceTable(view.data)
	view.SetSelectedFunc(func(row, column int) {})
	view.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey { return event })

	return view
}

// groupByNamespace keeps the order of the metrics within each namespace.
func groupByNamespace(metrics []types.Metric) []MetricNamespace {
	var byName = map[string]*MetricNamespace{}
	var namespaces []*MetricNamespace
	for _, metric := range metrics {
		var name = aws.ToString(metric.Namespace)
		var namespace, ok = byName[name]
		if !ok {
			namespace = &MetricNamespace{Name: name}
			byName[name] = namespace
			namespaces = append(namespaces, namespace)
		}
		namespace.Metrics = append(namespace.Metrics, metric)
	}

	var result = make([]MetricNamespace, 0, len(namespaces))
	for _, namespace := range namespaces {
		result = append(result, *namespace)
	}
	slices.SortFunc(result, func(a, b MetricNamespace) int { return strings.Compare(a.Name, b.Name) })
	return result
}

func (inst *MetricNamespaceTable) populateNamespaceTable(data []MetricNamespace) {
	var tableData []core.TableRow
	var privateData []string
	for _, namespace := range data {
		tableData = append(tableData, core.TableRow{
			namespace.Name,
			strconv.Itoa(len(namespace.Metrics)),
		})
		privateData = append(privateData, namespace.Name)
	}

	inst.SetData(tableData, privateData, 0)
	inst.Select(1, 0)
}

// RefreshNamespaces lists every metric, as there is no way to ask only for
// the namespaces, and keeps the metrics of each namespace to show when it
// is opened.
func (inst *MetricNamespaceTable) RefreshNamespaces() {
	var dataLoader = core.NewUiDataLoader(inst.serviceCtx.AppContext, 10)
	var namespaces []MetricNamespace

	dataLoader.AsyncLoadData(func(ctx context.Context) {
		var metrics, err = inst.serviceCtx.Api.ListMetrics(ctx, nil, "", "", true)
		if err != nil {
			inst.ErrorMessageCallback("%s", err.Error())
		}
		namespaces = groupByNamespace(metrics)
	})

	dataLoader.AsyncUpdateView(inst.Box, func() {
		inst.data = namespaces
		inst.populateNamespaceTable(inst.data)
	})
}

func (inst *MetricNamespaceTable) SetInputCapture(capture func(event *tcell.EventKey) *tcell.EventKey) {
	inst.SelectableTable.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Rune() {
		case core.APP_KEY_BINDINGS.Reset:
			inst.RefreshNamespaces()
			return nil
		}

		return capture(event)
	})
}

func (inst *MetricNamespaceTable) SetSelectedFunc(handler func(row int, column int)) {
	inst.SelectableTable.SetSelectedFunc(func(row, column int) {
		if row < 1 {
			return
		}
		inst.selectedNamespace = inst.GetPrivateData(row, 0)
		handler(row, column)
	})
}

// GetSelectedNamespace gives the namespace last opened, with the metrics found
// for it by the last listing.
func (inst *MetricNamespaceTable) GetSelectedNamespace() MetricNamespace {
	var idx = slices.IndexFunc(inst.data, func(n MetricNamespace) bool {
		return n.Name == inst.selectedNamespace
	})
	if idx == -1 {
		return MetricNamespace{}
	}
	return inst.data[idx]
}
