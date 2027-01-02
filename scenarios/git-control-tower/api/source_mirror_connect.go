package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"connectrpc.com/connect"
	"git-control-tower/internal/policygate"
	"git-control-tower/internal/sourceexport"
	"github.com/google/uuid"
	"github.com/vrooli/cli-core/cliutil"
	source_mirror "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/source_mirror"
	source_mirrorconnect "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/source_mirror/source_mirror_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const sourceMirrorApplyOperation = "repo.source_mirror.apply"

var _ source_mirrorconnect.SourceMirrorServiceHandler = (*sourceMirrorConnectServer)(nil)

type sourceMirrorConnectServer struct{ server *Server }

func (s *sourceMirrorConnectServer) PrepareMirror(ctx context.Context, req *connect.Request[source_mirror.PrepareMirrorRequest]) (*connect.Response[source_mirror.MirrorOperation], error) {
	if req == nil || req.Msg == nil || strings.TrimSpace(req.Msg.GetDistributionId()) == "" || strings.TrimSpace(req.Msg.GetRepositoryId()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("distribution and destination repository are required"))
	}
	if s.server.sourceMirrorStore == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("source mirror operation store is unavailable"))
	}
	if authErr := sourceMirrorHumanGuard(ctx, "prepare source mirror"); authErr != nil {
		return nil, authErr
	}
	staged, err := s.server.StageVerifiedSourceExport(ctx, req.Msg.GetDistributionId())
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("source export is unavailable or has not passed verification"))
	}
	defer staged.Close()
	if !sourceMirrorIdentityComplete(staged.Distribution) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("source distribution identity tuple is incomplete"))
	}
	repo, err := s.server.mutationRepo(ctx, strings.TrimSpace(req.Msg.GetRepositoryId()))
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	targetIdentity := mirrorTargetIdentity(repositoryIDFor(repo), repo.Path)
	plan, err := staged.PlanDestination(targetIdentity, repo.Path, req.Msg.GetDestinationPrefix())
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	now := time.Now().UTC()
	record := MirrorOperationRecord{ID: "gct-mirror-" + uuid.NewString(), DistributionID: staged.Distribution.GetDistributionId(), RepositoryID: repositoryIDFor(repo), TargetIdentity: targetIdentity, DestinationPrefix: plan.Prefix, Plan: plan, Unresolved: staged.Unresolved, RuntimeRequirements: staged.RuntimeRequirements, ArtifactDigest: staged.Distribution.GetArtifactDigest(), State: mirrorPrepared, CreatedAt: now, UpdatedAt: now}
	record.SourceScenario = staged.Distribution.GetScenario()
	record.SourceTargetKind = strings.TrimSpace(staged.Distribution.GetTargetKind())
	record.SourceTargetID = strings.TrimSpace(staged.Distribution.GetTargetId())
	if record.SourceTargetKind == "" && record.SourceTargetID == "" && record.SourceScenario != "" {
		record.SourceTargetKind, record.SourceTargetID = "scenario", record.SourceScenario
	}
	record.SourceDigest = staged.Distribution.GetSourceDigest()
	record.ClosureDigest = staged.Distribution.GetClosureDigest()
	record.RecipeDigest = staged.Distribution.GetRecipeDigest()
	record.PolicyDigest = staged.Distribution.GetPolicyDigest()
	record.ArtifactID = staged.Distribution.GetArtifactId()
	record.ApprovalDigest, err = mirrorApprovalDigest(record)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("could not bind source identity to the mirror plan"))
	}
	if err := s.server.sourceMirrorStore.Create(ctx, record); err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("could not persist the reviewed source mirror plan"))
	}
	return connect.NewResponse(mirrorOperationProto(record)), nil
}

