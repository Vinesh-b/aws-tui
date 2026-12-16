package services

import (
	"fmt"
	"slices"
	"strings"

	"aws-tui/internal/ui/core"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type HelpView struct {
	*tview.TextView
}

func (inst *HelpView) GetLastFocusedView() tview.Primitive {
	return inst.TextView
}

func NewHelpHomeView(appCtx *core.AppContext) core.ServicePage {
	appCtx.Theme.ChangeColourScheme(tcell.NewHexColor(0x005555))
	defer appCtx.Theme.ResetGlobalStyle()

	var textView = tview.NewTextView()
	var helpNavigation = &HelpView{TextView: textView}
	helpNavigation.SetBorderPadding(1, 1, 1, 1)

	helpNavigation.SetText(helpText())
	helpNavigation.
		SetTitle("Help").
		SetTitleAlign(tview.AlignLeft).
		SetBorder(true)

	var serviceRootView = core.NewServiceRootView(string(core.HELP), appCtx)

	serviceRootView.AddAndSwitchToPage("Help Home", helpNavigation, true)

	serviceRootView.InitPageNavigation()

	return serviceRootView
}

// helpSection is a heading and its keys, each with what it does
type helpSection struct {
	heading string
	keys    [][2]string
}

// helpText lists the keys as they are bound, so it follows the key bindings
// set in the settings file
func helpText() string {
	var keys = core.APP_KEY_BINDINGS
	// both is the keys of an action and its opposite, and either two keys of
	// one action, without the keys of sequences that are turned off
	var join = func(separator string, keys ...string) string {
		return strings.Join(slices.DeleteFunc(keys, func(s string) bool { return s == "" }), separator)
	}
	var both = func(a string, b string) string { return join(" / ", a, b) }
	var either = func(a string, b string) string { return join(", ", a, b) }
	var command = func(name string) string { return core.FormatRune(keys.CommandLine) + name }
	// The key that goes to the top alone waits for the rest of its sequence
	var moveTop = core.FormatSequenceOr(keys.MoveTopSequence, core.FormatRune(keys.MovePageTopRune))
	// withMod is the runes pressed with the modifier, written as "Alt+k/j"
	var withMod = func(mod tcell.ModMask, first rune, others ...rune) string {
		var names = []string{core.FormatModRune(mod, first)}
		for _, r := range others {
			names = append(names, core.FormatRune(r))
		}
		return strings.Join(names, "/")
	}

	var sections = []helpSection{
		{"Navigation", [][2]string{
			{core.FormatKey(keys.ToggleServicesMenu), "Show or hide the services menu"},
			{withMod(tcell.ModNone, keys.MoveLeftRune, keys.MoveDownRune, keys.MoveUpRune, keys.MoveRightRune),
				"Move between the services in the services menu"},
			{core.FormatKey(keys.ToggleServicePages), "Show or hide the pages of the service"},
			{both(keys.PageBackSequence, keys.PageForwardSequence), "Go to the page on the left / right"},
			{both(core.FormatModKey(keys.HistoryModKey, keys.HistoryBack), core.FormatModKey(keys.HistoryModKey, keys.HistoryForward)),
				"Go back / forward through the pages shown"},
			{core.FormatKey(keys.HistoryBackKey), "Go back through the pages shown, except while typing text"},
			{both(core.FormatKey(keys.ViewFocusUp), core.FormatKey(keys.ViewFocusDown)), "Move to the pane above / below"},
			{both(core.FormatKey(keys.ViewFocusLeft), core.FormatKey(keys.ViewFocusRight)), "Move to the pane on the left / right"},
			{withMod(keys.ViewResizeModKey, keys.MoveUpRune, keys.MoveDownRune, keys.MoveLeftRune, keys.MoveRightRune),
				"Move the split between two panes"},
			{core.FormatModRune(keys.ViewResizeModKey, keys.ViewResizeReset), "Put the splits back"},
			{core.FormatModRune(keys.ViewResizeModKey, keys.ViewSwap), "Swap the places of two panes"},
			{core.FormatKey(keys.Escape), "Hide the floating view, such as a menu or a search"},
			{core.FormatRune(keys.Help), "Show the keys of the selected pane"},
		}},
		{"Commands", [][2]string{
			{core.FormatRune(keys.CommandLine), "Type a command; Tab completes it, Esc closes it"},
			{command("q"), "Quit"},
			{command("w [file]"), "Save the selected table to a csv file"},
			{command("<service>"), "Go to the service, such as " + command("lambda") + " or " + command("logs")},
		}},
		{"Tables", [][2]string{
			{core.FormatKey(keys.Done), "Open the selected item"},
			{core.FormatRune(keys.Reset), "Load the table again"},
			{core.FormatRune(keys.MoveDownRune) + " on the last row", "Load more rows, in tables that load them a page at a time"},
			{core.FormatKey(keys.ClearTable), "Clear the table"},
			{core.FormatRune(keys.Find), "Search the table"},
			{both(core.FormatRune(keys.NextSearch), core.FormatRune(keys.PrevSearch)), "Go to the next / previous match"},
			{both(moveTop, core.FormatRune(keys.MovePageBottomRune)), "Go to the first / last row"},
			{both(core.FormatKey(keys.TextViewPageUp), core.FormatKey(keys.TextViewPageDown)), "Go half a page up / down"},
			{both(either(core.FormatRune(keys.MoveFirstColumn), core.FormatRune(keys.MoveLineStartRune)), core.FormatRune(keys.MoveLineEndRune)),
				"Go to the first / last column"},
			{core.FormatRune(keys.TextCopy), "Copy the text of the cell"},
			{keys.OpenLinkSequence, "Open the resource of the selected ARN"},
			{core.FormatRune(keys.TableQuery), "Query the table, such as DynamoDB, the marked log groups or the logs of a trace"},
			{core.FormatRune(keys.TableScan), "Search the DynamoDB table by filters only, with a scan"},
			{core.FormatRune(keys.Follow), "Follow the log stream as new events arrive, or stop following it"},
			{core.FormatRune(keys.TimeRange), "Show the next time range: of the log events, from all time to the last 7 days, or of the X-Ray traces, from the last 5 minutes to 6 hours"},
			{core.FormatRune(keys.Filter), "Show only the events of the log stream that match a filter pattern, which is searched for on the server"},
			{core.FormatRune(keys.Sort), "Sort by the selected column, then the other way, then as loaded"},
			{core.FormatRune(keys.Mark), "Mark the log group to query with Insights"},
			{either(core.FormatRune(keys.RemoveItem), keys.RemoveItemSequence), "Unmark the log group, or delete the saved query, DynamoDB item or S3 object"},
		}},
		{"Details", [][2]string{
			{core.FormatRune(keys.TextCopy), "Copy the value of the selected row"},
			{core.FormatRune(keys.ToggleRawView), "Switch between the details and the api response as json"},
			{keys.OpenLinkSequence, "Open the resource an underlined value links to"},
		}},
		{"Text views", [][2]string{
			{withMod(tcell.ModNone, keys.MoveUpRune, keys.MoveDownRune, keys.MoveLeftRune, keys.MoveRightRune),
				"Move up, down, left, right"},
			{both(core.FormatRune(keys.TextViewWordRight), core.FormatRune(keys.TextViewWordLeft)), "Move a word forward / back"},
			{core.FormatRune(keys.MoveLineStartRune), "Move to the first character of the line that is not blank"},
			{both(core.FormatRune(keys.MoveFirstColumn), core.FormatRune(keys.MoveLineEndRune)), "Move to the start / end of the line"},
			{both(core.FormatKey(keys.TextViewPageUp), core.FormatKey(keys.TextViewPageDown)), "Move half a page up / down"},
			{both(moveTop, core.FormatRune(keys.MovePageBottomRune)), "Move to the top / bottom"},
			{core.FormatRune(keys.TextViewVisualMode), "Select text in visual mode"},
			{core.FormatRune(keys.TextViewVisualLine), "Select whole lines in visual mode"},
			{core.FormatRune(keys.TextCopy), "Copy the selected text, in visual mode"},
			{both(core.FormatRune(keys.TextCopy)+"iw", core.FormatRune(keys.TextCopy)+"aw"), "Copy the word / the word and the blanks around it"},
			{both("iw", "aw"), "Select the word / the word and the blanks around it, in visual mode"},
			{core.FormatKey(keys.Escape), "Go back to normal mode"},
		}},
		{"Text inputs", [][2]string{
			{"Arrows", "Move the cursor"},
			{"Shift+Arrows", "Select text"},
			{"Ctrl+Q", "Copy the selected text"},
		}},
	}

	var text strings.Builder
	text.WriteString("The bar at the bottom of a service shows its name and pages.\n")
	for _, section := range sections {
		fmt.Fprintf(&text, "\n%s:\n", section.heading)
		for _, key := range section.keys {
			// A sequence that is turned off has no keys to list
			if key[0] == "" {
				continue
			}
			fmt.Fprintf(&text, " %-22s %s\n", key[0], key[1])
		}
	}
	return text.String()
}
