package authz

import (
	"context"
	"errors"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
	heldcopyconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/heldcopy/heldcopy_v1connect"
	livechangev1connect "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1/livechangev1connect"
	applyconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/apply/applyv1connect"
	backupconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/backup/backup_v1connect"
	computersconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers/computersv1connect"
	credentialconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/credentials/credentialsv1connect"
	firstjobconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/firstjob/firstjobv1connect"
	gitsourceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/gitsource/gitsourcev1connect"
	glossaryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/glossary/glossaryv1connect"
	hostconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/host/hostv1connect"
	houseconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/house/housev1connect"
	keysconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/keys/keysv1connect"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	libraryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library/libraryv1connect"
	managedconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/managed/managedv1connect"
	operatorinputsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/operatorinputs/operatorinputsv1connect"
	operatorstateconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/operatorstate/operatorstatev1connect"
	permissionsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/permissions/permissionsv1connect"
	readinessconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/readiness/readinessv1connect"
	selectionconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/selection/selectionv1connect"
	setupconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup/setupv1connect"
	supportconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/support/supportv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/house"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

const (
	MutationCapability = "vrooli-onboarding:write"
	readCapability     = "vrooli-onboarding:read"
	thisComputer       = "local"
)

// OperationEffect is the admission classification for one generated Connect
// procedure. Every procedure is listed explicitly so a newly added RPC cannot
// silently inherit read access and bypass the mutation boundary.
type OperationEffect uint8

const (
	OperationEffectUnknown OperationEffect = iota
	OperationEffectRead
	OperationEffectMutation
	// OperationEffectReveal is a sensitive read that returns a credential
	// value. It is admitted only under the same verified-human plus write
	// capability requirement as a mutation, never as a plain read.
	OperationEffectReveal
	// OperationEffectOpen wakes an app so that a person can look at it. It
	// changes no setting, so on this computer it asks for no more than a read
	// does. On another computer it takes a person who may change things there.
	OperationEffectOpen
	// OperationEffectConfirm changes something only with a name that says yes.
	// Without one it follows what was said yes to, which is a read.
	OperationEffectConfirm
)

var operationEffects = map[string]OperationEffect{
	// Browsing a private backup is as sensitive as starting a recovery. The
	// relay and the backup service also check the owner's proof independently.
	heldcopyconnect.HeldCopyServiceDescribeCopyProcedure:  OperationEffectMutation,
	heldcopyconnect.HeldCopyServiceListCopyProcedure:      OperationEffectMutation,
	heldcopyconnect.HeldCopyServiceStartRecoveryProcedure: OperationEffectMutation,
	heldcopyconnect.HeldCopyServiceGetRecoveryProcedure:   OperationEffectMutation,

	libraryconnect.LibraryServiceGetOverviewProcedure: OperationEffectRead,
	libraryconnect.LibraryServiceListAppsProcedure:    OperationEffectRead,
	libraryconnect.LibraryServiceGetAppProcedure:      OperationEffectRead,
	libraryconnect.LibraryServiceListPartsProcedure:   OperationEffectRead,
	libraryconnect.LibraryServiceAwaitChangeProcedure: OperationEffectRead,
	libraryconnect.LibraryServiceOpenAppProcedure:     OperationEffectOpen,
	libraryconnect.LibraryServicePlanChangeProcedure:  OperationEffectRead,
	libraryconnect.LibraryServiceApplyChangeProcedure: OperationEffectMutation,
	libraryconnect.LibraryServiceGetChangeProcedure:   OperationEffectRead,
	libraryconnect.LibraryServiceListChangesProcedure: OperationEffectRead,
	// Inspecting a local package or fetching a link is a sensitive read that a
	// person starts. Agents may look at the library, never read its files.
	libraryconnect.LibraryServiceInspectPackageSourceProcedure: OperationEffectMutation,
	libraryconnect.LibraryServiceGetPackageProvenanceProcedure: OperationEffectRead,
	// A Git source request reads a repository the person names and can start a
	// build, so it needs the same person boundary as a package source.
	gitsourceconnect.GitSourceServiceInspectGitSourceProcedure: OperationEffectMutation,
	gitsourceconnect.GitSourceServiceExecuteGitSourceProcedure: OperationEffectMutation,
	gitsourceconnect.GitSourceServiceBindGitSourceProcedure:    OperationEffectMutation,
	gitsourceconnect.GitSourceServicePlanGitSourceProcedure:    OperationEffectMutation,
	keysconnect.KeysServiceListKeysProcedure:                   OperationEffectRead,
	// Trying a key uses it, so it asks for as much as storing one.
	keysconnect.KeysServiceCheckKeyProcedure:                         OperationEffectMutation,
	houseconnect.HouseServiceGetHouseProcedure:                       OperationEffectRead,
	houseconnect.HouseServiceSetWorldProcedure:                       OperationEffectMutation,
	setupconnect.SetupServiceGetSetupProcedure:                       OperationEffectRead,
	setupconnect.SetupServiceListWantsProcedure:                      OperationEffectRead,
	setupconnect.SetupServicePlanSetupProcedure:                      OperationEffectRead,
	setupconnect.SetupServiceExportSetupProcedure:                    OperationEffectRead,
	setupconnect.SetupServiceGetRecoveryProcedure:                    OperationEffectRead,
	setupconnect.SetupServiceStartPracticeRestoreProcedure:           OperationEffectMutation,
	setupconnect.SetupServiceMakeRecoverySheetProcedure:              OperationEffectReveal,
	setupconnect.SetupServiceGetLeavingProcedure:                     OperationEffectRead,
	setupconnect.SetupServicePlanLeavingProcedure:                    OperationEffectRead,
	setupconnect.SetupServiceConfirmLeavingProcedure:                 OperationEffectConfirm,
	setupconnect.SetupServiceExecuteLeavingProcedure:                 OperationEffectMutation,
	setupconnect.SetupServiceVerifyLeavingProcedure:                  OperationEffectRead,
	firstjobconnect.FirstJobServiceGetJobFormProcedure:               OperationEffectRead,
	firstjobconnect.FirstJobServiceStartJobProcedure:                 OperationEffectMutation,
	firstjobconnect.FirstJobServiceGetJobRunProcedure:                OperationEffectRead,
	firstjobconnect.FirstJobServiceDecideJobProcedure:                OperationEffectMutation,
	firstjobconnect.FirstJobServiceStopJobProcedure:                  OperationEffectMutation,
	firstjobconnect.FirstJobServiceListRepeatsProcedure:              OperationEffectRead,
	firstjobconnect.FirstJobServiceSaveRepeatProcedure:               OperationEffectMutation,
	firstjobconnect.FirstJobServiceRemoveRepeatProcedure:             OperationEffectMutation,
	livechangev1connect.ChangeFeedServiceWatchChangesProcedure:       OperationEffectRead,
	computersconnect.ComputersServiceListComputersProcedure:          OperationEffectRead,
	computersconnect.ComputersServiceCreateInviteProcedure:           OperationEffectMutation,
	computersconnect.ComputersServiceListKnocksProcedure:             OperationEffectRead,
	computersconnect.ComputersServiceAnswerKnockProcedure:            OperationEffectMutation,
	computersconnect.ComputersServiceListWaitingProcedure:            OperationEffectRead,
	computersconnect.ComputersServiceQueueChangeProcedure:            OperationEffectMutation,
	computersconnect.ComputersServiceCancelWaitingProcedure:          OperationEffectMutation,
	computersconnect.ComputersServicePlanMoveProcedure:               OperationEffectRead,
	computersconnect.ComputersServiceStartMoveProcedure:              OperationEffectMutation,
	computersconnect.ComputersServiceGetMoveProcedure:                OperationEffectRead,
	computersconnect.ComputersServiceGiveBackProcedure:               OperationEffectConfirm,
	computersconnect.ComputersServiceListNearbyProcedure:             OperationEffectRead,
	computersconnect.ComputersServiceAskToJoinProcedure:              OperationEffectMutation,
	computersconnect.ComputersServiceGetAskProcedure:                 OperationEffectRead,
	computersconnect.ComputersServiceReviewJoinProcedure:             OperationEffectRead,
	computersconnect.ComputersServiceStartJoinProcedure:              OperationEffectMutation,
	computersconnect.ComputersServiceGetJoinProcedure:                OperationEffectRead,
	computersconnect.ComputersServiceCancelJoinProcedure:             OperationEffectMutation,
	computersconnect.ComputersServiceSetLevelProcedure:               OperationEffectMutation,
	computersconnect.ComputersServiceAskForMoreProcedure:             OperationEffectMutation,
	computersconnect.ComputersServiceRestartComputerProcedure:        OperationEffectMutation,
	computersconnect.ComputersServiceForgetComputerProcedure:         OperationEffectMutation,
	computersconnect.ComputersServicePlanBringProcedure:              OperationEffectRead,
	computersconnect.ComputersServiceStartBringProcedure:             OperationEffectMutation,
	computersconnect.ComputersServiceGetBringProcedure:               OperationEffectRead,
	computersconnect.ComputersServiceStopBringProcedure:              OperationEffectMutation,
	computersconnect.ComputersServiceContinueBringProcedure:          OperationEffectMutation,
	computersconnect.MovingServiceHandOverProcedure:                  OperationEffectMutation,
	computersconnect.MovingServiceTakeInProcedure:                    OperationEffectMutation,
	computersconnect.MovingServicePackKeysProcedure:                  OperationEffectReveal,
	computersconnect.MovingServiceKeptSizesProcedure:                 OperationEffectRead,
	supportconnect.AccountServiceGetAccountProcedure:                 OperationEffectRead,
	supportconnect.AccountServiceGetSignInProcedure:                  OperationEffectRead,
	supportconnect.AccountServiceStartSignInProcedure:                OperationEffectMutation,
	supportconnect.AccountServiceSignOutProcedure:                    OperationEffectMutation,
	supportconnect.SupportServiceGetSupportProcedure:                 OperationEffectRead,
	supportconnect.SupportServiceRefreshSupportProcedure:             OperationEffectMutation,
	supportconnect.SupportServiceSetInvitationProcedure:              OperationEffectMutation,
	applyconnect.ApplyServiceStartApplyProcedure:                     OperationEffectMutation,
	applyconnect.ApplyServiceGetApplyRunProcedure:                    OperationEffectRead,
	applyconnect.ApplyServiceGetApplyPlanProcedure:                   OperationEffectRead,
	applyconnect.ApplyServiceReviewApplyProcedure:                    OperationEffectMutation,
	applyconnect.ApplyServiceCancelApplyProcedure:                    OperationEffectMutation,
	credentialconnect.CredentialsServiceProvisionCredentialProcedure: OperationEffectMutation,
	credentialconnect.CredentialsServiceDiagnoseCredentialsProcedure: OperationEffectRead,
	credentialconnect.CredentialsServiceRevealCredentialProcedure:    OperationEffectReveal,
	hostconnect.HostServiceListHostRequirementsProcedure:             OperationEffectRead,
	hostconnect.HostServiceListHostCatalogProcedure:                  OperationEffectRead,
	// A plan may read an operator-named local archive path, so it needs the same
	// human boundary as the other local-file inspects. It changes nothing.
	hostconnect.HostServicePlanPortableMediaProcedure:    OperationEffectMutation,
	hostconnect.HostServiceApplyPortableMediaProcedure:   OperationEffectMutation,
	hostconnect.HostServiceRecheckPortableMediaProcedure: OperationEffectRead,
	// Optional account tool review and apply are local-owner only, even though
	// review changes nothing: both inspect the person's account installation.
	hostconnect.HostServicePlanAccountToolProcedure:          OperationEffectMutation,
	hostconnect.HostServiceApplyAccountToolProcedure:         OperationEffectMutation,
	hostconnect.HostServicePatchHostSafeguardConfigProcedure: OperationEffectMutation,
	hostconnect.HostServiceSetNotificationRecipientProcedure: OperationEffectMutation,
	// The explicit release metadata check may fetch from a server-configured
	// external release location, so it needs the same person boundary as the
	// other externally fetching reads. Ordinary status calls stay plain reads.
	managedconnect.ReleaseServiceCheckReleaseProcedure:                        OperationEffectMutation,
	managedconnect.ManagedServiceGetManagedRuntimeProcedure:                   OperationEffectRead,
	managedconnect.ManagedServiceReviewManagedRuntimeProcedure:                OperationEffectRead,
	managedconnect.ManagedServiceConfirmManagedRuntimeProcedure:               OperationEffectMutation,
	managedconnect.ManagedServiceReviewManagedRollbackProcedure:               OperationEffectRead,
	managedconnect.ManagedServiceConfirmManagedRollbackProcedure:              OperationEffectMutation,
	managedconnect.ManagedServiceReviewManagedRemovalProcedure:                OperationEffectRead,
	managedconnect.ManagedServiceConfirmManagedRemovalProcedure:               OperationEffectMutation,
	managedconnect.ManagedServiceGetCompanionChoiceProcedure:                  OperationEffectRead,
	managedconnect.ManagedServiceReviewCompanionChoiceProcedure:               OperationEffectRead,
	managedconnect.ManagedServiceConfirmCompanionChoiceProcedure:              OperationEffectMutation,
	managedconnect.FullSetupServiceGetFullSetupProcedure:                      OperationEffectRead,
	managedconnect.FullSetupServiceReviewFullSetupProcedure:                   OperationEffectRead,
	managedconnect.FullSetupServiceConfirmFullSetupProcedure:                  OperationEffectMutation,
	managedconnect.FullSetupServiceVerifyFullSetupProcedure:                   OperationEffectRead,
	managedconnect.FullSetupServiceReviewFullSetupUpgradeProcedure:            OperationEffectRead,
	managedconnect.FullSetupServiceConfirmFullSetupUpgradeProcedure:           OperationEffectMutation,
	managedconnect.FullSetupServiceReviewFullSetupRollbackProcedure:           OperationEffectRead,
	managedconnect.FullSetupServiceConfirmFullSetupRollbackProcedure:          OperationEffectMutation,
	backupconnect.WorkBackupServiceGetWorkBackupProcedure:                     OperationEffectRead,
	backupconnect.WorkBackupServicePlanWorkBackupProcedure:                    OperationEffectRead,
	backupconnect.WorkBackupServiceStartWorkBackupProcedure:                   OperationEffectMutation,
	backupconnect.WorkBackupServiceGetWorkBackupRunProcedure:                  OperationEffectRead,
	backupconnect.WorkBackupServiceGetWorkBackupCheckProcedure:                OperationEffectRead,
	backupconnect.WorkBackupServiceStartWorkBackupCheckProcedure:              OperationEffectMutation,
	operatorinputsconnect.OperatorInputsServiceListOperatorInputsProcedure:    OperationEffectRead,
	operatorinputsconnect.OperatorInputsServiceResolveOperatorInputsProcedure: OperationEffectMutation,
	operatorstateconnect.OperatorStateServiceGetOperatorStateProcedure:        OperationEffectRead,
	operatorstateconnect.OperatorStateServicePatchOperatorStateProcedure:      OperationEffectMutation,
	permissionsconnect.PermissionRegistryServiceListPermissionsProcedure:      OperationEffectRead,
	permissionsconnect.PermissionRegistryServiceReadPermissionProcedure:       OperationEffectRead,
	permissionsconnect.PermissionRegistryServiceWritePermissionProcedure:      OperationEffectMutation,
	readinessconnect.ReadinessServiceGetReadinessProcedure:                    OperationEffectRead,
	selectionconnect.SelectionServiceCreateHandoffProcedure:                   OperationEffectMutation,
	selectionconnect.SelectionServiceGetHandoffProcedure:                      OperationEffectRead,
	glossaryconnect.GlossaryServiceSearchGlossaryProcedure:                    OperationEffectRead,
	glossaryconnect.GlossaryServiceSearchConfigurationProcedure:               OperationEffectRead,
}

// ClassifyProcedure returns the explicit effect classification for a generated
// procedure. Unknown procedures are intentionally not treated as reads.
func ClassifyProcedure(procedure string) (OperationEffect, bool) {
	effect, ok := operationEffects[procedure]
	return effect, ok
}

// MutationInterceptor is the single onboarding mutation boundary. HTTP
// authentication is installed once by the API server; this boundary consumes
// only the verified principal and the shared capability grammar. It also says in
// every answer about a computer whether the caller may change it, by the same rule.
func MutationInterceptor() connect.Interceptor {
	return connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			effect, classified := ClassifyProcedure(req.Spec().Procedure)
			if !classified {
				return nil, connect.NewError(connect.CodeInternal, errors.New("onboarding operation has no authorization classification"))
			}
			if takesAPerson(effect, req.Any()) {
				if err := RequireMutation(ctx); err != nil {
					return nil, err
				}
			}
			response, err := next(ctx, req)
			if err == nil {
				sayWhoMayChange(ctx, response.Any())
			}
			return response, err
		}
	})
}

