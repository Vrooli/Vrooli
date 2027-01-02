package artifacts

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"content-desk/handlers/intents"
	ledgerhandler "content-desk/handlers/ledger"
	"content-desk/handlers/review"
	"content-desk/integrations/channelmanager"
	internalartifacts "content-desk/internal/artifacts"
	internalcampaigns "content-desk/internal/campaigns"
	internalclaims "content-desk/internal/claims"
	localdb "content-desk/internal/database"
	internalintents "content-desk/internal/intents"
	internalledger "content-desk/internal/ledger"
	internalposttypes "content-desk/internal/posttypes"
	internalprojects "content-desk/internal/projects"
	internalreview "content-desk/internal/review"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/storage"
	artifactsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/artifacts"
	artifactsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/artifacts/artifacts_v1connect"
	intentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/intents"
	intentsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/intents/intents_v1connect"
	ledgerv1 "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/ledger"
	ledgerconnect "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/ledger/ledger_v1connect"
	reviewv1 "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/review"
	reviewconnect "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/review/review_v1connect"
)

type localQueue struct {
	calls     int
	submitted []channelmanager.Submission
	err       error
}

func (*localQueue) CheckEligibility(_ context.Context, t channelmanager.Target) (channelmanager.Eligibility, error) {
	return channelmanager.Eligibility{Status: "eligible", IdentityRevision: "identity-v1", Destination: t.Destination, Route: t.Route, PlatformID: "linkedin", CheckedAt: time.Now().UTC().Format(time.RFC3339Nano), ExpiresAt: time.Now().Add(time.Minute).UTC().Format(time.RFC3339Nano)}, nil
}
func (q *localQueue) SubmitRelease(_ context.Context, submission channelmanager.Submission) (channelmanager.Receipt, error) {
	q.calls++
	q.submitted = append(q.submitted, submission)
	if q.err != nil {
		return channelmanager.Receipt{}, q.err
	}
	return channelmanager.Receipt{ID: "test-release", ActionID: "test-action", Status: "queued"}, nil
}

