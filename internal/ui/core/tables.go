package core

import (
	"aws-tui/internal/errors"
	"aws-tui/internal/utils"
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"fmt"
	"log"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

var nonAlphanumeric = regexp.MustCompile(`[^a-z0-9]+`)

type TableRow = []string

type CellData[T any] struct {
	text string
	ref  *T
}

type CellPosition struct {
	row int
	col int
}

func NewTableCell[T any](text string, ref *T) *tview.TableCell {
	// the table render processes the full string making it extremly slow so
	// we have to clamp the text length. The full text is only held in the
	// cell data, the displayed text shares it unless it needs clamping.
	var cellData = CellData[T]{text: text, ref: ref}
	var cell = tview.NewTableCell(utils.ClampStringLen(&cellData.text, 180)).
		SetAlign(tview.AlignLeft).
		SetReference(&cellData)
	return cell
}

func GetPrivateData[T any](cell *tview.TableCell) T {
	var privateData = cell.Reference
	if privateData == nil {
		return *new(T)
	}
	switch pd := privateData.(type) {
	case *CellData[T]:
		var cellDataRef = pd.ref
		if cellDataRef != nil {
			return *cellDataRef
		}
	}

	return *new(T)
}

func GetCellText[T any](cell *tview.TableCell) string {
	var privateData = cell.Reference
	if privateData == nil {
		return ""
	}
	switch pd := privateData.(type) {
	case *CellData[T]:
		return pd.text
	default:
		return pd.(*CellData[any]).text
	}
}

func SetTableHeading(table *tview.Table, theme *AppTheme, heading string, column int) {
	table.SetCell(0, column, NewTableCell[any](heading, nil).
		SetTextColor(theme.SecondaryTextColour).
		SetSelectable(false).
		SetBackgroundColor(theme.ContrastBackgroundColor),
	)
}

// moreRowsMarker is shown in the title of a table that has more rows to load
const moreRowsMarker = "⇣ more"

type SelectableTable[T any] struct {
	*SearchableView
	table                *tview.Table
	title                string
	titleExtra           string
	headings             TableRow
	rowCount             int
	all                  []tableRow[T]
	rows                 []tableRow[T]
	filter               string
	filterCols           []int
	pinnedFunc           func(row TableRow, private T) bool
	pinnedCount          int
	headingFunc          func(row TableRow, private T) bool
	nextSeq              int
	expansions           map[int]int
	sortCol              int
	sortDir              sortDirection
	privateColumn        int
	rowColourFunc        func(row TableRow, private T) (tcell.Color, bool)
	placeholderFunc      func(private T, column int) string
	searchPositions      []CellPosition
	currentSearchIdx     int
	HelpView             *FloatingHelpView
	ErrorMessageCallback func(text string, a ...any)
	// loadMore loads the next rows when the cursor moves down from the last
	// row. It is nil for tables that load all their rows at once.
	loadMore func()
	// loadingMore is true from asking for more rows until they come, with
	// moreFrom the row the cursor was on, which stays selected
	loadingMore bool
	moreFrom    int
	// hasMore is true if the table has more rows it can load, which its title
	// shows
	hasMore bool
	// selectionChanged runs as soon as the selection moves, and
	// selectionSettled once it has stopped moving, through settleDebouncer
	selectionChanged func(row int, column int)
	selectionSettled func(row int, column int)
	settleDebouncer  *Debouncer
}

func NewSelectableTable[T any](title string, headings TableRow, appCtx *AppContext) *SelectableTable[T] {
	var table = tview.NewTable().
		SetBorders(false).
		SetFixed(1, len(headings)-1)

	var view = &SelectableTable[T]{
		SearchableView:       NewSearchableView(table, appCtx),
		table:                table,
		title:                title,
		titleExtra:           "",
		headings:             headings,
		rowCount:             0,
		privateColumn:        -1,
		sortCol:              -1,
		searchPositions:      []CellPosition{},
		currentSearchIdx:     0,
		HelpView:             NewFloatingHelpView(appCtx),
		ErrorMessageCallback: func(text string, a ...any) {},
		selectionChanged:     func(row, column int) {},
		settleDebouncer:      NewDebouncer(appCtx, SelectionLoadDelay),
	}

	table.SetSelectionChangedFunc(func(row, column int) {
		view.selectionChanged(row, column)
		// The headings are not a row to load anything for
		if view.selectionSettled != nil && row > 0 {
			view.settleDebouncer.Run(func() { view.selectionSettled(row, column) })
		}
	})

	view.HelpView.View.
		AddKey(APP_KEY_BINDINGS.Escape, "Hide current floating view").
		AddRune(APP_KEY_BINDINGS.Help, "Help for selected view").
		AddRune(APP_KEY_BINDINGS.Reset, "Reset table").
		AddItem(FormatRune(APP_KEY_BINDINGS.CommandLine)+"w", "Save table to csv", nil).
		AddRune(APP_KEY_BINDINGS.TextCopy, "Copy cell text to clipboard").
		AddItem(APP_KEY_BINDINGS.OpenLinkSequence, "Open the resource of the selected ARN", nil).
		AddKey(APP_KEY_BINDINGS.ClearTable, "Clear table").
		AddRune(APP_KEY_BINDINGS.MoveUpRune, "Move up one row").
		AddRune(APP_KEY_BINDINGS.MoveDownRune, "Move down one row").
		AddItem(FormatSequenceOr(APP_KEY_BINDINGS.MoveTopSequence, FormatRune(APP_KEY_BINDINGS.MovePageTopRune)), "Go to first item", nil).
		AddRune(APP_KEY_BINDINGS.MovePageBottomRune, "Go to last item").
		AddRune(APP_KEY_BINDINGS.MoveFirstColumn, "Go to first column").
		AddRune(APP_KEY_BINDINGS.MoveLineEndRune, "Go to last column").
		AddKey(APP_KEY_BINDINGS.TextViewPageUp, "Go up half a page").
		AddKey(APP_KEY_BINDINGS.TextViewPageDown, "Go down half a page").
		AddKey(tcell.KeyPgUp, "Go up a page").
		AddKey(tcell.KeyPgDn, "Go down a page").
		AddRune(APP_KEY_BINDINGS.Find, "Search table").
		AddRune(APP_KEY_BINDINGS.Sort, "Sort by the selected column, then descending, then as loaded")

	view.
		AddRuneToggleOverlay("HELP", view.HelpView, APP_KEY_BINDINGS.Help, true)

	// The table to save with :w, and whose ARNs gx opens, is the one that had
	// the focus last
	table.SetFocusFunc(func() {
		appCtx.focusedTable = view
		appCtx.focusedLinks = view
	})

	view.SetTitle(title).
		SetTitleAlign(tview.AlignLeft).
		SetBorderPadding(0, 0, 0, 0).
		SetBorder(true)

	view.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey { return event })
	view.SetSearchDoneFunc(func(key tcell.Key) {})

	return view
}

