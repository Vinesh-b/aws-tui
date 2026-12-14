package services

import (
	"aws-tui/internal/ui/core"
)

// NewServicesHomeView is the menu of the services, which is empty until they
// are added
func NewServicesHomeView(appContext *core.AppContext) *core.TileMenu {
	return core.NewTileMenu(appContext)
}
