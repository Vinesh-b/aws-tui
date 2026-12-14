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

type VpcSubnetsTable struct {
	*core.SelectableTable[types.Subnet]
	data              []types.Subnet
	selectedVpcSubnet types.Subnet
	selectedVpc       types.Vpc
	serviceCtx        *core.ServiceContext[awsapi.Ec2Api]
}

func NewVpcSubnetsTable(
	serviceCtx *core.ServiceContext[awsapi.Ec2Api],
) *VpcSubnetsTable {

	var view = &VpcSubnetsTable{
		SelectableTable: core.NewSelectableTable[types.Subnet](
			"VPC Subnets",
			core.TableRow{
				"Name",
				"Subnet Id",
				"Status",
				"IPv4 CIDR Block",
				"Available IPv4 addresses",
				"Block Public Access",
				"AZ",
				"Owner Id",
				"Type",
			},
			serviceCtx.AppContext,
		).SetColumnExpansion(0, 1).SetFilterColumns(0, 1),
		data:              nil,
		selectedVpcSubnet: types.Subnet{},
		serviceCtx:        serviceCtx,
	}

	view.populateVpcSubnetsTable(view.data)
	view.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey { return event })
	view.SetSelectedFunc(func(row, column int) {})
	view.SetSelectionChangedFunc(func(row, column int) {})

	return view
}

func (inst *VpcSubnetsTable) populateVpcSubnetsTable(data []types.Subnet) {
	var tableData []core.TableRow
	var privateData []types.Subnet
	for _, row := range data {
		var name = ""
		for _, t := range row.Tags {
			if aws.ToString(t.Key) == "Name" {
				name = aws.ToString(t.Value)
				break
			}
		}
		var blockMode = ""
		if row.BlockPublicAccessStates != nil {
			blockMode = string(row.BlockPublicAccessStates.InternetGatewayBlockMode)
		}
		tableData = append(tableData, core.TableRow{
			name,
			aws.ToString(row.SubnetId),
			string(row.State),
			aws.ToString(row.CidrBlock),
			fmt.Sprintf("%d", aws.ToInt32(row.AvailableIpAddressCount)),
			blockMode,
			aws.ToString(row.AvailabilityZone),
			aws.ToString(row.OwnerId),
			aws.ToString(row.Type),
		})
		privateData = append(privateData, row)
	}

	inst.SetData(tableData, privateData, 0)
	inst.GetTable().SetFixed(1, 0)
}

func (inst *VpcSubnetsTable) RefreshVpcSubnets(reset bool, vpc types.Vpc) {
	var dataLoader = core.NewUiDataLoader(inst.serviceCtx.AppContext, 10)
	inst.selectedVpc = vpc

	var vpcId = aws.ToString(vpc.VpcId)
	var data []types.Subnet

	dataLoader.AsyncLoadData(func(ctx context.Context) {
		var err error
		data, err = inst.serviceCtx.Api.DescribeVpcSubnets(ctx, reset, vpcId)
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
		inst.populateVpcSubnetsTable(inst.data)
	})
}

func (inst *VpcSubnetsTable) SetSelectedFunc(handler func(row int, column int)) {
	inst.SelectableTable.SetSelectedFunc(func(row, column int) {
		if row < 1 {
			return
		}
		inst.selectedVpcSubnet = inst.GetPrivateData(row, 0)
		handler(row, column)
	})
}

func (inst *VpcSubnetsTable) SetSelectionChangedFunc(handler func(row int, column int)) {
	inst.SelectableTable.SetSelectionChangedFunc(func(row, column int) {
		if row < 1 {
			return
		}
		inst.selectedVpcSubnet = inst.GetPrivateData(row, 0)
		handler(row, column)
	})
}

func (inst *VpcSubnetsTable) SetInputCapture(capture func(event *tcell.EventKey) *tcell.EventKey) {
	inst.SelectableTable.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Rune() {
		case core.APP_KEY_BINDINGS.Reset:
			inst.RefreshVpcSubnets(true, inst.selectedVpc)
			return nil
		}
		return capture(event)
	})
}

func (inst *VpcSubnetsTable) GetSelectedVpcEndpoint() types.Subnet {
	return inst.selectedVpcSubnet
}