func (inst *SelectableTable[T]) RefreshTitle(rowcount int) {
	var tableTitle = ""

	if rowcount == 0 {
		rowcount = inst.rowCount
	}

	if len(inst.titleExtra) == 0 {
		tableTitle = fmt.Sprintf("%s ❬%d❭", inst.title, rowcount)
	} else {
		tableTitle = fmt.Sprintf("%s ❬%d❭ ❬%s❭", inst.title, rowcount, inst.titleExtra)
	}

	if inst.hasMore {
		tableTitle += " ❬" + moreRowsMarker + "❭"
	}

	if len(inst.filter) > 0 {
		tableTitle += fmt.Sprintf(" ❬filter: %s of %d❭", inst.filter, len(inst.all)-inst.pinnedCount)
	}

	if inst.sortDir != sortNone {
		tableTitle += fmt.Sprintf(" ❬sorted: %s %s❭", inst.headings[inst.sortCol], inst.sortDir.arrow())
	}

	if searchText := inst.GetSearchText(); len(searchText) > 0 && inst.filterCols == nil {
		tableTitle = fmt.Sprintf(
			"%s ❬%s: %d/%d❭",
			tableTitle,
			searchText,
			inst.currentSearchIdx+1,
			len(inst.searchPositions),
		)
	}

	inst.SetTitle(tableTitle)
}

// SetHeadings changes the columns of the table, for one whose columns are only
// known with its data. It takes the rows out, which are of the columns before,
// and ends the sort.
func (inst *SelectableTable[T]) SetHeadings(headings TableRow) {
	inst.headings = headings
	inst.sortCol, inst.sortDir = -1, sortNone
	inst.SetData(nil, nil, 0)
}

func (inst *SelectableTable[T]) SetData(data []TableRow, privateData []T, privateDataCol int) error {
	inst.all = nil
	inst.rows = nil
	inst.nextSeq = 0
	inst.rowCount = 0
	inst.hasMore = false
	inst.table.Clear()

	inst.RefreshTitle(0)

	inst.table.SetSelectable(true, true).SetSelectedStyle(
		tcell.Style{}.Background(inst.appCtx.Theme.MoreContrastBackgroundColor),
	)

	inst.drawHeadings()

	if len(data) == 0 {
		inst.MoreLoaded()
		return nil
	}

	if len(inst.headings) != len(data[0]) {
		return errors.NewCoreTableError(
			errors.InvalidDataDimensions,
			"Table data and headings dimensions do not match",
		)
	}

	if len(privateData) > 0 {
		if len(privateData) != len(data) {
			return errors.NewCoreTableError(
				errors.InvalidDataDimensions,
				"Table data and private data row counts do not match",
			)
		}

		if privateDataCol < 0 || privateDataCol >= len(inst.headings) {
			return errors.NewCoreTableError(
				errors.InvalidDataDimensions,
				"Private data column index out of bounds",
			)
		}

		inst.privateColumn = privateDataCol
	}

	inst.addRows(data, privateData)
	inst.arrange()
	inst.RefreshTitle(0)

	if len(inst.rows) == 0 {
		inst.MoreLoaded()
		return nil
	}

	// Select last, as the selection changed handlers read the private data
	inst.table.Select(inst.skipHeadings(inst.rowAfterLoad()), 0)

	return nil
}

// skipHeadings gives the first row from the table row on that isn't a heading,
// or the row itself if every row after it is
func (inst *SelectableTable[T]) skipHeadings(row int) int {
	if inst.headingFunc == nil {
		return row
	}
	for idx := max(row-1, 0); idx < len(inst.rows); idx++ {
		var private T
		if inst.rows[idx].private != nil {
			private = *inst.rows[idx].private
		}
		if !inst.headingFunc(inst.rows[idx].text, private) {
			return idx + 1
		}
	}
	return row
}

// addRows adds the rows to the model, and gives back the ones added. The data
// and private data are known to match.
func (inst *SelectableTable[T]) addRows(data []TableRow, privateData []T) []tableRow[T] {
	var first = len(inst.all)
	for i, rowData := range data {
		var row = tableRow[T]{text: rowData, seq: inst.nextSeq}
		inst.nextSeq++
		if i < len(privateData) {
			row.private = &privateData[i]
		}
		row.filterText = inst.filterTextOf(row.text)
		inst.all = append(inst.all, row)
	}
	return inst.all[first:]
}