func takesAPerson(effect OperationEffect, request any) bool {
	switch effect {
	case OperationEffectRead:
		return false
	case OperationEffectOpen:
		return elsewhere(request)
	case OperationEffectConfirm:
		about, ok := request.(interface{ GetConfirmName() string })
		return !ok || about.GetConfirmName() != ""
	default:
		return true
	}
}

func elsewhere(request any) bool {
	about, ok := request.(interface{ GetTarget() string })
	return ok && about.GetTarget() != "" && about.GetTarget() != thisComputer
}

// sayWhoMayChange marks the computer an answer came from. Another computer has
// said for itself what this one may do there. Whoever may only look here may only
// look there, and nothing said here widens a limit set there. Its answer is a
// message without a Go type, so both kinds are read by their fields.
func sayWhoMayChange(ctx context.Context, answer any) {
	message, ok := answer.(proto.Message)
	if !ok {
		return
	}
	about := message.ProtoReflect()
	field := about.Descriptor().Fields().ByName("computer")
	if field == nil || field.Message() == nil || field.Message().FullName() != (*libraryv1.Computer)(nil).ProtoReflect().Descriptor().FullName() || !about.Has(field) {
		return
	}
	computer := about.Mutable(field).Message()
	// The browser's route belongs to this request. Replace any value carried
	// back from another computer, just as we intersect its local permissions.
	who, signed := identity.PrincipalFromContext(ctx)
	remote := signed && who.IsVerified() && who.Source == identity.SourceCloudflareAccess
	computer.Set(field.Message().Fields().ByName("via_tunnel"), protoreflect.ValueOfBool(remote))
	target, mayChange := field.Message().Fields().ByName("target"), field.Message().Fields().ByName("can_change")
	if computer.Get(target).String() == thisComputer || computer.Get(mayChange).Bool() {
		computer.Set(mayChange, protoreflect.ValueOfBool(RequireMutation(ctx) == nil))
	}
}

