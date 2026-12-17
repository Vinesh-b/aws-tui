package app

import (
	"slices"

	"aws-tui/internal/settings"
	"aws-tui/internal/ui/apigateway"
	"aws-tui/internal/ui/athena"
	"aws-tui/internal/ui/bedrock"
	"aws-tui/internal/ui/cloudformation"
	"aws-tui/internal/ui/cloudtrail"
	"aws-tui/internal/ui/cloudwatch"
	"aws-tui/internal/ui/cognito"
	"aws-tui/internal/ui/core"
	"aws-tui/internal/ui/dynamodb"
	"aws-tui/internal/ui/ec2"
	"aws-tui/internal/ui/eventbridge"
	"aws-tui/internal/ui/iam"
	"aws-tui/internal/ui/kms"
	"aws-tui/internal/ui/lambda"
	"aws-tui/internal/ui/route53"
	"aws-tui/internal/ui/s3"
	"aws-tui/internal/ui/secretsmanager"
	"aws-tui/internal/ui/services"
	"aws-tui/internal/ui/sfn"
	"aws-tui/internal/ui/sns"
	"aws-tui/internal/ui/sqs"
	"aws-tui/internal/ui/ssm"
	"aws-tui/internal/ui/transfer"
	"aws-tui/internal/ui/vpc"
	"aws-tui/internal/ui/waf"
	"aws-tui/internal/ui/xray"
	"context"
	"fmt"
	"log"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/arn"
	"github.com/aws/smithy-go/logging"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type PageName = string

const (
	HOME_PAGE             PageName = "Services"
	SELECTED_SERVICE      PageName = "ServiceHome"
	FLOATING_SERVICE_LIST PageName = "FloatingServices"
)

type DebugLogView struct {
	*tview.TextView
}

func (inst *DebugLogView) GetLastFocusedView() tview.Primitive {
	return inst.TextView
}

const maxDebugLogLines = 5000

// NewDebugLogView follows the end of the log as lines arrive until the user
// scrolls up, and G follows again. The logger writes from background
// goroutines, so redraws are queued to the app.
func NewDebugLogView(app *tview.Application) *DebugLogView {
	var textView = tview.NewTextView().
		SetWordWrap(false).
		SetMaxLines(maxDebugLogLines).
		SetChangedFunc(func() { app.QueueUpdateDraw(func() {}) })
	textView.ScrollToEnd()

	return &DebugLogView{TextView: textView}
}

type ServiceItem struct {
	MainText      string
	SecondaryText string
	Shortcut      rune
	ServicePage   core.ServicePage
	// Build creates the page again, with new api objects and the current theme.
	// It is nil for pages that can be neither.
	Build func() core.ServicePage
	// HoldsAwsData is true for pages that must be built again when the api
	// clients change. Pages that are only built again for a new theme leave it
	// false, so switching profile does not replace the page being used.
	HoldsAwsData bool
	// Aliases are short commands for the page, beside its name
	Aliases []string
	// Group is the heading of the page in the services menu. Pages of the app
	// itself have none.
	Group string
	// TileName is a shorter name for the tile in the services menu, which is
	// MainText if it is empty
	TileName string
}

func newServiceItem(
	mainText string, secondaryText string, shortcut rune, build func() core.ServicePage,
) *ServiceItem {
	return &ServiceItem{
		MainText: mainText, SecondaryText: secondaryText, Shortcut: shortcut,
		ServicePage: build(), Build: build, HoldsAwsData: true,
	}
}

// themedServiceItem is a page that holds no data from AWS but takes its colours
// from the theme, so it is built again when the theme changes.
func themedServiceItem(
	mainText string, secondaryText string, shortcut rune, build func() core.ServicePage,
) *ServiceItem {
	return &ServiceItem{
		MainText: mainText, SecondaryText: secondaryText, Shortcut: shortcut,
		ServicePage: build(), Build: build,
	}
}

func staticServiceItem(
	mainText string, secondaryText string, shortcut rune, page core.ServicePage,
) *ServiceItem {
	return &ServiceItem{
		MainText: mainText, SecondaryText: secondaryText, Shortcut: shortcut,
		ServicePage: page,
	}
}

// rebuildServicePages replaces every page that holds AWS data with a new one,
// which drops what was loaded and the caches of its api objects.
func rebuildServicePages(pages *tview.Pages, items []*ServiceItem) {
	rebuildPages(pages, items, func(item *ServiceItem) bool { return item.HoldsAwsData })
}

// rebuildThemedPages replaces every page that can be built again, so they take
// the colours of the current theme.
func rebuildThemedPages(pages *tview.Pages, items []*ServiceItem) {
	rebuildPages(pages, items, func(item *ServiceItem) bool { return true })
}

func rebuildPages(pages *tview.Pages, items []*ServiceItem, include func(*ServiceItem) bool) {
	var visible = map[string]bool{}
	for _, name := range pages.GetPageNames(true) {
		visible[name] = true
	}

	for _, item := range items {
		if item.Build == nil || !include(item) {
			continue
		}
		if closer, ok := item.ServicePage.(interface{ Close() }); ok {
			closer.Close()
		}
		item.ServicePage = item.Build()
		pages.RemovePage(item.MainText)
		pages.AddPage(item.MainText, item.ServicePage, true, visible[item.MainText])
		// Service pages sit below the floating service list and the home page
		pages.SendToBack(item.MainText)
	}

	// Removing the only visible page makes the last page visible, which is the
	// home page, so put the visibility of every page back as it was
	for _, name := range pages.GetPageNames(false) {
		if visible[name] {
			pages.ShowPage(name)
		} else {
			pages.HidePage(name)
		}
	}
}

// navigator shows the service pages and keeps the history of the pages shown
type navigator struct {
	app     *tview.Application
	pages   *tview.Pages
	items   []*ServiceItem
	history *core.NavigationHistory
}

const navigationHistoryLimit = 100

func newNavigator(app *tview.Application, pages *tview.Pages, items []*ServiceItem) *navigator {
	return &navigator{app, pages, items, core.NewNavigationHistory(navigationHistoryLimit)}
}

func (inst *navigator) find(service string) (*ServiceItem, bool) {
	for _, item := range inst.items {
		if item.MainText == service {
			return item, true
		}
	}
	return nil, false
}

func locationOf(item *ServiceItem) core.Location {
	var location = core.Location{Service: item.MainText}
	if paged, ok := item.ServicePage.(core.PagedServicePage); ok {
		location.Page = paged.CurrentServicePage()
	}
	return location
}

// current is the location of the service in front, which is false when no
// service is, such as on the home page
func (inst *navigator) current() (core.Location, bool) {
	var name, _ = inst.pages.GetFrontPage()
	if item, ok := inst.find(name); ok {
		return locationOf(item), true
	}
	return core.Location{}, false
}

// recordPages keeps the pages shown in the page of the service, while the
// service is the one in front
func (inst *navigator) recordPages(item *ServiceItem, page core.ServicePage) {
	var paged, ok = page.(core.PagedServicePage)
	if !ok {
		return
	}
	paged.SetServicePageChangedFunc(func(name string) {
		if front, _ := inst.pages.GetFrontPage(); front == item.MainText {
			inst.history.Visit(core.Location{Service: item.MainText, Page: name})
		}
	})
}

// watch records the pages shown in the page of the service, and in the pages
// that replace it when it is built again
func (inst *navigator) watch(item *ServiceItem) {
	inst.recordPages(item, item.ServicePage)
	if build := item.Build; build != nil {
		item.Build = func() core.ServicePage {
			var page = build()
			inst.recordPages(item, page)
			return page
		}
	}
}

// movePage shows the page offset from the one shown, in the service in front
func (inst *navigator) movePage(offset int) {
	var name, _ = inst.pages.GetFrontPage()
	if item, ok := inst.find(name); ok {
		if paged, ok := item.ServicePage.(core.PagedServicePage); ok {
			paged.MoveServicePage(offset)
		}
	}
}

// showService switches to the service, on the page it was left on
func (inst *navigator) showService(item *ServiceItem) {
	inst.pages.SwitchToPage(item.MainText)
	inst.app.SetFocus(item.ServicePage.GetLastFocusedView())
	inst.history.Visit(locationOf(item))
}

// showServicePage switches to the service on the page, which is the only visit
// recorded, not the page the service was left on
func (inst *navigator) showServicePage(item *ServiceItem, page string) {
	inst.history.WithoutRecording(func() {
		inst.pages.SwitchToPage(item.MainText)
		if paged, ok := item.ServicePage.(core.PagedServicePage); ok {
			paged.ShowServicePage(page)
		}
		inst.app.SetFocus(item.ServicePage.GetLastFocusedView())
	})
	inst.history.Visit(locationOf(item))
}

// openResource switches to the page of the service of the resource and opens
// it there. Going back returns to where the link was opened from.
func (inst *navigator) openResource(resource arn.ARN) error {
	for _, item := range inst.items {
		var opener, ok = item.ServicePage.(core.ResourceOpener)
		if !ok || !opener.OpensArn(resource) {
			continue
		}
		// The service is shown on the page it was left on before the
		// resource is opened, which is not a page that was looked at
		inst.history.WithoutRecording(func() {
			inst.pages.SwitchToPage(item.MainText)
			opener.OpenResource(resource)
		})
		inst.app.SetFocus(item.ServicePage.GetLastFocusedView())
		inst.history.Visit(locationOf(item))
		return nil
	}
	return fmt.Errorf("can't open %s resources", resource.Service)
}

// openLogsQuery switches to the page of the service that runs Logs Insights
// queries and runs the query there. Going back returns to where it was opened
// from.
func (inst *navigator) openLogsQuery(query core.LogsQuery) error {
	for _, item := range inst.items {
		var opener, ok = item.ServicePage.(core.LogsQueryOpener)
		if !ok {
			continue
		}
		inst.history.WithoutRecording(func() {
			inst.pages.SwitchToPage(item.MainText)
			opener.OpenLogsQuery(query)
		})
		inst.app.SetFocus(item.ServicePage.GetLastFocusedView())
		inst.history.Visit(locationOf(item))
		return nil
	}
	return fmt.Errorf("can't open Logs Insights queries")
}

// canOpenResource is true if a service page can show the resource
func (inst *navigator) canOpenResource(resource arn.ARN) bool {
	return slices.ContainsFunc(inst.items, func(item *ServiceItem) bool {
		var opener, ok = item.ServicePage.(core.ResourceOpener)
		return ok && opener.OpensArn(resource)
	})
}

// show shows the location without it being a new visit. It is false if the
// service is no longer in the app.
func (inst *navigator) show(location core.Location) bool {
	var item, ok = inst.find(location.Service)
	if !ok {
		return false
	}
	inst.history.WithoutRecording(func() {
		inst.pages.SwitchToPage(item.MainText)
		if paged, ok := item.ServicePage.(core.PagedServicePage); ok && location.Page != "" {
			paged.ShowServicePage(location.Page)
		}
		inst.app.SetFocus(item.ServicePage.GetLastFocusedView())
	})
	return true
}

func (inst *navigator) Back() bool {
	var location, ok = inst.history.Back()
	return ok && inst.show(location)
}

func (inst *navigator) Forward() bool {
	var location, ok = inst.history.Forward()
	return ok && inst.show(location)
}

// restart starts the history again from the service in front, for when the
// pages it held were built again
func (inst *navigator) restart() {
	if location, ok := inst.current(); ok {
		inst.history.Restart(location)
	} else {
		inst.history.Clear()
	}
}

// awsServices are the services of AWS in the app, in the order of the services
// menu, where each group starts a row. A service is added by listing what its
// package gives here.
var awsServices = []core.Service{
	lambda.Service,
	ec2.Service,
	bedrock.Service,
	cloudformation.Service,
	ssm.Service,
	dynamodb.Service,
	s3.Service,
	athena.Service,
	transfer.Service,
	sfn.Service,
	eventbridge.Service,
	sqs.Service,
	sns.Service,
	cloudwatch.LogsService,
	cloudwatch.AlarmsService,
	cloudwatch.MetricsService,
	xray.Service,
	cloudtrail.Service,
	vpc.Service,
	route53.Service,
	apigateway.Service,
	waf.Service,
	iam.Service,
	kms.Service,
	secretsmanager.Service,
	cognito.Service,
}

// withAliases gives the item short commands, beside its name
func withAliases(item *ServiceItem, aliases ...string) *ServiceItem {
	item.Aliases = aliases
	return item
}

// withTileName gives the item a shorter name in the services menu
func withTileName(item *ServiceItem, name string) *ServiceItem {
	item.TileName = name
	return item
}

// awsServiceItem is the item of a service, whose page holds data from AWS
func awsServiceItem(service core.Service, appCtx *core.AppContext) *ServiceItem {
	var item = newServiceItem(
		service.Icon+" "+string(service.Id), service.Description, service.Shortcut,
		func() core.ServicePage { return service.Build(appCtx) },
	)
	item.Aliases = service.Aliases
	item.Group = string(service.Group)
	if service.ShortName != "" {
		item.TileName = service.Icon + " " + service.ShortName
	}
	return item
}

type appOptions struct {
	settingsPath       string
	pollSessionAtStart bool
	copyToSystem       func(text string) error
	profile            string
	startCommand       string
	readOnly           bool
	tasks              *core.BackgroundTasks
	standardLog        *log.Logger
}

// Option changes how the application is created.
type Option func(*appOptions)

// WithTasks runs what has to end before the program exits in the tasks, so that
// they can be waited for once the app has stopped
func WithTasks(tasks *core.BackgroundTasks) Option {
	return func(options *appOptions) { options.tasks = tasks }
}

// WithStandardLog makes the logger write to the debug logs of the app. Modules
// that log to the default logger would write over the screen otherwise.
func WithStandardLog(logger *log.Logger) Option {
	return func(options *appOptions) { options.standardLog = logger }
}

// WithReadOnly makes the app refuse everything that could change something in
// the account, whichever profile or region is switched to. The status bars
// show that it is read-only.
func WithReadOnly() Option {
	return func(options *appOptions) { options.readOnly = true }
}

// WithSettingsFile keeps the settings the user chooses, such as the theme, in the
// file. They are read when the application is created and written when they
// change. Without it nothing is read or written.
func WithSettingsFile(path string) Option {
	return func(options *appOptions) { options.settingsPath = path }
}

// WithSessionPollAtStart shows the session details as soon as a service is
// opened, instead of after the first poll interval. It is left out of tests so
// they do not look up the credentials.
func WithSessionPollAtStart() Option {
	return func(options *appOptions) { options.pollSessionAtStart = true }
}

// WithSystemClipboard copies to the function in place of the clipboard of the
// system, such as in tests, which should leave the clipboard of the user alone
func WithSystemClipboard(copy func(text string) error) Option {
	return func(options *appOptions) { options.copyToSystem = copy }
}

// WithProfile names the profile the config was loaded with, which the app shows
func WithProfile(profile string) Option {
	return func(options *appOptions) { options.profile = profile }
}

// WithStartCommand runs the command, such as "logs streams", as if it was
// typed in the command line once the app is created
func WithStartCommand(command string) Option {
	return func(options *appOptions) { options.startCommand = command }
}

// settingsStore keeps the settings the user chooses, and saves them in the
// settings file when the app has one. It is only used on the UI goroutine.
type settingsStore struct {
	path  string
	saved settings.Settings
}

func (inst *settingsStore) Settings() settings.Settings {
	return inst.saved
}

func (inst *settingsStore) Update(change func(saved *settings.Settings)) error {
	change(&inst.saved)
	if inst.path == "" {
		return nil
	}
	return settings.Save(inst.path, inst.saved)
}

// rebuildPagesForKeys replaces every page that can be built again but the one
// the keys were changed on, so the pages take the new keys
func rebuildPagesForKeys(pages *tview.Pages, items []*ServiceItem, changedOn *ServiceItem) {
	rebuildPages(pages, items, func(item *ServiceItem) bool { return item != changedOn })
}

// loadSettings reads the saved settings. Problems with them are returned to be
// logged, since the app still starts, with the defaults for what is missing.
func loadSettings(path string) (settings.Settings, []error) {
	if path == "" {
		return settings.Settings{}, nil
	}

	var saved, err = settings.Load(path)
	if err != nil {
		return settings.Settings{}, []error{err}
	}

	return saved, nil
}

func CreateApplication(
	ctx context.Context, config aws.Config, version string, opts ...Option,
) *tview.Application {
	var app, _ = newApplication(ctx, config, version, opts...)
	return app
}

// newApplication is the application with its context, which holds the api
// clients its pages are built with
func newApplication(
	ctx context.Context, config aws.Config, version string, opts ...Option,
) (*tview.Application, *core.AppContext) {
	var options appOptions
	for _, opt := range opts {
		opt(&options)
	}

	var saved, problems = loadSettings(options.settingsPath)

	// Before any view is built, as views list their keys in their help.
	problems = append(problems, core.ApplyKeyBindingOverrides(saved.Keys)...)

	var appTheme = core.DefaultTheme()
	if saved.Theme != "" {
		if preset, ok := core.FindThemePreset(saved.Theme); ok {
			appTheme = preset
		} else {
			problems = append(problems, fmt.Errorf("unknown theme %q in the settings file", saved.Theme))
		}
	}

	appTheme.ResetGlobalStyle()

	var (
		app           = tview.NewApplication()
		errorTextArea = NewDebugLogView(app)
		inAppLogger   = log.New(
			errorTextArea,
			log.Default().Prefix(),
			log.Default().Flags(),
		)
		appContext = core.NewAppContext(ctx, app, &config, inAppLogger, &appTheme)
	)
	appContext.PollSessionAtStart = options.pollSessionAtStart
	// Before the pages are built, as their apis keep the clients they get
	appContext.SetReadOnly(options.readOnly)
	if options.copyToSystem != nil {
		appContext.SetSystemClipboard(options.copyToSystem)
	}
	var store = &settingsStore{path: options.settingsPath, saved: saved}
	if options.standardLog != nil {
		options.standardLog.SetOutput(errorTextArea)
	}
	if options.tasks != nil {
		appContext.Tasks = options.tasks
	}
	appContext.DownloadDir = saved.Files.DownloadDir
	appContext.QueriesPath = settings.QueriesPath(options.settingsPath)
	appContext.AthenaQueriesPath = settings.AthenaQueriesPath(options.settingsPath)
	appContext.DynamoDBSearchesPath = settings.DynamoDBSearchesPath(options.settingsPath)

	for _, problem := range problems {
		inAppLogger.Print(problem)
	}

	config.Logger = logging.StandardLogger{Logger: inAppLogger}
	// The api clients must log to the in-app view; SDK warnings written to the
	// terminal would shift the whole screen.
	appContext.ResetApiClients(config, options.profile)

	var serviceViews []*ServiceItem
	for _, service := range awsServices {
		serviceViews = append(serviceViews, awsServiceItem(service, appContext))
	}
	serviceViews = append(serviceViews,
		themedServiceItem("󰘥 "+string(core.HELP), "Help docs on how to use this app", rune('?'), func() core.ServicePage {
			return services.NewHelpHomeView(appContext)
		}),
		themedServiceItem(" "+string(core.SETTINGS), "Configure and tweak the app", rune('s'), func() core.ServicePage {
			return services.NewSettingsView(appContext, store)
		}),
		staticServiceItem(" "+string(core.DEBUG_LOGS), "View debug logs", rune('0'),
			errorTextArea,
		),
		withTileName(withAliases(themedServiceItem(" "+string(core.PROFILE_SELECTION), "AWS Profile selection", rune('p'), func() core.ServicePage {
			return services.NewProfileSelectionView(appContext)
		}), "profile"), " Profile"),
		withTileName(withAliases(themedServiceItem(" "+string(core.REGION_SELECTION), "AWS Region selection", rune('r'), func() core.ServicePage {
			return services.NewRegionSelectionView(appContext)
		}), "region"), " Region"),
	)

	errorTextArea.
		SetBorder(true).
		SetTitle("Logs").
		SetTitleAlign(tview.AlignLeft)

	var servicesList = services.NewServicesHomeView(appContext)
	var versionView = tview.NewTextView().
		SetText(version).
		SetTextColor(tcell.ColorGrey)
	var flexLanding = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(servicesList, 0, 1, true).
		AddItem(versionView, 1, 0, false)
	flexLanding.SetBorder(true)

	var pages = tview.NewPages()
	var serviceListHidden = false
	var nav = newNavigator(app, pages, serviceViews)
	var sequencer = core.NewKeySequencer(appContext)

	for _, item := range serviceViews {
		var name = item.MainText
		pages.AddPage(name, item.ServicePage, true, true)
		servicesList.AddItem(core.TileMenuItem{
			Name:        name,
			Description: item.SecondaryText,
			TileName:    item.TileName,
			Group:       item.Group,
			Shortcut:    item.Shortcut,
			Selected: func() {
				nav.showService(item)
				serviceListHidden = true
			},
		})

		nav.watch(item)
	}

	// Links in one service open the resource in the page of its service
	appContext.SetResourceOpener(func(resource arn.ARN) error {
		if err := nav.openResource(resource); err != nil {
			return err
		}
		serviceListHidden = true
		return nil
	}, nav.canOpenResource)

	// Other services query their logs with Insights in the page of the logs
	appContext.SetLogsQueryOpener(func(query core.LogsQuery) error {
		if err := nav.openLogsQuery(query); err != nil {
			return err
		}
		serviceListHidden = true
		return nil
	})

	var floatingServices = core.NewFloatingTileMenu("Quick select", servicesList)

	var commandLine = core.NewCommandLine(appContext, pages)
	var appCommands = &commands{
		items:  serviceViews,
		appCtx: appContext,
		line:   commandLine,
		show: func(item *ServiceItem, page string) {
			if page == "" {
				nav.showService(item)
			} else {
				nav.showServicePage(item, page)
			}
			serviceListHidden = true
		},
		quit: app.Stop,
	}
	commandLine.SetRunFunc(appCommands.Run)

	// gt and gT change the page of the service in front, not of one behind
	// the services menu
	sequencer.SetMovePageFunc(func(offset int) {
		if serviceListHidden {
			nav.movePage(offset)
		}
	})
	commandLine.SetCompleteFunc(appCommands.Complete)

	pages.
		AddPage(FLOATING_SERVICE_LIST, floatingServices, true, true).
		AddAndSwitchToPage(HOME_PAGE, flexLanding, true)

	var lastFocus = app.GetFocus()
	app.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		event = core.NormalizeKeyEvent(event)
		if event = sequencer.HandleEvent(event, app.GetFocus()); event == nil {
			return nil
		}
		if event = commandLine.HandleEvent(event, app.GetFocus()); event == nil {
			return nil
		}
		var hideServiceListFunc = func() {
			pages.HidePage(FLOATING_SERVICE_LIST)
			app.SetFocus(lastFocus)
			serviceListHidden = true

		}

		// It comes before the keys with the history modifier, which could be
		// Ctrl and then take it
		if event.Key() == core.APP_KEY_BINDINGS.HistoryBackKey && !core.TypesText(app.GetFocus()) {
			if nav.Back() {
				serviceListHidden = true
			}
			return nil
		}

		if event.Modifiers() == core.APP_KEY_BINDINGS.HistoryModKey {
			var moved bool
			switch event.Key() {
			case core.APP_KEY_BINDINGS.HistoryBack:
				moved = nav.Back()
			case core.APP_KEY_BINDINGS.HistoryForward:
				moved = nav.Forward()
			default:
				return event
			}
			if moved {
				serviceListHidden = true
			}
			return nil
		}

		switch event.Key() {
		case core.APP_KEY_BINDINGS.Escape:
			if !serviceListHidden && servicesList.IsEscapable() {
				hideServiceListFunc()
				return nil
			}
		case core.APP_KEY_BINDINGS.ToggleServicesMenu:
			if serviceListHidden {
				lastFocus = app.GetFocus()
				pages.ShowPage(FLOATING_SERVICE_LIST)
				app.SetFocus(servicesList)
			} else {
				pages.HidePage(FLOATING_SERVICE_LIST)
				app.SetFocus(lastFocus)
			}
			serviceListHidden = !serviceListHidden
		}
		return event
	})

	appContext.OnApiClientsReset(func() {
		rebuildServicePages(pages, serviceViews)
		nav.restart()
	})

	// Views take their colours when they are built, so the pages are built
	// again for a new theme. The views that stay, as they hold the log or
	// are used to switch pages, are given the colours of the theme.
	appContext.OnThemeChanged(func() {
		if err := store.Update(func(saved *settings.Settings) { saved.Theme = appContext.Theme.Name }); err != nil {
			appContext.Logger.Print(err)
		}

		rebuildThemedPages(pages, serviceViews)

		var theme = appContext.Theme
		pages.SetBackgroundColor(theme.BackgroundColour)
		core.RestyleChrome(floatingServices, theme)
		core.RestyleChrome(flexLanding, theme)
		core.RestyleChrome(errorTextArea.TextView, theme)
		commandLine.Restyle(theme)
		versionView.SetTextColor(tcell.ColorGrey)

		// The page the theme was picked on has been replaced
		if name, _ := pages.GetFrontPage(); serviceListHidden {
			for _, item := range serviceViews {
				if item.MainText == name {
					app.SetFocus(item.ServicePage.GetLastFocusedView())
				}
			}
		}
	})

	// Views take some keys when they are built, so the pages are built again
	// for a new key, but the settings, where the key was changed, which
	// shows the new keys itself
	appContext.OnKeyBindingsChanged(func() {
		for _, item := range serviceViews {
			if serviceName(item) == string(core.SETTINGS) {
				rebuildPagesForKeys(pages, serviceViews, item)
			}
		}
	})

	// Copied text is sent to the terminal too, which is reached through the
	// screen the app draws on
	app.SetBeforeDrawFunc(func(screen tcell.Screen) bool {
		appContext.SetTerminal(screen)
		return false
	})

	app.SetRoot(pages, true)
	if options.startCommand != "" {
		appCommands.Run(options.startCommand, nil)
	}
	return app, appContext
}
