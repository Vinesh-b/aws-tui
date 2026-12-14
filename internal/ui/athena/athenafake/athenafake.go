// Package athenafake is an in-memory awsapi.AthenaApi for tests.
//
// All state is private and guarded by one mutex. Configure it with options when
// constructing, or with the Set methods afterwards. UI code calls the fake from
// background goroutines, so fields must never be touched directly.
package athenafake

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"aws-tui/internal/awsapi"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/athena/types"
	s3Types "github.com/aws/aws-sdk-go-v2/service/s3/types"
)

type databaseRef struct{ catalog, database string }

type tableRef struct{ catalog, database, table string }

type Api struct {
	awsapi.AthenaApi

	mtx        sync.Mutex
	catalogs   []string
	workGroups []string
	buckets    []string
	// databases are by data source, and tables by database
	databases map[string][]string
	tables    map[databaseRef][]string
	columns   map[tableRef][]string
	metadata  map[tableRef]types.TableMetadata
	// databasesGates hold ListDatabases back, by data source
	databasesGates map[string]<-chan struct{}
	// executions are given one for each time the state is asked for, and the
	// last of them after that
	executions []types.QueryExecution
	// pages are the results by the token they are asked for with
	pages map[string]awsapi.AthenaResultsPage

	sourcesErr error
	bucketsErr error
	tableErr   error
	startErr   error
	stopErr    error
	resultsErr error

	catalogLoads int
	queries      []awsapi.AthenaQuery
	stopped      []string
	polls        int
	tokens       []string
	tablesAsked  []string
}

type Option func(*Api)

func WithCatalogs(names ...string) Option {
	return func(f *Api) { f.catalogs = slices.Clone(names) }
}

func WithWorkGroups(names ...string) Option {
	return func(f *Api) { f.workGroups = slices.Clone(names) }
}

// WithOutputBuckets gives the buckets results can be written to
func WithOutputBuckets(names ...string) Option {
	return func(f *Api) { f.buckets = slices.Clone(names) }
}

// WithDatabases gives the databases of the data source
func WithDatabases(catalog string, names ...string) Option {
	return func(f *Api) { f.databases[catalog] = slices.Clone(names) }
}

// WithDatabasesGate holds the databases of the data source back until the
// channel is closed
func WithDatabasesGate(catalog string, gate <-chan struct{}) Option {
	return func(f *Api) { f.databasesGates[catalog] = gate }
}

// WithTables gives the tables of the database
func WithTables(catalog string, database string, names ...string) Option {
	return func(f *Api) { f.tables[databaseRef{catalog, database}] = slices.Clone(names) }
}

// WithColumns gives the columns of the table, the last of which it is
// partitioned by
func WithColumns(catalog string, database string, table string, names ...string) Option {
	return func(f *Api) { f.columns[tableRef{catalog, database, table}] = slices.Clone(names) }
}

// WithTable gives the table with the types of its columns, in place of
// WithColumns
func WithTable(catalog string, database string, table types.TableMetadata) Option {
	return func(f *Api) {
		f.metadata[tableRef{catalog, database, aws.ToString(table.Name)}] = cloneTable(table)
	}
}

func cloneTable(table types.TableMetadata) types.TableMetadata {
	table.Columns = slices.Clone(table.Columns)
	table.PartitionKeys = slices.Clone(table.PartitionKeys)
	return table
}

// SetTableErr makes only GetTable fail, or not with nil
func (f *Api) SetTableErr(err error) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.tableErr = err
}

// WithExecutions sets what GetQueryExecution gives: the first the first time it
// is asked, and so on, then the last of them every time after that. With none
// the query has succeeded. A query that was stopped is cancelled.
func WithExecutions(executions ...types.QueryExecution) Option {
	return func(f *Api) { f.executions = slices.Clone(executions) }
}

// WithResults gives the page of the results for the token, which is empty for
// the first page
func WithResults(token string, page awsapi.AthenaResultsPage) Option {
	return func(f *Api) { f.pages[token] = clonePage(page) }
}

// WithSourcesErr makes everything that lists fail
func WithSourcesErr(err error) Option { return func(f *Api) { f.sourcesErr = err } }

// WithOutputBucketsErr makes only listing the buckets fail
func WithOutputBucketsErr(err error) Option { return func(f *Api) { f.bucketsErr = err } }

func WithStartErr(err error) Option   { return func(f *Api) { f.startErr = err } }
func WithStopErr(err error) Option    { return func(f *Api) { f.stopErr = err } }
func WithResultsErr(err error) Option { return func(f *Api) { f.resultsErr = err } }

func New(options ...Option) *Api {
	var f = &Api{
		databases:      map[string][]string{},
		tables:         map[databaseRef][]string{},
		columns:        map[tableRef][]string{},
		metadata:       map[tableRef]types.TableMetadata{},
		databasesGates: map[string]<-chan struct{}{},
		pages:          map[string]awsapi.AthenaResultsPage{},
	}
	for _, option := range options {
		option(f)
	}
	return f
}

func clonePage(page awsapi.AthenaResultsPage) awsapi.AthenaResultsPage {
	page.Columns = slices.Clone(page.Columns)
	page.Rows = slices.Clone(page.Rows)
	for i := range page.Rows {
		page.Rows[i] = slices.Clone(page.Rows[i])
	}
	return page
}