func openWorkflowDatabase(t *testing.T, path string) *database.RoutedDB {
	t.Helper()
	dsn, err := storage.SQLiteDSNAt(path, storage.SQLiteTuning{TxLock: "immediate"})
	require.NoError(t, err)
	primary, err := sql.Open("sqlite", dsn)
	require.NoError(t, err)
	primary.SetMaxOpenConns(1)
	db := database.NewFromPrimary(primary)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestCampaignFreeDraftReviewApprovalPlanAndQueueWorkflowPersists(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "pp9-manual-recovery.db")
	db := openWorkflowDatabase(t, dbPath)
	require.NoError(t, database.EnsureSchemas(ctx, db,
		database.SchemaProviderFunc(localdb.SystemSchema), database.SchemaProviderFunc(internalartifacts.Schema),
		database.SchemaProviderFunc(internalcampaigns.Schema), database.SchemaProviderFunc(internalclaims.Schema),
		database.SchemaProviderFunc(internalintents.Schema), database.SchemaProviderFunc(internalledger.Schema),
		database.SchemaProviderFunc(internalposttypes.Schema), database.SchemaProviderFunc(internalprojects.Schema),
		database.SchemaProviderFunc(internalreview.Schema)))
	_, err := db.ExecContext(ctx, `UPDATE post_types SET status='active' WHERE id='dev-log'`)
	require.NoError(t, err)
	repo := internalartifacts.NewSQLiteRepository(db)
	queue := &localQueue{}
	artifactPath, artifactHandler := artifactsconnect.NewArtifactsServiceHandler(handler{repo: repo, submitter: queue, eligibility: queue})
	router := mux.NewRouter()
	connectx.RegisterServices(router, connectx.ServiceMount{Path: artifactPath, Handler: artifactHandler})
	review.Module(db).Mount(router)
	intents.Module(db).Mount(router)
	server := httptest.NewServer(router)
	artifactClient := artifactsconnect.NewArtifactsServiceClient(http.DefaultClient, server.URL)
	reviewClient := reviewconnect.NewReviewServiceClient(http.DefaultClient, server.URL)
	intentClient := intentsconnect.NewPublicationIntentServiceClient(http.DefaultClient, server.URL)

	createRequest := &artifactsv1.CreateDraftRequest{PostTypeId: "dev-log", Body: "Synthetic draft placeholder.", Channel: "linkedin", Format: "post", IdempotencyKey: "synthetic-workflow-create"}
	created, err := artifactClient.CreateDraft(ctx, connect.NewRequest(createRequest))
	require.NoError(t, err)
	replayed, err := artifactClient.CreateDraft(ctx, connect.NewRequest(createRequest))
	require.NoError(t, err)
	require.Equal(t, created.Msg.Draft.Id, replayed.Msg.Draft.Id, "retry after an ambiguous response must recover the same persisted draft")
	changedCreate := *createRequest
	changedCreate.Body = "Different synthetic wording"
	_, err = artifactClient.CreateDraft(ctx, connect.NewRequest(&changedCreate))
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	draft := created.Msg.Draft
	require.Empty(t, draft.CampaignId)
	require.Equal(t, "unassigned", draft.ProjectId)
	require.Equal(t, "requested", draft.Status)
	edited, err := artifactClient.UpdateDraftBody(ctx, connect.NewRequest(&artifactsv1.UpdateDraftBodyRequest{Id: draft.Id, Body: "A synthetic note tied to a local evidence receipt."}))
	require.NoError(t, err)
	draft = edited.Msg.Draft
	current, wordingID, verdicts := reviewFixture(t, ctx, artifactClient, reviewClient, draft)
	_, err = artifactClient.ApproveDraft(ctx, connect.NewRequest(&artifactsv1.ApproveDraftRequest{Id: draft.Id, ExpectedRevisionId: current.RevisionId, ExpectedBody: current.Body}))
	require.NoError(t, err)
	afterWording, err := artifactClient.GetDraftCurrentRevision(ctx, connect.NewRequest(&artifactsv1.GetDraftCurrentRevisionRequest{Id: draft.Id}))
	require.NoError(t, err)
	releaseIntent := &artifactsv1.ReleaseIntent{IdentityId: "synthetic-test-identity", Lane: "test-lane", Route: "manual", Visibility: "public", Destination: "org:fixture", EditorialPackageId: wordingID,
		ScheduledAt: time.Now().UTC().Add(time.Hour).Format(time.RFC3339), ExpiresAt: time.Now().UTC().Add(2 * time.Hour).Format(time.RFC3339), TimeZone: "UTC"}
	preview, err := artifactClient.GetReleaseReadiness(ctx, connect.NewRequest(&artifactsv1.GetReleaseReadinessRequest{DraftId: draft.Id, Intent: releaseIntent}))
	require.NoError(t, err)
	require.Equal(t, "needs_decision", preview.Msg.Decision, preview.Msg.Reasons)
	require.False(t, preview.Msg.ExternalActionAllowed)
	require.Equal(t, "editorial_only", preview.Msg.Approval)
	approval := &artifactsv1.ApproveDraftRequest{Id: draft.Id, Intent: releaseIntent, ExpectedPackageDigest: preview.Msg.Preview.PackageDigest, ExpectedRevisionId: current.RevisionId, ExpectedBody: current.Body}
	releaseIntent.FirstComment = "unreviewed change"
	_, err = artifactClient.ApproveDraft(ctx, connect.NewRequest(approval))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	releaseIntent.FirstComment = ""
	approved, err := artifactClient.ApproveDraft(ctx, connect.NewRequest(approval))
	require.NoError(t, err)
	require.Equal(t, "approved", approved.Msg.Draft.Status)
	afterDecision, err := artifactClient.GetDraftCurrentRevision(ctx, connect.NewRequest(&artifactsv1.GetDraftCurrentRevisionRequest{Id: draft.Id}))
	require.NoError(t, err)
	require.Equal(t, afterWording.Msg.CurrentRevision.ApprovedAt, afterDecision.Msg.CurrentRevision.ApprovedAt, "wording approval preserved")
	intent, err := intentClient.SetPublicationIntent(ctx, connect.NewRequest(&intentsv1.SetPublicationIntentRequest{DraftId: draft.Id, Destination: draft.Channel, DesiredLocalDate: "2026-12-01", TimeZone: "UTC", Daypart: "morning", ExpectedRevisionId: current.RevisionId, ExpectedBody: current.Body, IdempotencyKey: "synthetic-workflow-plan"}))
	require.NoError(t, err)
	require.Equal(t, "desired", intent.Msg.Intent.Status)
	releaseRequest := &artifactsv1.SubmitReleaseDraftRequest{Id: draft.Id, IdempotencyKey: "synthetic-workflow-handoff", DecisionId: approved.Msg.DecisionId, PackageDigest: approved.Msg.PackageDigest, DraftRevisionId: current.RevisionId}
	queue.err = errors.New("synthetic Channel Manager outage")
	_, err = artifactClient.SubmitReleaseDraft(ctx, connect.NewRequest(releaseRequest))
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
	require.Equal(t, 1, queue.calls)
	failedAttempt := queue.submitted[0]
	require.Equal(t, draft.Id, failedAttempt.DraftID)
	require.Equal(t, current.RevisionId, failedAttempt.DraftRevisionID, "even a failed handoff is bound to the exact approved revision")
	observation := &artifactsv1.RecordReleaseOutcomeRequest{ReceiptId: "test-release", DraftId: draft.Id, DraftRevisionId: current.RevisionId, PackageDigest: approved.Msg.PackageDigest, Status: "published", PlatformPostId: "synthetic-post",
		PublishedUrl: "https://example.test/fixture", PublishedAt: releaseIntent.ScheduledAt, ObservedAt: releaseIntent.ScheduledAt, AttemptId: "attempt-1", ObservationId: "observation-1", EvidenceSource: "manual"}
	_, err = artifactClient.RecordReleaseOutcomeV2(ctx, connect.NewRequest(observation))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "callback waits for the original release id")
	_, err = artifactClient.RecordReleaseOutcome(ctx, connect.NewRequest(observation))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "unversioned callback never advances a draft")
	stillApproved, err := artifactClient.GetDraftCurrentRevision(ctx, connect.NewRequest(&artifactsv1.GetDraftCurrentRevisionRequest{Id: draft.Id}))
	require.NoError(t, err)
	require.Equal(t, current.RevisionId, stillApproved.Msg.CurrentRevision.RevisionId)
	require.Equal(t, "approved", stillApproved.Msg.CurrentRevision.Status, "peer outage must not discard or unapprove local editorial work")

	staleDraft, err := artifactClient.CreateDraft(ctx, connect.NewRequest(&artifactsv1.CreateDraftRequest{PostTypeId: "dev-log", Body: "Stale synthetic wording.", Channel: "linkedin", Format: "post"}))
	require.NoError(t, err)
	staleBasis, err := artifactClient.GetDraftCurrentRevision(ctx, connect.NewRequest(&artifactsv1.GetDraftCurrentRevisionRequest{Id: staleDraft.Msg.Draft.Id}))
	require.NoError(t, err)
	_, err = artifactClient.UpdateDraftBody(ctx, connect.NewRequest(&artifactsv1.UpdateDraftBodyRequest{Id: staleDraft.Msg.Draft.Id, Body: "New synthetic wording."}))
	require.NoError(t, err)
	_, err = reviewClient.RecordReviewRun(ctx, connect.NewRequest(&reviewv1.RecordReviewRunRequest{DraftId: staleDraft.Msg.Draft.Id, ExpectedRevisionId: staleBasis.Msg.CurrentRevision.RevisionId, ExpectedBody: staleBasis.Msg.CurrentRevision.Body, Verdicts: verdicts}))
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	beforeRestart, err := reviewClient.ListReviewRuns(ctx, connect.NewRequest(&reviewv1.ListReviewRunsRequest{}))
	require.NoError(t, err)
	require.Len(t, beforeRestart.Msg.ReviewRuns, 1, "a stale retry must not create a review receipt")
	server.Close()

	// Reopen the file-backed database with a new pool, then remount the API to
	// prove the exact approval survives a producer restart and permits explicit
	// manual retry.
	require.NoError(t, db.Close())
	db = openWorkflowDatabase(t, dbPath)
	require.NoError(t, database.EnsureSchemas(ctx, db,
		database.SchemaProviderFunc(localdb.SystemSchema), database.SchemaProviderFunc(internalartifacts.Schema),
		database.SchemaProviderFunc(internalcampaigns.Schema), database.SchemaProviderFunc(internalclaims.Schema),
		database.SchemaProviderFunc(internalintents.Schema), database.SchemaProviderFunc(internalledger.Schema),
		database.SchemaProviderFunc(internalposttypes.Schema), database.SchemaProviderFunc(internalprojects.Schema),
		database.SchemaProviderFunc(internalreview.Schema)))
	repo = internalartifacts.NewSQLiteRepository(db)
	router = mux.NewRouter()
	queue.err = nil
	artifactPath, artifactHandler = artifactsconnect.NewArtifactsServiceHandler(handler{repo: repo, submitter: queue, eligibility: queue})
	connectx.RegisterServices(router, connectx.ServiceMount{Path: artifactPath, Handler: artifactHandler})
	review.Module(db).Mount(router)
	intents.Module(db).Mount(router)
	server = httptest.NewServer(router)
	defer server.Close()
	artifactClient = artifactsconnect.NewArtifactsServiceClient(http.DefaultClient, server.URL)
	reviewClient = reviewconnect.NewReviewServiceClient(http.DefaultClient, server.URL)
	intentClient = intentsconnect.NewPublicationIntentServiceClient(http.DefaultClient, server.URL)
	require.Equal(t, 1, queue.calls, "database reopen and API mount must not trigger an automatic retry")
	persistedBeforeRetry, err := artifactClient.GetDraftCurrentRevision(ctx, connect.NewRequest(&artifactsv1.GetDraftCurrentRevisionRequest{Id: draft.Id}))
	require.NoError(t, err)
	require.Equal(t, current.RevisionId, persistedBeforeRetry.Msg.CurrentRevision.RevisionId)
	require.Equal(t, "approved", persistedBeforeRetry.Msg.CurrentRevision.Status)
	release, err := artifactClient.SubmitReleaseDraft(ctx, connect.NewRequest(releaseRequest))
	require.NoError(t, err)
	require.Equal(t, "queued", release.Msg.ReleaseStatus)
	require.Equal(t, 2, queue.calls, "the caller explicitly retries after the peer recovers")
	require.Len(t, queue.submitted, 2)
	require.Equal(t, failedAttempt, queue.submitted[1], "manual retry retains the same idempotency key and approved revision")
	replayedAfterRestart, err := artifactClient.CreateDraft(ctx, connect.NewRequest(createRequest))
	require.NoError(t, err)
	require.Equal(t, draft.Id, replayedAfterRestart.Msg.Draft.Id, "durable create operation key must recover the existing draft after API remount")
	allDrafts, err := artifactClient.ListDrafts(ctx, connect.NewRequest(&artifactsv1.ListDraftsRequest{}))
	require.NoError(t, err)
	require.Len(t, allDrafts.Msg.Drafts, 2, "same-key create replay must not add a duplicate after API remount")
	persisted, err := artifactClient.GetDraftCurrentRevision(ctx, connect.NewRequest(&artifactsv1.GetDraftCurrentRevisionRequest{Id: draft.Id}))
	require.NoError(t, err)
	require.Equal(t, "approved", persisted.Msg.CurrentRevision.Status)
	require.True(t, persisted.Msg.CurrentRevision.HasApplicableReview)
	require.True(t, persisted.Msg.CurrentRevision.HasApplicableApproval)
	runs, err := reviewClient.ListReviewRuns(ctx, connect.NewRequest(&reviewv1.ListReviewRunsRequest{}))
	require.NoError(t, err)
	require.Len(t, runs.Msg.ReviewRuns, 1)
	planned, err := intentClient.ListPublicationIntents(ctx, connect.NewRequest(&intentsv1.ListPublicationIntentsRequest{DraftId: draft.Id}))
	require.NoError(t, err)
	require.Len(t, planned.Msg.Intents, 1)
	require.Equal(t, intent.Msg.Intent.Id, planned.Msg.Intents[0].Id)
	changed, err := artifactClient.UpdateDraftBody(ctx, connect.NewRequest(&artifactsv1.UpdateDraftBodyRequest{Id: draft.Id, Body: current.Body + " revised after approval"}))
	require.NoError(t, err)
	_, err = artifactClient.SubmitReleaseDraft(ctx, connect.NewRequest(&artifactsv1.SubmitReleaseDraftRequest{Id: changed.Msg.Draft.Id, IdempotencyKey: "must-not-handoff-revised"}))
	require.Error(t, err, "a revision change withdraws approval before another handoff")
	require.Equal(t, 2, queue.calls)
	late, err := artifactClient.RecordReleaseOutcomeV2(ctx, connect.NewRequest(observation))
	require.NoError(t, err)
	require.Equal(t, "blocked", late.Msg.Draft.Status, "a late receipt for the original revision must not publish its successor")
	require.Equal(t, current.RevisionId, late.Msg.DraftRevisionId)
	require.Equal(t, observation.ReceiptId, late.Msg.ReceiptId)
	require.Equal(t, observation.ObservationId, late.Msg.ObservationId)
	replay, err := artifactClient.RecordReleaseOutcomeV2(ctx, connect.NewRequest(observation))
	require.NoError(t, err)
	require.Equal(t, late.Msg.PublishRecordId, replay.Msg.PublishRecordId)
	observation.PublishedUrl = "https://example.test/other"
	_, err = artifactClient.RecordReleaseOutcomeV2(ctx, connect.NewRequest(observation))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Len(t, queue.submitted, 2)
}