// drawRow puts the cells of the row in the model at the place it has in the
// table, which is after the heading. The private data is held by the cell of
// the private column.
func (inst *SelectableTable[T]) drawRow(idx int) {
	var row = inst.rows[idx]
	var colour, coloured = inst.rowColourFunc, false
	var rowColour tcell.Color
	if colour != nil {
		var private T
		if row.private != nil {
			private = *row.private
		}
		rowColour, coloured = colour(row.text, private)
	}

	var isHeading = false
	if inst.headingFunc != nil {
		var private T
		if row.private != nil {
			private = *row.private
		}
		isHeading = inst.headingFunc(row.text, private)
	}

	for col, text := range row.text {
		var ref *T
		if col == inst.privateColumn {
			ref = row.private
		}
		var cell = NewTableCell[T](text, ref)
		if text == "" && inst.placeholderFunc != nil && row.private != nil {
			// The attributes stay when a search changes the colour
			cell.SetText(inst.placeholderFunc(*row.private, col)).
				SetAttributes(tcell.AttrDim | tcell.AttrItalic)
		}
		if coloured {
			cell.SetTextColor(rowColour)
		}
		if isHeading {
			cell.SetTextColor(inst.appCtx.Theme.SecondaryTextColour).
				SetAttributes(tcell.AttrBold).
				SetSelectable(false)
		}
		inst.table.SetCell(idx+1, col, cell)
	}
}

// drawHeadings puts the headings in the first row, with an arrow on the column
// the table is sorted by.
func (inst *SelectableTable[T]) drawHeadings() {
	for col, heading := range inst.headings {
		if inst.sortDir != sortNone && col == inst.sortCol {
			heading += " " + inst.sortDir.arrow()
		}
		SetTableHeading(inst.table, inst.appCtx.Theme, heading, col)
		if expansion, ok := inst.expansions[col]; ok {
			inst.table.GetCell(0, col).SetExpansion(expansion)
		}
	}
}

// SetColumnExpansion makes the column take a share of the width left over by the
// others, as tview does for a cell's expansion. It is kept when the headings are
// drawn again, such as when the table is loaded or sorted.
func (inst *SelectableTable[T]) SetColumnExpansion(col int, expansion int) *SelectableTable[T] {
	if inst.expansions == nil {
		inst.expansions = map[int]int{}
	}
	inst.expansions[col] = expansion
	if cell := inst.table.GetCell(0, col); cell != nil {
		cell.SetExpansion(expansion)
	}
	return inst
}

// SetRowColourFunc sets a function that picks the text colour of a row when it
// is added to the table. It is given the row text and the row's private data,
// which is the zero value if the data was added without any. Rows it returns
// false for keep their normal colour.
func (inst *SelectableTable[T]) SetRowColourFunc(
	colourFunc func(row TableRow, private T) (tcell.Color, bool),
) *SelectableTable[T] {
	inst.rowColourFunc = colourFunc
	return inst
}

// SetPlaceholderFunc sets what is shown, dimmed, in the empty cells of a row,
// such as NULL for a value that is not set, which is nothing for "". It is only
// shown: the cell is still empty when it is sorted, copied or saved.
func (inst *SelectableTable[T]) SetPlaceholderFunc(
	placeholder func(private T, column int) string,
) *SelectableTable[T] {
	inst.placeholderFunc = placeholder
	return inst
}

// SetHeadingFunc sets which rows are sub-headings, which start a group of the
// rows after them. A heading is bold and can't be selected. As sorting would
// move the headings away from their groups, a table with headings isn't sorted.
func (inst *SelectableTable[T]) SetHeadingFunc(heading func(row TableRow, private T) bool) *SelectableTable[T] {
	inst.headingFunc = heading
	return inst
}

// rowColourAt gives the colour the row colour func picks for a row that is in
// the table, which includes the heading as row 0.
func (inst *SelectableTable[T]) rowColourAt(row int) (tcell.Color, bool) {
	if inst.rowColourFunc == nil || row < 1 || row > len(inst.rows) {
		return 0, false
	}

	var model = inst.rows[row-1]
	var private T
	if model.private != nil {
		private = *model.private
	}

	return inst.rowColourFunc(model.text, private)
}

// ExtendData adds rows to the end of the table. The cursor stays on the row it
// was on, which is the last one when the rows were asked for by moving past it.
// When the table is sorted the new rows go to their place in the order, and the
// cursor stays on the same row, not on the same position.
func (inst *SelectableTable[T]) ExtendData(data []TableRow, privateData []T) error {
	if len(data) > 0 && len(inst.headings) != len(data[0]) {
		log.Println("Table data and headings dimensions do not match")
		return errors.NewCoreTableError(
			errors.InvalidDataDimensions,
			"Table data and headings dimensions do not match",
		)
	}

	if len(privateData) > 0 {
		if inst.privateColumn < 0 {
			return errors.NewCoreTableError(
				errors.InvalidDataDimensions,
				"Table data and private data not initialised in SetData call",
			)
		}

		if len(privateData) != len(data) {
			return errors.NewCoreTableError(
				errors.InvalidDataDimensions,
				"Table data and private data row counts do not match",
			)
		}
	}

	// The cursor stays on the last row it was on, which is moreFrom
	inst.MoreLoaded()

	var keep = len(inst.rows) // the row before the new ones, as a table row
	var keepSeq = -1
	if keep >= 1 {
		keepSeq = inst.rows[keep-1].seq
	}

	var added = inst.addRows(data, privateData)
	if len(inst.filter) == 0 && inst.sortDir == sortNone && inst.pinnedFunc == nil {
		// The rows go at the end, so the rows shown stay as they are
		for _, row := range added {
			row.order = len(inst.rows)
			inst.rows = append(inst.rows, row)
			inst.drawRow(len(inst.rows) - 1)
		}
		inst.rowCount = len(inst.rows)
	} else {
		inst.arrange()
		inst.reapplySearch()
		keep = min(inst.rowOfSeq(keepSeq, keep), len(inst.rows))
	}
	inst.RefreshTitle(0)

	inst.table.Select(keep, 0)
	return nil
}

