package core

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// maxPathCompletions keeps the list of a large directory to what is useful
const maxPathCompletions = 100

// tabKeyTaker is a view that uses the tab key itself while it has the focus,
// so the key does not switch the tab the view is in
type tabKeyTaker interface {
	TakesTabKey() bool
}

// PathInput is an input for the path of a local file, which Tab completes as a
// shell does
type PathInput struct {
	*InputField
	// completions are the paths in the list under the input, which is closed
	// when there are none
	completions []string
	// listAll lists the working directory for an empty path, which is only done
	// when it is asked for
	listAll bool
}

func NewPathInput(appCtx *AppContext) *PathInput {
	var theme = appCtx.Theme
	var view = &PathInput{InputField: NewInputField(theme)}

	view.SetAutocompleteStyles(
		theme.ContrastBackgroundColor,
		tcell.StyleDefault.Foreground(theme.PrimaryTextColour).Background(theme.ContrastBackgroundColor),
		theme.GetFocusFormItemStyle(),
	)
	// Names of files can hold what looks like a tag
	view.SetAutocompleteUseTags(false)
	view.SetAutocompleteFunc(func(text string) []string {
		view.completions = nil
		if text != "" || view.listAll {
			view.completions = completePath(text)
		}
		return view.completions
	})
	view.SetAutocompletedFunc(func(_ string, index int, source int) bool {
		if source == tview.AutocompletedNavigate || index < 0 || index >= len(view.completions) {
			return false
		}
		// The list is made again for the new text, which goes on into a
		// directory, and is closed for a file
		view.SetText(view.completions[index])
		return false
	})
	view.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Key() {
		case tcell.KeyEscape:
			view.completions = nil
		case tcell.KeyTab:
			if len(view.completions) == 0 {
				// Down opens the list
				view.listAll = true
				return tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone)
			}
		}
		view.listAll = false
		return event
	})

	return view
}

func (inst *PathInput) TakesTabKey() bool { return true }

// Blur closes the list, as the input under it does
func (inst *PathInput) Blur() {
	inst.completions = nil
	inst.InputField.Blur()
}

// MouseHandler gives the focus to this view and not to the one inside it,
// which would not be known to take the tab key
func (inst *PathInput) MouseHandler() func(
	action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive),
) (bool, tview.Primitive) {
	var handle = inst.InputField.MouseHandler()
	return func(
		action tview.MouseAction, event *tcell.EventMouse, setFocus func(p tview.Primitive),
	) (bool, tview.Primitive) {
		return handle(action, event, func(tview.Primitive) { setFocus(inst) })
	}
}

// completePath lists the paths that start with the text, which keep the way it
// is written, such as a leading ~. Directories end with a separator. Hidden
// files are only listed once their dot is typed. A path that is complete has
// nothing to list.
func completePath(text string) []string {
	var dir, prefix = filepath.Split(text)
	if text == "~" {
		return []string{"~" + string(filepath.Separator)}
	}

	var resolved = "."
	if dir != "" {
		var err error
		if resolved, err = ResolvePath(dir); err != nil {
			return nil
		}
	}
	var entries, err = os.ReadDir(resolved)
	if err != nil {
		return nil
	}

	var paths []string
	for _, entry := range entries {
		var name = entry.Name()
		if !strings.HasPrefix(name, prefix) || (strings.HasPrefix(name, ".") && prefix == "") {
			continue
		}
		var path = dir + name
		// Follows links, which the entry does not
		if info, err := os.Stat(filepath.Join(resolved, name)); err == nil && info.IsDir() {
			path += string(filepath.Separator)
		}
		paths = append(paths, path)
		if len(paths) == maxPathCompletions {
			break
		}
	}
	if len(paths) == 1 && paths[0] == text {
		return nil
	}
	return paths
}
