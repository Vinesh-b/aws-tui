package core

// NoShortcut is the shortcut of a service that has none in the services menu
const NoShortcut rune = '󰯉'

// ServiceGroup is the heading a service is shown under in the services menu
type ServiceGroup string

const (
	COMPUTE_GROUP ServiceGroup = "Compute"
	DATA_GROUP    ServiceGroup = "Data"
	EVENTS_GROUP  ServiceGroup = "Events"
	OBSERVE_GROUP ServiceGroup = "Observe"
	NETWORK_GROUP ServiceGroup = "Network"
	SECURE_GROUP  ServiceGroup = "Secure"
)

// Service is how a service is added to the app: its package gives one of these
// and the app lists it. Everything the app needs to show the service in the
// services menu, go to it with a command and build its page is here.
type Service struct {
	// Id is the name of the service, which is also its command in lower case
	// without spaces
	Id ViewId
	// ShortName is shown on the tile of the service in place of the Id, which is
	// used if it is empty
	ShortName string
	// Group is the heading of the service in the services menu
	Group ServiceGroup
	// Icon is shown before the name in the services menu
	Icon string
	// Description is shown for the selected service in the services menu
	Description string
	// Shortcut is the key that opens the service from the services menu, which
	// is NoShortcut for none
	Shortcut rune
	// Aliases are short commands for the service, beside its name
	Aliases []string
	// Build creates the page of the service with new api objects, which use the
	// api clients the app context has at the time. It is called again when the
	// clients or the theme change.
	Build func(appCtx *AppContext) ServicePage
}
