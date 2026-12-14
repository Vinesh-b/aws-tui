package core

import (
	"slices"

	"aws-tui/internal/utils"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"github.com/rivo/uniseg"
)

const (
	tileHeight = 3
	// minTileColumns is how many tiles of a group are shown on a row, at least,
	// before the others go on a new row
	minTileColumns = 5
	// menuFooterHeight is the line above the footer, the description of the
	// selected item and the items without a group
	menuFooterHeight = 3
	menuStripGap     = 3

	menuListItemHeight = 2
	// The size of the menu in a floating window when it is shown as a list
	menuListWidth  = 68
	menuListHeight = 25
)

// TileMenuItem is something to open from a TileMenu
type TileMenuItem struct {
	Name        string
	Description string
	// TileName is a shorter name to show on the tile, which is the name if it
	// is empty
	TileName string
	// Group is the heading the tile is shown under. Items without one are shown
	// in a line below the tiles.
	Group string
	// Shortcut is the key that opens the item, which is NoShortcut for none
	Shortcut rune
	Selected func()
}

func (inst *TileMenuItem) tileName() string {
	if inst.TileName != "" {
		return inst.TileName
	}
	return inst.Name
}

func (inst *TileMenuItem) hasShortcut() bool {
	return inst.Shortcut != NoShortcut && inst.Shortcut != 0
}

// stripText is the item in the line below the tiles
func (inst *TileMenuItem) stripText() string {
	if inst.hasShortcut() {
		return string(inst.Shortcut) + " " + inst.tileName()
	}
	return inst.tileName()
}

// TileMenu shows items as tiles under their groups, or as a list where the
// tiles don't fit. It can be searched, which shows the items
// that match without their groups, the best match first.
type TileMenu struct {
	*SearchableView
	grid *tileGrid
}

func NewTileMenu(appContext *AppContext) *TileMenu {
	var grid = &tileGrid{Box: tview.NewBox()}
	var view = &TileMenu{
		SearchableView: NewSearchableView(grid, appContext),
		grid:           grid,
	}
	view.ApplyTheme(appContext.Theme)
	view.SetSearchChangedFunc(grid.search)
	return view
}

// AddItem adds the item after the others of its group. Groups are shown in the
// order they are first added.
func (inst *TileMenu) AddItem(item TileMenuItem) {
	var items = inst.grid.items
	var index = len(items)
	for i, other := range items {
		if other.Group == item.Group {
			index = i + 1
		}
	}
	inst.grid.items = slices.Insert(items, index, &item)
	inst.grid.search(inst.GetSearchText())
}

// ApplyTheme replaces the colours the menu was given
func (inst *TileMenu) ApplyTheme(theme *AppTheme) {
	inst.grid.applyTheme(theme)
}

// IsEscapable is true when Esc can hide the menu, as it isn't needed to hide
// the search
func (inst *TileMenu) IsEscapable() bool {
	return !inst.SearchableView.IsEscapable()
}

// placedItem is where an item is shown, from the top left of the menu, before
// the tiles are scrolled
type placedItem struct {
	item                *TileMenuItem
	x, y, width, height int
}

type placedLabel struct {
	text string
	y    int
}

// tileLayout is where everything is shown in a menu of some size. The rows
// scroll within the first viewHeight lines, in steps of the height of a row so
// none is shown in part. The strip stays in place.
type tileLayout struct {
	tiles      bool
	rows       [][]placedItem
	strip      []placedItem
	labels     []placedLabel
	rowHeight  int
	viewHeight int
}

// allRows are the rows to move through, with the strip as the last one
func (inst *tileLayout) allRows() [][]placedItem {
	if len(inst.strip) == 0 {
		return inst.rows
	}
	return append(append([][]placedItem{}, inst.rows...), inst.strip)
}

// tileGrid draws the items of a TileMenu and moves through them
type tileGrid struct {
	*tview.Box
	items    []*TileMenuItem
	shown    []*TileMenuItem
	selected *TileMenuItem
	// searching is true while only the items that match are shown
	searching bool
	offset    int

	textStyle        tcell.Style
	descriptionStyle tcell.Style
	shortcutStyle    tcell.Style
	borderStyle      tcell.Style
	labelStyle       tcell.Style
	selectedStyle    tcell.Style
	// selectedBorderStyle is for what is around the selected item, on the
	// background of the menu
	selectedBorderStyle tcell.Style
}

