package core

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/gdamore/tcell/v2"
)

// SavedQueriesTable lists the queries the user has saved, each with a name of
// its own, in the order of their names. It asks before one is replaced or
// deleted, and leaves keeping them in a file to its page.
type SavedQueriesTable[T any] struct {
	*SelectableTable[T]
	queries []T
	nameOf  func(query T) string
	// changedFunc is called with the queries once one is saved or deleted
	changedFunc func(queries []T)
	// confirm asks before doing what can't be undone
	confirm func(title string, message string, confirmLabel string, action func())
}

func NewSavedQueriesTable[T any](nameOf func(query T) string, appCtx *AppContext) *SavedQueriesTable[T] {
	var table = &SavedQueriesTable[T]{
		SelectableTable: NewSelectableTable[T](
			"Saved Queries", TableRow{"Name"}, appCtx,
		).SetColumnExpansion(0, 1).SetFilterColumns(0),
		nameOf:      nameOf,
		changedFunc: func(queries []T) {},
		confirm:     func(title string, message string, confirmLabel string, action func()) { action() },
	}

	table.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Rune() == APP_KEY_BINDINGS.RemoveItem {
			table.DeleteSelected()
			return nil
		}
		return event
	})
	table.HelpView.View.
		AddItem("Enter", "Open the query", nil).
		AddItem(FormatSequenceOr(
			APP_KEY_BINDINGS.RemoveItemSequence, FormatRune(APP_KEY_BINDINGS.RemoveItem),
		), "Delete the query", nil)
	table.SetQueries(nil)

	return table
}

// SetConfirmFunc sets what asks before a query is deleted or replaced
func (inst *SavedQueriesTable[T]) SetConfirmFunc(
	confirm func(title string, message string, confirmLabel string, action func()),
) {
	inst.confirm = confirm
}

// SetChangedFunc sets what is called with the queries once one is saved or
// deleted, to keep them
func (inst *SavedQueriesTable[T]) SetChangedFunc(handler func(queries []T)) {
	inst.changedFunc = handler
}

// SetQuerySelectedFunc sets what is called with the query that is opened
func (inst *SavedQueriesTable[T]) SetQuerySelectedFunc(handler func(query T)) {
	inst.SetSelectedFunc(func(row, column int) {
		if row < 1 {
			return
		}
		handler(inst.GetPrivateData(row, 0))
	})
}

// SetQueries shows the queries, such as those that were kept, in place of the
// ones there are
func (inst *SavedQueriesTable[T]) SetQueries(queries []T) {
	inst.queries = slices.Clone(queries)
	var rows []TableRow
	for _, query := range inst.queries {
		rows = append(rows, TableRow{inst.nameOf(query)})
	}
	inst.SetData(rows, inst.queries, 0)
	inst.Select(1, 0)
}

// change shows the queries and has them kept
func (inst *SavedQueriesTable[T]) change(queries []T) {
	inst.SetQueries(queries)
	inst.changedFunc(slices.Clone(queries))
}

// indexOf is where the query with the name is, or -1 if there is none
func (inst *SavedQueriesTable[T]) indexOf(name string) int {
	return slices.IndexFunc(inst.queries, func(query T) bool { return inst.nameOf(query) == name })
}

// Save keeps the query. If there is one that has its name, it is replaced once
// that is confirmed.
func (inst *SavedQueriesTable[T]) Save(query T) {
	var name = inst.nameOf(query)
	var idx = inst.indexOf(name)
	if idx < 0 || reflect.DeepEqual(inst.queries[idx], query) {
		inst.store(query)
		return
	}
	inst.confirm(
		"Replace Query", fmt.Sprintf("Replace the saved query %q?", name), "Replace",
		func() { inst.store(query) },
	)
}

// store keeps the query, in place of the one that has its name
func (inst *SavedQueriesTable[T]) store(query T) {
	var queries = slices.Clone(inst.queries)
	if idx := inst.indexOf(inst.nameOf(query)); idx >= 0 {
		queries[idx] = query
	} else {
		queries = append(queries, query)
	}
	slices.SortFunc(queries, func(a, b T) int { return strings.Compare(inst.nameOf(a), inst.nameOf(b)) })
	inst.change(queries)
}

// DeleteSelected forgets the query of the selected row once that is confirmed.
// It is found by its name, as the rows can be sorted and filtered.
func (inst *SavedQueriesTable[T]) DeleteSelected() {
	var row, _ = inst.GetTable().GetSelection()
	if row < 1 {
		return
	}
	var name = inst.nameOf(inst.GetPrivateData(row, 0))
	inst.confirm("Delete Query", fmt.Sprintf("Delete the saved query %q?", name), "Delete", func() {
		inst.change(slices.DeleteFunc(
			slices.Clone(inst.queries), func(query T) bool { return inst.nameOf(query) == name },
		))
	})
}