func (inst *SelectableTable[T]) SearchTableText(searchCols []int, search string) []CellPosition {
	return searchTextInTable[T](inst.table, inst.appCtx.Theme, searchCols, search)
}

func (inst *SelectableTable[T]) GetCellText(row int, column int) string {
	return GetCellText[T](inst.table.GetCell(row, column))
}

// openSelectedLink opens the resource of the selected cell if its text is an
// ARN. It is only looked at when asked, so showing, filtering and sorting
// tables does no work for links.
func (inst *SelectableTable[T]) openSelectedLink() {
	var row, col = inst.table.GetSelection()
	if row < 1 {
		return
	}
	var text = strings.TrimSpace(inst.GetCellText(row, col))
	if !strings.HasPrefix(text, "arn:") {
		return
	}
	if err := inst.appCtx.OpenResource(text); err != nil {
		inst.ErrorMessageCallback("%s", err.Error())
	}
}

func (inst *SelectableTable[T]) GetPrivateData(row int, column int) T {
	return GetPrivateData[T](inst.table.GetCell(row, column))
}

// escapeCsvFormula prefixes cells that spreadsheet applications would
// interpret as formulas, so values such as object keys can't execute on open.
func escapeCsvFormula(text string) string {
	if strings.HasPrefix(text, "=") || strings.HasPrefix(text, "+") ||
		strings.HasPrefix(text, "-") || strings.HasPrefix(text, "@") ||
		strings.HasPrefix(text, "\t") || strings.HasPrefix(text, "\r") {
		return "'" + text
	}
	return text
}

// SetLoadMoreFunc sets how the table loads its next rows, which it does when
// the cursor moves down from the last row, as in a list that scrolls on
func (inst *SelectableTable[T]) SetLoadMoreFunc(loadMore func()) {
	inst.loadMore = loadMore
}

// MoreLoaded is called when the rows asked for have come, which SetData and
// ExtendData do. Tables that show their rows in another way call it.
func (inst *SelectableTable[T]) MoreLoaded() {
	inst.loadingMore = false
}

// movesPastLastRow is true for a key that moves the cursor down while it is on
// the last row, when the table has more rows to load and is not loading them
func (inst *SelectableTable[T]) movesPastLastRow(event *tcell.EventKey) bool {
	var row, _ = inst.table.GetSelection()
	if inst.loadMore == nil || inst.loadingMore || row != inst.table.GetRowCount()-1 {
		return false
	}
	return IsMoveDownKey(event)
}

// IsMoveDownKey is true for a key that moves the cursor of a table down
func IsMoveDownKey(event *tcell.EventKey) bool {
	switch event.Key() {
	case tcell.KeyDown, tcell.KeyPgDn, tcell.KeyCtrlF, tcell.KeyEnd, APP_KEY_BINDINGS.TextViewPageDown:
		return true
	case tcell.KeyRune:
		// The table moves with j and G whatever the bindings are
		var r = event.Rune()
		return event.Modifiers() == tcell.ModNone && (r == 'j' || r == 'G' ||
			r == APP_KEY_BINDINGS.MoveDownRune || r == APP_KEY_BINDINGS.MovePageBottomRune)
	}
	return false
}

func (inst *SelectableTable[T]) askForMore() {
	var row, _ = inst.table.GetSelection()
	inst.loadingMore = true
	inst.moreFrom = row
	inst.loadMore()
}

// rowAfterLoad is the row to select once the rows are set: the one the cursor
// was on when more rows were asked for, or else the first
func (inst *SelectableTable[T]) rowAfterLoad() int {
	var row = 1
	if inst.loadingMore && inst.moreFrom <= inst.rowCount {
		row = inst.moreFrom
	}
	inst.MoreLoaded()
	return row
}

func (inst *SelectableTable[T]) holds(view tview.Primitive) bool {
	return view == inst.table
}

// defaultCsvPath is where the table is proposed to be saved
func (inst *SelectableTable[T]) defaultCsvPath() string {
	return filepath.Join(inst.appCtx.DownloadDir, defaultCsvName(inst.title, time.Now()))
}

// saveCsv writes the rows shown to a new csv file in the background, and then
// calls done on the UI goroutine. The directory proposed for the next file
// follows the file saved.
func (inst *SelectableTable[T]) saveCsv(filename string, done func(savedPath string, err error)) {
	var rows = inst.snapshotRows()
	go func() {
		var savedPath, err = writeCsvFile(filename, rows)
		inst.appCtx.App.QueueUpdateDraw(func() {
			if err == nil {
				inst.appCtx.DownloadDir = filepath.Dir(savedPath)
			}
			done(savedPath, err)
		})
	}()
}

