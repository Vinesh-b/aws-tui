package core

import (
	"cmp"
	"slices"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// halfPage is how many rows half a page of the height is, which is at least
// one so that the cursor always moves
func halfPage(height int) int {
	return max(height/2, 1)
}

// moveHalfPageKey moves the cursor of the table half a page when the event is
// a key for it, and returns whether it is. fixedRows are the rows of headings
// at the top.
func moveHalfPageKey(table *tview.Table, event *tcell.EventKey, fixedRows int) bool {
	var direction int
	switch event.Key() {
	case APP_KEY_BINDINGS.TextViewPageUp:
		direction = -1
	case APP_KEY_BINDINGS.TextViewPageDown:
		direction = 1
	default:
		return false
	}

	var row, col = table.GetSelection()
	var last = table.GetRowCount() - 1
	if last < fixedRows {
		return true
	}
	var _, _, _, height = table.GetInnerRect()
	var target = row + direction*halfPage(height-fixedRows)
	target = min(max(target, fixedRows), last)

	// Headings between the rows can't be selected, so the cursor goes on to the
	// row after one, or back when there is none
	var isHeading = func(row int) bool { return table.GetCell(row, 0).NotSelectable }
	var found = target
	for found >= fixedRows && found <= last && isHeading(found) {
		found += direction
	}
	if found < fixedRows || found > last {
		found = target
		for found != row && isHeading(found) {
			found -= direction
		}
	}
	if found != row {
		table.Select(found, col)
	}
	return true
}

// moveColumnKey moves the cursor of the table to its first or last column when
// the event is a key for it, and returns whether it is
func moveColumnKey(table *tview.Table, event *tcell.EventKey) bool {
	// The rune of a key pressed with Ctrl is its letter
	if event.Key() != tcell.KeyRune || event.Modifiers() != tcell.ModNone {
		return false
	}

	var target int
	switch event.Rune() {
	case APP_KEY_BINDINGS.MoveFirstColumn, APP_KEY_BINDINGS.MoveLineStartRune:
		target = 0
	case APP_KEY_BINDINGS.MoveLineEndRune:
		target = table.GetColumnCount() - 1
	default:
		return false
	}

	if row, col := table.GetSelection(); col != target {
		table.Select(row, target)
	}
	return true
}

func compareCells(a CellPosition, b CellPosition) int {
	return cmp.Or(cmp.Compare(a.row, b.row), cmp.Compare(a.col, b.col))
}

// nextMatch is the index of the first match after the cursor, or the first of
// all when there is none. The matches are in order, row by row.
func nextMatch(matches []CellPosition, cursor CellPosition) int {
	var idx, onMatch = slices.BinarySearchFunc(matches, cursor, compareCells)
	if onMatch {
		idx++
	}
	return idx % len(matches)
}

// prevMatch is the index of the last match before the cursor, or the last of
// all when there is none
func prevMatch(matches []CellPosition, cursor CellPosition) int {
	var idx, _ = slices.BinarySearchFunc(matches, cursor, compareCells)
	return (idx - 1 + len(matches)) % len(matches)
}