// ErrNeedsPerson is why an agent is refused. Agents may look and plan.
var ErrNeedsPerson = errors.New("a person has to say yes to this, in " + house.ProductName)

// RequireMutation lets a person through who may change this computer. A caller
// that says it is an agent is not one, also when it sits at this computer or
// carries a person's sign-in: whoever approves is never whoever acts.
func RequireMutation(ctx context.Context) error {
	principal, ok := identity.PrincipalFromContext(ctx)
	if IsAgent(ctx) {
		return connect.NewError(connect.CodePermissionDenied, ErrNeedsPerson)
	}
	if !ok {
		return nobodyKnown(ctx, ErrOnlyLook, ErrSignInFirst)
	}
	if _, err := authn.RequireIndependentHuman(ctx); err != nil {
		return connect.NewError(connect.CodePermissionDenied, ErrNeedsPerson)
	}
	if _, err := authn.RequireCapability(ctx, MutationCapability); err != nil {
		return connect.NewError(connect.CodePermissionDenied, errors.New("you may look at this computer, and not change it"))
	}
	if principal.Subject == "" {
		return nobodyKnown(ctx, ErrOnlyLook, ErrSignInFirst)
	}
	return nil
}

// IsAgent reports whether the caller is an agent, or brought an agent's identity
// that cannot be checked right now.
func IsAgent(ctx context.Context) bool {
	if principal, ok := identity.PrincipalFromContext(ctx); ok && principal.Kind == identity.ActorAgent {
		return true
	}
	claim := provenance.FromContext(ctx)
	return claim.IsAgent() || claim.VerificationStatus == provenance.VerificationUnavailable || claim.VerificationStatus == provenance.VerificationInvalid
}