func (inst *tileGrid) applyTheme(theme *AppTheme) {
	inst.SetBackgroundColor(theme.BackgroundColour)
	inst.textStyle = textStyle(theme.PrimaryTextColour, theme)
	inst.descriptionStyle = textStyle(theme.PlaceholderTextColour, theme)
	inst.shortcutStyle = textStyle(theme.SecondaryTextColour, theme)
	inst.borderStyle = textStyle(theme.BorderColour, theme)
	inst.labelStyle = textStyle(theme.TitleColour, theme)
	inst.selectedBorderStyle = textStyle(theme.SecondaryTextColour, theme)
	inst.selectedStyle = inst.selectedBorderStyle.Background(theme.MoreContrastBackgroundColor)
}

// search shows the items that match and selects the best one. Without a search
// every item is shown again, and the one that was selected stays so.
func (inst *tileGrid) search(text string) {
	inst.searching = text != ""
	inst.shown = utils.FuzzySearch(text, inst.items, func(item *TileMenuItem) string {
		return item.Name + " " + item.Description
	})
	if inst.searching || inst.selected == nil {
		inst.selected = nil
		if len(inst.shown) > 0 {
			inst.selected = inst.shown[0]
		}
	}
}

// groups are the items of each group, in the order the groups were added, and
// the items that have none
func (inst *tileGrid) groups() (names []string, members map[string][]*TileMenuItem) {
	members = map[string][]*TileMenuItem{}
	for _, item := range inst.items {
		if item.Group != "" && len(members[item.Group]) == 0 {
			names = append(names, item.Group)
		}
		members[item.Group] = append(members[item.Group], item)
	}
	return names, members
}

// tileWidth fits the longest name, with a space before it and the borders
func (inst *tileGrid) tileWidth() int {
	var width = 0
	for _, item := range inst.items {
		width = max(width, uniseg.StringWidth(item.tileName()))
	}
	return width + 3
}

// labelWidth fits the longest group, with a space on each side
func (inst *tileGrid) labelWidth() int {
	var width = 0
	for _, item := range inst.items {
		width = max(width, uniseg.StringWidth(item.Group))
	}
	return width + 2
}

// tileColumns is how many tiles of a group fit on a row in the width, but no
// less than minTileColumns and no more than the largest group has
func (inst *tileGrid) tileColumns(width int) int {
	var names, members = inst.groups()
	var most = 0
	for _, name := range names {
		most = max(most, len(members[name]))
	}
	var fitting = (width - inst.labelWidth()) / inst.tileWidth()
	return max(1, min(most, max(minTileColumns, fitting)))
}

// tilesSize is the size that shows every group, with as many tiles on a row as
// tileColumns gives for the width
func (inst *tileGrid) tilesSize(maxWidth int) (width int, height int) {
	var columns = inst.tileColumns(maxWidth)
	var names, members = inst.groups()
	var rows = 0
	for _, name := range names {
		rows += (len(members[name]) + columns - 1) / columns
	}
	return inst.labelWidth() + columns*inst.tileWidth(), rows*tileHeight + menuFooterHeight
}

// fitsTiles is true if a menu of the size can be shown as tiles, which may need
// to scroll down but not to the side. Searching does not change it.
func (inst *tileGrid) fitsTiles(width int, height int) bool {
	var needed, _ = inst.tilesSize(width)
	return width >= needed && height >= tileHeight+menuFooterHeight
}

func (inst *tileGrid) layout(width int, height int) *tileLayout {
	if !inst.fitsTiles(width, height) {
		return inst.listLayout(width, height)
	}

	var layout = &tileLayout{
		tiles:      true,
		rowHeight:  tileHeight,
		viewHeight: (height - menuFooterHeight) / tileHeight * tileHeight,
	}
	var tileWidth = inst.tileWidth()
	var addRow = func(items []*TileMenuItem, x int) {
		var row []placedItem
		for i, item := range items {
			row = append(row, placedItem{
				item, x + i*tileWidth, len(layout.rows) * tileHeight, tileWidth, tileHeight,
			})
		}
		layout.rows = append(layout.rows, row)
	}

	if inst.searching {
		for items := range slices.Chunk(inst.shown, max(1, width/tileWidth)) {
			addRow(items, 0)
		}
		return layout
	}

	var columns = inst.tileColumns(width)
	var names, members = inst.groups()
	for _, name := range names {
		layout.labels = append(layout.labels, placedLabel{name, len(layout.rows)*tileHeight + 1})
		for items := range slices.Chunk(members[name], columns) {
			addRow(items, inst.labelWidth())
		}
	}
	var x = 1
	for _, item := range members[""] {
		var itemWidth = uniseg.StringWidth(item.stripText())
		layout.strip = append(layout.strip, placedItem{item, x, height - 1, itemWidth, 1})
		x += itemWidth + menuStripGap
	}
	return layout
}

