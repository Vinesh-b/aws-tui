package athena

import (
	"context"
	"slices"
	"time"

	"aws-tui/internal/ui/core"
)

// sourcesLoadTimeout is how long the names of a picker, or the tables of a
// database, have to load, which are many pages in a large account
const sourcesLoadTimeout = 30 * time.Second

const (
	pickerLoadingText = "Loading…"
	pickerEmptyText   = "-"
)

// PickerView picks one of the names it loads, such as a database. Loading
// them again keeps the name that is picked if it is still one of them.
type PickerView struct {
	*core.DropDown
	// ErrorMessageCallback reports the names failing to load
	ErrorMessageCallback func(text string, a ...any)

	appCtx *core.AppContext
	// preferred is picked when the name picked before is not one of those
	// loaded, if it is one of them itself, and otherwise the first is
	preferred  string
	pickedFunc func(name string)
	names      []string
	// picked is the name picked last, which is kept while the names load
	picked string
	// loadId is the load under way, which tells the names of an earlier one
	// from those of the latest
	loadId  int
	loading bool
	// showing is set while the view picks a name itself
	showing bool
}

func NewPickerView(label string, preferred string, appCtx *core.AppContext) *PickerView {
	var view = &PickerView{
		DropDown:             core.NewDropDown(appCtx.Theme),
		ErrorMessageCallback: func(text string, a ...any) {},
		appCtx:               appCtx,
		preferred:            preferred,
		pickedFunc:           func(name string) {},
	}
	view.SetLabel(label)
	view.show(nil, pickerEmptyText)
	return view
}

// SetPickedFunc sets what is called with the name that is picked, by the user
// or once the names are loaded, which is empty if there are none
func (inst *PickerView) SetPickedFunc(handler func(name string)) {
	inst.pickedFunc = handler
}

// Picked is the name picked, which is empty while there is none
func (inst *PickerView) Picked() string {
	var _, name = inst.GetCurrentOption()
	return name
}

// Names are the names to pick from
func (inst *PickerView) Names() []string {
	return slices.Clone(inst.names)
}

// IsLoading is whether the names are being loaded, until which none is picked
func (inst *PickerView) IsLoading() bool {
	return inst.loading
}

// Prefer picks the name, or has it picked once the names are loaded. A name
// that is not one of those loaded is left out.
func (inst *PickerView) Prefer(name string) {
	var index = slices.Index(inst.names, name)
	if name == "" || (index < 0 && len(inst.names) > 0) {
		return
	}
	inst.picked = name
	if index >= 0 && name != inst.Picked() {
		inst.SetCurrentOption(index)
	}
}

// show puts the names in and picks one of them, without calling the picked
// func. The text is shown in place of a name when there are none.
func (inst *PickerView) show(names []string, emptyText string) {
	inst.names = names
	inst.showing = true
	defer func() { inst.showing = false }()

	inst.SetOptions(names, inst.selected)
	inst.SetTextOptions("", "", "", "", emptyText)

	var index = slices.Index(names, inst.picked)
	if index < 0 {
		index = slices.Index(names, inst.preferred)
	}
	if index < 0 && len(names) > 0 {
		index = 0
	}
	inst.SetCurrentOption(index)
}

func (inst *PickerView) selected(name string, index int) {
	if inst.showing || index < 0 {
		return
	}
	inst.picked = name
	inst.pickedFunc(name)
}

// Reset leaves nothing to pick, and drops the names still being loaded
func (inst *PickerView) Reset() {
	inst.loadId++
	inst.loading = false
	inst.show(nil, pickerEmptyText)
	inst.pickedFunc("")
}

// Load loads the names in the background, in place of those being loaded, and
// then picks one of them. There are none until then.
func (inst *PickerView) Load(load func(ctx context.Context) ([]string, error)) {
	inst.loadId++
	inst.loading = true
	inst.show(nil, pickerLoadingText)
	inst.pickedFunc("")

	// A drop down has no title for a loader to show its progress in
	var loadId = inst.loadId
	go func() {
		var ctx, cancel = context.WithTimeout(inst.appCtx.Ctx, sourcesLoadTimeout)
		defer cancel()
		var names, err = load(ctx)

		inst.appCtx.App.QueueUpdateDraw(func() {
			if loadId != inst.loadId {
				return
			}
			inst.loading = false
			if err != nil {
				inst.ErrorMessageCallback("%s", core.ErrorText(err))
			}
			inst.show(names, pickerEmptyText)
			// Failing to load them does not forget the one picked before
			if name := inst.Picked(); name != "" {
				inst.picked = name
			}
			inst.pickedFunc(inst.Picked())
		})
	}()
}
