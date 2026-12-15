package cloudwatch

import (
	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/core"

	"github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

const (
	MetricTabNameDetails = "Details"
	MetricTabNameChart   = "Chart"
)

// The pages of the metrics: the namespaces, then the metrics of one of them.
const (
	metricsPageNamespaces = iota
	metricsPageMetrics
)

type MetricNamespacesPageView struct {
	*core.ServicePageView
	NamespaceTable *MetricNamespaceTable
}

func NewMetricNamespacesPageView(
	namespaceTable *MetricNamespaceTable,
	serviceCtx *core.ServiceContext[awsapi.CloudWatchMetricsApi],
) *MetricNamespacesPageView {
	var serviceView = core.NewServicePageView(serviceCtx.AppContext)
	serviceView.MainPage.AddItem(namespaceTable, 0, 1, true)

	serviceView.InitViewNavigation([][]core.View{{namespaceTable}})

	namespaceTable.ErrorMessageCallback = func(text string, a ...any) {
		serviceView.DisplayMessage(core.ErrorPrompt, text, a...)
	}

	return &MetricNamespacesPageView{
		ServicePageView: serviceView,
		NamespaceTable:  namespaceTable,
	}
}

type MetricDetailsView struct {
	*core.ServicePageView
	MetricListTable    *MetricListTable
	MetricDetailsTable *MetricDetailsTable
	MetricChartView    *MetricChartView
	serviceCtx         *core.ServiceContext[awsapi.CloudWatchMetricsApi]
}

func NewMetricsDetailsView(
	metricListTable *MetricListTable,
	metricDetailsTable *MetricDetailsTable,
	metricChartView *MetricChartView,
	serviceViewCtx *core.ServiceContext[awsapi.CloudWatchMetricsApi],
) *MetricDetailsView {
	const metricsTableSize = 3500

	var tabView = core.NewTabViewHorizontal(serviceViewCtx.AppContext).
		AddAndSwitchToTab(MetricTabNameChart, metricChartView, 0, 1, true).
		AddTab(MetricTabNameDetails, metricDetailsTable, 0, 1, true)

	tabView.SetOnTabChangeFunc(func(tabName string, index int) {
		metricChartView.SetVisible(tabName == MetricTabNameChart)
	})
	// The first tab is shown without a change of tab
	metricChartView.SetVisible(true)

	var mainPage = core.NewResizableView(
		tabView, metricsTableSize,
		metricListTable, metricsTableSize,
		tview.FlexRow,
		serviceViewCtx.AppContext,
	).SetFocusedPane(metricListTable)

	var serviceView = core.NewServicePageView(serviceViewCtx.AppContext)
	serviceView.MainPage.AddItem(mainPage, 0, 1, true)

	serviceView.InitViewNavigation([][]core.View{{mainPage}})

	var errorHandler = func(text string, a ...any) {
		serviceView.DisplayMessage(core.ErrorPrompt, text, a...)
	}

	metricListTable.ErrorMessageCallback = errorHandler
	metricDetailsTable.ErrorMessageCallback = errorHandler
	metricChartView.ErrorMessageCallback = errorHandler

	return &MetricDetailsView{
		ServicePageView:    serviceView,
		MetricListTable:    metricListTable,
		MetricDetailsTable: metricDetailsTable,
		MetricChartView:    metricChartView,
		serviceCtx:         serviceViewCtx,
	}
}

func (inst *MetricDetailsView) InitInputCapture() {
	inst.MetricListTable.SetSelectionChangedFunc(func(row, column int) {
		var metric = inst.MetricListTable.GetSelectedMetric()
		inst.MetricDetailsTable.RefreshDetails(metric, false)
	})
	inst.MetricListTable.SetSelectionSettledFunc(func(row, column int) {
		var metric = inst.MetricListTable.GetSelectedMetric()
		inst.MetricChartView.SetMetric(metric)
		LoadMetricAlarms(
			inst.serviceCtx, inst.MetricDetailsTable.Box, metric, inst.MetricDetailsTable.ErrorMessageCallback,
			func(alarms []types.MetricAlarm, loaded bool) {
				inst.MetricDetailsTable.SetAlarms(metric, alarms, loaded)
				inst.MetricChartView.SetAlarms(metric, alarms)
			},
		)
	})
}

func NewMetricsHomeView(appCtx *core.AppContext, api awsapi.CloudWatchMetricsApi) core.ServicePage {
	appCtx.Theme.ChangeColourScheme(tcell.NewHexColor(0x660000))
	defer appCtx.Theme.ResetGlobalStyle()

	var serviceCtx = core.NewServiceViewContext(appCtx, api)

	var namespacesView = NewMetricNamespacesPageView(NewMetricNamespaceTable(serviceCtx), serviceCtx)
	var metricsDetailsView = NewMetricsDetailsView(
		NewMetricsTable(serviceCtx),
		NewMetricDetailsTable(serviceCtx),
		NewMetricChartView(serviceCtx),
		serviceCtx,
	)
	metricsDetailsView.InitInputCapture()

	var serviceRootView = core.NewServiceRootView(string(core.CLOUDWATCH_METRICS), appCtx)

	serviceRootView.
		AddAndSwitchToPage("Namespaces", namespacesView, true).
		AddPage("Metrics", metricsDetailsView, true, true)

	serviceRootView.InitPageNavigation()

	var namespaceTable = namespacesView.NamespaceTable
	namespaceTable.SetSelectedFunc(func(row, column int) {
		var namespace = namespaceTable.GetSelectedNamespace()
		metricsDetailsView.MetricListTable.SetNamespace(namespace.Name, namespace.Metrics)
		serviceRootView.ChangePage(metricsPageMetrics, nil)
	})

	return serviceRootView
}
