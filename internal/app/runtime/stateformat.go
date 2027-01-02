package runtimeapp

import (
	"fmt"

	"github.com/vrooli/vrooli/internal/agentsession"
	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/applist"
	"github.com/vrooli/vrooli/internal/artifactlease"
	"github.com/vrooli/vrooli/internal/baselinefloor"
	"github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/cloudtarget"
	"github.com/vrooli/vrooli/internal/coreactivation"
	"github.com/vrooli/vrooli/internal/gocache"
	"github.com/vrooli/vrooli/internal/hostsession"
	"github.com/vrooli/vrooli/internal/hostwatchdog"
	"github.com/vrooli/vrooli/internal/hostwireless"
	"github.com/vrooli/vrooli/internal/lifecycle/retainedruntime"
	"github.com/vrooli/vrooli/internal/lightingruntime"
	"github.com/vrooli/vrooli/internal/operatorcapability"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/peerrecord"
	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/internal/projectstate"
	"github.com/vrooli/vrooli/internal/recovery"
	"github.com/vrooli/vrooli/internal/releaseauthority"
	"github.com/vrooli/vrooli/internal/resources"
	manifest "github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/internal/resources/wordpress"
	"github.com/vrooli/vrooli/internal/runtimesupervisor"
	"github.com/vrooli/vrooli/internal/safeguards/emergency-watchdog"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/securestore"
	"github.com/vrooli/vrooli/internal/setpoint"
	"github.com/vrooli/vrooli/internal/setup"
	"github.com/vrooli/vrooli/internal/setup/assets"
	"github.com/vrooli/vrooli/internal/stateformat"
	"github.com/vrooli/vrooli/internal/templatevalidation"
	"github.com/vrooli/vrooli/internal/tools/triposr-source"
	"github.com/vrooli/vrooli/packages/capacity/schedule"
	"github.com/vrooli/vrooli/packages/kopiaregistry-go"
	"github.com/vrooli/vrooli/packages/recoverypoint"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

// versionedStateStores is the complete inventory of persistence owners and the
// format each one speaks. The manifest is built by iterating this map, so there
// is no second, source-derived list to drift from it.
//
// Declaring an owner means: name its write version and read versions, derive
// its schema digest from its compiled types (or pin a frozen source contract
// when its stored promise is code), classify what it owns — declared paths,
// contract-only, discardable or external — and prove any additive claim with a
// downlevel fixture.
var versionedStateStores = map[string]func() (stateformat.Store, error){
	"runtime-registry":     func() (stateformat.Store, error) { return scenarioruntime.StateFormat(), nil },
	"core-activation":      coreactivation.StateFormat,
	"capacity":             capacity.StateFormat,
	"capacity-schedule":    schedule.StateFormat,
	"host-session":         hostsession.StateFormat,
	"process-records":      process.StateFormat,
	"operator-capability":  operatorcapability.StateFormat,
	"host-lighting-intent": lightingruntime.StateFormat,
	// The progress record's paths are owned here, beside its only writer.
	"root-rebaseline-progress":    rebaselineProgressStateFormat,
	"project-setup":               projectstate.StateFormat,
	"setup-state":                 setup.StateFormat,
	"sustain-observations":        setpoint.StateFormat,
	"installation-inventory":      cliinstall.StateFormat,
	"peer-records":                peerrecord.StateFormat,
	"watchdog-publication":        emergencywatchdog.StateFormat,
	"agent-sessions":              agentsession.StateFormat,
	"scenario-contract":           scenario.StateFormat,
	"resource-manifest":           manifest.StateFormat,
	"setup-assets":                assets.StateFormat,
	"triposr-source":              triposrsource.StateFormat,
	"coding-agent-recovery":       recovery.StateFormat,
	"operator-state":              operatorstate.StateFormat,
	"supervisor-owner":            runtimesupervisor.StateFormat,
	"artifact-leases":             artifactlease.StateFormat,
	"secure-store":                securestore.StateFormat,
	"agent-catalogs":              agentCatalogsStateFormat,
	"resource-artifact-cache":     resourcedeployment.StateFormat,
	"template-validation-markers": templatevalidation.StateFormat,
	"scenario-cli-install":        scenarioCLIInstallStateFormat,
	"release-authority":           releaseauthority.StateFormat,
	"added-apps":                  appinstall.StateFormat,
	"app-list":                    applist.StateFormat,
	"baseline-floor":              baselinefloor.StateFormat,
	"retained-runtime":            retainedruntime.StateFormat,
	"kopia-registry":              kopiaregistry.StateFormat,
	"recovery-points":             recoverypoint.StateFormat,
	"guard-modes":                 guardModesStateFormat,
	"go-cache":                    gocache.StateFormat,
	"tool-installation":           toolInstallationStateFormat,
	"break-glass":                 breakGlassStateFormat,
	"credential-recovery":         credentialRecoveryStateFormat,
	"harness-lifecycle":           harnessLifecycleStateFormat,
	"prepared-root-bundle":        preparedRootBundleStateFormat,
	"host-watchdog-state":         hostwatchdog.StateFormat,
	"companion-state":             resources.CompanionStateFormat,
	"cloud-target":                cloudtarget.StateFormat,
	"wordpress-state":             wordpress.StateFormat,
	// Derived caches: real bytes, no compatibility contract. See
	// stateformat_discardable.go for the reader evidence behind each claim.
	"lifecycle-cache":  lifecycleCacheStateFormat,
	"host-facts-cache": hostFactsCacheStateFormat,
	"resources":        resources.StateFormat,
	// Code-contract owners: the stored promise is the source itself.
	"resource-storage":            resources.ResourceStorageStateFormat,
	"acquisition":                 acquisitionStateFormat,
	"native-operation-identities": nativeOperationIdentitiesStateFormat,
	"host-wireless":               hostwireless.StateFormat,
	"agent-catalog-assets":        catalogAssetsStateFormat,
	"agent-catalogs-asset-policy": catalogAssetPolicyStateFormat,
}

// NativeStateFormatManifest is the versioned compatibility manifest for this
// executable, derived from the store registry alone. There is no second,
// source-derived inventory to drift from it: a persistence owner that is not in
// the registry does not exist as far as the executable is concerned.
func NativeStateFormatManifest() (stateformat.Manifest, error) {
	stores := make([]stateformat.Store, 0, len(versionedStateStores))
	for name, provider := range versionedStateStores {
		store, err := provider()
		if err != nil {
			return stateformat.Manifest{}, fmt.Errorf("state format for owner %s: %w", name, err)
		}
		if store.Name != name {
			return stateformat.Manifest{}, fmt.Errorf("state format for owner %s declares itself %q", name, store.Name)
		}
		stores = append(stores, store)
	}
	if err := stateformat.SortStores(stores); err != nil {
		return stateformat.Manifest{}, err
	}
	manifest := stateformat.Manifest{Format: stateformat.ManifestFormat, Stores: stores}
	if err := manifest.Seal(); err != nil {
		return stateformat.Manifest{}, err
	}
	return manifest, nil
}

// NativeStateFormatDigest is the manifest's self-digest, or "" when the
// executable cannot assemble one. It is the value an image reports as its
// persistent-state contract: two images carrying the same formats report the
// same digest, and a compatible change reports a different one that admission
// accepts directionally.
func NativeStateFormatDigest() string {
	manifest, err := NativeStateFormatManifest()
	if err != nil {
		return ""
	}
	return manifest.Digest
}
