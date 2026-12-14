package awsapi

import (
	"context"
	"log"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/athena"
	"github.com/aws/aws-sdk-go-v2/service/athena/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3Types "github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// AthenaQuery is a query with where it runs. What is empty is left to the
// defaults of Athena, such as the primary workgroup.
type AthenaQuery struct {
	Query     string
	Catalog   string
	Database  string
	WorkGroup string
	// OutputBucket is the S3 bucket the results are written to, which is empty
	// for the location of the workgroup. A workgroup can enforce its own
	// location, in which case this is not used.
	OutputBucket string
}

// OutputLocation is where in S3 the results are asked to be written, which is
// empty for the location of the workgroup
func (q AthenaQuery) OutputLocation() string {
	if q.OutputBucket == "" {
		return ""
	}
	return "s3://" + q.OutputBucket + "/"
}

// AthenaResultsPage is a page of the results of a query. A value that is nil
// is NULL.
type AthenaResultsPage struct {
	Columns []string
	Rows    [][]*string
	// NextToken asks for the next page, which is empty on the last one
	NextToken string
}

type AthenaApi interface {
	// ListDataCatalogs returns the data sources, by name
	ListDataCatalogs(ctx context.Context) ([]types.DataCatalogSummary, error)
	// ListDatabases returns the databases of the data source, by name
	ListDatabases(ctx context.Context, catalog string) ([]types.Database, error)
	// ListTables returns the tables and views of the database, by name. They
	// only have their name and type, as a database can have many of them.
	ListTables(ctx context.Context, catalog string, database string) ([]types.TableMetadata, error)
	// GetTable returns the table with its columns
	GetTable(ctx context.Context, catalog string, database string, table string) (types.TableMetadata, error)
	// ListWorkGroups returns the workgroups that can run queries, by name
	ListWorkGroups(ctx context.Context) ([]types.WorkGroupSummary, error)
	// ListOutputBuckets returns the S3 buckets results can be written to, by
	// name, which are those in the region the queries run in
	ListOutputBuckets(ctx context.Context) ([]s3Types.Bucket, error)
	// StartQuery starts the query and returns its ID
	StartQuery(ctx context.Context, query AthenaQuery) (string, error)
	// StopQuery asks for the query to be stopped, which takes a moment
	StopQuery(ctx context.Context, queryId string) error
	// GetQueryExecution returns the state and statistics of the query
	GetQueryExecution(ctx context.Context, queryId string) (types.QueryExecution, error)
	// GetQueryResults returns the page of the results of the token, which is
	// empty for the first. The headings Athena gives as the first row of some
	// results are left out.
	GetQueryResults(ctx context.Context, queryId string, token string) (AthenaResultsPage, error)
}

type athenaApi struct {
	baseApi
}

func NewAthenaApi(
	clients *AwsApiClients,
	logger *log.Logger,
) AthenaApi {
	return &athenaApi{
		baseApi: baseApi{clients: clients, logger: logger},
	}
}

func (inst *athenaApi) ListDataCatalogs(ctx context.Context) ([]types.DataCatalogSummary, error) {
	var paginator = athena.NewListDataCatalogsPaginator(inst.clients.athena, &athena.ListDataCatalogsInput{})
	var catalogs, err = collectPaginator(paginator.HasMorePages, func() ([]types.DataCatalogSummary, error) {
		var output, err = paginator.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		return output.DataCatalogsSummary, nil
	})
	sortByKey(catalogs, func(catalog types.DataCatalogSummary) *string { return catalog.CatalogName })
	return catalogs, inst.logErr(err)
}

func (inst *athenaApi) ListDatabases(ctx context.Context, catalog string) ([]types.Database, error) {
	if err := requireArg("data source", catalog); err != nil {
		return []types.Database{}, err
	}

	var paginator = athena.NewListDatabasesPaginator(inst.clients.athena, &athena.ListDatabasesInput{
		CatalogName: aws.String(catalog),
	})
	var databases, err = collectPaginator(paginator.HasMorePages, func() ([]types.Database, error) {
		var output, err = paginator.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		return output.DatabaseList, nil
	})
	sortByKey(databases, func(database types.Database) *string { return database.Name })
	return databases, inst.logErr(err)
}

func (inst *athenaApi) ListTables(
	ctx context.Context, catalog string, database string,
) ([]types.TableMetadata, error) {
	if err := requireArg("data source", catalog); err != nil {
		return []types.TableMetadata{}, err
	}
	if err := requireArg("database", database); err != nil {
		return []types.TableMetadata{}, err
	}

	var paginator = athena.NewListTableMetadataPaginator(inst.clients.athena, &athena.ListTableMetadataInput{
		CatalogName:     aws.String(catalog),
		DatabaseName:    aws.String(database),
		AttributesToGet: []types.TableAttributes{types.TableAttributesName, types.TableAttributesTableType},
	})
	var tables, err = collectPaginator(paginator.HasMorePages, func() ([]types.TableMetadata, error) {
		var output, err = paginator.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		return output.TableMetadataList, nil
	})
	sortByKey(tables, func(table types.TableMetadata) *string { return table.Name })
	return tables, inst.logErr(err)
}

func (inst *athenaApi) GetTable(
	ctx context.Context, catalog string, database string, table string,
) (types.TableMetadata, error) {
	if err := requireArg("data source", catalog); err != nil {
		return types.TableMetadata{}, err
	}
	if err := requireArg("database", database); err != nil {
		return types.TableMetadata{}, err
	}
	if err := requireArg("table", table); err != nil {
		return types.TableMetadata{}, err
	}

	var output, err = inst.clients.athena.GetTableMetadata(ctx, &athena.GetTableMetadataInput{
		CatalogName:  aws.String(catalog),
		DatabaseName: aws.String(database),
		TableName:    aws.String(table),
	})
	if err != nil {
		return types.TableMetadata{}, inst.logErr(err)
	}
	if output.TableMetadata == nil {
		return types.TableMetadata{}, nil
	}
	return *output.TableMetadata, nil
}

func (inst *athenaApi) ListWorkGroups(ctx context.Context) ([]types.WorkGroupSummary, error) {
	var paginator = athena.NewListWorkGroupsPaginator(inst.clients.athena, &athena.ListWorkGroupsInput{})
	var workGroups, err = collectPaginator(paginator.HasMorePages, func() ([]types.WorkGroupSummary, error) {
		var output, err = paginator.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		var enabled []types.WorkGroupSummary
		for _, workGroup := range output.WorkGroups {
			if workGroup.State != types.WorkGroupStateDisabled {
				enabled = append(enabled, workGroup)
			}
		}
		return enabled, nil
	})
	sortByKey(workGroups, func(workGroup types.WorkGroupSummary) *string { return workGroup.Name })
	return workGroups, inst.logErr(err)
}

func (inst *athenaApi) ListOutputBuckets(ctx context.Context) ([]s3Types.Bucket, error) {
	var paginator = s3.NewListBucketsPaginator(inst.clients.s3, &s3.ListBucketsInput{
		BucketRegion: optionalString(inst.clients.Config.Region),
	})
	var buckets, err = collectPaginator(paginator.HasMorePages, func() ([]s3Types.Bucket, error) {
		var output, err = paginator.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		return output.Buckets, nil
	})
	sortByKey(buckets, func(bucket s3Types.Bucket) *string { return bucket.Name })
	return buckets, inst.logErr(err)
}

func (inst *athenaApi) StartQuery(ctx context.Context, query AthenaQuery) (string, error) {
	if err := requireArg("query", query.Query); err != nil {
		return "", err
	}

	var input = &athena.StartQueryExecutionInput{
		QueryString: aws.String(query.Query),
		WorkGroup:   optionalString(query.WorkGroup),
	}
	if query.Catalog != "" || query.Database != "" {
		input.QueryExecutionContext = &types.QueryExecutionContext{
			Catalog:  optionalString(query.Catalog),
			Database: optionalString(query.Database),
		}
	}

	if location := query.OutputLocation(); location != "" {
		input.ResultConfiguration = &types.ResultConfiguration{OutputLocation: aws.String(location)}
	}

	var output, err = inst.clients.athena.StartQueryExecution(ctx, input)
	if err != nil {
		return "", inst.logErr(err)
	}
	return aws.ToString(output.QueryExecutionId), nil
}

func (inst *athenaApi) StopQuery(ctx context.Context, queryId string) error {
	if err := requireArg("query ID", queryId); err != nil {
		return err
	}

	var _, err = inst.clients.athena.StopQueryExecution(ctx, &athena.StopQueryExecutionInput{
		QueryExecutionId: aws.String(queryId),
	})
	return inst.logErr(err)
}

func (inst *athenaApi) GetQueryExecution(ctx context.Context, queryId string) (types.QueryExecution, error) {
	if err := requireArg("query ID", queryId); err != nil {
		return types.QueryExecution{}, err
	}

	var output, err = inst.clients.athena.GetQueryExecution(ctx, &athena.GetQueryExecutionInput{
		QueryExecutionId: aws.String(queryId),
	})
	if err != nil {
		return types.QueryExecution{}, inst.logErr(err)
	}
	if output.QueryExecution == nil {
		return types.QueryExecution{}, nil
	}
	return *output.QueryExecution, nil
}

func (inst *athenaApi) GetQueryResults(
	ctx context.Context, queryId string, token string,
) (AthenaResultsPage, error) {
	if err := requireArg("query ID", queryId); err != nil {
		return AthenaResultsPage{}, err
	}

	var output, err = inst.clients.athena.GetQueryResults(ctx, &athena.GetQueryResultsInput{
		QueryExecutionId: aws.String(queryId),
		NextToken:        optionalString(token),
	})
	if err != nil {
		return AthenaResultsPage{}, inst.logErr(err)
	}

	var page = AthenaResultsPage{NextToken: aws.ToString(output.NextToken)}
	if output.ResultSet == nil {
		return page, nil
	}
	if metadata := output.ResultSet.ResultSetMetadata; metadata != nil {
		for _, column := range metadata.ColumnInfo {
			page.Columns = append(page.Columns, aws.ToString(column.Name))
		}
	}
	for idx, row := range output.ResultSet.Rows {
		var values = make([]*string, 0, len(row.Data))
		for _, datum := range row.Data {
			values = append(values, datum.VarCharValue)
		}
		if token == "" && idx == 0 && isHeadingRow(page.Columns, values) {
			continue
		}
		page.Rows = append(page.Rows, values)
	}
	return page, nil
}

// isHeadingRow is whether the row only repeats the names of the columns, which
// the first row of the results of a SELECT does, but not that of SHOW TABLES
func isHeadingRow(columns []string, values []*string) bool {
	if len(columns) == 0 || len(values) != len(columns) {
		return false
	}
	for idx, column := range columns {
		if values[idx] == nil || *values[idx] != column {
			return false
		}
	}
	return true
}
