package cloudwatch

import (
	"context"
	"fmt"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/core"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
	"github.com/gdamore/tcell/v2"
)

// SelectedGroupsTable lists the log groups to mark the ones to be queried. The
// marked ones are above all the others, whatever the search and the sort are,
// and are listed even if the log groups are not loaded.
type SelectedGroupsTable struct {
	*core.SelectableTable[string]
	marks *LogGroupMarks
	// logGroups are the names of the log groups that are loaded
	logGroups  []string
	serviceCtx *core.ServiceContext[awsapi.CloudWatchLogsApi]
}

func NewSelectedGroupsTable(
	serviceViewCtx *core.ServiceContext[awsapi.CloudWatchLogsApi],
	marks *LogGroupMarks,
) *SelectedGroupsTable {

	var view = &SelectedGroupsTable{
		SelectableTable: core.NewSelectableTable[string](
			"Log Groups",
			core.TableRow{
				"",
				"Name",
			},
			serviceViewCtx.AppContext,
		).SetColumnExpansion(logGroupNameCol, 1).SetFilterColumns(logGroupNameCol),
		marks:      marks,
		serviceCtx: serviceViewCtx,
	}

	view.SetPinnedFunc(func(_ core.TableRow, logGroup string) bool { return marks.Has(logGroup) })
	view.populateSelectedGroupsTable()
	marks.OnChange(view.populateSelectedGroupsTable)
	view.SetSearchDoneFunc(func(key tcell.Key) {
		if key == core.APP_KEY_BINDINGS.Done {
			view.selectFirstMatch()
		}
	})
	view.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Rune() {
		case core.APP_KEY_BINDINGS.Reset:
			view.RefreshLogGroups()
			return nil
		case core.APP_KEY_BINDINGS.Mark:
			view.changeMark(view.marks.Toggle)
			return nil
		case core.APP_KEY_BINDINGS.RemoveItem:
			if view.marks.Has(view.GetSelectedLogGroup()) {
				view.changeMark(view.marks.Remove)
			}
			return nil
		}
		return event
	})

	return view
}

// changeMark changes the mark of the selected log group, which moves its row,
// and leaves the cursor on the log group that was after it
func (inst *SelectedGroupsTable) changeMark(change func(logGroup string)) {
	var logGroup = inst.GetSelectedLogGroup()
	var row, col = inst.GetTable().GetSelection()
	if row > 0 && row+1 < inst.GetTable().GetRowCount() {
		inst.Select(row+1, col)
	}
	change(logGroup)
}

// selectFirstMatch moves the cursor to the first log group the search found, as
// the marked ones above it are shown whether they match or not
func (inst *SelectedGroupsTable) selectFirstMatch() {
	var firstMatch = inst.marks.Len() + 1
	if len(inst.GetSearchText()) > 0 && firstMatch < inst.GetTable().GetRowCount() {
		inst.Select(firstMatch, 0)
	}
}

// populateSelectedGroupsTable lists the marked log groups and then the others,
// with the cursor on the log group it was on
func (inst *SelectedGroupsTable) populateSelectedGroupsTable() {
	var selected = inst.GetSelectedLogGroup()
	var _, selectedCol = inst.GetTable().GetSelection()

	var tableData []core.TableRow
	var privateData = inst.marks.All()
	for _, group := range privateData {
		tableData = append(tableData, core.TableRow{logGroupMarker, group})
	}
	for _, group := range inst.logGroups {
		if !inst.marks.Has(group) {
			tableData = append(tableData, core.TableRow{"", group})
			privateData = append(privateData, group)
		}
	}

	var extra = ""
	if count := inst.marks.Len(); count > 0 {
		extra = fmt.Sprintf("%d marked", count)
	}
	inst.SetTitleExtra(extra)
	inst.SetData(tableData, privateData, logGroupNameCol)

	if len(selected) == 0 {
		return
	}
	for row := 1; row < inst.GetTable().GetRowCount(); row++ {
		if inst.GetPrivateData(row, logGroupNameCol) == selected {
			inst.Select(row, selectedCol)
			return
		}
	}
}

// SetLogGroups sets the log groups there are to mark
func (inst *SelectedGroupsTable) SetLogGroups(logGroups []types.LogGroup) {
	inst.logGroups = make([]string, 0, len(logGroups))
	for _, logGroup := range logGroups {
		inst.logGroups = append(inst.logGroups, aws.ToString(logGroup.LogGroupName))
	}
	inst.populateSelectedGroupsTable()
}

// RefreshLogGroups loads the log groups there are to mark. The marks are kept.
func (inst *SelectedGroupsTable) RefreshLogGroups() {
	var dataLoader = core.NewUiDataLoader(inst.serviceCtx.AppContext, 10)
	var logGroups []types.LogGroup

	dataLoader.AsyncLoadData(func(ctx context.Context) {
		var err error
		logGroups, err = inst.serviceCtx.Api.ListLogGroups(ctx, true)
		if err != nil {
			inst.ErrorMessageCallback("%s", err.Error())
		}
	})

	dataLoader.AsyncUpdateView(inst.Box, func() {
		inst.SetLogGroups(logGroups)
	})
}

// GetSelectedLogGroup is the log group the cursor is on, or empty without one
func (inst *SelectedGroupsTable) GetSelectedLogGroup() string {
	var row, _ = inst.GetTable().GetSelection()
	if row < 1 || row >= inst.GetTable().GetRowCount() {
		return ""
	}
	return inst.GetPrivateData(row, logGroupNameCol)
}