func (inst *tileGrid) listLayout(width int, height int) *tileLayout {
	var layout = &tileLayout{
		rowHeight:  menuListItemHeight,
		viewHeight: max(menuListItemHeight, height/menuListItemHeight*menuListItemHeight),
	}
	for i, item := range inst.shown {
		layout.rows = append(layout.rows, []placedItem{
			{item, 0, i * menuListItemHeight, width, menuListItemHeight},
		})
	}
	return layout
}

func (inst *tileGrid) currentLayout() *tileLayout {
	var _, _, width, height = inst.GetInnerRect()
	return inst.layout(width, height)
}

// scrollToSelected scrolls as little as needed to show the selected item. The
// rows stay where they are when it is in the strip.
func (inst *tileGrid) scrollToSelected(layout *tileLayout) {
	for _, row := range layout.rows {
		for _, placed := range row {
			if placed.item == inst.selected {
				inst.offset = max(min(inst.offset, placed.y), placed.y+placed.height-layout.viewHeight)
			}
		}
	}
	// The offset can be from a layout of another size
	inst.offset = inst.offset / layout.rowHeight * layout.rowHeight
	inst.offset = max(0, min(inst.offset, len(layout.rows)*layout.rowHeight-layout.viewHeight))
}

// inView is true if the line of the rows is not scrolled away
func (inst *tileGrid) inView(layout *tileLayout, y int) bool {
	return y >= inst.offset && y < inst.offset+layout.viewHeight
}

func (inst *tileGrid) Draw(screen tcell.Screen) {
	inst.DrawForSubclass(screen, inst)
	var x, y, width, height = inst.GetInnerRect()
	if width <= 0 || height <= 0 {
		return
	}

	var layout = inst.layout(width, height)
	inst.scrollToSelected(layout)
	var maxX = x + width

	for _, label := range layout.labels {
		if inst.inView(layout, label.y) {
			drawText(screen, x+1, y+label.y-inst.offset, maxX, label.text, inst.labelStyle)
		}
	}
	for _, row := range layout.rows {
		for _, placed := range row {
			if !inst.inView(layout, placed.y) {
				continue
			}
			if layout.tiles {
				inst.drawTile(screen, placed, x+placed.x, y+placed.y-inst.offset)
			} else {
				inst.drawListItem(screen, placed, x+1, y+placed.y-inst.offset, maxX-1, y+height)
			}
		}
	}
	if layout.tiles {
		inst.drawFooter(screen, layout, x, y, width, height)
	}
}

func fillLine(screen tcell.Screen, x int, y int, width int, r rune, style tcell.Style) {
	for i := range width {
		screen.SetContent(x+i, y, r, nil, style)
	}
}

func (inst *tileGrid) drawTile(screen tcell.Screen, placed placedItem, x int, y int) {
	var horizontal, vertical = tview.BoxDrawingsLightHorizontal, tview.BoxDrawingsLightVertical
	var topLeft, topRight = tview.BoxDrawingsLightArcDownAndRight, tview.BoxDrawingsLightArcDownAndLeft
	var bottomLeft, bottomRight = tview.BoxDrawingsLightArcUpAndRight, tview.BoxDrawingsLightArcUpAndLeft
	var border, text = inst.borderStyle, inst.textStyle
	if placed.item == inst.selected {
		horizontal, vertical = tview.BoxDrawingsHeavyHorizontal, tview.BoxDrawingsHeavyVertical
		topLeft, topRight = tview.BoxDrawingsHeavyDownAndRight, tview.BoxDrawingsHeavyDownAndLeft
		bottomLeft, bottomRight = tview.BoxDrawingsHeavyUpAndRight, tview.BoxDrawingsHeavyUpAndLeft
		border, text = inst.selectedBorderStyle, inst.selectedStyle
	}

	var right, bottom = x + placed.width - 1, y + placed.height - 1
	fillLine(screen, x, y, placed.width, horizontal, border)
	fillLine(screen, x, y+1, placed.width, ' ', text)
	fillLine(screen, x, bottom, placed.width, horizontal, border)
	screen.SetContent(x, y, topLeft, nil, border)
	screen.SetContent(right, y, topRight, nil, border)
	screen.SetContent(x, y+1, vertical, nil, border)
	screen.SetContent(right, y+1, vertical, nil, border)
	screen.SetContent(x, bottom, bottomLeft, nil, border)
	screen.SetContent(right, bottom, bottomRight, nil, border)

	if placed.item.hasShortcut() {
		screen.SetContent(right-2, y, placed.item.Shortcut, nil, inst.shortcutStyle)
	}
	drawText(screen, x+2, y+1, right, placed.item.tileName(), text)
}

