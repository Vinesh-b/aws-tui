package app

import (
	"testing"

	"aws-tui/internal/ui/core"
	"aws-tui/internal/ui/uitest"

	"github.com/gdamore/tcell/v2"
)

func TestAwsServices__AreAllInAGroup(t *testing.T) {
	for _, service := range awsServices {
		if service.Group == "" {
			t.Errorf("%s has no group in the services menu", service.Id)
		}
	}
}

func TestCreateApplication__ServicesMenuShowsTilesWithIconsAndOpensThem(t *testing.T) {
	var tuiApp, screen = startApp(t)
	uitest.OnUI(t, tuiApp, func() { screen.SetSize(120, 30) })
	tuiApp.QueueEvent(tcell.NewEventResize(120, 30))
	// The last tile of the widest group, and the line below the tiles
	uitest.AwaitScreenText(t, tuiApp, screen, "│ "+awsServices[4].Icon+" Systems Manager│")
	uitest.AwaitScreenText(t, tuiApp, screen, "Lambda: Lambdas and logs")
	uitest.AwaitScreenText(t, tuiApp, screen, "test-version")

	// Down to the first tile of the groups below, to the logs
	typeRunes(tuiApp, "jjj")
	uitest.AwaitScreenText(t, tuiApp, screen, "CloudWatch Logs: Log groups, streams and Insights queries")
	pressEnter(tuiApp)
	uitest.AwaitScreenText(t, tuiApp, screen, "Log Group Details")

	tuiApp.QueueEvent(tcell.NewEventKey(core.APP_KEY_BINDINGS.ToggleServicesMenu, 0, tcell.ModNone))
	uitest.AwaitScreenText(t, tuiApp, screen, "Quick select")
	uitest.AwaitScreenText(t, tuiApp, screen, "┃ "+awsServices[13].Icon+" CW Logs")
}

func TestCreateApplication__ServicesMenuSearchOpensTheBestMatch(t *testing.T) {
	var tuiApp, screen = startApp(t)
	uitest.OnUI(t, tuiApp, func() { screen.SetSize(120, 30) })
	tuiApp.QueueEvent(tcell.NewEventResize(120, 30))
	uitest.AwaitScreenText(t, tuiApp, screen, "Lambda: Lambdas and logs")

	typeRunes(tuiApp, string(core.APP_KEY_BINDINGS.Find)+"settings")
	uitest.AwaitScreenText(t, tuiApp, screen, "Settings: Configure and tweak the app")
	// The first closes the search, the second opens the tile
	pressEnter(tuiApp)
	pressEnter(tuiApp)

	awaitInUse(t, tuiApp, screen, "Default")
}