// SetDatabases changes the databases of the data source
func (f *Api) SetDatabases(catalog string, names ...string) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.databases[catalog] = slices.Clone(names)
}

// SetExecutions changes what GetQueryExecution gives, starting from the first
func (f *Api) SetExecutions(executions ...types.QueryExecution) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.executions = slices.Clone(executions)
	f.polls = 0
}

// CatalogLoads is how many times the data sources were asked for
func (f *Api) CatalogLoads() int {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return f.catalogLoads
}

// TablesAsked gives the names GetTable was called with, oldest first
func (f *Api) TablesAsked() []string {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return slices.Clone(f.tablesAsked)
}

// Queries gives each query started, oldest first
func (f *Api) Queries() []awsapi.AthenaQuery {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return slices.Clone(f.queries)
}

// StoppedQueries gives the ids StopQuery was called with, oldest first
func (f *Api) StoppedQueries() []string {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return slices.Clone(f.stopped)
}

// ResultTokens gives the tokens results were asked for with, oldest first
func (f *Api) ResultTokens() []string {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	return slices.Clone(f.tokens)
}

func (f *Api) ListDataCatalogs(ctx context.Context) ([]types.DataCatalogSummary, error) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.catalogLoads++
	var catalogs []types.DataCatalogSummary
	for _, name := range f.catalogs {
		catalogs = append(catalogs, types.DataCatalogSummary{CatalogName: aws.String(name)})
	}
	return catalogs, f.sourcesErr
}

func (f *Api) ListWorkGroups(ctx context.Context) ([]types.WorkGroupSummary, error) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	var workGroups []types.WorkGroupSummary
	for _, name := range f.workGroups {
		workGroups = append(workGroups, types.WorkGroupSummary{Name: aws.String(name)})
	}
	return workGroups, f.sourcesErr
}

func (f *Api) ListOutputBuckets(ctx context.Context) ([]s3Types.Bucket, error) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	if f.bucketsErr != nil {
		return nil, f.bucketsErr
	}
	var buckets []s3Types.Bucket
	for _, name := range f.buckets {
		buckets = append(buckets, s3Types.Bucket{Name: aws.String(name)})
	}
	return buckets, f.sourcesErr
}

func (f *Api) ListDatabases(ctx context.Context, catalog string) ([]types.Database, error) {
	f.mtx.Lock()
	var gate = f.databasesGates[catalog]
	f.mtx.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	f.mtx.Lock()
	defer f.mtx.Unlock()
	var databases []types.Database
	for _, name := range f.databases[catalog] {
		databases = append(databases, types.Database{Name: aws.String(name)})
	}
	return databases, f.sourcesErr
}

func (f *Api) ListTables(ctx context.Context, catalog string, database string) ([]types.TableMetadata, error) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	var tables []types.TableMetadata
	for _, name := range f.tables[databaseRef{catalog, database}] {
		tables = append(tables, types.TableMetadata{Name: aws.String(name)})
	}
	return tables, f.sourcesErr
}

func (f *Api) GetTable(
	ctx context.Context, catalog string, database string, table string,
) (types.TableMetadata, error) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.tablesAsked = append(f.tablesAsked, table)
	if f.tableErr != nil {
		return types.TableMetadata{}, f.tableErr
	}
	if metadata, ok := f.metadata[tableRef{catalog, database, table}]; ok {
		return cloneTable(metadata), f.sourcesErr
	}
	var metadata = types.TableMetadata{Name: aws.String(table)}
	var names = f.columns[tableRef{catalog, database, table}]
	for idx, name := range names {
		var column = types.Column{Name: aws.String(name)}
		if idx == len(names)-1 {
			metadata.PartitionKeys = append(metadata.PartitionKeys, column)
		} else {
			metadata.Columns = append(metadata.Columns, column)
		}
	}
	return metadata, f.sourcesErr
}

// StartQuery starts the query, which is given the id query-1 for the first
// query, query-2 for the next and so on
func (f *Api) StartQuery(ctx context.Context, query awsapi.AthenaQuery) (string, error) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.queries = append(f.queries, query)
	return fmt.Sprintf("query-%d", len(f.queries)), f.startErr
}

func (f *Api) StopQuery(ctx context.Context, queryId string) error {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	if f.stopErr != nil {
		return f.stopErr
	}
	f.stopped = append(f.stopped, queryId)
	return nil
}

func (f *Api) GetQueryExecution(ctx context.Context, queryId string) (types.QueryExecution, error) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	var state = types.QueryExecutionStateSucceeded
	if slices.Contains(f.stopped, queryId) {
		state = types.QueryExecutionStateCancelled
	} else if len(f.executions) > 0 {
		var execution = f.executions[min(f.polls, len(f.executions)-1)]
		f.polls++
		return execution, nil
	}
	return types.QueryExecution{Status: &types.QueryExecutionStatus{State: state}}, nil
}

func (f *Api) GetQueryResults(
	ctx context.Context, queryId string, token string,
) (awsapi.AthenaResultsPage, error) {
	f.mtx.Lock()
	defer f.mtx.Unlock()
	f.tokens = append(f.tokens, token)
	return clonePage(f.pages[token]), f.resultsErr
}
