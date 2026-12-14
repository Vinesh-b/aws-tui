package awsapi

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/athena/types"
)

func athenaResponse(body string) *http.Response {
	return response(200, "application/x-amz-json-1.1", body)
}

func TestAthenaListDataCatalogsGathersEveryPageSortedByName(t *testing.T) {
	var fake = useFakeAws(t, func(call int, req *http.Request, body string) *http.Response {
		if target := req.Header.Get("X-Amz-Target"); !strings.HasSuffix(target, ".ListDataCatalogs") {
			t.Errorf("target = %s, want ListDataCatalogs", target)
		}
		if call == 1 {
			return athenaResponse(`{"DataCatalogsSummary":[{"CatalogName":"redshift"}],"NextToken":"t1"}`)
		}
		return athenaResponse(`{"DataCatalogsSummary":[{"CatalogName":"AwsDataCatalog","Type":"GLUE"}]}`)
	})

	var catalogs, err = NewAthenaApi(fake.clients, testLogger()).ListDataCatalogs(context.Background())

	if err != nil {
		t.Fatal(err)
	}
	if len(catalogs) != 2 || aws.ToString(catalogs[0].CatalogName) != "AwsDataCatalog" ||
		aws.ToString(catalogs[1].CatalogName) != "redshift" {
		t.Errorf("catalogs = %v, want [AwsDataCatalog redshift]", catalogs)
	}
	if body := fake.requestBody(1); !strings.Contains(body, `"NextToken":"t1"`) {
		t.Errorf("second request = %s, want the token of the first page", body)
	}
}

func TestAthenaListDatabasesAsksForThoseOfTheDataSourceSortedByName(t *testing.T) {
	var fake = useFakeAws(t, func(int, *http.Request, string) *http.Response {
		return athenaResponse(`{"DatabaseList":[{"Name":"sales"},{"Name":"default"}]}`)
	})

	var databases, err = NewAthenaApi(fake.clients, testLogger()).ListDatabases(context.Background(), "AwsDataCatalog")

	if err != nil {
		t.Fatal(err)
	}
	if len(databases) != 2 || aws.ToString(databases[0].Name) != "default" {
		t.Errorf("databases = %v, want [default sales]", databases)
	}
	if body := fake.requestBody(0); !strings.Contains(body, `"CatalogName":"AwsDataCatalog"`) {
		t.Errorf("request = %s, want the data source", body)
	}
}

func TestAthenaListTablesAsksForThoseOfTheDatabaseSortedByName(t *testing.T) {
	var fake = useFakeAws(t, func(int, *http.Request, string) *http.Response {
		return athenaResponse(`{"TableMetadataList":[{"Name":"orders"},{"Name":"customers"}]}`)
	})

	var tables, err = NewAthenaApi(fake.clients, testLogger()).ListTables(context.Background(), "AwsDataCatalog", "sales")

	if err != nil {
		t.Fatal(err)
	}
	if len(tables) != 2 || aws.ToString(tables[0].Name) != "customers" {
		t.Errorf("tables = %v, want [customers orders]", tables)
	}
	for _, want := range []string{`"CatalogName":"AwsDataCatalog"`, `"DatabaseName":"sales"`} {
		if body := fake.requestBody(0); !strings.Contains(body, want) {
			t.Errorf("request = %s, want %s in it", body, want)
		}
	}
}

func TestAthenaGetTableAsksForItByNameWithItsColumns(t *testing.T) {
	var fake = useFakeAws(t, func(int, *http.Request, string) *http.Response {
		return athenaResponse(`{"TableMetadata":{"Name":"orders","Columns":[{"Name":"id","Type":"int"}],"PartitionKeys":[{"Name":"day"}]}}`)
	})

	var table, err = NewAthenaApi(fake.clients, testLogger()).GetTable(context.Background(), "AwsDataCatalog", "sales", "orders")

	if err != nil {
		t.Fatal(err)
	}
	if len(table.Columns) != 1 || aws.ToString(table.Columns[0].Name) != "id" || len(table.PartitionKeys) != 1 {
		t.Errorf("table = %+v, want its column and partition key", table)
	}
	for _, want := range []string{`"CatalogName":"AwsDataCatalog"`, `"DatabaseName":"sales"`, `"TableName":"orders"`} {
		if body := fake.requestBody(0); !strings.Contains(body, want) {
			t.Errorf("request = %s, want %s in it", body, want)
		}
	}
}