// drawListItem draws the item as the lists of tview do, with the shortcuts in a
// column before the names
func (inst *tileGrid) drawListItem(
	screen tcell.Screen, placed placedItem, x int, y int, maxX int, maxY int,
) {
	const shortcutWidth = 4
	var text = inst.textStyle
	if placed.item == inst.selected {
		text = inst.selectedStyle
		fillLine(screen, x+shortcutWidth, y, maxX-x-shortcutWidth, ' ', text)
	}
	if placed.item.hasShortcut() {
		drawText(screen, x, y, maxX, "("+string(placed.item.Shortcut)+")", inst.shortcutStyle)
	}
	drawText(screen, x+shortcutWidth, y, maxX, placed.item.Name, text)
	if y+1 < maxY {
		drawText(screen, x+shortcutWidth, y+1, maxX, placed.item.Description, inst.descriptionStyle)
	}
}

func (inst *tileGrid) drawFooter(
	screen tcell.Screen, layout *tileLayout, x int, y int, width int, height int,
) {
	var maxX = x + width
	var top = y + height - menuFooterHeight
	fillLine(screen, x, top, width, tview.BoxDrawingsLightHorizontal, inst.borderStyle)
	if inst.selected != nil {
		var end = drawText(screen, x+1, top+1, maxX, inst.selected.Name, inst.textStyle)
		drawText(screen, end, top+1, maxX, ": "+inst.selected.Description, inst.descriptionStyle)
	}
	for _, placed := range layout.strip {
		var shortcut, text = inst.shortcutStyle, inst.textStyle
		if placed.item == inst.selected {
			shortcut, text = inst.selectedStyle, inst.selectedStyle
		}
		drawText(screen, x+placed.x, y+placed.y, maxX, placed.item.stripText(), text)
		if placed.item.hasShortcut() {
			drawText(screen, x+placed.x, y+placed.y, maxX, string(placed.item.Shortcut), shortcut)
		}
	}
}

// position is the row and the column of the selected item, which is false if
// nothing is shown
func (inst *tileGrid) position(rows [][]placedItem) (row int, column int, ok bool) {
	for i := range rows {
		for j, placed := range rows[i] {
			if placed.item == inst.selected {
				return i, j, true
			}
		}
	}
	return 0, 0, false
}

// moveRows selects the item closest to the selected one, the number of rows
// below it, or above it if it is negative. Past the last row it goes on from
// the first one if it wraps, and stops there if not.
func (inst *tileGrid) moveRows(offset int, wrap bool) {
	var rows = inst.currentLayout().allRows()
	var row, column, ok = inst.position(rows)
	if !ok {
		return
	}

	var target = row + offset
	if wrap {
		target = (target%len(rows) + len(rows)) % len(rows)
	} else {
		target = max(0, min(target, len(rows)-1))
	}

	// Twice the middle, which is a whole number
	var middle = func(placed placedItem) int { return 2*placed.x + placed.width }
	var distance = func(placed placedItem) int {
		var apart = middle(placed) - middle(rows[row][column])
		return max(apart, -apart)
	}
	var closest = rows[target][0]
	for _, placed := range rows[target] {
		if distance(placed) < distance(closest) {
			closest = placed
		}
	}
	inst.selected = closest.item
}

// moveItems selects the item the number of items after the selected one, going
// on to the next row at the end of one and to the first item after the last
func (inst *tileGrid) moveItems(offset int) {
	var items []*TileMenuItem
	var current = -1
	for _, row := range inst.currentLayout().allRows() {
		for _, placed := range row {
			if placed.item == inst.selected {
				current = len(items)
			}
			items = append(items, placed.item)
		}
	}
	if current >= 0 {
		inst.selected = items[(current+offset+len(items))%len(items)]
	}
}

func (inst *tileGrid) open(item *TileMenuItem) {
	if item == nil {
		return
	}
	inst.selected = item
	if item.Selected != nil {
		item.Selected()
	}
}

