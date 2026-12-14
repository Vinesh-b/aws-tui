package athena

import (
	"fmt"
	"slices"
	"strings"

	"aws-tui/internal/settings"
	"aws-tui/internal/ui/core"

	"github.com/gdamore/tcell/v2"
)

// SavedQueriesTable lists the queries the user has saved, and keeps them and
// the query run last in their file
type SavedQueriesTable struct {
	*core.SelectableTable[settings.AthenaQuery]
	queries settings.AthenaQueries
	// confirm asks before doing what can't be undone
	confirm func(title string, message string, confirmLabel string, action func())
	appCtx  *core.AppContext
}

func NewSavedQueriesTable(appCtx *core.AppContext) *SavedQueriesTable {
	var table = &SavedQueriesTable{
		SelectableTable: core.NewSelectableTable[settings.AthenaQuery](
			"Saved Queries", core.TableRow{"Name"}, appCtx,
		).SetColumnExpansion(0, 1).SetFilterColumns(0),
		confirm: func(title string, message string, confirmLabel string, action func()) { action() },
		appCtx:  appCtx,
	}

	if path := appCtx.AthenaQueriesPath; path != "" {
		var loaded, err = settings.LoadAthenaQueries(path)
		if err != nil {
			appCtx.Logger.Print(err)
		}
		table.queries = loaded
	}

	table.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Rune() == core.APP_KEY_BINDINGS.RemoveItem {
			table.deleteSelected()
			return nil
		}
		return event
	})
	table.HelpView.View.
		AddItem("Enter", "Open the query", nil).
		AddItem(core.FormatSequenceOr(
			core.APP_KEY_BINDINGS.RemoveItemSequence, core.FormatRune(core.APP_KEY_BINDINGS.RemoveItem),
		), "Delete the query", nil)
	table.showQueries()

	return table
}

// SetConfirmFunc sets what asks before a query is deleted or replaced
func (inst *SavedQueriesTable) SetConfirmFunc(
	confirm func(title string, message string, confirmLabel string, action func()),
) {
	inst.confirm = confirm
}

func (inst *SavedQueriesTable) showQueries() {
	var rows []core.TableRow
	for _, query := range inst.queries.Saved {
		rows = append(rows, core.TableRow{query.Name})
	}
	inst.SetData(rows, inst.queries.Saved, 0)
	inst.Select(1, 0)
}

// SetQuerySelectedFunc sets what is called with the query that is opened
func (inst *SavedQueriesTable) SetQuerySelectedFunc(handler func(query settings.AthenaQuery)) {
	inst.SetSelectedFunc(func(row, column int) {
		if row < 1 {
			return
		}
		handler(inst.GetPrivateData(row, 0))
	})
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

// Save keeps the query. If there is one that has its name, it is replaced once
// that is confirmed.
func (inst *SavedQueriesTable) Save(query settings.AthenaQuery) {
	var idx = slices.IndexFunc(inst.queries.Saved, func(q settings.AthenaQuery) bool { return q.Name == query.Name })
	if idx < 0 || inst.queries.Saved[idx] == query {
		inst.store(query)
		return
	}
	inst.confirm(
		"Replace Query", fmt.Sprintf("Replace the saved query %q?", query.Name), "Replace",
		func() { inst.store(query) },
	)
}

// store keeps the query, in place of the one that has its name
func (inst *SavedQueriesTable) store(query settings.AthenaQuery) {
	var idx = slices.IndexFunc(inst.queries.Saved, func(q settings.AthenaQuery) bool { return q.Name == query.Name })
	if idx >= 0 {
		inst.queries.Saved[idx] = query
	} else {
		inst.queries.Saved = append(inst.queries.Saved, query)
	}
	slices.SortFunc(inst.queries.Saved, func(a, b settings.AthenaQuery) int { return strings.Compare(a.Name, b.Name) })

	inst.persist()
	inst.showQueries()
}

// deleteSelected forgets the query of the selected row once that is confirmed.
// It is found by its name, as the rows can be sorted and filtered.
func (inst *SavedQueriesTable) deleteSelected() {
	var row, _ = inst.GetTable().GetSelection()
	if row < 1 {
		return
	}
	var name = inst.GetPrivateData(row, 0).Name
	inst.confirm("Delete Query", fmt.Sprintf("Delete the saved query %q?", name), "Delete", func() {
		inst.queries.Saved = slices.DeleteFunc(inst.queries.Saved, func(q settings.AthenaQuery) bool { return q.Name == name })
		inst.persist()
		inst.showQueries()
	})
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