func (s *sourceMirrorConnectServer) GetMirrorOperation(ctx context.Context, req *connect.Request[source_mirror.GetMirrorOperationRequest]) (*connect.Response[source_mirror.MirrorOperation], error) {
	if req == nil || req.Msg == nil || strings.TrimSpace(req.Msg.GetOperationId()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("operation id is required"))
	}
	if s.server.sourceMirrorStore == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("source mirror operation store is unavailable"))
	}
	if authErr := sourceMirrorHumanGuard(ctx, "read source mirror operation"); authErr != nil {
		return nil, authErr
	}
	record, err := s.server.sourceMirrorStore.Get(ctx, req.Msg.GetOperationId())
	if errors.Is(err, ErrMirrorOperationNotFound) {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("source mirror operation could not be read"))
	}
	if record.State == mirrorApplying {
		repo, repoErr := s.server.mutationRepo(ctx, record.RepositoryID)
		if repoErr == nil && mirrorTargetIdentity(repositoryIDFor(repo), repo.Path) == record.TargetIdentity {
			unlock, lockErr := s.server.repoLock.Acquire(ctx, repo.Path)
			if lockErr == nil {
				readback, reconcileErr := sourceexport.ReconcileDestinationPlan(repo.Path, record.Plan)
				category, safeError := "", ""
				if reconcileErr != nil {
					readback.State = mirrorUnknown
					readback.Receipt.PlanDigest = record.Plan.Digest
					category, safeError = "destination_readback_failed", "The interrupted destination write could not be verified."
				} else if readback.State == mirrorUnknown {
					category, safeError = "destination_drift", "The destination differs from the reviewed source manifest."
				}
				_ = s.server.sourceMirrorStore.Transition(ctx, record.ID, []string{mirrorApplying}, readback.State, readback.Receipt, category, safeError, time.Now().UTC())
				unlock()
				record, _ = s.server.sourceMirrorStore.Get(ctx, record.ID)
			}
		} else {
			_ = s.server.sourceMirrorStore.Transition(ctx, record.ID, []string{mirrorApplying}, mirrorUnknown, sourceexport.ApplyReceipt{PlanDigest: record.Plan.Digest}, "destination_reconciliation_unavailable", "The destination could not be checked after an interrupted apply.", time.Now().UTC())
			record, _ = s.server.sourceMirrorStore.Get(ctx, record.ID)
		}
	}
	return connect.NewResponse(mirrorOperationProto(record)), nil
}

type mirrorOperationPageCursor struct {
	DistributionID string `json:"distribution_id"`
	RepositoryID   string `json:"repository_id"`
	CreatedAtNS    int64  `json:"created_at_ns"`
	OperationID    string `json:"operation_id"`
}

