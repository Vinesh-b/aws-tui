// Package vpcfake is an in-memory awsapi.Ec2Api for the VPC tests.
//
// All state is private and guarded by one mutex. Configure it with options when
// constructing, or with the Set methods afterwards. UI code calls the fake from
// background goroutines, so fields must never be touched directly.
package vpcfake

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"aws-tui/internal/awsapi"

	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

type Api struct {
	awsapi.Ec2Api

	mtx            sync.Mutex
	networkAcls    []types.NetworkAcl
	subnets        []types.Subnet
	err            error
	aclListings    int
	subnetListings int

	// What each VPC, by ID, has, and how long its calls are held back
	vpcs              []types.Vpc
	vpcSubnets        map[string][]types.Subnet
	vpcSecurityGroups map[string][]types.SecurityGroup
	vpcEndpoints      map[string][]types.VpcEndpoint
	delays            map[string]time.Duration

	calls []string
}

type Option func(*Api)

func WithNetworkAcls(acls []types.NetworkAcl) Option {
	return func(f *Api) { f.networkAcls = slices.Clone(acls) }
}

func WithSubnets(subnets []types.Subnet) Option {
	return func(f *Api) { f.subnets = slices.Clone(subnets) }
}

// WithVpcs sets the VPCs ListVpcs gives
func WithVpcs(vpcs []types.Vpc) Option {
	return func(f *Api) { f.vpcs = slices.Clone(vpcs) }
}

// WithVpcSubnets sets the subnets of each VPC, by its ID
func WithVpcSubnets(subnets map[string][]types.Subnet) Option {
	return func(f *Api) { f.vpcSubnets = maps.Clone(subnets) }
}

// WithVpcSecurityGroups sets the security groups of each VPC, by its ID
func WithVpcSecurityGroups(groups map[string][]types.SecurityGroup) Option {
	return func(f *Api) { f.vpcSecurityGroups = maps.Clone(groups) }
}

// WithVpcEndpoints sets the endpoints of each VPC, by its ID
func WithVpcEndpoints(endpoints map[string][]types.VpcEndpoint) Option {
	return func(f *Api) { f.vpcEndpoints = maps.Clone(endpoints) }
}

// WithDelays holds back every call for each VPC named by ID, by the time
// given, as a slow api would. Use it in uitest.RunInBubble, where the wait
// takes no real time.
func WithDelays(delays map[string]time.Duration) Option {
	return func(f *Api) { f.delays = maps.Clone(delays) }
}

func WithErr(err error) Option { return func(f *Api) { f.err = err } }

func New(options ...Option) *Api {
	var f = &Api{}
	for _, option := range options {
		option(f)
	}
	return f
}

func (f *Api) SetNetworkAcls(acls []types.NetworkAcl) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.networkAcls = slices.Clone(acls)
}

func (f *Api) SetSubnets(subnets []types.Subnet) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.subnets = slices.Clone(subnets)
}

func (f *Api) SetErr(err error) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.err = err
}

// NetworkAclListings is how many times the network ACLs were listed.
func (f *Api) NetworkAclListings() int {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return f.aclListings
}

func (f *Api) ListNetworkAcls(ctx context.Context, force bool) ([]types.NetworkAcl, error) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.aclListings++
	return slices.Clone(f.networkAcls), f.err
}

// SubnetListings is how many times the subnets were listed.
func (f *Api) SubnetListings() int {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return f.subnetListings
}

func (f *Api) ListSubnets(ctx context.Context, force bool) ([]types.Subnet, error) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.subnetListings++
	return slices.Clone(f.subnets), f.err
}

func (f *Api) ListVpcs(ctx context.Context, force bool) ([]types.Vpc, error) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return slices.Clone(f.vpcs), f.err
}

// Calls returns every call made so far for one VPC, formatted as
// "<method> <vpc id>"
func (f *Api) Calls() []string {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return slices.Clone(f.calls)
}

// VpcsCalledWith returns the IDs of the VPCs the method was called for, oldest
// first
func (f *Api) VpcsCalledWith(method string) []string {
	var vpcIds []string
	for _, call := range f.Calls() {
		if vpcId, ok := strings.CutPrefix(call, method+" "); ok {
			vpcIds = append(vpcIds, vpcId)
		}
	}
	return vpcIds
}

// call notes the call for the VPC, and then holds it back by the delay of the
// VPC
func (f *Api) call(method string, vpcId string) {
	f.mtx.Lock()
	f.calls = append(f.calls, method+" "+vpcId)
	var delay = f.delays[vpcId]
	f.mtx.Unlock()
	time.Sleep(delay) // sleep-ok: simulated api latency
}

func (f *Api) DescribeVpcSubnets(ctx context.Context, force bool, vpcId string) ([]types.Subnet, error) {
	f.call("DescribeVpcSubnets", vpcId)
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return slices.Clone(f.vpcSubnets[vpcId]), f.err
}

func (f *Api) DescribeVpcSecurityGroups(
	ctx context.Context, force bool, vpcId string,
) ([]types.SecurityGroup, error) {
	f.call("DescribeVpcSecurityGroups", vpcId)
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return slices.Clone(f.vpcSecurityGroups[vpcId]), f.err
}

func (f *Api) DescribeVpcEndpoints(ctx context.Context, force bool, vpcId string) ([]types.VpcEndpoint, error) {
	f.call("DescribeVpcEndpoints", vpcId)
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return slices.Clone(f.vpcEndpoints[vpcId]), f.err
}