// defaultCsvName names the file after the table and the time it is saved, so
// saving twice doesn't collide with the existing file.
func defaultCsvName(title string, now time.Time) string {
	var slug = strings.Trim(nonAlphanumeric.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if slug == "" {
		slug = "table"
	}
	return slug + "-" + now.Format("20060102-150405") + ".csv"
}

// snapshotRows copies the displayed cell text so the table can be written
// to file off the UI goroutine.
func (inst *SelectableTable[T]) snapshotRows() [][]string {
	var rows = [][]string{}
	for r := range inst.table.GetRowCount() {
		var rowdata = []string{}
		for c := range inst.table.GetColumnCount() {
			var text = GetCellText[T](inst.table.GetCell(r, c))
			rowdata = append(rowdata, escapeCsvFormula(text))
		}
		rows = append(rows, rowdata)
	}
	return rows
}

// ResolvePath turns the path typed by the user into an absolute one, expanding
// a leading ~ to the home directory.
func ResolvePath(input string) (string, error) {
	var name = strings.TrimSpace(input)
	if name == "" {
		return "", fmt.Errorf("file path is empty")
	}

	if name == "~" || strings.HasPrefix(name, "~/") || strings.HasPrefix(name, "~"+string(filepath.Separator)) {
		var home, err = os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("cannot expand ~: %w", err)
		}
		name = filepath.Join(home, name[1:])
	}

	return filepath.Abs(name)
}

// resolveSavePath is the absolute path of a file to write
func resolveSavePath(input string) (string, error) {
	var abs, err = ResolvePath(input)
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(abs); err == nil && info.IsDir() {
		return "", fmt.Errorf("%s is a directory", abs)
	}
	return abs, nil
}

// A table can hold values that were decrypted to show them, such as secure
// parameters, so the file it is saved to and the directories made for it are
// kept to the user. Directories that are already there are left as they are.
const (
	csvDirPerm  = 0o700
	csvFilePerm = 0o600
)

// writeCsvFile writes the rows to a new file, creating its parent directories,
// and returns the absolute path that was written.
func writeCsvFile(filename string, rows [][]string) (savedPath string, err error) {
	savedPath, err = resolveSavePath(filename)
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(filepath.Dir(savedPath), csvDirPerm); err != nil {
		return "", err
	}

	var file *os.File
	file, err = os.OpenFile(savedPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, csvFilePerm)
	if err != nil {
		if os.IsExist(err) {
			return "", fmt.Errorf("%s already exists", savedPath)
		}
		return "", err
	}
	defer func() {
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
	}()

	var csvWriter = csv.NewWriter(file)
	if err = csvWriter.WriteAll(rows); err != nil {
		return "", err
	}
	return savedPath, csvWriter.Error()
}

func (inst *SelectableTable[T]) DumpTableToCsv(filename string) error {
	var _, err = writeCsvFile(filename, inst.snapshotRows())
	return err
}

func (inst *SelectableTable[T]) SetInputCapture(capture func(event *tcell.EventKey) *tcell.EventKey) {
	var highlight_search = func(event *tcell.EventKey) *tcell.EventKey {
		var searchCount = len(inst.searchPositions)
		if searchCount > 0 {
			var row, col = inst.table.GetSelection()
			var cursor = CellPosition{row, col}
			switch event.Rune() {
			case APP_KEY_BINDINGS.NextSearch:
				inst.currentSearchIdx = nextMatch(inst.searchPositions, cursor)
			case APP_KEY_BINDINGS.PrevSearch:
				inst.currentSearchIdx = prevMatch(inst.searchPositions, cursor)
			default:
				return event
			}

			var pos = inst.searchPositions[inst.currentSearchIdx]
			inst.table.Select(pos.row, pos.col)

			inst.RefreshTitle(0)
		}

		return event
	}

	inst.table.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		// Ignore navigation if table is empty (headings only)
		// ToDo: Why does it dead-lock without this with rapid key inputs?
		if inst.table.GetRowCount() <= 1 {
			switch event.Rune() {
			case APP_KEY_BINDINGS.Reset, APP_KEY_BINDINGS.TimeRange:
				return capture(event)
			}
			return nil
		}

		if inst.movesPastLastRow(event) {
			inst.askForMore()
		}

		switch event.Key() {
		case APP_KEY_BINDINGS.ClearTable:
			inst.sortDir = sortNone
			inst.SetData(nil, nil, 0)
			inst.privateColumn = -1
			return nil
		}

		if moveHalfPageKey(inst.table, event, 1) || moveColumnKey(inst.table, event) {
			return nil
		}

		switch event.Rune() {
		case APP_KEY_BINDINGS.TextCopy:
			var row, col = inst.table.GetSelection()
			inst.appCtx.CopyText(inst.GetCellText(row, col))
			return nil
		case APP_KEY_BINDINGS.Sort:
			if event.Key() == tcell.KeyRune {
				var _, col = inst.table.GetSelection()
				inst.CycleSort(col)
				return nil
			}
		}

		if inst.HighlightSearch {
			if event = highlight_search(event); event == nil {
				return nil
			}
		}

		return capture(event)
	})
}

func (inst *SelectableTable[T]) SetSearchDoneFunc(handler func(key tcell.Key)) {
	var highlight_search = func(key tcell.Key) {
		switch key {
		case APP_KEY_BINDINGS.Done:
			inst.searchPositions = highlightTableSearch[T](
				inst.table,
				inst.appCtx.Theme,
				inst.GetSearchText(),
				[]int{},
				inst.rowColourAt,
			)
			inst.currentSearchIdx = 0
		}
	}

	inst.SearchableView.SetSearchDoneFunc(func(key tcell.Key) {
		if inst.HighlightSearch {
			highlight_search(key)
		}
		handler(key)
	})
}