func (s *sourceMirrorConnectServer) ListMirrorOperations(ctx context.Context, req *connect.Request[source_mirror.ListMirrorOperationsRequest]) (*connect.Response[source_mirror.ListMirrorOperationsResponse], error) {
	if req == nil || req.Msg == nil || strings.TrimSpace(req.Msg.GetDistributionId()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("source distribution id is required"))
	}
	if s.server.sourceMirrorStore == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("source mirror operation store is unavailable"))
	}
	if authErr := sourceMirrorHumanGuard(ctx, "list source mirror operations"); authErr != nil {
		return nil, authErr
	}
	pageSize := int(req.Msg.GetPageSize())
	if pageSize == 0 {
		pageSize = 25
	}
	if pageSize < 1 || pageSize > 100 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("page_size must be between 1 and 100"))
	}
	distributionID, repositoryID := strings.TrimSpace(req.Msg.GetDistributionId()), strings.TrimSpace(req.Msg.GetRepositoryId())
	var afterNS int64
	afterID := ""
	if token := strings.TrimSpace(req.Msg.GetPageToken()); token != "" {
		if len(token) > 2048 {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("page token is invalid"))
		}
		raw, err := base64.RawURLEncoding.DecodeString(token)
		var cursor mirrorOperationPageCursor
		if err != nil || json.Unmarshal(raw, &cursor) != nil || cursor.DistributionID != distributionID || cursor.RepositoryID != repositoryID || cursor.CreatedAtNS <= 0 || strings.TrimSpace(cursor.OperationID) == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("page token is invalid for this distribution and destination filter"))
		}
		afterNS, afterID = cursor.CreatedAtNS, cursor.OperationID
	}
	page, err := s.server.sourceMirrorStore.ListSummaries(ctx, distributionID, repositoryID, afterNS, afterID, pageSize+1)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("source mirror operation history could not be read"))
	}
	response := &source_mirror.ListMirrorOperationsResponse{}
	hasMore := len(page.Operations) > pageSize
	if hasMore {
		page.Operations = page.Operations[:pageSize]
	}
	for _, item := range page.Operations {
		response.Operations = append(response.Operations, &source_mirror.MirrorOperationSummary{
			OperationId: item.ID, State: item.State, DistributionId: item.DistributionID, RepositoryId: item.RepositoryID,
			DestinationPrefix: item.DestinationPrefix, ArtifactDigest: item.ArtifactDigest, ErrorCategory: item.ErrorCategory,
			SafeError: item.SafeError, CreatedAt: timestamppb.New(item.CreatedAt), UpdatedAt: timestamppb.New(item.UpdatedAt),
			SourceTargetKind: item.SourceTargetKind, SourceTargetId: item.SourceTargetID,
		})
	}
	if hasMore && len(page.Operations) > 0 {
		last := page.Operations[len(page.Operations)-1]
		cursor, err := json.Marshal(mirrorOperationPageCursor{DistributionID: distributionID, RepositoryID: repositoryID, CreatedAtNS: last.CreatedAtNS, OperationID: last.ID})
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.New("could not encode source mirror history cursor"))
		}
		response.NextPageToken = base64.RawURLEncoding.EncodeToString(cursor)
	}
	return connect.NewResponse(response), nil
}

func (s *sourceMirrorConnectServer) ConfirmMirror(ctx context.Context, req *connect.Request[source_mirror.ConfirmMirrorRequest]) (*connect.Response[source_mirror.MirrorIntent], error) {
	if req == nil || req.Msg == nil || strings.TrimSpace(req.Msg.GetOperationId()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("operation id is required"))
	}
	if s.server.sourceMirrorStore == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("source mirror operation store is unavailable"))
	}
	principal, ok := policygate.PrincipalFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("authenticate before confirming a source mirror"))
	}
	if principal.Kind != cliutil.CallerKindHuman {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("only a human can confirm a source mirror"))
	}
	record, err := s.server.sourceMirrorStore.Get(ctx, req.Msg.GetOperationId())
	if err != nil {
		return nil, mirrorStoreError(err)
	}
	if (record.State != mirrorPrepared && record.State != mirrorUnknown) || record.Plan.ConflictCount != 0 {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("source mirror plan is not eligible for confirmation"))
	}
	if len(record.Unresolved) > 0 {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("source dependency closure has unresolved obligations; resolve them and create a new verified export before copying"))
	}
	if !mirrorApprovalRecordValid(record) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("persisted mirror approval identity is invalid"))
	}
	if err := s.server.verifyMirrorPlanCurrent(ctx, record, record.State == mirrorUnknown); err != nil {
		return nil, connect.NewError(connect.CodeAborted, errors.New("source or destination changed; prepare and review a new plan"))
	}
	intent, err := s.server.intentService.Issue(ctx, principal, policygate.IntentRequest{RepositoryID: record.RepositoryID, Operation: sourceMirrorApplyOperation, ExpectedRevision: record.Plan.Digest, SubjectDigest: record.ApprovalDigest, PolicyVersion: "gct-source-mirror-v1"})
	if err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("could not issue single-use source mirror confirmation"))
	}
	return connect.NewResponse(&source_mirror.MirrorIntent{IntentId: intent.ID, OperationId: record.ID, ExpiresAt: intent.ExpiresAt.UTC().Format(time.RFC3339Nano), SingleUse: true}), nil
}

