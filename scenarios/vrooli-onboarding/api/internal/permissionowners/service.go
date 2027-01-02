// Package permissionowners joins every permission that a person can give to the part
// that keeps it.
package permissionowners

import (
	"github.com/vrooli/api-core/operatorsession"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/approveddependencies"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/climanifestpermissions"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/decisionpermissions"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/hosttoolpermissions"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	operatorstateapi "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/operatorstateapi"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/posturepermissions"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/safeguardpermissions"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/standinggrantpermissions"
)

// Service composes owner-defined permission providers
// around the operator-state owner API. Core authority writes still flow through
// that API's masked CAS and durable receipt transaction.
func Service() operatorstateapi.Service {
	store := installation.SettingsStore()
	owner := operatorstateapi.New(store, installation.Validate)
	enrollmentStore, _ := operatorsession.DefaultFileStore()
	return operatorstateapi.New(store, installation.Validate,
		bridgeScopePermissionProvider(), bridgeCredentialGrantPermissionProvider(),
		approvedDependencyPermissionProvider(), climanifestPermissionProvider(),
		posturepermissions.NewUpdateControl(owner), posturepermissions.NewSessionMode(enrollmentStore), posturepermissions.NewTrustPosture(owner),
		decisionpermissions.New(decisionpermissions.NewDiscoveredClient()),
		standinggrantpermissions.New(standinggrantpermissions.NewDiscoveredClient()),
		safeguardpermissions.New(owner, safeguardpermissions.NewOwnerWriter(owner), hostSafeguardPermissionInventory),
		hosttoolpermissions.New(hostToolPermissionInventory, owner, hosttoolpermissions.NewOwnerWriter(owner)),
	)
}

func climanifestPermissionProvider() *climanifestpermissions.Provider {
	root, err := installation.Catalog()
	if err != nil {
		root = ""
	}
	return climanifestpermissions.New(root)
}

func approvedDependencyPermissionProvider() *approveddependencies.PermissionProvider {
	root, err := installation.Catalog()
	if err != nil {
		root = ""
	}
	return approveddependencies.NewPermissionProvider(approveddependencies.New(root))
}
