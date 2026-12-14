package vpc

import (
	"errors"
	"testing"
	"time"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/core"
	"aws-tui/internal/ui/uitest"
	"aws-tui/internal/ui/vpc/vpcfake"

	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/gdamore/tcell/v2"
)

// vpcTab is a tab that lists what the selected VPC has. The one item each VPC
// of the tests has in it is named by the ID of the VPC, in the second column.
type vpcTab struct {
	name   string
	key    rune
	method string
	table  func(view *VpcDetailsPageView) uitest.TableView
	// refresh loads the tab for the VPC
	refresh func(view *VpcDetailsPageView, vpc types.Vpc)
}

var vpcTabs = []vpcTab{
	{
		VpcTabNameSubnets, '2', "DescribeVpcSubnets",
		func(view *VpcDetailsPageView) uitest.TableView { return view.VpcSubnetsTable },
		func(view *VpcDetailsPageView, vpc types.Vpc) { view.VpcSubnetsTable.RefreshVpcSubnets(true, vpc) },
	},
	{
		VpcTabNameSecurityGroups, '3', "DescribeVpcSecurityGroups",
		func(view *VpcDetailsPageView) uitest.TableView { return view.VpcSecurityGroupsTable },
		func(view *VpcDetailsPageView, vpc types.Vpc) {
			view.VpcSecurityGroupsTable.RefreshVpcSecurityGroups(true, vpc)
		},
	},
	{
		VpcTabNameEndpoints, '4', "DescribeVpcEndpoints",
		func(view *VpcDetailsPageView) uitest.TableView { return view.VpcEndpointsTable },
		func(view *VpcDetailsPageView, vpc types.Vpc) { view.VpcEndpointsTable.RefreshVpcEndpoints(true, vpc) },
	},
}

func newSelectionFake(options ...vpcfake.Option) *vpcfake.Api {
	var vpcs []types.Vpc
	var subnets = map[string][]types.Subnet{}
	var groups = map[string][]types.SecurityGroup{}
	var endpoints = map[string][]types.VpcEndpoint{}
	for _, id := range []string{"vpc-1", "vpc-2", "vpc-3", "vpc-4"} {
		vpcs = append(vpcs, newVpc(id, nil))
		subnets[id] = []types.Subnet{newSubnet("of-"+id, nil)}
		groups[id] = []types.SecurityGroup{newSecurityGroup("of-"+id, nil)}
		endpoints[id] = []types.VpcEndpoint{newEndpoint("of-"+id, nil)}
	}
	return vpcfake.New(append([]vpcfake.Option{
		vpcfake.WithVpcs(vpcs),
		vpcfake.WithVpcSubnets(subnets),
		vpcfake.WithVpcSecurityGroups(groups),
		vpcfake.WithVpcEndpoints(endpoints),
	}, options...)...)
}

// showVpcsPage shows the page with its VPCs loaded and the list focused
func showVpcsPage(t *testing.T, api *vpcfake.Api) (*VpcDetailsPageView, tcell.SimulationScreen) {
	t.Helper()
	var serviceCtx = uitest.NewServiceContextWith[awsapi.Ec2Api](api)
	var view = NewVpcDetailsPageView(
		NewVpcListTable(serviceCtx),
		NewVpcDetailsTable(serviceCtx),
		NewVpcEndpointsTable(serviceCtx),
		NewVpcSubnetsTable(serviceCtx),
		NewVpcSecurityGroupsTable(serviceCtx),
		serviceCtx,
	)
	var screen = uitest.ShowPage(t, serviceCtx.App, view)
	uitest.OnUI(t, serviceCtx.App, func() { serviceCtx.App.SetFocus(view.VpcListTable) })
	view.VpcListTable.RefreshVpcs(true)
	uitest.Eventually(t, serviceCtx.App, func() bool {
		return view.VpcListTable.GetTable().GetRowCount() == 5
	}, "the VPCs to be listed")
	return view, screen
}