func (s *sourceMirrorConnectServer) ApplyMirror(ctx context.Context, req *connect.Request[source_mirror.ApplyMirrorRequest]) (*connect.Response[source_mirror.MirrorOperation], error) {
	if req == nil || req.Msg == nil || strings.TrimSpace(req.Msg.GetOperationId()) == "" || strings.TrimSpace(req.Msg.GetIntentId()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("operation and confirmation intent are required"))
	}
	if s.server.sourceMirrorStore == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("source mirror operation store is unavailable"))
	}
	principal, ok := policygate.PrincipalFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("authenticate before applying a source mirror"))
	}
	if principal.Kind != cliutil.CallerKindHuman {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("agents cannot apply source mirrors"))
	}
	record, err := s.server.sourceMirrorStore.Get(ctx, req.Msg.GetOperationId())
	if err != nil {
		return nil, mirrorStoreError(err)
	}
	if record.State == mirrorApplied {
		return connect.NewResponse(mirrorOperationProto(record)), nil
	}
	if record.State != mirrorPrepared && record.State != mirrorUnknown {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("source mirror operation is not ready to apply"))
	}
	if len(record.Unresolved) > 0 {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("source dependency closure has unresolved obligations; resolve them and create a new verified export before copying"))
	}
	if !mirrorApprovalRecordValid(record) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("persisted mirror approval identity is invalid"))
	}
	staged, err := s.server.StageVerifiedSourceExport(ctx, record.DistributionID)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("verified source export is no longer available"))
	}
	defer staged.Close()
	if !sameMirrorSourceIdentity(staged.Distribution, record) {
		return nil, connect.NewError(connect.CodeAborted, errors.New("verified source artifact changed since confirmation"))
	}
	if !sameMirrorReviewEvidence(staged, record) {
		return nil, connect.NewError(connect.CodeAborted, errors.New("source obligations or runtime requirements changed since review"))
	}
	repo, err := s.server.mutationRepo(ctx, record.RepositoryID)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	if mirrorTargetIdentity(repositoryIDFor(repo), repo.Path) != record.TargetIdentity {
		return nil, connect.NewError(connect.CodeAborted, errors.New("destination repository identity changed"))
	}
	unlock, err := s.server.repoLock.Acquire(ctx, repo.Path)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("destination repository is busy"))
	}
	defer unlock()
	current, err := staged.PlanDestination(record.TargetIdentity, repo.Path, record.DestinationPrefix)
	if err != nil || !sameMirrorSourcePlan(current, record.Plan) || (record.State == mirrorPrepared && current.Digest != record.Plan.Digest) || current.ConflictCount != 0 {
		return nil, connect.NewError(connect.CodeAborted, errors.New("source or destination changed since plan review"))
	}
	consumed, err := s.server.intentService.Consume(ctx, principal, req.Msg.GetIntentId(), record.RepositoryID, sourceMirrorApplyOperation, record.Plan.Digest, record.ApprovalDigest)
	if err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("source mirror confirmation is expired, used, or does not match this plan"))
	}
	writeCtx := policygate.WithIntent(ctx, consumed.AsHumanIntent())
	if err := requireHumanMutation(writeCtx, "source mirror apply"); err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, err)
	}
	if err := s.server.sourceMirrorStore.Transition(ctx, record.ID, []string{record.State}, mirrorApplying, sourceexport.ApplyReceipt{}, "", "", time.Now().UTC()); err != nil {
		return nil, connect.NewError(connect.CodeAborted, errors.New("source mirror operation was claimed by another request"))
	}
	receipt, applyErr := sourceexport.ApplyDestinationPlan(repo.Path, staged.Root, staged.Files, record.Plan, func(targetIdentity, planDigest string) error {
		if targetIdentity != record.TargetIdentity || planDigest != record.Plan.Digest {
			return errors.New("confirmation binding does not match the reviewed target")
		}
		return requireHumanMutation(writeCtx, "source mirror apply")
	})
	if record.State == mirrorUnknown {
		receipt.AppliedPaths = mergeMirrorPaths(record.AppliedPaths, receipt.AppliedPaths)
	}
	if applyErr != nil {
		_ = s.server.sourceMirrorStore.Transition(ctx, record.ID, []string{mirrorApplying}, mirrorUnknown, receipt, "destination_apply_failed", "Some destination files may have been written; inspect this operation before retrying.", time.Now().UTC())
		s.server.auditLogAsync(AuditEntry{Operation: AuditOperation("source_mirror_apply"), RepoDir: repo.Path, Success: false, Error: "source mirror apply failed; operation retained for recovery", Timestamp: time.Now().UTC()})
		return nil, connect.NewError(connect.CodeAborted, errors.New("source mirror did not complete; operation state is retained for recovery"))
	}
	if err := s.server.sourceMirrorStore.Transition(ctx, record.ID, []string{mirrorApplying}, mirrorApplied, receipt, "", "", time.Now().UTC()); err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("files were written and verified; operation receipt will be reconciled on read"))
	}
	s.server.auditLogAsync(AuditEntry{Operation: AuditOperation("source_mirror_apply"), RepoDir: repo.Path, Success: true, Timestamp: time.Now().UTC()})
	updated, err := s.server.sourceMirrorStore.Get(ctx, record.ID)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("source mirror receipt could not be read"))
	}
	return connect.NewResponse(mirrorOperationProto(updated)), nil
}