// SetSelectionChangedFunc runs the handler as soon as the selection moves. It
// is for what has to follow the selection straight away, such as the selected
// item that other keys act on. Use SetSelectionSettledFunc for what calls the
// api.
func (inst *SelectableTable[T]) SetSelectionChangedFunc(
	handler func(row int, column int),
) *SelectableTable[T] {
	inst.selectionChanged = handler
	return inst
}

// SetSelectionSettledFunc runs the handler for the row the selection stops on,
// after the handler of SetSelectionChangedFunc. Moving one row runs it
// straight away, while moving quickly through the rows runs it only once they
// have stayed selected for SelectionLoadDelay, so the rows passed on the way
// aren't loaded. It is not run for the headings.
func (inst *SelectableTable[T]) SetSelectionSettledFunc(
	handler func(row int, column int),
) *SelectableTable[T] {
	inst.selectionSettled = handler
	return inst
}

func (inst *SelectableTable[T]) SetSelectedFunc(
	handler func(row int, column int),
) *SelectableTable[T] {
	inst.table.SetSelectedFunc(handler)
	return inst
}

func (inst *SelectableTable[T]) Select(row int, column int) *SelectableTable[T] {
	inst.table.Select(row, column)
	return inst
}

func (inst *SelectableTable[T]) GetCell(row int, column int) *tview.TableCell {
	return inst.table.GetCell(row, column)
}

// SetHasMore says whether the table has more rows to load, which is shown in
// its title. SetData says there are none, as the rows it sets are all there are
// until the table is told otherwise.
func (inst *SelectableTable[T]) SetHasMore(hasMore bool) {
	inst.hasMore = hasMore
	inst.RefreshTitle(0)
}

func (inst *SelectableTable[T]) SetTitleExtra(extra string) {
	inst.titleExtra = extra
}

func (inst *SelectableTable[T]) GetTable() *tview.Table {
	return inst.table
}

func (inst *SelectableTable[T]) ScrollToBeginning() *SelectableTable[T] {
	inst.table.ScrollToBeginning()
	return inst
}

// detailsValueCol is the column of a details row that holds the value
const detailsValueCol = 1

// detailsPreviewMinWidth is the narrowest the inside of the details can be and
// still show the preview, below it the table takes all of the width.
const detailsPreviewMinWidth = 100

const detailsPreviewProportion = 2

type DetailsTable struct {
	*tview.Flex
	appCtx               *AppContext
	table                *tview.Table
	preview              *SearchableTextView
	raw                  *SearchableTextView
	rawData              any
	showingRaw           bool
	links                map[int]string
	title                string
	titleExtra           string
	data                 []TableRow
	ErrorMessageCallback func(text string, a ...any)
}

func NewDetailsTable(title string, appCtx *AppContext) *DetailsTable {
	var table = tview.NewTable().
		SetBorders(false).
		SetSelectable(true, false).
		SetSelectedStyle(
			tcell.Style{}.Background(appCtx.Theme.MoreContrastBackgroundColor),
		)

	var view = &DetailsTable{
		Flex:                 tview.NewFlex(),
		appCtx:               appCtx,
		table:                table,
		preview:              NewSearchableTextView("Value", appCtx),
		raw:                  NewSearchableTextView("", appCtx),
		title:                title,
		titleExtra:           "",
		data:                 nil,
		ErrorMessageCallback: func(text string, a ...any) {},
	}

	view.SetTitle(title).
		SetTitleAlign(tview.AlignLeft).
		SetBorderPadding(0, 0, 1, 1).
		SetBorder(true)

	view.SetDirection(tview.FlexColumn)
	view.showTableView()

	// Services capture the keys of the table, so the raw view key is taken
	// before the event reaches it.
	view.Flex.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyRune && event.Rune() == APP_KEY_BINDINGS.ToggleRawView && view.canToggleRawView() {
			view.toggleRawView()
			return nil
		}
		return event
	})
	// The links opened with gx are those of the details that had the focus last
	table.SetFocusFunc(func() { appCtx.focusedLinks = view })
	view.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey { return event })
	view.SetSelectionChangedFunc(func(row, column int) {})

	return view
}

func (inst *DetailsTable) showTableView() {
	// The preview shows the whole of values too long or nested for the table
	inst.Flex.Clear().
		AddItem(inst.table, 0, 3, true).
		AddItem(inst.preview, 0, detailsPreviewProportion, false)
}

// SetRawData sets what the raw view shows as json, which is usually the api
// response the rows are taken from. Without raw data there is no raw view.
func (inst *DetailsTable) SetRawData(data any) {
	inst.rawData = data
	if inst.showingRaw {
		inst.showRawData()
	}
}

// canToggleRawView is false when typing elsewhere, such as in a search, so the
// key is only taken from the table or the raw text.
func (inst *DetailsTable) canToggleRawView() bool {
	if inst.rawData == nil && !inst.showingRaw {
		return false
	}
	var focused = inst.appCtx.App.GetFocus()
	return focused == inst.table || focused == inst.raw.syntaxArea
}

func (inst *DetailsTable) toggleRawView() {
	inst.showingRaw = !inst.showingRaw
	if inst.showingRaw {
		inst.showRawData()
		inst.Flex.Clear().AddItem(inst.raw, 0, 1, true)
		inst.appCtx.App.SetFocus(inst.raw)
		return
	}

	inst.showTableView()
	inst.appCtx.App.SetFocus(inst.table)
}

