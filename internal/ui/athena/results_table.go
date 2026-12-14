package athena

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/core"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/athena/types"
	"github.com/rivo/tview"
)

// defaultPollInterval is the time between asking for the state of a query that
// is still running
const defaultPollInterval = time.Second

// recordCol is the column whose cells hold the whole row
const recordCol = 0

// queryRun is a query started from the table. Its fields are only used on the
// UI goroutine, but for those that are set when it is made.
type queryRun struct {
	started time.Time
	// stop asks for the query to be stopped, by what is watching it
	stop chan struct{}
	done bool
	// id and nextToken ask for the next page of the results
	id        string
	nextToken string
}

// nullText is what a value that is not set is shown as
const nullText = "NULL"

// resultRecord is a row of the results. It is written as JSON with its columns
// in the order of the query, which a map would not keep.
type resultRecord struct {
	keys   []string
	values []*string
}

// placeholder tells a value that is not set from one that is empty text
func (inst resultRecord) placeholder(column int) string {
	if column < len(inst.values) && inst.values[column] == nil {
		return nullText
	}
	return ""
}

func (inst resultRecord) MarshalJSON() ([]byte, error) {
	var text bytes.Buffer
	text.WriteByte('{')
	for idx, key := range inst.keys {
		if idx > 0 {
			text.WriteByte(',')
		}
		var name, err = json.Marshal(key)
		if err != nil {
			return nil, err
		}
		var value []byte
		if value, err = json.Marshal(inst.values[idx]); err != nil {
			return nil, err
		}
		text.Write(name)
		text.WriteByte(':')
		text.Write(value)
	}
	text.WriteByte('}')
	return text.Bytes(), nil
}

// QueryResultsTable runs a query and shows its results, whose columns are
// those of the query
type QueryResultsTable struct {
	*core.SelectableTable[resultRecord]
	table        *tview.Table
	columns      []string
	run          *queryRun
	status       string
	pollInterval time.Duration
	serviceCtx   *core.ServiceContext[awsapi.AthenaApi]
}

func NewQueryResultsTable(serviceCtx *core.ServiceContext[awsapi.AthenaApi]) *QueryResultsTable {
	var selectableTable = core.NewSelectableTable[resultRecord]("Query Results", nil, serviceCtx.AppContext)

	var view = &QueryResultsTable{
		SelectableTable: selectableTable,
		table:           selectableTable.GetTable(),
		pollInterval:    defaultPollInterval,
		serviceCtx:      serviceCtx,
	}

	view.HighlightSearch = true
	view.SetPlaceholderFunc(resultRecord.placeholder)
	view.SetLoadMoreFunc(view.loadMore)
	view.table.SetFixed(1, 0)
	view.showResults(nil, nil)

	return view
}

// SetSelectionChangedFunc leaves out the headings, which have no record
func (inst *QueryResultsTable) SetSelectionChangedFunc(
	handler func(row int, column int),
) *QueryResultsTable {
	inst.SelectableTable.SetSelectionChangedFunc(func(row, column int) {
		if row < 1 || row >= inst.table.GetRowCount() {
			return
		}
		handler(row, column)
	})
	return inst
}

// Columns are the names of the columns of the results
func (inst *QueryResultsTable) Columns() []string {
	return slices.Clone(inst.columns)
}

// recordKeys are the names of the columns, numbered where a name is repeated,
// as that of the second id of a join, so that no value is lost in a record
func recordKeys(columns []string) []string {
	var keys = make([]string, 0, len(columns))
	var used = map[string]bool{}
	for _, column := range columns {
		var key = column
		for count := 2; used[key]; count++ {
			key = fmt.Sprintf("%s (%d)", column, count)
		}
		used[key] = true
		keys = append(keys, key)
	}
	return keys
}