// What somebody whom nobody vouches for is told: how to go on. Where the person at
// the computer counts without a sign-in, there is none to offer.
var (
	ErrOnlyLook     = errors.New("you can only look here. To change something, open " + house.ProductName + " on the computer itself or through your own address")
	ErrSignInFirst  = errors.New("you can only look here. Sign in to change something")
	ErrOnlyThisOne  = errors.New("other computers are not shown here. Open " + house.ProductName + " on the computer itself or through your own address")
	ErrSignInForAll = errors.New("other computers are shown after you sign in")
)

// RequireSomebody lets everybody through who is known and may look, agents too.
// Other computers show nothing to anybody else.
func RequireSomebody(ctx context.Context) error {
	if _, err := authn.RequireCapability(ctx, readCapability); err == nil || RequireMutation(ctx) == nil || provenance.FromContext(ctx).IsVerifiedAgent() {
		return nil
	}
	return nobodyKnown(ctx, ErrOnlyThisOne, ErrSignInForAll)
}

// SomebodyInterceptor is for a service about the other computers. Bridge is asked
// there as this computer, so nobody unknown gets that far. The procedures in
// answersAll see to it themselves.
func SomebodyInterceptor(answersAll ...string) connect.Interceptor {
	return connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, request connect.AnyRequest) (connect.AnyResponse, error) {
			if !slices.Contains(answersAll, request.Spec().Procedure) {
				if err := RequireSomebody(ctx); err != nil {
					return nil, err
				}
			}
			return next(ctx, request)
		}
	})
}

