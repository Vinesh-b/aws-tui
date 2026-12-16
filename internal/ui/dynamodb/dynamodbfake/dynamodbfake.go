// Package dynamodbfake is an in-memory awsapi.DynamoDBApi for tests.
//
// All state is private and guarded by one mutex. Configure it with options when
// constructing, or with the Set methods afterwards. UI code calls the fake from
// background goroutines, so fields must never be touched directly.
package dynamodbfake

import (
	"context"
	"slices"
	"sync"

	"aws-tui/internal/awsapi"

	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/expression"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// ItemRef identifies an item by table and key.
type ItemRef struct {
	TableName string
	Key       map[string]any
}

type Put struct {
	TableName string
	Item      map[string]any
}

type Update struct {
	TableName string
	Key       map[string]any
	Set       map[string]any
	Remove    []string
}

type Api struct {
	awsapi.DynamoDBApi

	mtx         sync.Mutex
	tables      []string
	description *types.TableDescription
	items       []map[string]any
	tags        []types.Tag
	err         error
	queryFunc   func(ctx context.Context, call int) ([]map[string]any, error)
	putErr      error
	updateErr   error
	deleteErr   error
	queries     []awsapi.DynamoDBReadOptions
	scans       []awsapi.DynamoDBReadOptions
	// scanForces are whether each scan was to start again
	scanForces []bool
	// morePages is whether every page has others after it
	morePages bool
	// scannedCount and capacity are those of every page, when set
	scannedCount *int32
	capacity     *float64
	puts         []Put
	updates      []Update
	deleted      []ItemRef
}

type Option func(*Api)

func WithTables(tables []string) Option { return func(f *Api) { f.tables = tables } }
func WithDescription(description *types.TableDescription) Option {
	return func(f *Api) { f.description = description }
}
func WithItems(items []map[string]any) Option { return func(f *Api) { f.items = items } }
func WithTags(tags []types.Tag) Option        { return func(f *Api) { f.tags = tags } }
func WithErr(err error) Option                { return func(f *Api) { f.err = err } }
func WithPutErr(err error) Option             { return func(f *Api) { f.putErr = err } }
func WithUpdateErr(err error) Option          { return func(f *Api) { f.updateErr = err } }
func WithDeleteErr(err error) Option          { return func(f *Api) { f.deleteErr = err } }

// WithPageStats gives every page of a scan or query the count of items read
// and the capacity taken. Without it, a page read as many items as it has and
// the capacity is unknown.
func WithPageStats(scannedCount int32, capacity float64) Option {
	return func(f *Api) { f.scannedCount, f.capacity = &scannedCount, &capacity }
}

// WithMorePages says that every page has others after it, until SetMorePages
func WithMorePages() Option { return func(f *Api) { f.morePages = true } }

// WithQueryFunc gives the result of each query by its call number, starting at 0.
func WithQueryFunc(fn func(ctx context.Context, call int) ([]map[string]any, error)) Option {
	return func(f *Api) { f.queryFunc = fn }
}

func New(options ...Option) *Api {
	var f = &Api{}
	for _, option := range options {
		option(f)
	}
	return f
}

func (f *Api) SetItems(items []map[string]any) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.items = items
}

// SetMorePages says whether the pages from now on have others after them
func (f *Api) SetMorePages(morePages bool) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.morePages = morePages
}

// ScanForces returns, for every scan made so far, whether it was to start
// again instead of reading the next page.
func (f *Api) ScanForces() []bool {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return slices.Clone(f.scanForces)
}

func (f *Api) Items() []map[string]any {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return f.items
}

func (f *Api) SetDescription(description *types.TableDescription) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.description = description
}

// QueriedIndexes returns the index name of every query made so far.
func (f *Api) QueriedIndexes() []string {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return indexNames(f.queries)
}

// Queries returns the read options of every query made so far.
func (f *Api) Queries() []awsapi.DynamoDBReadOptions {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return slices.Clone(f.queries)
}

// Scans returns the read options of every scan made so far.
func (f *Api) Scans() []awsapi.DynamoDBReadOptions {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return slices.Clone(f.scans)
}

func indexNames(reads []awsapi.DynamoDBReadOptions) []string {
	var names = make([]string, 0, len(reads))
	for _, read := range reads {
		names = append(names, read.IndexName)
	}
	return names
}

// page is the page of the items, with the stats set for every page. The lock
// must be held.
func (f *Api) page(items []map[string]any) awsapi.DynamoDBPage {
	var page = awsapi.DynamoDBPage{Items: items, ScannedCount: int32(len(items)), HasMore: f.morePages}
	if f.scannedCount != nil {
		page.ScannedCount = *f.scannedCount
	}
	if f.capacity != nil {
		var capacity = *f.capacity
		page.ConsumedCapacity = &capacity
	}
	return page
}

// ScannedIndexes returns the index name of every scan made so far.
func (f *Api) ScannedIndexes() []string {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return indexNames(f.scans)
}

func (f *Api) Puts() []Put {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return slices.Clone(f.puts)
}

func (f *Api) Updates() []Update {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return slices.Clone(f.updates)
}

func (f *Api) Deleted() []ItemRef {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return slices.Clone(f.deleted)
}

func (f *Api) ListTables(ctx context.Context, force bool) ([]string, error) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return f.tables, f.err
}

func (f *Api) DescribeTable(ctx context.Context, tableName string) (*types.TableDescription, error) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return f.description, f.err
}

func (f *Api) ListTags(ctx context.Context, force bool, resourceArn string) ([]types.Tag, error) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return f.tags, f.err
}

func (f *Api) ScanTable(
	ctx context.Context, tableName string, scanExpression expression.Expression,
	options awsapi.DynamoDBReadOptions, force bool,
) (awsapi.DynamoDBPage, error) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.scans = append(f.scans, options)
	f.scanForces = append(f.scanForces, force)
	return f.page(f.items), f.err
}

func (f *Api) QueryTable(
	ctx context.Context, tableName string, queryExpression expression.Expression,
	options awsapi.DynamoDBReadOptions, force bool,
) (awsapi.DynamoDBPage, error) {
	f.mtx.Lock()
	f.queries = append(f.queries, options)
	var call = len(f.queries) - 1
	var queryFunc = f.queryFunc
	var page, err = f.page(f.items), f.err
	f.mtx.Unlock()
	if queryFunc != nil {
		var items, err = queryFunc(ctx, call)
		f.mtx.Lock()
		defer f.mtx.Unlock()
		return f.page(items), err
	}
	return page, err
}

func (f *Api) PutItem(ctx context.Context, tableName string, item map[string]any) error {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.puts = append(f.puts, Put{TableName: tableName, Item: item})
	return f.putErr
}

func (f *Api) UpdateItem(
	ctx context.Context, tableName string, key map[string]any, set map[string]any, remove []string,
) error {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.updates = append(f.updates, Update{TableName: tableName, Key: key, Set: set, Remove: remove})
	return f.updateErr
}

func (f *Api) DeleteItem(ctx context.Context, tableName string, key map[string]any) error {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.deleted = append(f.deleted, ItemRef{TableName: tableName, Key: key})
	return f.deleteErr
}