// tableRows are the rows as they are shown, which have a cell for each column,
// and their records
func (inst *QueryResultsTable) tableRows(rows [][]*string) ([]core.TableRow, []resultRecord) {
	var keys = recordKeys(inst.columns)
	var texts = make([]core.TableRow, 0, len(rows))
	var records = make([]resultRecord, 0, len(rows))
	for _, values := range rows {
		var text = make(core.TableRow, len(keys))
		var record = resultRecord{keys: keys, values: make([]*string, len(keys))}
		copy(record.values, values)
		for colIdx, value := range record.values {
			text[colIdx] = aws.ToString(value)
		}
		texts = append(texts, text)
		records = append(records, record)
	}
	return texts, records
}

// showResults shows the columns and the first rows of a query in place of
// those of the one before
func (inst *QueryResultsTable) showResults(columns []string, rows [][]*string) {
	inst.columns = columns
	inst.SetHeadings(columns)
	var texts, records = inst.tableRows(rows)
	inst.SetData(texts, records, recordCol)
	inst.refreshStatus()
}

// addResults adds the rows after those shown, or where they go in the sort. The
// cursor stays in its column.
func (inst *QueryResultsTable) addResults(rows [][]*string) {
	var _, column = inst.table.GetSelection()
	var texts, records = inst.tableRows(rows)
	if inst.table.GetRowCount() <= 1 {
		// There are none to add to, as the first page can be empty
		inst.SetData(texts, records, recordCol)
	} else {
		inst.ExtendData(texts, records)
	}
	inst.refreshStatus()

	var row, _ = inst.table.GetSelection()
	inst.table.Select(row, column)
}

func (inst *QueryResultsTable) refreshStatus() {
	inst.SetTitleExtra(inst.status)
	inst.SetHasMore(inst.run != nil && inst.run.nextToken != "")
	inst.RefreshTitle(0)
}

func (inst *QueryResultsTable) setStatus(status string) {
	inst.status = status
	inst.refreshStatus()
}

func isQueryRunning(state types.QueryExecutionState) bool {
	return state == types.QueryExecutionStateQueued || state == types.QueryExecutionStateRunning
}

// statusText says how far the query has got, e.g. "Running · 4s · 1.2MB
// scanned"
func statusText(label string, elapsed time.Duration, statistics *types.QueryExecutionStatistics) string {
	var parts = []string{label, elapsed.Round(time.Second).String()}
	if statistics != nil && statistics.DataScannedInBytes != nil {
		parts = append(parts, core.FormatCompactNumber(float64(*statistics.DataScannedInBytes))+"B scanned")
	}
	return strings.Join(parts, " · ")
}

// stateLabel is the state as it is shown, such as Succeeded for SUCCEEDED
func stateLabel(state types.QueryExecutionState) string {
	var text = string(state)
	if text == "" {
		return "Unknown"
	}
	return text[:1] + strings.ToLower(text[1:])
}

// outputOverridden is whether the results were written somewhere else than the
// query asked for, which is where a workgroup that enforces its settings has
// them written, without an error
func outputOverridden(query awsapi.AthenaQuery, execution types.QueryExecution) bool {
	if query.OutputBucket == "" || execution.ResultConfiguration == nil {
		return false
	}
	var location = aws.ToString(execution.ResultConfiguration.OutputLocation)
	return location != "" && !strings.HasPrefix(location, query.OutputLocation())
}

// ExecuteQuery runs the query in the background and shows its first results
// once it is done. It is false if another query is still running, which is not
// stopped for this one, as it could be in the middle of changing a table.
func (inst *QueryResultsTable) ExecuteQuery(query awsapi.AthenaQuery) bool {
	if inst.run != nil && !inst.run.done {
		inst.ErrorMessageCallback("A query is still running, wait for it or stop it first")
		return false
	}

	var run = &queryRun{started: time.Now(), stop: make(chan struct{}, 1)}
	inst.run = run
	inst.status = "Starting"
	inst.MoreLoaded()
	inst.showResults(nil, nil)

	go inst.runQuery(run, query)
	return true
}

