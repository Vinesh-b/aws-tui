package cloudwatch

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/cloudwatch/cloudwatchfake"
	"aws-tui/internal/ui/core"
	"aws-tui/internal/ui/uitest"

	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
)

func newSelectedGroupsTable(groups ...string) *SelectedGroupsTable {
	var marks = NewLogGroupMarks()
	for _, group := range groups {
		marks.Add(group)
	}
	return NewSelectedGroupsTable(uitest.NewServiceContext[awsapi.CloudWatchLogsApi](), marks)
}

func TestSelectedGroupsTable__ShowsGroupsSortedByName(t *testing.T) {
	var table = newSelectedGroupsTable("/b", "/c", "/a")

	uitest.AssertTableRows(t, table, []core.TableRow{{"", "Name"}, {logGroupMarker, "/a"}, {logGroupMarker, "/b"}, {logGroupMarker, "/c"}})
}

func TestSelectedGroupsTable__EmptyShowsOnlyHeading(t *testing.T) {
	var table = newSelectedGroupsTable()

	uitest.AssertTableRows(t, table, []core.TableRow{{"", "Name"}})
}

func TestSelectedGroupsTable__MarkingSameGroupTwiceKeepsOneEntry(t *testing.T) {
	var table = newSelectedGroupsTable("/a", "/a")

	if got := table.marks.All(); !slices.Equal(got, []string{"/a"}) {
		t.Errorf("groups = %v, want [/a]", got)
	}
}

func TestSelectedGroupsTable__EmptyGroupNameIsIgnored(t *testing.T) {
	var table = newSelectedGroupsTable("")

	if got := table.marks.All(); len(got) != 0 {
		t.Errorf("groups = %v, want none", got)
	}
}

func TestSelectedGroupsTable__MarkingAGroupListsIt(t *testing.T) {
	var table = newSelectedGroupsTable("/b")

	table.marks.Add("/a")

	uitest.AssertTableRows(t, table, []core.TableRow{{"", "Name"}, {logGroupMarker, "/a"}, {logGroupMarker, "/b"}})
}

func TestSelectedGroupsTable__UnmarkKeyUnmarksTheSelectedGroup(t *testing.T) {
	var table = newSelectedGroupsTable("/a", "/b")
	table.Select(1, 0)

	uitest.PressTableRune(table, core.APP_KEY_BINDINGS.RemoveItem)

	if got := table.marks.All(); !slices.Equal(got, []string{"/b"}) {
		t.Errorf("groups = %v, want [/b]", got)
	}
	uitest.AssertTableRows(t, table, []core.TableRow{{"", "Name"}, {logGroupMarker, "/b"}})
}

func TestSelectedGroupsTable__FirstGroupIsSelectedAfterPopulate(t *testing.T) {
	var table = newSelectedGroupsTable("/b", "/a")

	if got := table.GetSelectedLogGroup(); got != "/a" {
		t.Errorf("selected group = %q, want %q", got, "/a")
	}
}

func TestSelectedGroupsTable__SelectingRowTracksSelectedGroup(t *testing.T) {
	var table = newSelectedGroupsTable("/a", "/b")

	table.Select(2, 0)

	if got := table.GetSelectedLogGroup(); got != "/b" {
		t.Errorf("selected group = %q, want %q", got, "/b")
	}
}

// withLogGroups is the table with the log groups /a to /e loaded
func withLogGroups(marked ...string) *SelectedGroupsTable {
	var table = newSelectedGroupsTable(marked...)
	table.SetLogGroups([]types.LogGroup{
		newLogGroup("/a"), newLogGroup("/b"), newLogGroup("/c"), newLogGroup("/d"), newLogGroup("/e"),
	})
	return table
}

func TestSelectedGroupsTable__MarkedGroupsAreAboveTheOthers(t *testing.T) {
	// /z is marked but isn't one of those loaded
	var table = withLogGroups("/z", "/c")

	uitest.AssertTableRows(t, table, []core.TableRow{
		{"", "Name"}, {logGroupMarker, "/c"}, {logGroupMarker, "/z"}, {"", "/a"}, {"", "/b"}, {"", "/d"}, {"", "/e"},
	})
}