func (inst *DetailsTable) showRawData() {
	inst.raw.SetTitle(inst.GetTitle() + " JSON")
	var text, err = formatRawJson(inst.rawData)
	if err != nil {
		inst.raw.SetJsonHighlighting(false)
		inst.raw.SetText(err.Error(), false)
		return
	}
	inst.raw.SetJsonHighlighting(true)
	inst.raw.SetText(text, false)
}

// formatRawJson indents the data as json without the unset fields, which api
// types have a lot of.
func formatRawJson(data any) (string, error) {
	var encoded, err = json.Marshal(data)
	if err != nil {
		return "", err
	}

	var parsed any
	if err = json.Unmarshal(encoded, &parsed); err != nil {
		return "", err
	}

	var indented []byte
	indented, err = json.MarshalIndent(dropUnsetJson(parsed), "", "  ")
	return string(indented), err
}

// dropUnsetJson removes the fields of objects that are null, empty strings or
// empty objects. Api types give unset enums as empty strings.
func dropUnsetJson(value any) any {
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			item = dropUnsetJson(item)
			if isUnsetJson(item) {
				delete(v, key)
				continue
			}
			v[key] = item
		}
	case []any:
		for i, item := range v {
			v[i] = dropUnsetJson(item)
		}
	}
	return value
}

func isUnsetJson(value any) bool {
	switch v := value.(type) {
	case nil:
		return true
	case string:
		return len(v) == 0
	case map[string]any:
		return len(v) == 0
	}
	return false
}

func (inst *DetailsTable) Draw(screen tcell.Screen) {
	var _, _, width, _ = inst.GetInnerRect()
	var proportion = detailsPreviewProportion
	if width < detailsPreviewMinWidth {
		proportion = 0
	}
	inst.ResizeItem(inst.preview, 0, proportion)
	inst.Flex.Draw(screen)
}

// showPreview shows the value of the row in the preview, with json values
// formatted.
func (inst *DetailsTable) showPreview(row int) {
	if row < 0 || row >= inst.table.GetRowCount() {
		inst.preview.SetTitle("Value")
		inst.preview.SetJsonHighlighting(false)
		inst.preview.SetText("", false)
		return
	}

	var label = inst.GetCellText(row, 0)
	var value = inst.GetCellText(row, detailsValueCol)
	var formatted, isJson = formatJsonValue(value)

	inst.preview.SetTitle(label)
	// Highlighting turns wrapping off, which plain values need to be read whole
	inst.preview.SetJsonHighlighting(isJson)
	inst.preview.SetText(formatted, false)
}

// formatJsonValue indents values that are json objects or arrays. Other values
// are returned as they are.
func formatJsonValue(value string) (string, bool) {
	var parsed any
	if err := json.Unmarshal([]byte(value), &parsed); err != nil {
		return value, false
	}

	switch parsed.(type) {
	case map[string]any, []any:
		var indented, err = json.MarshalIndent(parsed, "", "  ")
		if err != nil {
			return value, false
		}
		return string(indented), true
	}
	return value, false
}

// detailsPlaceholder is shown in place of empty values
const detailsPlaceholder = "-"

// detailsSectionIndent is shown before the labels of rows in a section
const detailsSectionIndent = "  "

// DetailsSection is a heading and the rows under it, for a details table.
// Sections without rows are left out.
func DetailsSection(title string, rows ...TableRow) []TableRow {
	if len(rows) == 0 {
		return nil
	}
	return append([]TableRow{{title}}, rows...)
}

// detailsLinkCol is the column of a details row with the ARN its value links to
const detailsLinkCol = 2

// detailsRowLink is the ARN the value of the row links to, which is empty for
// rows without a link. Values that are ARNs of resources a page can show link
// to themselves, as they are used by so many services.
func detailsRowLink(appCtx *AppContext, row TableRow) string {
	if len(row) > detailsLinkCol {
		return row[detailsLinkCol]
	}
	if len(row) > detailsValueCol && appCtx.CanOpenResource(row[detailsValueCol]) {
		return row[detailsValueCol]
	}
	return ""
}

// DetailsLink is a row whose value links to the resource of the ARN, which is
// opened in the page of its service. Without an ARN it is a plain row.
func DetailsLink(label string, value string, resourceArn string) TableRow {
	if len(resourceArn) == 0 {
		return TableRow{label, value}
	}
	return TableRow{label, value, resourceArn}
}