// StopQuery asks for the query to be stopped if one is running. It is running
// until Athena says that it has stopped.
func (inst *QueryResultsTable) StopQuery() {
	if inst.run == nil || inst.run.done {
		return
	}
	select {
	case inst.run.stop <- struct{}{}:
	default:
		// It has been asked to already
	}
	inst.setStatus("Stopping")
}

// finish shows the status the query ended with, and lets another one run
func (inst *QueryResultsTable) finish(run *queryRun, status string, err error) {
	inst.serviceCtx.App.QueueUpdateDraw(func() {
		run.done = true
		inst.setStatus(status)
		if err != nil {
			inst.ErrorMessageCallback("%s", core.ErrorText(err))
		}
	})
}

// runQuery starts the query and watches it until it is no longer running. It
// is the only one to stop it, so a query that is asked to stop while it is
// being started is stopped as well.
func (inst *QueryResultsTable) runQuery(run *queryRun, query awsapi.AthenaQuery) {
	var ctx, api = inst.serviceCtx.Ctx, inst.serviceCtx.Api

	var queryId, err = api.StartQuery(ctx, query)
	if err != nil {
		inst.finish(run, "Failed to start", err)
		return
	}

	var execution types.QueryExecution
	var state types.QueryExecutionState
	var stopping = false
	for {
		execution, err = api.GetQueryExecution(ctx, queryId)
		if err != nil {
			inst.finish(run, "Failed to get the state", err)
			return
		}
		state = ""
		if execution.Status != nil {
			state = execution.Status.State
		}
		if !isQueryRunning(state) {
			break
		}

		var label = stateLabel(state)
		if stopping {
			label = "Stopping"
		}
		var status = statusText(label, time.Since(run.started), execution.Statistics)
		inst.serviceCtx.App.QueueUpdateDraw(func() {
			// A stop asked for since is shown until it is taken up
			if len(run.stop) == 0 {
				inst.setStatus(status)
			}
		})

		select {
		case <-ctx.Done():
			return
		case <-run.stop:
			if err = api.StopQuery(ctx, queryId); err != nil {
				inst.ErrorMessageCallback("%s", core.ErrorText(err))
			}
			stopping = err == nil
		case <-time.After(inst.pollInterval):
		}
	}

	var status = statusText(stateLabel(state), time.Since(run.started), execution.Statistics)
	switch state {
	case types.QueryExecutionStateSucceeded:
		if outputOverridden(query, execution) {
			status += " · output bucket set by the workgroup"
		}
	case types.QueryExecutionStateCancelled:
		inst.finish(run, status, nil)
		return
	default:
		var reason = ""
		if execution.Status != nil {
			reason = aws.ToString(execution.Status.StateChangeReason)
		}
		if reason == "" {
			reason = "no reason was given"
		}
		inst.finish(run, status, fmt.Errorf("Query failed: %s", reason))
		return
	}

	var page awsapi.AthenaResultsPage
	page, err = api.GetQueryResults(ctx, queryId, "")
	if err != nil {
		inst.finish(run, status+" · failed to get the results", err)
		return
	}
	inst.serviceCtx.App.QueueUpdateDraw(func() {
		run.done = true
		run.id, run.nextToken = queryId, page.NextToken
		inst.status = status
		inst.showResults(page.Columns, page.Rows)
		inst.table.Select(1, 0)
		inst.table.ScrollToBeginning()
	})
}

// loadMore adds the next page of the results, keeping the cell selected
func (inst *QueryResultsTable) loadMore() {
	var run = inst.run
	if run == nil || run.nextToken == "" {
		inst.MoreLoaded()
		return
	}

	var queryId, token = run.id, run.nextToken
	go func() {
		var page, err = inst.serviceCtx.Api.GetQueryResults(inst.serviceCtx.Ctx, queryId, token)
		inst.serviceCtx.App.QueueUpdateDraw(func() {
			// Another query has been run since
			if inst.run != run {
				return
			}
			inst.MoreLoaded()
			if err != nil {
				inst.ErrorMessageCallback("%s", core.ErrorText(err))
				return
			}

			run.nextToken = page.NextToken
			inst.addResults(page.Rows)
		})
	}()
}