func TestAthenaListWorkGroupsLeavesOutThoseThatAreDisabled(t *testing.T) {
	var fake = useFakeAws(t, func(int, *http.Request, string) *http.Response {
		return athenaResponse(`{"WorkGroups":[{"Name":"primary","State":"ENABLED"},{"Name":"old","State":"DISABLED"},{"Name":"analysts","State":"ENABLED"}]}`)
	})

	var workGroups, err = NewAthenaApi(fake.clients, testLogger()).ListWorkGroups(context.Background())

	if err != nil {
		t.Fatal(err)
	}
	if len(workGroups) != 2 || aws.ToString(workGroups[0].Name) != "analysts" || aws.ToString(workGroups[1].Name) != "primary" {
		t.Errorf("workgroups = %v, want [analysts primary]", workGroups)
	}
}

// Athena only writes results to a bucket in the region it runs in
func TestAthenaListOutputBucketsAsksForThoseOfTheRegionSortedByName(t *testing.T) {
	var regions = make(chan string, 2)
	var fake = useFakeAws(t, func(call int, req *http.Request, body string) *http.Response {
		regions <- req.URL.Query().Get("bucket-region")
		if call == 1 {
			return response(200, "application/xml", `<ListAllMyBucketsResult><Buckets><Bucket><Name>results</Name></Bucket></Buckets>`+
				`<ContinuationToken>t1</ContinuationToken></ListAllMyBucketsResult>`)
		}
		return response(200, "application/xml", `<ListAllMyBucketsResult><Buckets><Bucket><Name>archive</Name></Bucket></Buckets></ListAllMyBucketsResult>`)
	})

	var buckets, err = NewAthenaApi(fake.clients, testLogger()).ListOutputBuckets(context.Background())

	if err != nil {
		t.Fatal(err)
	}
	if len(buckets) != 2 || aws.ToString(buckets[0].Name) != "archive" || aws.ToString(buckets[1].Name) != "results" {
		t.Errorf("buckets = %v, want [archive results]", buckets)
	}
	for range 2 {
		if region := <-regions; region != "us-east-1" {
			t.Errorf("region asked for = %q, want that of the clients", region)
		}
	}
}

func TestAthenaStartQueryRunsItWhereItIsAskedTo(t *testing.T) {
	var fake = useFakeAws(t, func(int, *http.Request, string) *http.Response {
		return athenaResponse(`{"QueryExecutionId":"q-1"}`)
	})

	var id, err = NewAthenaApi(fake.clients, testLogger()).StartQuery(context.Background(), AthenaQuery{
		Query: "SELECT 1", Catalog: "AwsDataCatalog", Database: "sales", WorkGroup: "analysts", OutputBucket: "results",
	})

	if err != nil || id != "q-1" {
		t.Fatalf("id = %q, err = %v, want q-1", id, err)
	}
	for _, want := range []string{
		`"QueryString":"SELECT 1"`, `"Catalog":"AwsDataCatalog"`, `"Database":"sales"`, `"WorkGroup":"analysts"`,
		`"OutputLocation":"s3://results/"`,
	} {
		if body := fake.requestBody(0); !strings.Contains(body, want) {
			t.Errorf("request = %s, want %s in it", body, want)
		}
	}
}

