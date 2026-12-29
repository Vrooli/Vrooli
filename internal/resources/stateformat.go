package resources

import (
	"reflect"

	"github.com/vrooli/binaryfetch"
	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/stateformat"
)

// resourcesSchemaDigestV3 freezes the v3 stored shape of the resource control plane's
// records: the managed-update ledger, journal, fences, credential snapshots and
// input cleanup receipts; managed-service state, install facts and compose
// provenance; broker, model-cache, liveness and qualification state; and the
// operator archive lists. It is the compiled shape plus the format facts that
// select how those bytes are interpreted (schema versions, the native launcher
// profile and the credential-snapshot MAC derivation). v1-v3 remain readable
// with their original digests because resource manifests and external state
// outlive this binary. v4's module-only and exact-wheel controls change runtime
// behavior, so older readers that ignore them are not rollback-compatible.
const resourcesSchemaDigestV1 = "34a6755d7894c616c6db8f49eaa0232d3d3f961610a7a9944cdca74b8c5444d6"
const resourcesSchemaDigestV2 = "5bbd14a7569a0e0538cc6b76e2f138aa8105b456bf08f9fa91be90cda9735443"
const resourcesSchemaDigestV3 = "3a4b3926367285bdcb189f05defa307fc72931db7aeecab2e9363edeb442fcf9"
const resourcesSchemaDigestV4 = "ef28b3b3ba18cd4d7a790f5ed3aebd65f7caa57fc7ff84f24a51824f99cbf95a"

// v5 changes only the embedded resource manifest, by the four fields that
// store's own v5 adds. It is additive from v4 for the reason given there.
const resourcesSchemaDigestV5 = "852c2ac3c0c9aa5d451d46e2a4601fde734be4f9cbb12c10c34b7217cbada599"

// additiveFromResources follows the manifest's claim, which its v4 reader test
// earns.
const additiveFromResources stateformat.Version = 4

