package artifacts

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"content-desk/handlers/review"
	"content-desk/integrations/channelmanager"
	core "content-desk/internal/artifacts"
	"content-desk/internal/campaigns"
	"content-desk/internal/claims"
	"content-desk/internal/ledger"
	"content-desk/internal/posttypes"
	"content-desk/internal/projects"
	reviewrepo "content-desk/internal/review"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	api "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/artifacts"
	artifactclient "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/artifacts/artifacts_v1connect"
	reviewclient "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/review/review_v1connect"
)

type fixtureResolver string

func (r fixtureResolver) ResolveScenarioURLDefault(context.Context, string) (string, error) {
	return string(r), nil
}

func fixtureRepository(t *testing.T) (core.Repository, *database.RoutedDB) {
	t.Helper()
	db := openWorkflowDatabase(t, filepath.Join(t.TempDir(), "content.db"))
	require.NoError(t, database.EnsureSchemas(context.Background(), db,
		database.SchemaProviderFunc(core.Schema), database.SchemaProviderFunc(campaigns.Schema),
		database.SchemaProviderFunc(claims.Schema), database.SchemaProviderFunc(ledger.Schema),
		database.SchemaProviderFunc(posttypes.Schema), database.SchemaProviderFunc(projects.Schema), database.SchemaProviderFunc(reviewrepo.Schema)))
	return core.NewSQLiteRepository(db), db
}

// TestPrivateChannelPeer is launched only by the isolated Channel Manager
// fixture. No registry discovery, real identity or production draft is used.
func TestPrivateChannelPeer(t *testing.T) {
	raw := os.Getenv("CHANNEL_MANAGER_PRIVATE_PEER_URL")
	if raw == "" {
		t.Skip("run through Channel Manager's private peer fixture")
	}
	u, err := url.Parse(raw)
	require.NoError(t, err)
	require.Equal(t, "http", u.Scheme)
	require.Equal(t, "127.0.0.1", u.Hostname())
	require.NotEmpty(t, u.Port())
	require.Equal(t, "http://"+u.Host, raw)
	ctx := context.Background()
	transport := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer transport.CloseIdleConnections()
	bridge := func(route, body string) {
		t.Helper()
		res, err := transport.Post(raw+"/fixture/"+route, "text/plain", strings.NewReader(body))
		require.NoError(t, err)
		defer res.Body.Close()
		detail, err := io.ReadAll(io.LimitReader(res.Body, 2048))
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, res.StatusCode, string(detail))
	}
	peer := channelmanager.NewClientWithResolver(fixtureResolver(raw), transport)
	repo, db := fixtureRepository(t)
	path, h := artifactclient.NewArtifactsServiceHandler(handler{repo: repo, submitter: peer, eligibility: peer})
	router := mux.NewRouter()
	router.PathPrefix(path).Handler(h)
	review.Module(db).Mount(router)
	server := httptest.NewServer(router)
	defer server.Close()
	bridge("ready", server.URL)
	c := artifactclient.NewArtifactsServiceClient(transport, server.URL)
	reviewer := reviewclient.NewReviewServiceClient(transport, server.URL)
	draft, err := c.CreateDraft(ctx, connect.NewRequest(&api.CreateDraftRequest{OneOff: true, Body: "Private rehearsal of a release handoff.", Channel: "linkedin", Format: "text", Lane: "launch", IdempotencyKey: "private-peer-draft"}))
	require.NoError(t, err)
	current, wordingID, _ := reviewFixture(t, ctx, c, reviewer, draft.Msg.Draft)
	now := time.Now().UTC()
	intent := &api.ReleaseIntent{IdentityId: "publisher", Lane: "launch", Destination: "owned-channel", Route: "manual", Visibility: "public", TimeZone: "UTC", EditorialPackageId: wordingID,
		ScheduledAt: now.Add(2 * time.Hour).Format(time.RFC3339), ExpiresAt: now.Add(3 * time.Hour).Format(time.RFC3339)}
	ready, err := c.GetReleaseReadiness(ctx, connect.NewRequest(&api.GetReleaseReadinessRequest{DraftId: current.DraftId, Intent: intent}))
	require.NoError(t, err)
	require.Equal(t, "needs_decision", ready.Msg.Decision, ready.Msg.Reasons)
	approved, err := c.ApproveDraft(ctx, connect.NewRequest(&api.ApproveDraftRequest{Id: current.DraftId, ExpectedRevisionId: current.RevisionId, ExpectedBody: current.Body, Intent: intent, ExpectedPackageDigest: ready.Msg.Preview.PackageDigest}))
	require.NoError(t, err)
	req := connect.NewRequest(&api.SubmitReleaseDraftRequest{Id: current.DraftId, DraftRevisionId: current.RevisionId, PackageDigest: approved.Msg.PackageDigest, DecisionId: approved.Msg.DecisionId, IdempotencyKey: "private-peer-handoff"})
	result, err := c.SubmitReleaseDraft(ctx, req)
	require.NoError(t, err)
	require.NotEmpty(t, result.Msg.ReleaseId)
	bridge("execute", result.Msg.ReleaseId)
	got, err := repo.ReleaseState(ctx, current.DraftId, "")
	require.NoError(t, err)
	require.Equal(t, result.Msg.ReleaseId, got.ReceiptID)
	require.Equal(t, current.RevisionId, got.ReceiptRevision)
	require.Equal(t, approved.Msg.PackageDigest, got.ReceiptDigest)
	require.Equal(t, "published", got.ObservationStatus)
	require.Equal(t, core.DraftPublished, got.Draft.Status)
	var count int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM ledger_publish_records").Scan(&count))
	require.Equal(t, 1, count)
	t.Logf("Private release %s matched revision %s and digest %s via %s", got.ReceiptID, got.ReceiptRevision, got.ReceiptDigest, got.EvidenceSource)
}