// This local fixture proves the source-to-current-revision binding and the
// changed-revision gate without manufacturing a release or a metric. The
// separate Channel Manager and ledger tests cover their receipt and projection
// contracts using isolated synthetic records.
func TestOneOffSourceRevisionRetryAndChangedRevisionBlockHandoff(t *testing.T) {
	ctx := context.Background()
	db := database.NewFromPrimary(databasetest.NewSQLite(t))
	require.NoError(t, database.EnsureSchemas(ctx, db,
		database.SchemaProviderFunc(localdb.SystemSchema), database.SchemaProviderFunc(internalartifacts.Schema),
		database.SchemaProviderFunc(internalcampaigns.Schema), database.SchemaProviderFunc(internalclaims.Schema),
		database.SchemaProviderFunc(internalintents.Schema), database.SchemaProviderFunc(internalledger.Schema),
		database.SchemaProviderFunc(internalposttypes.Schema), database.SchemaProviderFunc(internalprojects.Schema),
		database.SchemaProviderFunc(internalreview.Schema)))
	repo := internalartifacts.NewSQLiteRepository(db)
	queue := &localQueue{}
	artifactPath, artifactHandler := artifactsconnect.NewArtifactsServiceHandler(handler{repo: repo, submitter: queue})
	router := mux.NewRouter()
	connectx.RegisterServices(router, connectx.ServiceMount{Path: artifactPath, Handler: artifactHandler})
	review.Module(db).Mount(router)
	ledgerhandler.Module(db).Mount(router)
	server := httptest.NewServer(router)
	defer server.Close()
	artifactClient := artifactsconnect.NewArtifactsServiceClient(http.DefaultClient, server.URL)
	reviewClient := reviewconnect.NewReviewServiceClient(http.DefaultClient, server.URL)
	ledgerClient := ledgerconnect.NewLedgerServiceClient(http.DefaultClient, server.URL)

	// Synthetic source tuple: the deliverable reference/hash remains in the
	// protected reconciliation map; Content Desk owns the immutable body/revision.
	const body = "Fixture-only source-backed Reddit text."
	sourceBodyHash := sha256.Sum256([]byte(body))
	create := &artifactsv1.CreateDraftRequest{OneOff: true, Body: body, Channel: "reddit", Format: "text", IdempotencyKey: "source-revision-proof"}
	created, err := artifactClient.CreateDraft(ctx, connect.NewRequest(create))
	require.NoError(t, err)
	replayed, err := artifactClient.CreateDraft(ctx, connect.NewRequest(create))
	require.NoError(t, err)
	require.Equal(t, created.Msg.Draft.Id, replayed.Msg.Draft.Id)
	require.Empty(t, created.Msg.Draft.CampaignId)
	require.Empty(t, created.Msg.Draft.PostTypeId)
	require.True(t, created.Msg.Draft.OneOff)
	changedCreate := *create
	changedCreate.Body = body + " changed"
	_, err = artifactClient.CreateDraft(ctx, connect.NewRequest(&changedCreate))
	require.Error(t, err, "an idempotency key cannot be rebound to changed source content")

	currentResponse, err := artifactClient.GetDraftCurrentRevision(ctx, connect.NewRequest(&artifactsv1.GetDraftCurrentRevisionRequest{Id: created.Msg.Draft.Id}))
	require.NoError(t, err)
	current := currentResponse.Msg.CurrentRevision
	require.NotEmpty(t, current.RevisionId)
	require.Equal(t, hex.EncodeToString(sourceBodyHash[:]), current.BodySha256)
	require.Equal(t, body, current.Body)

	modes, err := reviewClient.ListRequiredReviewModes(ctx, connect.NewRequest(&reviewv1.ListRequiredReviewModesRequest{}))
	require.NoError(t, err)
	require.NotEmpty(t, modes.Msg.Modes, "one-off drafts retain the global review policy")
	var verdicts []*reviewv1.Verdict
	for _, mode := range modes.Msg.Modes {
		verdicts = append(verdicts, &reviewv1.Verdict{Mode: mode, Passed: true, Evidence: "Synthetic fixture check only."})
	}
	reviewRun, err := reviewClient.RecordReviewRun(ctx, connect.NewRequest(&reviewv1.RecordReviewRunRequest{DraftId: created.Msg.Draft.Id, ExpectedRevisionId: current.RevisionId, ExpectedBody: current.Body, Verdicts: verdicts}))
	require.NoError(t, err)
	require.Equal(t, current.RevisionId, reviewRun.Msg.ReviewRun.SourceRevisionId)

	updated, err := artifactClient.UpdateDraftBody(ctx, connect.NewRequest(&artifactsv1.UpdateDraftBodyRequest{Id: created.Msg.Draft.Id, Body: body + " revised"}))
	require.NoError(t, err)
	newCurrent, err := artifactClient.GetDraftCurrentRevision(ctx, connect.NewRequest(&artifactsv1.GetDraftCurrentRevisionRequest{Id: created.Msg.Draft.Id}))
	require.NoError(t, err)
	require.NotEqual(t, current.RevisionId, newCurrent.Msg.CurrentRevision.RevisionId)
	require.NotEqual(t, current.BodySha256, newCurrent.Msg.CurrentRevision.BodySha256)
	require.False(t, newCurrent.Msg.CurrentRevision.HasApplicableReview)
	_, err = artifactClient.SubmitReleaseDraft(ctx, connect.NewRequest(&artifactsv1.SubmitReleaseDraftRequest{Id: updated.Msg.Draft.Id, IdempotencyKey: "must-not-handoff"}))
	require.Error(t, err, "a changed, unapproved revision must not reach Channel Manager")
	require.Zero(t, queue.calls)

	records, err := ledgerClient.ListPublishRecords(ctx, connect.NewRequest(&ledgerv1.ListPublishRecordsRequest{}))
	require.NoError(t, err)
	require.Empty(t, records.Msg.PublishRecords, "a blocked handoff leaves no publish record")
	metrics, err := ledgerClient.GetDraftMetrics(ctx, connect.NewRequest(&ledgerv1.GetDraftMetricsRequest{DraftId: created.Msg.Draft.Id, StaleAfterDays: 1}))
	require.NoError(t, err)
	require.False(t, metrics.Msg.HasMeasurements, "no real readback remains missing, not zero")
	require.Empty(t, metrics.Msg.Readings)
}

