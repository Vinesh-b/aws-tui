package athena

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"aws-tui/internal/ui/athena/athenafake"
	"aws-tui/internal/ui/uitest"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/athena/types"
)

const overriddenStatus = "output bucket set by the workgroup"

// succeededIn is a query that wrote its results to the location
func succeededIn(location string) types.QueryExecution {
	var succeeded = execution(types.QueryExecutionStateSucceeded)
	succeeded.ResultConfiguration = &types.ResultConfiguration{OutputLocation: aws.String(location)}
	return succeeded
}

func TestOutputBucket__ResultsAreWrittenToTheOnePicked(t *testing.T) {
	var tests = []struct {
		name string
		// picked is left as it is when it is empty
		picked     string
		location   string
		want       string
		overridden bool
	}{
		{"none", "", "s3://workgroup/q.csv", "", false},
		{"bucket", "results", "s3://results/q.csv", "results", false},
		{"bucket the workgroup overrides", "results", "s3://results-of-the-workgroup/q.csv", "results", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var api = athenafake.New(sourceOptions(athenafake.WithExecutions(succeededIn(tt.location)))...)
			var view, _ = showQueryPage(t, api)
			awaitTables(t, view, "events")
			if tt.picked != "" {
				pick(t, view, view.QueryView.OutputView, tt.picked)
			}

			runQuery(t, view, "SELECT 1")

			awaitStatus(t, view, "Succeeded")
			if got := api.Queries(); len(got) != 1 || got[0].OutputBucket != tt.want {
				t.Errorf("queries = %+v, want one with the output bucket %q", got, tt.want)
			}
			uitest.OnUI(t, view.serviceCtx.App, func() {
				if got := strings.Contains(view.ResultsTable.GetTitle(), overriddenStatus); got != tt.overridden {
					t.Errorf("title = %q, says it is overridden = %v, want %v", view.ResultsTable.GetTitle(), got, tt.overridden)
				}
			})
		})
	}
}

func TestOutputBucket__TheOneUsedLastComesBackNextTime(t *testing.T) {
	var path = filepath.Join(t.TempDir(), "athena-queries.json")
	var view = showQueryPageWithFile(t, path)
	awaitTables(t, view, "events")
	pick(t, view, view.QueryView.OutputView, "results")
	runQuery(t, view, "SELECT 1")

	var next = showQueryPageWithFile(t, path)
	awaitTables(t, next, "events")

	uitest.OnUI(t, next.serviceCtx.App, func() {
		if got := next.QueryView.OutputView.Picked(); got != "results" {
			t.Errorf("output bucket = %q, want the one used last", got)
		}
	})
}

// Listing buckets is often not allowed to those who can run queries
func TestOutputBucket__QueriesRunWithoutOneWhenTheBucketsCannotBeListed(t *testing.T) {
	var api = athenafake.New(sourceOptions(athenafake.WithOutputBucketsErr(errors.New("access denied")))...)
	var view, screen = showQueryPage(t, api)
	uitest.AwaitScreenText(t, view.serviceCtx.App, screen, "Can't list the buckets for the output: access denied")
	awaitTables(t, view, "events")

	runQuery(t, view, "SELECT 1")

	awaitStatus(t, view, "Succeeded")
	if got := api.Queries(); len(got) != 1 || got[0].OutputBucket != "" {
		t.Errorf("queries = %+v, want one without an output bucket", got)
	}
}
