package athena

import (
	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/core"
)

// Service adds the service to the app
var Service = core.Service{
	Id:          core.ATHENA,
	Group:       core.DATA_GROUP,
	Icon:        "\U000F0866",
	Description: "Query data sources and databases with SQL",
	Shortcut:    '7',
	Build: func(appCtx *core.AppContext) core.ServicePage {
		return NewAthenaHomeView(appCtx, awsapi.NewAthenaApi(appCtx.GetApiClients(), appCtx.Logger))
	},
}