func (inst *tileGrid) InputHandler() func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
	return inst.WrapInputHandler(func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
		if event.Key() == tcell.KeyRune {
			inst.handleRune(event.Rune())
			return
		}

		var layout = inst.currentLayout()
		var pageRows = max(1, layout.viewHeight/layout.rowHeight)
		switch event.Key() {
		case tcell.KeyUp:
			inst.moveRows(-1, true)
		case tcell.KeyDown:
			inst.moveRows(1, true)
		case tcell.KeyLeft, tcell.KeyBacktab:
			inst.moveItems(-1)
		case tcell.KeyRight, tcell.KeyTab:
			inst.moveItems(1)
		case tcell.KeyPgUp:
			inst.moveRows(-pageRows, false)
		case tcell.KeyPgDn:
			inst.moveRows(pageRows, false)
		case tcell.KeyHome, tcell.KeyEnd:
			inst.moveToEdge(event.Key() == tcell.KeyEnd)
		case tcell.KeyEnter:
			inst.open(inst.selected)
		}
	})
}

// moveToEdge selects the last item, or else the first
func (inst *tileGrid) moveToEdge(last bool) {
	var rows = inst.currentLayout().allRows()
	if len(rows) == 0 {
		return
	}
	var row, column = 0, 0
	if last {
		row = len(rows) - 1
		column = len(rows[row]) - 1
	}
	inst.selected = rows[row][column].item
}

func (inst *tileGrid) handleRune(r rune) {
	switch r {
	case APP_KEY_BINDINGS.MoveUpRune:
		inst.moveRows(-1, true)
		return
	case APP_KEY_BINDINGS.MoveDownRune:
		inst.moveRows(1, true)
		return
	case APP_KEY_BINDINGS.MoveLeftRune:
		inst.moveItems(-1)
		return
	case APP_KEY_BINDINGS.MoveRightRune:
		inst.moveItems(1)
		return
	case APP_KEY_BINDINGS.MovePageTopRune:
		inst.moveToEdge(false)
		return
	case APP_KEY_BINDINGS.MovePageBottomRune:
		inst.moveToEdge(true)
		return
	case ' ':
		inst.open(inst.selected)
		return
	}
	for _, item := range inst.shown {
		if item.hasShortcut() && item.Shortcut == r {
			inst.open(item)
			return
		}
	}
}

// itemAt is the item shown at the position on the screen, or nil
func (inst *tileGrid) itemAt(screenX int, screenY int) *TileMenuItem {
	var left, top, _, _ = inst.GetInnerRect()
	var x, y = screenX - left, screenY - top
	var layout = inst.currentLayout()
	var find = func(row []placedItem, y int) *TileMenuItem {
		for _, placed := range row {
			if x >= placed.x && x < placed.x+placed.width && y >= placed.y && y < placed.y+placed.height {
				return placed.item
			}
		}
		return nil
	}

	if y < layout.viewHeight {
		for _, row := range layout.rows {
			if item := find(row, y+inst.offset); item != nil {
				return item
			}
		}
	}
	return find(layout.strip, y)
}

func (inst *tileGrid) MouseHandler() func(
	action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive),
) (consumed bool, capture tview.Primitive) {
	return inst.WrapMouseHandler(func(
		action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive),
	) (consumed bool, capture tview.Primitive) {
		if !inst.InRect(event.Position()) {
			return false, nil
		}
		switch action {
		case tview.MouseLeftClick:
			setFocus(inst)
			inst.open(inst.itemAt(event.Position()))
			return true, nil
		case tview.MouseScrollUp:
			inst.moveRows(-1, false)
			return true, nil
		case tview.MouseScrollDown:
			inst.moveRows(1, false)
			return true, nil
		}
		return false, nil
	})
}

// FloatingTileMenu shows a TileMenu in a window in the middle of the screen,
// large enough for the tiles, or for a list where the tiles don't fit
type FloatingTileMenu struct {
	*tview.Flex
	menu *TileMenu
}

func NewFloatingTileMenu(title string, menu *TileMenu) *FloatingTileMenu {
	var window = tview.NewFlex().AddItem(menu, 0, 1, true)
	window.SetBorder(true).SetTitle(title)
	return &FloatingTileMenu{Flex: window, menu: menu}
}

// Draw takes the middle of the space the window was given
func (inst *FloatingTileMenu) Draw(screen tcell.Screen) {
	const borders = 2
	var x, y, maxWidth, maxHeight = inst.GetRect()
	var width, height = menuListWidth, menuListHeight
	if inst.menu.grid.fitsTiles(maxWidth-borders, maxHeight-borders) {
		width, height = inst.menu.grid.tilesSize(maxWidth - borders)
	}
	width, height = min(width+borders, maxWidth), min(height+borders, maxHeight)
	inst.SetRect(x+(maxWidth-width)/2, y+(maxHeight-height)/2, width, height)
	inst.Flex.Draw(screen)
}
