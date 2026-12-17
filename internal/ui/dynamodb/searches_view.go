package dynamodb

import (
	"reflect"
	"slices"
	"strings"

	"aws-tui/internal/errors"
	"aws-tui/internal/settings"
	"aws-tui/internal/ui/core"

	"github.com/rivo/tview"
)

// maxRecentSearches is how many of the searches run are listed for a table
const maxRecentSearches = 20

// recentSearch is a search that was run, with the summary that describes it
type recentSearch struct {
	summary string
	search  settings.DynamoDBSearch
}

// recentSearches are the searches that were run on each table, the latest
// first. They are not written to a file, as what is searched for can be
// personal data, which is only kept when the user saves the search.
type recentSearches struct {
	tables map[string][]recentSearch
}

// add puts the search first, in place of the same one run earlier
func (inst *recentSearches) add(tableName string, run recentSearch) {
	var others = slices.DeleteFunc(slices.Clone(inst.tables[tableName]), func(other recentSearch) bool {
		return reflect.DeepEqual(other.search, run.search)
	})
	var all = append([]recentSearch{run}, others...)
	inst.tables[tableName] = all[:min(len(all), maxRecentSearches)]
}

// DynamoDBSearchesView lists the searches of a table the user saved, and those
// that were run since the app started
type DynamoDBSearchesView struct {
	*tview.Flex
	SavedTable           *core.SavedQueriesTable[settings.DynamoDBSearch]
	RecentTable          *core.SelectableTable[recentSearch]
	ErrorMessageCallback func(text string, a ...any)
	InfoMessageCallback  func(text string, a ...any)

	appCtx    *core.AppContext
	tableName string
	saved     settings.DynamoDBSearches
	recent    *recentSearches
	// saving is the search being saved, until it is kept
	saving *settings.DynamoDBSearch
}

func NewDynamoDBSearchesView(appCtx *core.AppContext) *DynamoDBSearchesView {
	var view = &DynamoDBSearchesView{
		Flex: tview.NewFlex().SetDirection(tview.FlexColumn),
		SavedTable: core.NewSavedQueriesTable(
			func(search settings.DynamoDBSearch) string { return search.Name }, appCtx,
		),
		RecentTable: core.NewSelectableTable[recentSearch](
			"Recent Searches", core.TableRow{"Search"}, appCtx,
		).SetColumnExpansion(0, 1).SetFilterColumns(0),
		ErrorMessageCallback: func(text string, a ...any) {},
		InfoMessageCallback:  func(text string, a ...any) {},
		appCtx:               appCtx,
		recent: core.KeptState(appCtx, "dynamodb.recentSearches", func() *recentSearches {
			return &recentSearches{tables: map[string][]recentSearch{}}
		}),
	}
	view.
		AddItem(view.SavedTable, 0, 1, true).
		AddItem(view.RecentTable, 0, 2, true)

	if path := appCtx.DynamoDBSearchesPath; path != "" {
		var loaded, err = settings.LoadDynamoDBSearches(path)
		if err != nil {
			appCtx.Logger.Print(err)
		}
		view.saved = loaded
	}
	view.SavedTable.SetChangedFunc(view.keepSaved)

	var runKey = core.FormatKey(core.APP_KEY_BINDINGS.RunQuery)
	view.SavedTable.HelpView.View.AddItem(runKey, "Run the search", nil)
	view.RecentTable.HelpView.View.
		AddItem("Enter", "Open the search in the form", nil).
		AddItem(runKey, "Run the search", nil)
	view.SetSelectedTable("")

	return view
}

// SetSelectedTable lists the searches of the table
func (inst *DynamoDBSearchesView) SetSelectedTable(tableName string) {
	inst.tableName = tableName
	inst.SavedTable.SetQueries(inst.saved.Tables[tableName])
	inst.showRecent()
}

func (inst *DynamoDBSearchesView) showRecent() {
	var rows []core.TableRow
	var runs = inst.recent.tables[inst.tableName]
	for _, run := range runs {
		rows = append(rows, core.TableRow{tview.Escape(run.summary)})
	}
	inst.RecentTable.SetData(rows, runs, 0)
	inst.RecentTable.Select(1, 0)
}

// SetOpenFunc sets what is called with the search that is opened
func (inst *DynamoDBSearchesView) SetOpenFunc(open func(search settings.DynamoDBSearch)) {
	inst.SavedTable.SetQuerySelectedFunc(open)
	inst.RecentTable.SetSelectedFunc(func(row, column int) {
		if row > 0 {
			open(inst.RecentTable.GetPrivateData(row, 0).search)
		}
	})
}

// SelectedSearch is the search in the selected row of the list with the focus
func (inst *DynamoDBSearchesView) SelectedSearch() (settings.DynamoDBSearch, bool) {
	if inst.RecentTable.HasFocus() {
		var row, _ = inst.RecentTable.GetTable().GetSelection()
		if row < 1 || row >= inst.RecentTable.GetTable().GetRowCount() {
			return settings.DynamoDBSearch{}, false
		}
		return inst.RecentTable.GetPrivateData(row, 0).search, true
	}
	var row, _ = inst.SavedTable.GetTable().GetSelection()
	if row < 1 || row >= inst.SavedTable.GetTable().GetRowCount() {
		return settings.DynamoDBSearch{}, false
	}
	return inst.SavedTable.GetPrivateData(row, 0), true
}

