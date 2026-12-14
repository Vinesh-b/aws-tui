package athena

import (
	"context"
	"strings"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/core"

	"github.com/aws/aws-sdk-go-v2/aws"
)

// tableColumns are the columns of the tables of the database that is picked,
// each loaded once it is first named in the query, to suggest them. It is only
// used on the UI goroutine.
type tableColumns struct {
	serviceCtx *core.ServiceContext[awsapi.AthenaApi]
	catalog    string
	database   string
	// tables are the names of the tables, by their name in lower case
	tables map[string]string
	// columns are by the name of the table, which is there without any from
	// when they are asked for
	columns map[string][]string
	// resetId tells the columns of a database picked earlier from those of the
	// one picked
	resetId int
}

func newTableColumns(serviceCtx *core.ServiceContext[awsapi.AthenaApi]) *tableColumns {
	var columns = &tableColumns{serviceCtx: serviceCtx}
	columns.Reset("", "", nil)
	return columns
}

// Reset forgets the columns, for the tables of another database
func (inst *tableColumns) Reset(catalog string, database string, tables []string) {
	inst.resetId++
	inst.catalog, inst.database = catalog, database
	inst.columns = map[string][]string{}
	inst.tables = make(map[string]string, len(tables))
	for _, table := range tables {
		inst.tables[strings.ToLower(table)] = table
	}
}

// InQuery gives the columns of the tables the query names, in the order they
// are named. Those that are not loaded are loaded in the background, to be
// given the next time.
func (inst *tableColumns) InQuery(query string) []string {
	var found []string
	var seen = map[string]bool{}
	// A name with a dash is in quotes
	var words = strings.FieldsFunc(query, func(c rune) bool { return !isSqlWordRune(c) && c != '-' })
	for _, word := range words {
		var table, ok = inst.tables[strings.ToLower(word)]
		if !ok || seen[table] {
			continue
		}
		seen[table] = true

		var columns, asked = inst.columns[table]
		if !asked {
			inst.load(table)
		}
		found = append(found, columns...)
	}
	return found
}

// load asks for the columns of the table. Failing to only leaves them out of
// what is suggested, which the api logs, and is not tried again for each key.
func (inst *tableColumns) load(table string) {
	inst.columns[table] = nil

	var resetId, catalog, database = inst.resetId, inst.catalog, inst.database
	go func() {
		var ctx, cancel = context.WithTimeout(inst.serviceCtx.Ctx, sourcesLoadTimeout)
		defer cancel()
		var metadata, err = inst.serviceCtx.Api.GetTable(ctx, catalog, database, table)
		if err != nil {
			return
		}

		var columns []string
		for _, column := range metadata.Columns {
			columns = append(columns, aws.ToString(column.Name))
		}
		for _, column := range metadata.PartitionKeys {
			columns = append(columns, aws.ToString(column.Name))
		}
		inst.serviceCtx.App.QueueUpdateDraw(func() {
			if resetId == inst.resetId {
				inst.columns[table] = columns
			}
		})
	}()
}