func (s *Server) verifyMirrorPlanCurrent(ctx context.Context, record MirrorOperationRecord, allowPartial bool) error {
	staged, err := s.StageVerifiedSourceExport(ctx, record.DistributionID)
	if err != nil {
		return err
	}
	defer staged.Close()
	if !sameMirrorSourceIdentity(staged.Distribution, record) {
		return errors.New("source artifact changed")
	}
	if !sameMirrorReviewEvidence(staged, record) {
		return errors.New("source obligations or runtime requirements changed")
	}
	repo, err := s.mutationRepo(ctx, record.RepositoryID)
	if err != nil {
		return err
	}
	if mirrorTargetIdentity(repositoryIDFor(repo), repo.Path) != record.TargetIdentity {
		return errors.New("destination identity changed")
	}
	current, err := staged.PlanDestination(record.TargetIdentity, repo.Path, record.DestinationPrefix)
	if err != nil {
		return err
	}
	if current.ConflictCount != 0 || !sameMirrorSourcePlan(current, record.Plan) || (!allowPartial && current.Digest != record.Plan.Digest) {
		return errors.New("mirror plan changed")
	}
	return nil
}

func sameMirrorReviewEvidence(staged *StagedSourceExport, record MirrorOperationRecord) bool {
	return staged != nil && sameMirrorStrings(staged.Unresolved, record.Unresolved) && sameMirrorStrings(staged.RuntimeRequirements, record.RuntimeRequirements)
}

func sameMirrorStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	left = append([]string(nil), left...)
	right = append([]string(nil), right...)
	sort.Strings(left)
	sort.Strings(right)
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func sameMirrorSourcePlan(current, reviewed sourceexport.DestinationPlan) bool {
	if current.TargetIdentity != reviewed.TargetIdentity || current.Prefix != reviewed.Prefix || len(current.Files) != len(reviewed.Files) {
		return false
	}
	for i, file := range current.Files {
		prior := reviewed.Files[i]
		if file.Path != prior.Path || file.SHA256 != prior.SHA256 || file.Mode != prior.Mode || file.SizeBytes != prior.SizeBytes {
			return false
		}
	}
	return true
}

