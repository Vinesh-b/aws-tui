package core

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// The test menu has a row of 3 tiles, one of 2 and the strip. Its tiles are 8
// wide, after 7 for the groups.
const (
	testTilesWidth  = 31
	testTilesHeight = 9
)

func newTestTileMenu(theme *AppTheme, opened *[]string) *TileMenu {
	var appCtx = NewAppContext(context.Background(), tview.NewApplication(), nil, nil, theme)
	var menu = NewTileMenu(appCtx)
	for _, item := range []TileMenuItem{
		{Name: "Alpha", Description: "letters", Group: "One", Shortcut: '1'},
		{Name: "Bravo", Description: "cheering", Group: "One", Shortcut: NoShortcut},
		{Name: "Delta", Description: "rivers", Group: "Three", Shortcut: NoShortcut},
		{Name: "Long Charlie", TileName: "Chas", Description: "people", Group: "One", Shortcut: '2'},
		{Name: "Echo", Description: "sounds", Group: "Three", Shortcut: NoShortcut},
		{Name: "Help", Description: "docs", Shortcut: '?'},
		{Name: "Quit", Description: "leave", Shortcut: NoShortcut},
	} {
		item.Selected = func() { *opened = append(*opened, item.Name) }
		menu.AddItem(item)
	}
	return menu
}

func drawPrimitive(t *testing.T, view tview.Primitive, width int, height int) tcell.SimulationScreen {
	t.Helper()
	var screen = tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(screen.Fini)
	screen.SetSize(width, height)
	view.SetRect(0, 0, width, height)
	view.Draw(screen)
	screen.Show()
	return screen
}

func screenLines(screen tcell.SimulationScreen) []string {
	var cells, width, height = screen.GetContents()
	var lines []string
	for row := range height {
		var line strings.Builder
		for col := range width {
			line.WriteString(string(cells[row*width+col].Runes))
		}
		lines = append(lines, strings.TrimRight(line.String(), " "))
	}
	return lines
}