// AddRecent lists the search first in those that were run on the table
func (inst *DynamoDBSearchesView) AddRecent(summary string, search settings.DynamoDBSearch) {
	inst.recent.add(inst.tableName, recentSearch{summary: summary, search: search})
	inst.showRecent()
}

// Save keeps the search by its name. If the table has one with the name, it is
// replaced once that is confirmed.
func (inst *DynamoDBSearchesView) Save(search settings.DynamoDBSearch) {
	inst.saving = &search
	inst.SavedTable.Save(search)
}

// keepSaved writes the searches of the table to the file, and says so for one
// that was just saved, as the list is not in view then
func (inst *DynamoDBSearchesView) keepSaved(searches []settings.DynamoDBSearch) {
	var tables = map[string][]settings.DynamoDBSearch{}
	for name, others := range inst.saved.Tables {
		tables[name] = others
	}
	if len(searches) > 0 {
		tables[inst.tableName] = searches
	} else {
		delete(tables, inst.tableName)
	}
	inst.saved.Tables = tables

	var saving = inst.saving
	inst.saving = nil

	if path := inst.appCtx.DynamoDBSearchesPath; path != "" {
		if err := settings.SaveDynamoDBSearches(path, inst.saved); err != nil {
			inst.ErrorMessageCallback("%s", err.Error())
			return
		}
	}
	if saving != nil && slices.ContainsFunc(searches, func(search settings.DynamoDBSearch) bool {
		return reflect.DeepEqual(search, *saving)
	}) {
		inst.InfoMessageCallback("Saved the search %q", saving.Name)
	}
}

// Search is the search as it is entered, without a name
func (inst *DynamoDBSearchInputView) Search() settings.DynamoDBSearch {
	var search = settings.DynamoDBSearch{
		Index:      inst.GetSelectedIndexName(),
		Key:        strings.TrimSpace(inst.pkInput.GetText()),
		Attributes: strings.Join(inst.projectedAttributes(), ","),
		StrongRead: inst.readDropDown.Selected() == "strong",
		Descending: inst.isDescending(),
	}
	if inst.hasSortKey() {
		var values = append(inst.sortKeyValues(), "")
		search.SortCondition = inst.skComparator.Selected()
		search.SortValue, search.SortValue2 = values[0], values[1]
	}
	for _, filter := range inst.filters {
		if filter.IsEmpty() {
			continue
		}
		var values = []string{filter.Value1.GetText(), filter.Value2.GetText()}[:filter.valueCount()]
		values = append(values, "", "")
		search.Filters = append(search.Filters, settings.DynamoDBFilter{
			Attribute: strings.TrimSpace(filter.AttributeNameInput.GetText()),
			Type:      filter.TypeDropDown.Selected(),
			Condition: filter.ConditionDropDown.Selected(),
			Value:     strings.TrimSpace(values[0]),
			Value2:    strings.TrimSpace(values[1]),
		})
	}
	return search
}

// SetSearch enters the search in place of what the form has. It is an error if
// the table no longer has what the search needs, such as its index.
func (inst *DynamoDBSearchInputView) SetSearch(search settings.DynamoDBSearch) error {
	var position = slices.IndexFunc(inst.indexes, func(index queryIndex) bool { return index.name == search.Index })
	if position < 0 {
		return errors.NewDDBViewError(errors.InvalidOption, "The table has no index "+search.Index)
	}

	inst.Reset()
	inst.nameInput.SetText(search.Name)
	inst.indexDropDown.SetCurrentOption(position)
	inst.pkInput.SetText(search.Key)
	inst.projectedAttributesInput.SetText(search.Attributes)
	if search.StrongRead {
		inst.readDropDown.Select("strong")
	}
	if search.Descending {
		inst.orderDropDown.Select("desc")
	}
	if len(search.SortCondition) > 0 {
		if !inst.skComparator.Select(search.SortCondition) {
			return errors.NewDDBViewError(
				errors.InvalidOption, "The sort key can't be compared with "+search.SortCondition)
		}
		inst.skValues.first.SetText(search.SortValue)
		inst.skValues.second.SetText(search.SortValue2)
	}
	for _, saved := range search.Filters {
		var filter = inst.filters[len(inst.filters)-1]
		filter.AttributeNameInput.SetText(saved.Attribute)
		if !filter.TypeDropDown.Select(saved.Type) || !filter.ConditionDropDown.Select(saved.Condition) {
			return errors.NewDDBViewError(
				errors.InvalidOption, "The filter on "+saved.Attribute+" can't compare a "+saved.Type+" with "+saved.Condition)
		}
		filter.Value1.SetText(saved.Value)
		filter.Value2.SetText(saved.Value2)
	}
	return nil
}
