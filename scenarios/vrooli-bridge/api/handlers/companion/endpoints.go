package companion

import (
	companionconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion/companionv1connect"
	"vrooli-bridge/internal/module"
)

var Endpoints = []module.EndpointDescriptor{
	{ID: "companion_install", Path: companionconnect.CompanionServiceInstallProcedure, Method: "POST", Summary: "Install a listed background program", Category: "companion"},
	{ID: "companion_inspect", Path: companionconnect.CompanionServiceInspectProcedure, Method: "POST", Summary: "Inspect a listed background program", Category: "companion"},
	{ID: "companion_upgrade", Path: companionconnect.CompanionServiceUpgradeProcedure, Method: "POST", Summary: "Upgrade a listed background program", Category: "companion"},
	{ID: "companion_revoke", Path: companionconnect.CompanionServiceRevokeProcedure, Method: "POST", Summary: "Revoke a listed background program", Category: "companion"},
	{ID: "companion_remove", Path: companionconnect.CompanionServiceRemoveProcedure, Method: "POST", Summary: "Remove a listed background program", Category: "companion"},
}