// nobodyKnown refuses somebody who has no rights here, and says where to get them.
func nobodyKnown(ctx context.Context, here, signIn error) *connect.Error {
	status, _ := identity.StatusFromContext(ctx)
	why := here
	// Whoever is signed in already gets no further by doing it again.
	if _, signedIn := identity.PrincipalFromContext(ctx); !signedIn && len(status.ProviderSources) > 0 && !slices.Contains(status.ProviderSources, identity.SourcePersonalLocal) {
		why = signIn
	}
	err := connect.NewError(connect.CodeUnauthenticated, why)
	if recoveryURL := strings.TrimSpace(status.RecoveryURL); recoveryURL != "" {
		err.Meta().Set("Vrooli-Auth-Recovery-Url", recoveryURL)
	}
	if source := strings.TrimSpace(string(status.Source)); source != "" {
		err.Meta().Set("Vrooli-Auth-Source", source)
	}
	providers := make([]string, 0, len(status.ProviderSources))
	for _, provider := range status.ProviderSources {
		if source := strings.TrimSpace(string(provider)); source != "" {
			providers = append(providers, source)
		}
	}
	if len(providers) > 0 {
		err.Meta().Set("Vrooli-Auth-Providers", strings.Join(providers, ","))
	}
	return err
}

func IsMutationProcedure(procedure string) bool {
	effect, classified := ClassifyProcedure(procedure)
	return classified && effect == OperationEffectMutation
}