// StateFormat describes the resource control plane's durable records.
//
// The store is External: it owns authoritative bytes, but they live in project
// trees (".vrooli/resources"), user XDG roots and privileged directories that
// the root transition does not own. Compatibility is still enforced, because a
// rollback that misinterprets a managed-update fence is just as dangerous; the
// receipt reports that the transition cannot restore these bytes instead of
// pretending it can.
func StateFormat() (stateformat.Store, error) {
	roots := []reflect.Type{
		reflect.TypeFor[managedUpdateLedger](),
		reflect.TypeFor[ManagedServiceUpdate](),
		reflect.TypeFor[ManagedUpdateEvent](),
		reflect.TypeFor[ManagedUpdateCredentialSnapshot](),
		reflect.TypeFor[ManagedUpdateLegacyObservation](),
		reflect.TypeFor[managedUpdateExecFence](),
		reflect.TypeFor[managedUpdateInputCleanup](),
		reflect.TypeFor[ManagedServiceState](),
		reflect.TypeFor[openRGBInitialAttempt](),
		reflect.TypeFor[ManagedServiceArtifact](),
		reflect.TypeFor[ResourceManifest](),
		reflect.TypeFor[OpenRGBDevicePolicyRecord](),
		reflect.TypeFor[openRGBNativeOwner](),
		reflect.TypeFor[openRGBNativeCapsule](),
		reflect.TypeFor[openRGBDeviceSetupStoredPlan](),
		reflect.TypeFor[openRGBDeviceSetupApplied](),
		reflect.TypeFor[InstallFacts](),
		reflect.TypeFor[managedComposeManifest](),
		reflect.TypeFor[binaryfetch.ComposeStep](),
		reflect.TypeFor[ComposeCandidateReceipt](),
		reflect.TypeFor[BrokerState](),
		reflect.TypeFor[ModelCacheUsage](),
		reflect.TypeFor[livenessState](),
		reflect.TypeFor[resourceQualificationObservation](),
		reflect.TypeFor[DeprecatedResourceList](),
		reflect.TypeFor[BlueprintArchivedResourceList](),
	}
	roots = append(roots, hostreqkit.OpenRGBPermissionPersistentTypes()...)
	shapes, err := stateformat.DescribeTypes(roots...)
	if err != nil {
		return stateformat.Store{}, err
	}
	digest, err := stateformat.DigestSchema(struct {
		Shapes any            `json:"shapes"`
		Facts  map[string]any `json:"facts"`
	}{shapes, resourceStateFacts()})
	if err != nil {
		return stateformat.Store{}, err
	}
	return stateformat.Store{
		Name:         "resources",
		Write:        5,
		Reads:        []stateformat.Version{1, 2, 3, 4, 5},
		AdditiveFrom: additiveFromResources,
		Schemas: map[stateformat.Version]string{
			1: resourcesSchemaDigestV1,
			2: resourcesSchemaDigestV2,
			3: resourcesSchemaDigestV3,
			4: resourcesSchemaDigestV4,
			5: digest,
		},
		Vocabulary: stateformat.CanonicalVocabulary(
			string(ClosureUnknown),
			string(ClosureUnresolved),
			string(MismatchBytesChanged),
			string(MismatchDeclarationMoved),
			string(MismatchUnwitnessed),
			string(UpdateAborted),
			string(UpdateBeginAbort),
			string(UpdateCandidateReady),
			string(UpdateCandidateStarted),
			string(UpdateCandidateStarting),
			string(UpdateCandidateVerified),
			string(UpdateCandidateVerifying),
			string(UpdateCommitting),
			string(UpdateFailedPreserved),
			string(UpdateFailedRestored),
			string(UpdateFailure),
			string(UpdateFinishDisabled),
			string(UpdateFinishPreserved),
			string(UpdateFinishRestored),
			string(UpdateFinishSuccess),
			string(UpdateLaunchCandidate),
			string(UpdateLaunchRestore),
			string(UpdateLaunchRollbackProbe),
			string(UpdateOriginalVerified),
			string(UpdatePreserveCommitting),
			string(UpdatePreserving),
			string(UpdatePrimaryStarted),
			string(UpdatePrimaryStarting),
			string(UpdatePrimaryStopped),
			string(UpdatePrimaryStopping),
			string(UpdatePrimaryVerified),
			string(UpdatePrimaryVerifying),
			string(UpdateRecoveryFailed),
			string(UpdateRecoveryNeeded),
			string(UpdateResourceDisabled),
			string(UpdateRestoreCommitting),
			string(UpdateRestoreRequired),
			string(UpdateRestoreStarted),
			string(UpdateRestoreStarting),
			string(UpdateRestoreVerified),
			string(UpdateRestoreVerifying),
			string(UpdateRestoring),
			string(UpdateRetireRestore),
			string(UpdateRetryRecovery),
			string(UpdateRollbackProbeStarted),
			string(UpdateRollbackProbeStarting),
			string(UpdateRollbackProbeVerified),
			string(UpdateRollbackProbeVerifying),
			string(UpdateStopPrimary),
			string(UpdateSucceeded),
			string(VaultStateProcessStarted),
			string(VaultStateReachable),
			string(VaultStateSealed),
			string(VaultStateUninitialized),
			string(VaultStateUnsealed),
			string(VaultStateUsable),
			string(managedExecAdmissionInitial),
			string(openRGBInitialQuiescent),
			string(openRGBInitialServing),
			string(openRGBInitialSubmitted),
			openRGBPlatformDarwin,
			openRGBPlatformWindows,
			ErrorCodeCommandUnavailable,
			ErrorCodeOperationFailed,
			StatusCodeCommandError,
			StatusCodeInvalidStatusPayload,
			StatusCodeOK,
			StatusCodeTimeout,
			StatusCodeUnavailable,
			StatusCodeUnsupportedPlatform,
			accelBridgeExternalCli,
			accelBridgeManagedService,
			accelBridgeNativeCli,
			blueprintArchivedResourcesPath,
			blueprintDirPath,
			deprecatedResourcesPath,
			driversCliCloudAPI,
			installFactsFile,
			managedComposeManifestSchemaVersion,
			managedServiceAcquisitionDir,
			managedServiceAcquisitionFile,
			managedServiceHealthy,
			managedServiceStateFile,
			managedServiceUnhealthy,
			managedUpdateCredentialDefaultField,
			managedUpdateExecFenceClaimed,
			managedUpdateExecFencePrepared,
			managedUpdateExecFenceRevoked,
			managedUpdateLedgerFile,
			managedUpdateRolePrimary,
			managedUpdateRoleRestored,
			modelCacheEventInstalled,
			modelCacheEventStarted,
			modelCacheEventStopped,
			openRGBServerDefaultHost,
			openRGBServerDefaultPort,
			openRGBServerLegacy,
			openRGBServerLoopback,
			openRGBProfilesSettings,
			openRGBProfileOpen,
			openRGBProfileExit,
			openRGBProfileResume,
			openRGBProfileSuspend,
			openRGBProfileServiceStart,
			openRGBProfileServiceStop,
			openRGBDisabledProfileJSON,
			openRGBHIDSafeMode,
			openRGBClientSettings,
			openRGBSavedClients,
			openRGBServerSettings,
			openRGBExportAllControllers,
			openRGBDevicePolicyFilename,
			openRGBDeviceSetupPendingState,
			openRGBDeviceSetupAppliedState,
			openRGBDeviceSetupRolledBackState,
			openRGBResourceName,
			pumpkinResourceName,
			openRGBSealedAppDir,
			openRGBSealedEnvelope,
			openRGBSealedStagesDir,
			openRGBSealedServingProfile,
			openRGBMacOrphanFramework,
			qualificationObservationRelativePath,
			resourceMetadataRootPath,
			restoredResourcesDirPath,
			userResourceHostID,
			vaultBootstrapVault,
			runtimeProbeStatusFailed,
			runtimeProbeStatusPassed,
			companionPIDPattern,
		),
		External: true,
	}, nil
}

// resourceStateFacts are the format facts that select how the stored bytes are
// interpreted. They are not fields of any envelope, so a change to one would
// otherwise leave the shape digest unchanged.
func resourceStateFacts() map[string]any {
	return map[string]any{
		"managedUpdateSchemaVersion":             managedUpdateSchemaVersion,
		"openRGBInitialSchemaVersion":            openRGBInitialSchemaVersion,
		"openRGBDevicePolicySchemaVersion":       openRGBDevicePolicySchemaVersion,
		"openRGBNativeDevicePolicySchemaVersion": openRGBNativeDevicePolicySchemaVersion,
		"openRGBNativeOwnerVersion":              openRGBNativeOwnerVersion,
		"openRGBNativeCapsuleVersion":            openRGBNativeCapsuleVersion,
		"native_launcher_publication_profile":    platform.NativeLauncherProfileOpenRGB,
		"openRGBNativeBootRetirementVersion":     openRGBNativeBootRetirementVersion,
		"managedUpdateCredentialSchemaVersion":   managedUpdateCredentialSchemaVersion,
		"managedUpdateExecFenceSchemaVersion":    managedUpdateExecFenceSchemaVersion,
		"managedUpdateInputCleanupSchemaVersion": managedUpdateInputCleanupSchemaVersion,
		"managedComposeManifestSchemaVersion":    managedComposeManifestSchemaVersion,
		"credential_snapshot_mac_sample":         credentialSnapshotMACSample(),
	}
}