func TestSelectedGroupsTable__MarkedGroupsStayAboveWhenSortedAndSearched(t *testing.T) {
	var table = withLogGroups("/b")
	table.Select(1, logGroupNameCol)

	uitest.PressTableRune(table, core.APP_KEY_BINDINGS.Sort)
	uitest.PressTableRune(table, core.APP_KEY_BINDINGS.Sort)

	uitest.AssertTableRows(t, table, []core.TableRow{
		{"", "Name ▼"}, {logGroupMarker, "/b"}, {"", "/e"}, {"", "/d"}, {"", "/c"}, {"", "/a"},
	})

	table.SetSearchText("d")

	uitest.AssertTableRows(t, table, []core.TableRow{{"", "Name ▼"}, {logGroupMarker, "/b"}, {"", "/d"}})
	if got := table.GetSelectedLogGroup(); got != "/d" {
		t.Errorf("selected group = %q, want the one found", got)
	}
}

func TestSelectedGroupsTable__MarkKeyMovesTheGroupUpAndTheCursorToTheNext(t *testing.T) {
	var table = withLogGroups()
	table.Select(3, logGroupNameCol)

	uitest.PressTableRune(table, core.APP_KEY_BINDINGS.Mark)
	uitest.PressTableRune(table, core.APP_KEY_BINDINGS.Mark)

	uitest.AssertTableRows(t, table, []core.TableRow{
		{"", "Name"}, {logGroupMarker, "/c"}, {logGroupMarker, "/d"}, {"", "/a"}, {"", "/b"}, {"", "/e"},
	})
	if got := table.GetSelectedLogGroup(); got != "/e" {
		t.Errorf("selected group = %q, want /e", got)
	}
	if title := table.GetTitle(); !strings.Contains(title, "2 marked") {
		t.Errorf("title = %q, want the marked count", title)
	}
}

func TestSelectedGroupsTable__MarkKeyOnAMarkedGroupPutsItBack(t *testing.T) {
	var table = withLogGroups("/c")
	table.Select(1, 0)

	uitest.PressTableRune(table, core.APP_KEY_BINDINGS.Mark)

	uitest.AssertTableRows(t, table, []core.TableRow{
		{"", "Name"}, {"", "/a"}, {"", "/b"}, {"", "/c"}, {"", "/d"}, {"", "/e"},
	})
}

func TestSelectedGroupsTable__UnmarkKeyOnAGroupThatIsNotMarkedDoesNothing(t *testing.T) {
	var table = withLogGroups("/a")
	table.Select(3, 0)

	uitest.PressTableRune(table, core.APP_KEY_BINDINGS.RemoveItem)

	if got := table.marks.All(); !slices.Equal(got, []string{"/a"}) {
		t.Errorf("groups = %v, want [/a]", got)
	}
	if got := table.GetSelectedLogGroup(); got != "/c" {
		t.Errorf("selected group = %q, want /c", got)
	}
}

func TestSelectedGroupsTable__ResetKeyLoadsTheGroupsAndKeepsTheMarks(t *testing.T) {
	var api = cloudwatchfake.New(cloudwatchfake.WithLogGroups(newLogGroup("/a"), newLogGroup("/b")))
	var serviceCtx = uitest.NewServiceContextWith[awsapi.CloudWatchLogsApi](api)
	var marks = NewLogGroupMarks()
	marks.Add("/b")
	var table = NewSelectedGroupsTable(serviceCtx, marks)
	uitest.RunApp(t, serviceCtx.App)

	uitest.OnUI(t, serviceCtx.App, func() { uitest.PressTableRune(table, core.APP_KEY_BINDINGS.Reset) })

	uitest.AwaitRows(t, serviceCtx.App, table, []core.TableRow{{"", "Name"}, {logGroupMarker, "/b"}, {"", "/a"}})
}

func TestSelectedGroupsTable__FailingToLoadIsReported(t *testing.T) {
	var api = cloudwatchfake.New(cloudwatchfake.WithErr(errors.New("access denied")))
	var serviceCtx = uitest.NewServiceContextWith[awsapi.CloudWatchLogsApi](api)
	var table = NewSelectedGroupsTable(serviceCtx, NewLogGroupMarks())
	var callback, received = uitest.CaptureErrors()
	table.ErrorMessageCallback = callback
	uitest.RunApp(t, serviceCtx.App)

	table.RefreshLogGroups()

	if got := uitest.AwaitError(t, received); got != "access denied" {
		t.Errorf("message = %q, want access denied", got)
	}
}
