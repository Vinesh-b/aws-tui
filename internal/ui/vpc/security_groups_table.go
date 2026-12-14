package vpc

import (
	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/core"
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"

	"github.com/gdamore/tcell/v2"
)

type VpcSecurityGroupsTable struct {
	*core.SelectableTable[types.SecurityGroup]
	data                  []types.SecurityGroup
	selectedSecurityGroup types.SecurityGroup
	selectedVpc           types.Vpc
	serviceCtx            *core.ServiceContext[awsapi.Ec2Api]
}

func NewVpcSecurityGroupsTable(
	serviceCtx *core.ServiceContext[awsapi.Ec2Api],
) *VpcSecurityGroupsTable {
	var view = &VpcSecurityGroupsTable{
		SelectableTable: core.NewSelectableTable[types.SecurityGroup](
			"VPC Security Groups",
			core.TableRow{
				"Name",
				"Group Id",
				"Group Name",
				"Description",
				"Inbound Rule Count",
				"Outbound Rule Count",
				"Owner Id",
			},
			serviceCtx.AppContext,
		).SetColumnExpansion(0, 1).SetFilterColumns(0, 1),
		data:                  nil,
		selectedSecurityGroup: types.SecurityGroup{},
		serviceCtx:            serviceCtx,
	}

	view.populateVpcSecurityGroupsTable(view.data)
	view.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey { return event })
	view.SetSelectedFunc(func(row, column int) {})
	view.SetSelectionChangedFunc(func(row, column int) {})

	return view
}

func (inst *VpcSecurityGroupsTable) populateVpcSecurityGroupsTable(data []types.SecurityGroup) {
	var tableData []core.TableRow
	var privateData []types.SecurityGroup
	for _, row := range data {
		var name = ""
		for _, t := range row.Tags {
			if aws.ToString(t.Key) == "Name" {
				name = aws.ToString(t.Value)
				break
			}
		}
		tableData = append(tableData, core.TableRow{
			name,
			aws.ToString(row.GroupId),
			aws.ToString(row.GroupName),
			aws.ToString(row.Description),
			fmt.Sprintf("%d", len(row.IpPermissions)),
			fmt.Sprintf("%d", len(row.IpPermissionsEgress)),
			aws.ToString(row.OwnerId),
		})
		privateData = append(privateData, row)
	}

	inst.SetData(tableData, privateData, 0)
	inst.GetTable().SetFixed(1, 0)
}

func (inst *VpcSecurityGroupsTable) RefreshVpcSecurityGroups(reset bool, vpc types.Vpc) {
	var dataLoader = core.NewUiDataLoader(inst.serviceCtx.AppContext, 10)
	inst.selectedVpc = vpc

	var vpcId = aws.ToString(vpc.VpcId)
	var data []types.SecurityGroup

	dataLoader.AsyncLoadData(func(ctx context.Context) {
		var err error
		data, err = inst.serviceCtx.Api.DescribeVpcSecurityGroups(ctx, reset, vpcId)
		if err != nil {
			inst.ErrorMessageCallback("%s", err.Error())
		}
	})

	dataLoader.AsyncUpdateView(inst.Box, func() {
		// Another VPC was selected while these loaded. The loader puts back the
		// title from before it loaded, so it is set again.
		if aws.ToString(inst.selectedVpc.VpcId) != vpcId {
			inst.RefreshTitle(0)
			return
		}

		if !reset {
			inst.data = append(inst.data, data...)
		} else {
			inst.data = data
		}
		inst.populateVpcSecurityGroupsTable(inst.data)
	})
}

func (inst *VpcSecurityGroupsTable) SetSelectedFunc(handler func(row int, column int)) {
	inst.SelectableTable.SetSelectedFunc(func(row, column int) {
		if row < 1 {
			return
		}
		inst.selectedSecurityGroup = inst.GetPrivateData(row, 0)
		handler(row, column)
	})
}

func (inst *VpcSecurityGroupsTable) SetSelectionChangedFunc(handler func(row int, column int)) {
	inst.SelectableTable.SetSelectionChangedFunc(func(row, column int) {
		if row < 1 {
			return
		}
		inst.selectedSecurityGroup = inst.GetPrivateData(row, 0)
		handler(row, column)
	})
}

func (inst *VpcSecurityGroupsTable) SetInputCapture(capture func(event *tcell.EventKey) *tcell.EventKey) {
	inst.SelectableTable.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Rune() {
		case core.APP_KEY_BINDINGS.Reset:
			inst.RefreshVpcSecurityGroups(true, inst.selectedVpc)
			return nil
		}
		return capture(event)
	})
}

func (inst *VpcSecurityGroupsTable) GetSelectedSecurityGroup() types.SecurityGroup {
	return inst.selectedSecurityGroup
}