func sameMirrorSourceIdentity(distribution interface {
	GetScenario() string
	GetTargetKind() string
	GetTargetId() string
	GetSourceDigest() string
	GetClosureDigest() string
	GetRecipeDigest() string
	GetPolicyDigest() string
	GetArtifactId() string
	GetArtifactDigest() string
}, record MirrorOperationRecord) bool {
	if distribution == nil {
		return false
	}
	kind, id := distribution.GetTargetKind(), distribution.GetTargetId()
	if kind == "" && id == "" {
		kind, id = "scenario", distribution.GetScenario()
	}
	return distribution.GetScenario() == record.SourceScenario && kind == record.SourceTargetKind && id == record.SourceTargetID && distribution.GetSourceDigest() == record.SourceDigest && distribution.GetClosureDigest() == record.ClosureDigest && distribution.GetRecipeDigest() == record.RecipeDigest && distribution.GetPolicyDigest() == record.PolicyDigest && distribution.GetArtifactId() == record.ArtifactID && distribution.GetArtifactDigest() == record.ArtifactDigest
}

func sourceMirrorIdentityComplete(distribution interface {
	GetScenario() string
	GetTargetKind() string
	GetTargetId() string
	GetSourceDigest() string
	GetClosureDigest() string
	GetRecipeDigest() string
	GetPolicyDigest() string
	GetArtifactId() string
	GetArtifactDigest() string
}) bool {
	if distribution == nil {
		return false
	}
	kind, id := strings.TrimSpace(distribution.GetTargetKind()), strings.TrimSpace(distribution.GetTargetId())
	if kind == "" && id == "" {
		kind, id = "scenario", strings.TrimSpace(distribution.GetScenario())
	}
	return (kind == "scenario" || kind == "resource") && id != "" && (distribution.GetScenario() == "" || (kind == "scenario" && id == distribution.GetScenario())) && strings.TrimSpace(distribution.GetSourceDigest()) != "" && strings.TrimSpace(distribution.GetClosureDigest()) != "" && strings.TrimSpace(distribution.GetRecipeDigest()) != "" && strings.TrimSpace(distribution.GetPolicyDigest()) != "" && strings.TrimSpace(distribution.GetArtifactId()) != "" && strings.TrimSpace(distribution.GetArtifactDigest()) != ""
}

func mirrorApprovalRecordValid(record MirrorOperationRecord) bool {
	computed, err := mirrorApprovalDigest(record)
	return err == nil && computed == record.ApprovalDigest && sourceMirrorIdentityComplete(mirrorDistributionIdentity{scenario: record.SourceScenario, targetKind: record.SourceTargetKind, targetID: record.SourceTargetID, sourceDigest: record.SourceDigest, closureDigest: record.ClosureDigest, recipeDigest: record.RecipeDigest, policyDigest: record.PolicyDigest, artifactID: record.ArtifactID, artifactDigest: record.ArtifactDigest})
}

type mirrorDistributionIdentity struct{ scenario, targetKind, targetID, sourceDigest, closureDigest, recipeDigest, policyDigest, artifactID, artifactDigest string }

func (d mirrorDistributionIdentity) GetScenario() string       { return d.scenario }
func (d mirrorDistributionIdentity) GetTargetKind() string     { return d.targetKind }
func (d mirrorDistributionIdentity) GetTargetId() string       { return d.targetID }
func (d mirrorDistributionIdentity) GetSourceDigest() string   { return d.sourceDigest }
func (d mirrorDistributionIdentity) GetClosureDigest() string  { return d.closureDigest }
func (d mirrorDistributionIdentity) GetRecipeDigest() string   { return d.recipeDigest }
func (d mirrorDistributionIdentity) GetPolicyDigest() string   { return d.policyDigest }
func (d mirrorDistributionIdentity) GetArtifactId() string     { return d.artifactID }
func (d mirrorDistributionIdentity) GetArtifactDigest() string { return d.artifactDigest }