func TestAthenaStartQueryLeavesOutWhatIsNotPicked(t *testing.T) {
	var fake = useFakeAws(t, func(int, *http.Request, string) *http.Response {
		return athenaResponse(`{"QueryExecutionId":"q-1"}`)
	})

	var _, err = NewAthenaApi(fake.clients, testLogger()).StartQuery(context.Background(), AthenaQuery{Query: "SHOW DATABASES"})

	if err != nil {
		t.Fatal(err)
	}
	for _, unwanted := range []string{"QueryExecutionContext", "WorkGroup", "ResultConfiguration"} {
		if body := fake.requestBody(0); strings.Contains(body, unwanted) {
			t.Errorf("request = %s, want no %s in it", body, unwanted)
		}
	}
}

// The SQL of a query can change data, so it is not sent whatever it is
func TestAthenaStartQueryIsRefusedWhenReadOnly(t *testing.T) {
	var fake = useReadOnlyFakeAws(t, `{"QueryExecutionId":"q-1"}`)

	var _, err = NewAthenaApi(fake.clients, testLogger()).StartQuery(context.Background(), AthenaQuery{Query: "DROP TABLE orders"})

	var readOnly *ReadOnlyError
	if !errors.As(err, &readOnly) || fake.calls() != 0 {
		t.Errorf("err = %v after %d calls, want it refused without a call", err, fake.calls())
	}
}

func resultTexts(page AthenaResultsPage) [][]string {
	var rows [][]string
	for _, row := range page.Rows {
		var texts []string
		for _, value := range row {
			if value == nil {
				texts = append(texts, "NULL")
			} else {
				texts = append(texts, *value)
			}
		}
		rows = append(rows, texts)
	}
	return rows
}

func TestAthenaGetQueryResultsLeavesOutTheHeadingsOfTheFirstPage(t *testing.T) {
	const metadata = `"ResultSetMetadata":{"ColumnInfo":[{"Name":"id","Type":"integer"},{"Name":"name","Type":"varchar"}]}`
	const headings = `{"Data":[{"VarCharValue":"id"},{"VarCharValue":"name"}]}`
	var tests = []struct {
		name  string
		token string
		rows  string
		want  [][]string
	}{
		{"first page", "", headings + `,{"Data":[{"VarCharValue":"1"},{}]}`, [][]string{{"1", "NULL"}}},
		{"first page without headings", "", `{"Data":[{"VarCharValue":"1"},{"VarCharValue":"a"}]}`, [][]string{{"1", "a"}}},
		{"later page", "t1", headings, [][]string{{"id", "name"}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var fake = useFakeAws(t, func(int, *http.Request, string) *http.Response {
				return athenaResponse(`{"NextToken":"next","ResultSet":{` + metadata + `,"Rows":[` + tt.rows + `]}}`)
			})

			var page, err = NewAthenaApi(fake.clients, testLogger()).GetQueryResults(context.Background(), "q-1", tt.token)

			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(page.Columns, []string{"id", "name"}) || page.NextToken != "next" {
				t.Errorf("page = %+v, want the columns and the next token", page)
			}
			if got := resultTexts(page); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("rows = %v, want %v", got, tt.want)
			}
			if sent := strings.Contains(fake.requestBody(0), `"NextToken":"t1"`); sent != (tt.token != "") {
				t.Errorf("request = %s, want the token only when there is one", fake.requestBody(0))
			}
		})
	}
}

func TestAthenaGetQueryExecutionGivesItsState(t *testing.T) {
	var fake = useFakeAws(t, func(int, *http.Request, string) *http.Response {
		return athenaResponse(`{"QueryExecution":{"QueryExecutionId":"q-1","Status":{"State":"FAILED","StateChangeReason":"no such table"}}}`)
	})

	var execution, err = NewAthenaApi(fake.clients, testLogger()).GetQueryExecution(context.Background(), "q-1")

	if err != nil {
		t.Fatal(err)
	}
	if execution.Status == nil || execution.Status.State != types.QueryExecutionStateFailed ||
		aws.ToString(execution.Status.StateChangeReason) != "no such table" {
		t.Errorf("execution = %+v, want it failed with its reason", execution)
	}
}
