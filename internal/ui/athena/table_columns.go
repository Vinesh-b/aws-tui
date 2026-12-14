package athena

import (
	"context"
	"strings"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/core"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/athena/types"
)

// tableSchema is the columns of a table, and those it is partitioned by, which
// are there once it is loaded without an error
type tableSchema struct {
	columns    []types.Column
	partitions []types.Column
	err        error
	loaded     bool
	// waiting are called once it is loaded
	waiting []func(schema *tableSchema)
}

// names are those of the columns, with the ones it is partitioned by last
func (inst *tableSchema) names() []string {
	var names []string
	for _, column := range inst.columns {
		names = append(names, aws.ToString(column.Name))
	}
	for _, column := range inst.partitions {
		names = append(names, aws.ToString(column.Name))
	}
	return names
}

// tableColumns are the columns of the tables of the database that is picked,
// each loaded once it is first named in the query, to suggest them, or is
// expanded in the list of tables. It is only used on the UI goroutine.
type tableColumns struct {
	serviceCtx *core.ServiceContext[awsapi.AthenaApi]
	catalog    string
	database   string
	// tables are the names of the tables, by their name in lower case
	tables map[string]string
	// schemas are by the name of the table, from when they are asked for
	schemas map[string]*tableSchema
}

func newTableColumns(serviceCtx *core.ServiceContext[awsapi.AthenaApi]) *tableColumns {
	var columns = &tableColumns{serviceCtx: serviceCtx}
	columns.Reset("", "", nil)
	return columns
}

// Reset forgets the columns, for the tables of another database
func (inst *tableColumns) Reset(catalog string, database string, tables []string) {
	inst.catalog, inst.database = catalog, database
	inst.schemas = map[string]*tableSchema{}
	inst.tables = make(map[string]string, len(tables))
	for _, table := range tables {
		inst.tables[strings.ToLower(table)] = table
	}
}

// InQuery gives the columns of the tables the query names, in the order they
// are named. Those that are not loaded are loaded in the background, to be
// given the next time. Failing to only leaves them out of what is suggested,
// which the api logs, and is not tried again for each key.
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

		var schema, asked = inst.schemas[table]
		if !asked {
			inst.load(table)
			continue
		}
		found = append(found, schema.names()...)
	}
	return found
}

// Load calls the handler with the columns of the table, straight away if they
// are loaded. They are asked for again if that failed the last time. It is not
// called if another database is picked before they come.
func (inst *tableColumns) Load(table string, handler func(schema *tableSchema)) {
	var schema, asked = inst.schemas[table]
	if !asked || schema.err != nil {
		schema = inst.load(table)
	}
	if schema.loaded {
		handler(schema)
		return
	}
	schema.waiting = append(schema.waiting, handler)
}

// load asks for the columns of the table
func (inst *tableColumns) load(table string) *tableSchema {
	var schema = &tableSchema{}
	inst.schemas[table] = schema

	var catalog, database = inst.catalog, inst.database
	go func() {
		var ctx, cancel = context.WithTimeout(inst.serviceCtx.Ctx, sourcesLoadTimeout)
		defer cancel()
		var metadata, err = inst.serviceCtx.Api.GetTable(ctx, catalog, database, table)

		inst.serviceCtx.App.QueueUpdateDraw(func() {
			// Another database has been picked since, or the tables loaded again
			if inst.schemas[table] != schema {
				return
			}
			schema.loaded, schema.err = true, err
			if err == nil {
				schema.columns, schema.partitions = metadata.Columns, metadata.PartitionKeys
			}
			for _, handler := range schema.waiting {
				handler(schema)
			}
			schema.waiting = nil
		})
	}()
	return schema
}