func mirrorApprovalDigest(record MirrorOperationRecord) (string, error) {
	identity, err := json.Marshal(struct {
		OperationID    string   `json:"operation_id"`
		DistributionID string   `json:"distribution_id"`
		SourceScenario string   `json:"source_scenario"`
		TargetKind     string   `json:"source_target_kind"`
		TargetID       string   `json:"source_target_id"`
		SourceDigest   string   `json:"source_digest"`
		ClosureDigest  string   `json:"closure_digest"`
		RecipeDigest   string   `json:"recipe_digest"`
		PolicyDigest   string   `json:"policy_digest"`
		ArtifactID     string   `json:"artifact_id"`
		ArtifactDigest string   `json:"artifact_digest"`
		TargetIdentity string   `json:"target_identity"`
		PlanDigest     string   `json:"plan_digest"`
		Unresolved     []string `json:"unresolved_obligations"`
		Runtime        []string `json:"runtime_requirements"`
	}{record.ID, record.DistributionID, record.SourceScenario, record.SourceTargetKind, record.SourceTargetID, record.SourceDigest, record.ClosureDigest, record.RecipeDigest, record.PolicyDigest, record.ArtifactID, record.ArtifactDigest, record.TargetIdentity, record.Plan.Digest, record.Unresolved, record.RuntimeRequirements})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(identity)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func mergeMirrorPaths(existing, latest []string) []string {
	seen := make(map[string]struct{}, len(existing)+len(latest))
	merged := make([]string, 0, len(existing)+len(latest))
	for _, path := range append(append([]string(nil), existing...), latest...) {
		if _, ok := seen[path]; ok {
			continue
		}
		seen[path] = struct{}{}
		merged = append(merged, path)
	}
	sort.Strings(merged)
	return merged
}

func mirrorTargetIdentity(repositoryID, repoPath string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(repositoryID) + "\x00" + filepath.Clean(repoPath)))
	return "gct-target:sha256:" + hex.EncodeToString(sum[:])
}

func mirrorStoreError(err error) error {
	if errors.Is(err, ErrMirrorOperationNotFound) {
		return connect.NewError(connect.CodeNotFound, err)
	}
	return connect.NewError(connect.CodeUnavailable, errors.New("source mirror operation store is unavailable"))
}

func sourceMirrorHumanGuard(ctx context.Context, action string) *connect.Error {
	principal, ok := policygate.PrincipalFromContext(ctx)
	if !ok {
		return connect.NewError(connect.CodeUnauthenticated, fmt.Errorf("authenticate before %s", action))
	}
	if principal.Kind != cliutil.CallerKindHuman {
		return connect.NewError(connect.CodePermissionDenied, fmt.Errorf("only a human can %s", action))
	}
	return nil
}

func mirrorOperationProto(record MirrorOperationRecord) *source_mirror.MirrorOperation {
	msg := &source_mirror.MirrorOperation{OperationId: record.ID, State: record.State, DistributionId: record.DistributionID, RepositoryId: record.RepositoryID, TargetIdentity: record.TargetIdentity, DestinationPrefix: record.DestinationPrefix, PlanDigest: record.Plan.Digest, AddCount: int32(record.Plan.AddCount), IdenticalCount: int32(record.Plan.SameCount), ConflictCount: int32(record.Plan.ConflictCount), UnresolvedObligations: record.Unresolved, RuntimeRequirements: record.RuntimeRequirements, ArtifactDigest: record.ArtifactDigest, ManifestDigest: record.ManifestDigest, AppliedPaths: record.AppliedPaths, ErrorCategory: record.ErrorCategory, SafeError: record.SafeError, CreatedAt: timestamppb.New(record.CreatedAt), UpdatedAt: timestamppb.New(record.UpdatedAt), SourceScenario: record.SourceScenario, SourceDigest: record.SourceDigest, ClosureDigest: record.ClosureDigest, RecipeDigest: record.RecipeDigest, PolicyDigest: record.PolicyDigest, ArtifactId: record.ArtifactID, ApprovalDigest: record.ApprovalDigest, SourceTargetKind: record.SourceTargetKind, SourceTargetId: record.SourceTargetID}
	for _, file := range record.Plan.Files {
		msg.Files = append(msg.Files, &source_mirror.MirrorFile{Path: file.Path, Change: string(file.Kind), Sha256: file.SHA256, Mode: file.Mode, SizeBytes: file.SizeBytes, PreimageSha256: file.PreimageSHA256, PreimageMode: file.PreimageMode})
	}
	return msg
}
