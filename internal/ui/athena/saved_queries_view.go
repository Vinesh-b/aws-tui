package athena

import (
	"aws-tui/internal/settings"
	"aws-tui/internal/ui/core"
)

// SavedQueriesTable lists the queries the user has saved, and keeps them and
// the query run last in their file
type SavedQueriesTable struct {
	*core.SavedQueriesTable[settings.AthenaQuery]
	queries settings.AthenaQueries
	appCtx  *core.AppContext
}

func NewSavedQueriesTable(appCtx *core.AppContext) *SavedQueriesTable {
	var table = &SavedQueriesTable{
		SavedQueriesTable: core.NewSavedQueriesTable(
			func(query settings.AthenaQuery) string { return query.Name }, appCtx,
		),
		appCtx: appCtx,
	}

	if path := appCtx.AthenaQueriesPath; path != "" {
		var loaded, err = settings.LoadAthenaQueries(path)
		if err != nil {
			appCtx.Logger.Print(err)
		}
		table.queries = loaded
	}

	table.SetQueries(table.queries.Saved)
	table.SetChangedFunc(func(queries []settings.AthenaQuery) {
		table.queries.Saved = queries
		table.persist()
	})

	return table
}

// persist keeps the queries, which is reported if it fails
func (inst *SavedQueriesTable) persist() {
	var path = inst.appCtx.AthenaQueriesPath
	if path == "" {
		return
	}
	if err := settings.SaveAthenaQueries(path, inst.queries); err != nil {
		inst.ErrorMessageCallback("%s", err.Error())
	}
}

// Last is the query that was run last, which is empty if there is none
func (inst *SavedQueriesTable) Last() settings.AthenaQuery {
	return inst.queries.Last
}

// LastOutputBucket is the bucket the query that was run last wrote its results
// to, which is empty for the location of its workgroup
func (inst *SavedQueriesTable) LastOutputBucket() string {
	return inst.queries.OutputBucket
}

// RememberLast keeps the query as the one run last, and the bucket its results
// are written to, to be put back next time
func (inst *SavedQueriesTable) RememberLast(query settings.AthenaQuery, outputBucket string) {
	if inst.queries.Last == query && inst.queries.OutputBucket == outputBucket {
		return
	}
	inst.queries.Last = query
	inst.queries.OutputBucket = outputBucket
	inst.persist()
}