// SetData shows rows of a label and a value. A row with only a label is a
// heading, which starts a section of the rows after it up to the next heading.
// Rows in a section are indented. Empty values are shown as a placeholder, but
// copying or previewing them gives the empty value. Rows made with DetailsLink,
// and values that are ARNs of resources a page can show, are underlined and can
// be opened.
func (inst *DetailsTable) SetData(data []TableRow) error {
	for _, row := range data {
		if len(row) < 1 || len(row) > 3 {
			log.Println("Table data and headings dimensions do not match")
			return errors.NewCoreTableError(
				errors.InvalidDataDimensions,
				"Table data and headings dimensions do not match",
			)
		}
	}
	inst.table.Clear()
	inst.links = map[int]string{}

	var tableTitle = inst.title
	if len(inst.titleExtra) > 0 {
		tableTitle = fmt.Sprintf("%s ❬%s❭", inst.title, inst.titleExtra)
	}
	inst.SetTitle(tableTitle)

	var theme = inst.appCtx.Theme
	var inSection = false
	for rowIdx, rowData := range data {
		if len(rowData) == 1 {
			// The value cell is left unset so moving the selection skips the row
			inst.table.SetCell(rowIdx, 0, NewTableCell[any](rowData[0], nil).
				SetTextColor(theme.SecondaryTextColour).
				SetAttributes(tcell.AttrBold).
				SetSelectable(false),
			)
			inSection = true
			continue
		}

		var labelCell = NewTableCell[any](rowData[0], nil).
			SetTextColor(theme.PrimaryTextColour)
		if inSection {
			labelCell.SetText(detailsSectionIndent + labelCell.Text)
		}
		inst.table.SetCell(rowIdx, 0, labelCell)

		var valueCell = NewTableCell[any](rowData[detailsValueCol], nil).
			SetTextColor(theme.TertiaryTextColour)
		if len(rowData[detailsValueCol]) == 0 {
			valueCell.SetText(detailsPlaceholder).SetTextColor(theme.PlaceholderTextColour)
		}
		if link := detailsRowLink(inst.appCtx, rowData); len(link) > 0 {
			inst.links[rowIdx] = link
			valueCell.SetAttributes(tcell.AttrUnderline)
		}
		inst.table.SetCell(rowIdx, detailsValueCol, valueCell)
	}

	var row, _ = inst.table.GetSelection()
	inst.showPreview(row)

	return nil
}

func (inst *DetailsTable) SetInputCapture(capture func(event *tcell.EventKey) *tcell.EventKey) {
	inst.table.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if moveHalfPageKey(inst.table, event, 0) {
			return nil
		}

		switch event.Rune() {
		case APP_KEY_BINDINGS.TextCopy:
			var row, _ = inst.table.GetSelection()
			inst.appCtx.CopyText(inst.GetCellText(row, detailsValueCol))
			return nil
		}
		return capture(event)
	})
}

func (inst *DetailsTable) holds(view tview.Primitive) bool {
	return view == inst.table
}

// openSelectedLink opens the resource the selected row links to, if it does
func (inst *DetailsTable) openSelectedLink() {
	var row, _ = inst.table.GetSelection()
	if link, ok := inst.links[row]; ok {
		if err := inst.appCtx.OpenResource(link); err != nil {
			inst.ErrorMessageCallback("%s", err.Error())
		}
	}
}

// GetLink is the ARN the value of the row links to, if it has one
func (inst *DetailsTable) GetLink(row int) (string, bool) {
	var link, ok = inst.links[row]
	return link, ok
}

func (inst *DetailsTable) SetSelectionChangedFunc(
	handler func(row int, column int),
) *DetailsTable {
	inst.table.SetSelectionChangedFunc(func(row, column int) {
		inst.showPreview(row)
		handler(row, column)
	})
	return inst
}

func (inst *DetailsTable) SetSelectedFunc(
	handler func(row int, column int),
) *DetailsTable {
	inst.table.SetSelectedFunc(handler)
	return inst
}

func (inst *DetailsTable) Select(row int, column int) *DetailsTable {
	inst.table.Select(row, column)
	return inst
}

func (inst *DetailsTable) GetCell(row int, column int) *tview.TableCell {
	return inst.table.GetCell(row, column)
}

func (inst *DetailsTable) GetCellText(row int, column int) string {
	return GetCellText[any](inst.table.GetCell(row, column))
}

func (inst *DetailsTable) ScrollToBeginning() *DetailsTable {
	inst.table.ScrollToBeginning()
	return inst
}

func (inst *DetailsTable) SetTitleExtra(extra string) {
	inst.titleExtra = extra
}

func searchTextInTable[T any](table *tview.Table, theme *AppTheme, searchCols []int, search string) []CellPosition {
	var resultPositions = []CellPosition{}
	if len(search) <= 0 {
		return resultPositions
	}

	if len(searchCols) <= 0 {
		for c := range table.GetColumnCount() {
			searchCols = append(searchCols, c)
		}
	}
	var rows = table.GetRowCount()
	for r := 1; r < rows; r++ {
		for _, c := range searchCols {
			var cell = table.GetCell(r, c)
			var text = GetCellText[T](cell)
			if strings.Contains(text, search) {
				cell.SetTextColor(theme.TertiaryTextColour)
				resultPositions = append(resultPositions, CellPosition{r, c})
			}
		}
	}

	return resultPositions
}

// rowColourLookup returns the colour the row colour func gives a row of the
// table, if there is one.
type rowColourLookup func(row int) (tcell.Color, bool)

// clearSearchHighlights puts every row back to its normal colour, which is the
// colour from rowColour if it has one for the row, else the primary colour.
func clearSearchHighlights(table *tview.Table, theme *AppTheme, rowColour rowColourLookup) {
	var rows = table.GetRowCount()
	var cols = table.GetColumnCount()

	for r := 1; r < rows; r++ {
		var colour = theme.PrimaryTextColour
		if rowColour != nil {
			if rowColor, ok := rowColour(r); ok {
				colour = rowColor
			}
		}

		for c := range cols {
			table.GetCell(r, c).SetTextColor(colour)
		}
	}
}

func highlightTableSearch[T any](
	table *tview.Table,
	theme *AppTheme,
	search string,
	cols []int,
	rowColour rowColourLookup,
) []CellPosition {
	clearSearchHighlights(table, theme, rowColour)

	var foundPositions []CellPosition
	if len(search) > 0 {
		foundPositions = searchTextInTable[T](table, theme, cols, search)
		if len(foundPositions) > 0 {
			table.Select(foundPositions[0].row, foundPositions[0].col)
		}
	}
	return foundPositions
}