func reviewFixture(t *testing.T, ctx context.Context, artifactClient artifactsconnect.ArtifactsServiceClient, reviewClient reviewconnect.ReviewServiceClient, draft *artifactsv1.Draft) (*artifactsv1.DraftCurrentRevision, string, []*reviewv1.Verdict) {
	t.Helper()
	for _, event := range []string{"begin", "complete", "check"} {
		response, transitionErr := artifactClient.TransitionDraft(ctx, connect.NewRequest(&artifactsv1.TransitionDraftRequest{Id: draft.Id, Event: event}))
		require.NoError(t, transitionErr)
		draft = response.Msg.Draft
	}
	require.Equal(t, "checking", draft.Status)
	currentResponse, err := artifactClient.GetDraftCurrentRevision(ctx, connect.NewRequest(&artifactsv1.GetDraftCurrentRevisionRequest{Id: draft.Id}))
	require.NoError(t, err)
	current := currentResponse.Msg.CurrentRevision
	modes, err := reviewClient.ListRequiredReviewModes(ctx, connect.NewRequest(&reviewv1.ListRequiredReviewModesRequest{PostTypeId: draft.PostTypeId}))
	require.NoError(t, err)
	require.NotEmpty(t, modes.Msg.Modes)
	var verdicts []*reviewv1.Verdict
	for _, mode := range modes.Msg.Modes {
		verdicts = append(verdicts, &reviewv1.Verdict{Mode: mode, Passed: true, Evidence: "Synthetic local check: no unsupported claim or imitation was found."})
	}
	reviewed, err := reviewClient.RecordReviewRun(ctx, connect.NewRequest(&reviewv1.RecordReviewRunRequest{DraftId: draft.Id, ExpectedRevisionId: current.RevisionId, ExpectedBody: current.Body, Verdicts: verdicts}))
	require.NoError(t, err)
	require.Equal(t, current.RevisionId, reviewed.Msg.ReviewRun.SourceRevisionId)
	transitioned, err := artifactClient.TransitionDraft(ctx, connect.NewRequest(&artifactsv1.TransitionDraftRequest{Id: draft.Id, Event: "review_pass"}))
	require.NoError(t, err)
	require.Equal(t, "reviewed", transitioned.Msg.Draft.Status)
	wording, err := reviewClient.CreateEditorialPackage(ctx, connect.NewRequest(&reviewv1.CreateEditorialPackageRequest{DraftId: draft.Id, ExpectedRevisionId: current.RevisionId, ExpectedBody: current.Body, IdempotencyKey: "wording-" + current.RevisionId}))
	require.NoError(t, err)

	return current, wording.Msg.EditorialPackage.Id, verdicts
}