func assertLines(t *testing.T, screen tcell.SimulationScreen, want []string) {
	t.Helper()
	if got := screenLines(screen); !slices.Equal(got, want) {
		t.Errorf("screen =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func pressMenuKeys(menu *TileMenu, events ...*tcell.EventKey) {
	for _, event := range events {
		menu.grid.InputHandler()(event, func(tview.Primitive) {})
	}
}

func menuRunes(text string) []*tcell.EventKey {
	var events []*tcell.EventKey
	for _, r := range text {
		events = append(events, tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	return events
}

func menuKey(key tcell.Key) []*tcell.EventKey {
	return []*tcell.EventKey{tcell.NewEventKey(key, 0, tcell.ModNone)}
}

func TestTileMenu__ShowsARowOfTilesForEachGroup(t *testing.T) {
	var menu = newTestTileMenu(&AppTheme{}, &[]string{})

	assertLines(t, drawPrimitive(t, menu, testTilesWidth, testTilesHeight), []string{
		"       ┏━━━━1━┓╭──────╮╭────2─╮",
		" One   ┃ Alpha┃│ Bravo││ Chas │",
		"       ┗━━━━━━┛╰──────╯╰──────╯",
		"       ╭──────╮╭──────╮",
		" Three │ Delta││ Echo │",
		"       ╰──────╯╰──────╯",
		"───────────────────────────────",
		" Alpha: letters",
		" ? Help   Quit",
	})
}

func TestTileMenu__IsAListWhereTheTilesDoNotFit(t *testing.T) {
	var menu = newTestTileMenu(&AppTheme{}, &[]string{})

	assertLines(t, drawPrimitive(t, menu, testTilesWidth-1, 5), []string{
		" (1) Alpha",
		"     letters",
		"     Bravo",
		"     cheering",
		"",
	})
}

func TestTileMenu__ScrollsToTheSelectedItem(t *testing.T) {
	var menu = newTestTileMenu(&AppTheme{}, &[]string{})
	drawPrimitive(t, menu, testTilesWidth, testTilesHeight-1)

	pressMenuKeys(menu, menuRunes("j")...)

	// Only one row fits, and none is shown in part
	var lines = screenLines(drawPrimitive(t, menu, testTilesWidth, testTilesHeight-1))
	if lines[1] != " Three ┃ Delta┃│ Echo │" || lines[3] != "" {
		t.Errorf("screen =\n%s\nwant the second row alone", strings.Join(lines, "\n"))
	}
}

func TestTileMenu__MovesBetweenTiles(t *testing.T) {
	var tests = []struct {
		name string
		keys []*tcell.EventKey
		want string
	}{
		{"right", menuRunes("l"), "Bravo"},
		{"right goes on to the next row", menuRunes("lll"), "Delta"},
		{"left from the first wraps to the last", menuRunes("h"), "Quit"},
		{"right from the last wraps to the first", menuRunes("hl"), "Alpha"},
		{"down keeps the column", menuRunes("lj"), "Echo"},
		{"down to a shorter row takes the closest", menuRunes("llj"), "Echo"},
		{"down reaches the items without a group", menuRunes("jj"), "Quit"},
		{"down from the last row wraps to the first", menuRunes("jjj"), "Alpha"},
		{"up wraps to the last row", menuRunes("k"), "Quit"},
		{"arrows", slices.Concat(menuKey(tcell.KeyRight), menuKey(tcell.KeyDown), menuKey(tcell.KeyLeft)), "Delta"},
		{"end", menuKey(tcell.KeyEnd), "Quit"},
		{"home", slices.Concat(menuRunes("lj"), menuKey(tcell.KeyHome)), "Alpha"},
		{"bottom key", menuRunes("G"), "Quit"},
		{"top key", menuRunes("ljg"), "Alpha"},
		{"page down stops at the last row", slices.Concat(menuKey(tcell.KeyPgDn), menuKey(tcell.KeyPgDn)), "Quit"},
		{"page up stops at the first row", slices.Concat(menuRunes("j"), menuKey(tcell.KeyPgUp)), "Alpha"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var menu = newTestTileMenu(&AppTheme{}, &[]string{})
			drawPrimitive(t, menu, testTilesWidth, testTilesHeight)

			pressMenuKeys(menu, tt.keys...)

			if got := menu.grid.selected.Name; got != tt.want {
				t.Errorf("selected = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestTileMenu__MovesThroughTheList(t *testing.T) {
	var menu = newTestTileMenu(&AppTheme{}, &[]string{})
	drawPrimitive(t, menu, testTilesWidth-1, 4)

	pressMenuKeys(menu, menuRunes("jj")...)

	if got := menu.grid.selected.Name; got != "Long Charlie" {
		t.Errorf("selected = %q, want the third of the groups in order", got)
	}
	var lines = screenLines(drawPrimitive(t, menu, testTilesWidth-1, 4))
	if lines[2] != " (2) Long Charlie" {
		t.Errorf("screen =\n%s\nwant it scrolled to the selected item", strings.Join(lines, "\n"))
	}
}

func TestTileMenu__OpensItems(t *testing.T) {
	var tests = []struct {
		name string
		keys []*tcell.EventKey
		want []string
	}{
		{"enter", slices.Concat(menuRunes("l"), menuKey(tcell.KeyEnter)), []string{"Bravo"}},
		{"space", menuRunes("l "), []string{"Bravo"}},
		{"shortcut of a tile", menuRunes("2"), []string{"Long Charlie"}},
		{"shortcut below the tiles", menuRunes("?"), []string{"Help"}},
		{"a key that is no shortcut", menuRunes("9"), nil},
		{"the icon for no shortcut", menuRunes(string(NoShortcut)), nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var opened []string
			var menu = newTestTileMenu(&AppTheme{}, &opened)
			drawPrimitive(t, menu, testTilesWidth, testTilesHeight)

			pressMenuKeys(menu, tt.keys...)

			if !slices.Equal(opened, tt.want) {
				t.Errorf("opened = %v, want %v", opened, tt.want)
			}
		})
	}
}

func TestTileMenu__SearchShowsMatchesWithoutGroups(t *testing.T) {
	var opened []string
	var menu = newTestTileMenu(&AppTheme{}, &opened)

	// Found by its description
	menu.SetSearchText("rivers")

	var lines = screenLines(drawPrimitive(t, menu, testTilesWidth, testTilesHeight))
	if lines[1] != "┃ Delta┃" || lines[7] != " Delta: rivers" || lines[8] != "" {
		t.Errorf("screen =\n%s\nwant only Delta", strings.Join(lines, "\n"))
	}
	pressMenuKeys(menu, menuKey(tcell.KeyEnter)...)
	if !slices.Equal(opened, []string{"Delta"}) {
		t.Errorf("opened = %v, want the match", opened)
	}
}

func TestTileMenu__ClearingTheSearchKeepsTheSelectedItem(t *testing.T) {
	var menu = newTestTileMenu(&AppTheme{}, &[]string{})
	menu.SetSearchText("rivers")

	menu.SetSearchText("")

	var lines = screenLines(drawPrimitive(t, menu, testTilesWidth, testTilesHeight))
	if lines[1] != " One   │ Alpha││ Bravo││ Chas │" || lines[4] != " Three ┃ Delta┃│ Echo │" {
		t.Errorf("screen =\n%s\nwant every item, with Delta selected", strings.Join(lines, "\n"))
	}
}

func TestTileMenu__KeysDoNothingWithoutItems(t *testing.T) {
	var opened []string
	var menu = newTestTileMenu(&AppTheme{}, &opened)
	menu.SetSearchText("nothing-matches")
	drawPrimitive(t, menu, testTilesWidth, testTilesHeight)

	pressMenuKeys(menu, menuRunes("hjkl 1")...)
	for _, key := range []tcell.Key{tcell.KeyEnter, tcell.KeyHome, tcell.KeyEnd, tcell.KeyPgDn} {
		pressMenuKeys(menu, menuKey(key)...)
	}

	if len(opened) > 0 || menu.grid.selected != nil {
		t.Errorf("opened = %v, selected = %v, want nothing", opened, menu.grid.selected)
	}
}

func TestTileMenu__ClicksOpenTheItemUnderThem(t *testing.T) {
	var tests = []struct {
		name string
		x, y int
		want []string
	}{
		{"tile", 24, 1, []string{"Long Charlie"}},
		{"second row", 7, 3, []string{"Delta"}},
		{"below the tiles", 10, 8, []string{"Quit"}},
		{"group", 2, 1, nil},
		{"description", 8, 7, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var opened []string
			var menu = newTestTileMenu(&AppTheme{}, &opened)
			drawPrimitive(t, menu, testTilesWidth, testTilesHeight)

			menu.grid.MouseHandler()(
				tview.MouseLeftClick, tcell.NewEventMouse(tt.x, tt.y, tcell.Button1, tcell.ModNone),
				func(tview.Primitive) {},
			)

			if !slices.Equal(opened, tt.want) {
				t.Errorf("opened = %v, want %v", opened, tt.want)
			}
		})
	}
}

func TestRestyleChrome__GivesATileMenuTheNewTheme(t *testing.T) {
	keepGlobalStyle(t)
	var theme = DefaultTheme()
	var menu = newTestTileMenu(&theme, &[]string{})
	var nord = ThemePresets()[2]

	RestyleChrome(NewFloatingTileMenu("", menu), &nord)

	var screen = drawPrimitive(t, menu, testTilesWidth, testTilesHeight)
	for _, want := range []struct {
		text   string
		fg, bg tcell.Color
	}{
		{"One", nord.TitleColour, nord.BackgroundColour},
		{"Delta", nord.PrimaryTextColour, nord.BackgroundColour},
		{"letters", nord.PlaceholderTextColour, nord.BackgroundColour},
		{"? Help", nord.SecondaryTextColour, nord.BackgroundColour},
	} {
		if fg, bg := styleOf(t, screen, want.text); fg != want.fg || bg != want.bg {
			t.Errorf("%q = fg %x bg %x, want fg %x bg %x",
				want.text, fg.Hex(), bg.Hex(), want.fg.Hex(), want.bg.Hex())
		}
	}
	if fg, bg := styleOf(t, screen, "Alpha"); fg != nord.SecondaryTextColour || bg != nord.MoreContrastBackgroundColor {
		t.Errorf("selected tile = fg %x bg %x, want the colours of a selected row", fg.Hex(), bg.Hex())
	}
}

// styleOf is the colours of the first cell of the text, which can have
// characters of several bytes before it on its line
func styleOf(t *testing.T, screen tcell.SimulationScreen, text string) (fg, bg tcell.Color) {
	t.Helper()
	var cells, width, _ = screen.GetContents()
	for row, line := range screenLines(screen) {
		if before, _, found := strings.Cut(line, text); found {
			var fg, bg, _ = cells[row*width+len([]rune(before))].Style.Decompose()
			return fg, bg
		}
	}
	t.Fatalf("%q is not on the screen", text)
	return 0, 0
}

func TestFloatingTileMenu__IsAsLargeAsTheTilesInTheMiddle(t *testing.T) {
	var window = NewFloatingTileMenu("Pick", newTestTileMenu(&AppTheme{}, &[]string{}))

	drawPrimitive(t, window, 53, 21)

	if x, y, width, height := window.GetRect(); x != 10 || y != 5 || width != testTilesWidth+2 || height != testTilesHeight+2 {
		t.Errorf("window = %d,%d %dx%d", x, y, width, height)
	}
}

func TestFloatingTileMenu__StaysOnAScreenTooSmallForTheTiles(t *testing.T) {
	var window = NewFloatingTileMenu("Pick", newTestTileMenu(&AppTheme{}, &[]string{}))

	drawPrimitive(t, window, 25, 10)

	if x, y, width, height := window.GetRect(); x != 0 || y != 0 || width != 25 || height != 10 {
		t.Errorf("window = %d,%d %dx%d, want all of the screen", x, y, width, height)
	}
}

// newLargeGroupMenu has a group of 7 tiles, each 5 wide after 3 for the groups,
// and one of a single tile
func newLargeGroupMenu() *TileMenu {
	var appCtx = NewAppContext(context.Background(), tview.NewApplication(), nil, nil, &AppTheme{})
	var menu = NewTileMenu(appCtx)
	for _, name := range []string{"a1", "a2", "a3", "a4", "a5", "a6", "a7"} {
		menu.AddItem(TileMenuItem{Name: name, Group: "A"})
	}
	menu.AddItem(TileMenuItem{Name: "b1", Group: "B"})
	return menu
}

func TestTileMenu__AGroupGoesOnANewRowAfterFiveTilesOrMoreIfTheyFit(t *testing.T) {
	var tests = []struct {
		name  string
		width int
		want  []string
	}{
		{"five fit", 28, []string{" A ┃ a1┃│ a2││ a3││ a4││ a5│", "   │ a6││ a7│", " B │ b1│"}},
		{"six fit", 33, []string{" A ┃ a1┃│ a2││ a3││ a4││ a5││ a6│", "   │ a7│", " B │ b1│"}},
		{"all fit", 60, []string{" A ┃ a1┃│ a2││ a3││ a4││ a5││ a6││ a7│", " B │ b1│", ""}},
		{"four fit, so it is a list", 27, []string{"", "", ""}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var lines = screenLines(drawPrimitive(t, newLargeGroupMenu(), tt.width, 12))

			var isList = lines[0] == "     a1"
			if wantList := tt.want[0] == ""; isList != wantList {
				t.Fatalf("shown as a list = %v, want %v:\n%s", isList, wantList, strings.Join(lines, "\n"))
			}
			if got := []string{lines[1], lines[4], lines[7]}; !isList && !slices.Equal(got, tt.want) {
				t.Errorf("names =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestTileMenu__MovesDownWithinAGroupOfSeveralRows(t *testing.T) {
	var menu = newLargeGroupMenu()
	drawPrimitive(t, menu, 28, 12)

	pressMenuKeys(menu, menuRunes("lj")...)

	if got := menu.grid.selected.Name; got != "a7" {
		t.Errorf("selected = %q, want the tile below a2", got)
	}
}

func TestFloatingTileMenu__IsTallEnoughForGroupsOfSeveralRows(t *testing.T) {
	var window = NewFloatingTileMenu("Pick", newLargeGroupMenu())

	drawPrimitive(t, window, 32, 20)

	if _, _, width, height := window.GetRect(); width != 30 || height != 14 {
		t.Errorf("window = %dx%d, want 30x14", width, height)
	}
}