func pressVpcKey(t *testing.T, view *VpcDetailsPageView, key rune) {
	t.Helper()
	uitest.PressKeyEvent(t, view.serviceCtx.App, tcell.NewEventKey(tcell.KeyRune, key, tcell.ModNone))
}

func TestVpcPage__OpenTabFollowsTheSelectedVpc(t *testing.T) {
	for _, tab := range vpcTabs {
		t.Run(tab.name, func(t *testing.T) {
			uitest.RunInBubble(t, func(t *testing.T) {
				var view, _ = showVpcsPage(t, newSelectionFake())
				var app = view.serviceCtx.App

				// The tab is opened from the list, which keeps the focus
				pressVpcKey(t, view, tab.key)
				uitest.Eventually(t, app, func() bool {
					return tab.table(view).GetCellText(1, 1) == "of-vpc-1"
				}, "the tab to list what the first VPC has")

				pressVpcKey(t, view, core.APP_KEY_BINDINGS.MoveDownRune)
				uitest.Eventually(t, app, func() bool {
					return tab.table(view).GetCellText(1, 1) == "of-vpc-2"
				}, "the tab to list what the second VPC has")

				uitest.OnUI(t, app, func() {
					if !view.VpcListTable.HasFocus() {
						t.Error("the list lost the focus")
					}
				})
			})
		})
	}
}

func TestVpcPage__MovingThroughVpcsLoadsTheOpenTabOnlyForTheVpcItStopsOn(t *testing.T) {
	for _, tab := range vpcTabs {
		t.Run(tab.name, func(t *testing.T) {
			uitest.RunInBubble(t, func(t *testing.T) {
				var api = newSelectionFake()
				var view, _ = showVpcsPage(t, api)
				uitest.OnUI(t, view.serviceCtx.App, func() { view.TabsView.SwitchToTab(tab.name) })

				uitest.AssertMovingThroughLoadsOnlyWhereItStops(t, view.serviceCtx.App, uitest.MoveThrough[string]{
					Table: view.VpcListTable, Passed: "vpc-3", StopsOn: "vpc-4",
					Loaded: func() []string { return api.VpcsCalledWith(tab.method) },
				})

				// Only the tab that is open is loaded
				for _, other := range vpcTabs {
					if got := api.VpcsCalledWith(other.method); other.name != tab.name && len(got) != 0 {
						t.Errorf("%s loaded for %v while it was not open", other.name, got)
					}
				}
			})
		})
	}
}

func TestVpcPage__SlowerEarlierVpcIsDropped(t *testing.T) {
	for _, tab := range vpcTabs {
		t.Run(tab.name, func(t *testing.T) {
			uitest.RunInBubble(t, func(t *testing.T) {
				var view, _ = showVpcsPage(t, newSelectionFake(
					vpcfake.WithDelays(map[string]time.Duration{"vpc-1": 300 * time.Millisecond}),
				))
				var app = view.serviceCtx.App
				var showsLatest = func() bool { return tab.table(view).GetCellText(1, 1) == "of-vpc-2" }

				uitest.OnUI(t, app, func() {
					tab.refresh(view, newVpc("vpc-1", nil))
					tab.refresh(view, newVpc("vpc-2", nil))
				})

				uitest.Eventually(t, app, showsLatest, "the tab to list what the latest VPC has")
				uitest.Consistently(t, app, 500*time.Millisecond, showsLatest, "an earlier VPC replaced the latest one")
			})
		})
	}
}

func TestVpcPage__TabsReportApiErrors(t *testing.T) {
	for _, tab := range vpcTabs {
		t.Run(tab.name, func(t *testing.T) {
			uitest.RunInBubble(t, func(t *testing.T) {
				var api = newSelectionFake()
				var view, screen = showVpcsPage(t, api)
				api.SetErr(errors.New("access denied"))

				pressVpcKey(t, view, tab.key)

				uitest.AwaitScreenText(t, view.serviceCtx.App, screen, "access denied")
			})
		})
	}
}
