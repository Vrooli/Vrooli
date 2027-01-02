package channelmanager

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"channel-manager/integrations/assetstudio"
	"channel-manager/integrations/contentdesk"
	core "channel-manager/internal/channelmanager"
	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/scheduletest"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/channel-manager/v1/channelmanager"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/channel-manager/v1/channelmanager/channelmanager_v1connect"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite"
)

type approvalFixture struct {
	deliveryStub
	p           core.ReleasePackage
	unavailable bool
	barrier     func()
}

func (f *approvalFixture) ResolveApproved(_ context.Context, _, _, _, _ string) (core.ReleasePackage, error) {
	if f.barrier != nil {
		f.barrier()
	}
	if f.unavailable {
		return core.ReleasePackage{}, errors.New("offline")
	}
	return f.p, nil
}

// A private fixture counts every submission, deliberately without upstream
// deduplication. The consumer cannot get green by masking a second send.
type destinationFixture struct {
	file   string
	now    func() time.Time
	denied bool
	mutate func(*core.PublicationObservation)
	cut    func(string)
}

func (d *destinationFixture) Qualified(q core.CapabilityQuery, b core.IdentityBinding) bool {
	return !d.denied && b.Destination == "owned-channel" && q.Destination == b.Destination && q.Action == "publish"
}
func (d *destinationFixture) Submit(_ context.Context, p core.ReleasePackage, key string) error {
	if d.cut != nil {
		d.cut("before-effect")
	}
	f, err := os.OpenFile(d.file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	observed := core.PublicationObservation{ID: "event-" + key, AttemptID: key, Source: "verified_provider_receipt", PlatformPostID: "private123",
		PublishedURL: "https://youtu.be/private123", Subject: p.IdentityID, Destination: p.Destination, PackageDigest: p.Digest,
		Visibility: p.Visibility, EvidenceRef: "fixture/observation", PublishedAt: d.now(), ObservedAt: d.now(), FirstCommentStatus: "not_requested"}
	if err := json.NewEncoder(f).Encode(observed); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if d.cut != nil {
		d.cut("after-acceptance")
	}
	return context.DeadlineExceeded
}
func (d *destinationFixture) Lookup(_ context.Context, _ core.ReleasePackage, key string) (core.PublicationObservation, error) {
	var o core.PublicationObservation
	raw, err := os.ReadFile(d.file)
	if err != nil || json.Unmarshal(raw, &o) != nil || o.AttemptID != key {
		return o, errors.New("missing or ambiguous")
	}
	if d.mutate != nil {
		d.mutate(&o)
	}
	return o, nil
}

type releaseHarness struct {
	t         *testing.T
	path      string
	now       *scheduletest.FakeClock
	db        *sql.DB
	store     core.Store
	service   *core.Service
	server    *httptest.Server
	client    rpc.ChannelManagerServiceClient
	source    *approvalFixture
	peer      contentdesk.Deliverer
	assets    *assetResolverStub
	assetPeer assetstudio.Resolver
	provider  *destinationFixture
}

func privateInstallation(t *testing.T) *releaseHarness {
	t.Helper()
	root := t.TempDir()
	clock := scheduletest.New(time.Date(2028, 1, 1, 9, 0, 0, 0, time.UTC))
	h := &releaseHarness{t: t, path: filepath.Join(root, "channel.db"), now: clock, source: &approvalFixture{}, assets: &assetResolverStub{},
		provider: &destinationFixture{file: filepath.Join(root, "effects.jsonl"), now: clock.Now}}
	h.open()
	t.Cleanup(h.close)
	return h
}
func (h *releaseHarness) open() {
	t := h.t
	db, err := sql.Open("sqlite", h.path+"?_pragma=busy_timeout(5000)")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	_, err = db.Exec(core.Schema())
	require.NoError(t, err)
	platforms, programs, err := core.LoadDescriptors("../../../data")
	require.NoError(t, err)
	config, err := core.NewWithClock(platforms, programs, h.now)
	require.NoError(t, err)
	config.Provider = h.provider
	h.db, h.store, h.service = db, core.NewStore(db), config
	router := mux.NewRouter()
	delivery := h.peer
	if delivery == nil {
		delivery = h.source
	}
	assets := h.assetPeer
	if assets == nil {
		assets = h.assets
	}
	moduleWithClock(config, h.store, delivery, nil, assets, h.now).Mount(router)
	h.server = httptest.NewServer(browserOperatorFixture(router))
	h.client = rpc.NewChannelManagerServiceClient(h.server.Client(), h.server.URL)
}
func (h *releaseHarness) close()   { h.server.Close(); require.NoError(h.t, h.db.Close()) }
func (h *releaseHarness) restart() { h.close(); h.open() }
func (h *releaseHarness) activate(platform, profile string) string {
	t := h.t
	s, err := h.store.Snapshot(t.Context(), h.service)
	require.NoError(t, err)
	require.NoError(t, s.CreateIdentity(core.Identity{ID: "publisher", PlatformID: platform, Handle: "Product", Purpose: "brand", EnvironmentRef: "fixture"}))
	require.NoError(t, h.store.Save(t.Context(), s))
	result, err := h.client.ActivateIdentity(t.Context(), connect.NewRequest(&pb.ActivateIdentityRequest{IdentityId: "publisher", Destination: "owned-channel", Lanes: []string{"launch"}, ProofRef: "test/owned", ExpiresAt: stamp(h.now.Now().Add(48 * time.Hour)), WorkspaceProfileId: profile}))
	require.NoError(t, err)
	require.Equal(t, "eligible", result.Msg.Eligibility)
	return result.Msg.IdentityRevision
}
func (h *releaseHarness) draft(platform, revision string) *pb.SubmitReleaseRequest {
	p := core.ReleasePackage{Origin: "content-desk", DraftID: "work", Revision: "rev-1", DecisionID: "decision-1", Digest: strings.Repeat("a", 64),
		ApprovedAt: h.now.Now(), ExpiresAt: h.now.Now().Add(4 * time.Hour), ScheduledAt: "2028-01-01T10:20:00Z", Zone: "UTC",
		IdentityID: "publisher", IdentityRevision: revision, PlatformID: platform, Destination: "owned-channel", Lane: "launch", Route: "manual", Format: "text",
		Title: "Frame 36", Body: "Compare the next click with your existing setup.", Visibility: "public"}
	h.source.p = p
	return &pb.SubmitReleaseRequest{IdentityId: p.IdentityID, Lane: p.Lane, DraftId: p.DraftID, DraftRevisionId: p.Revision, DecisionId: p.DecisionID, PackageDigest: p.Digest, IdempotencyKey: "work-key"}
}
func (h *releaseHarness) state() *core.Service {
	s, err := h.store.Snapshot(h.t.Context(), h.service)
	require.NoError(h.t, err)
	return s
}
func controlFor(r *pb.ReleaseReceipt) *connect.Request[pb.ReleaseControlRequest] {
	return connect.NewRequest(&pb.ReleaseControlRequest{ReleaseId: r.Id, PackageDigest: r.PackageDigest})
}

// [REQ:CHANMGR-P0-014] [REQ:CHANMGR-P0-020] [REQ:CHANMGR-P0-021]
// Two origins share one identity-day. After the winner, the other origin
// cannot acquire a second reservation or complete a generic action.
func TestUnifiedWorkspaceAndContentDeskAdmission(t *testing.T) {
	h := privateInstallation(t)
	ctx := t.Context()
	draft := strings.Replace(approved, "Scheduled", "Draft", 1)
	draft = strings.Replace(draft, `"st":`, `"link":"https://shop.example/launch","st":`, 1)
	ws, err := h.store.SaveWorkspace(ctx, core.Workspace{State: json.RawMessage(fmt.Sprintf(initialWorkspace, draft, ""))})
	require.NoError(t, err)
	revision := h.activate("linkedin", "new:0")
	m := &pb.WorkspaceReleaseRequest{WorkspaceRevision: ws.Revision + 1, PostId: 1, IdentityId: "publisher", Lane: "launch", ScheduledAt: "2028-01-01T10:20:00Z", ExpiresAt: "2028-01-01T11:00:00Z"}
	preview, err := h.client.PrepareWorkspaceRelease(ctx, connect.NewRequest(m))
	require.NoError(t, err)
	require.Empty(t, h.state().Releases)
	require.Contains(t, preview.Msg.Preview.DestinationUrl, "utm_content=pl_")
	require.Contains(t, preview.Msg.Preview.Body, preview.Msg.Preview.DestinationUrl)
	m.IdempotencyKey = "local-key"
	m.PackageDigest = strings.Repeat("0", 64)
	_, err = h.client.AdmitWorkspaceRelease(ctx, connect.NewRequest(m))
	require.Error(t, err)
	m.PackageDigest = preview.Msg.PackageDigest
	admitted, err := h.client.AdmitWorkspaceRelease(ctx, connect.NewRequest(m))
	require.NoError(t, err)
	require.True(t, proto.Equal(preview.Msg.Preview, admitted.Msg.Preview))
	_, err = h.client.SubmitReleaseV2(ctx, connect.NewRequest(h.draft("linkedin", revision)))
	require.ErrorContains(t, err, "cadence")
	require.Len(t, h.state().Actions, 1)
	require.Error(t, h.state().Complete(admitted.Msg.ActionId, "click", h.now.Now()))
	_, err = h.client.BeginRelease(ctx, controlFor(admitted.Msg))
	require.Error(t, err)
	h.now.Advance(80 * time.Minute)
	h.restart()
	begun, err := h.client.BeginRelease(ctx, controlFor(admitted.Msg))
	require.NoError(t, err)
	require.Equal(t, "reconcile", begun.Msg.NextAction)
	_, err = h.client.BeginRelease(ctx, controlFor(admitted.Msg))
	require.Error(t, err)
	_, err = h.client.CancelRelease(ctx, controlFor(admitted.Msg))
	require.Error(t, err)
	report := &pb.ReportPublicationRequest{ReleaseId: admitted.Msg.Id, AttemptId: begun.Msg.AttemptId, PlatformPostId: "private123", PublishedUrl: "https://linkedin.com/posts/private123", PublishedAt: stamp(h.now.Now()), FirstCommentStatus: "not_requested"}
	recorded, err := h.client.ReportPublication(ctx, connect.NewRequest(report))
	require.NoError(t, err)
	require.Equal(t, "manual_owner_report", recorded.Msg.OutcomeSource)
	h.restart()
	_, err = h.client.ReportPublication(ctx, connect.NewRequest(report))
	require.NoError(t, err)
	report.PlatformPostId = "changed"
	_, err = h.client.ReportPublication(ctx, connect.NewRequest(report))
	require.Error(t, err)
	places, err := h.store.PublishedPlacements(ctx)
	require.NoError(t, err)
	require.Len(t, places, 1)
	require.Equal(t, preview.Msg.Preview.DestinationUrl, places[0].DestinationURL)
	current, err := h.store.LoadWorkspace(ctx)
	require.NoError(t, err)
	require.Contains(t, string(current.State), `"st":"Published"`)
	require.Contains(t, string(current.State), `"outcomeSource":"manual_owner_report"`)
	t.Logf("LinkedIn private profile, shared day, manual report, restart and exact URL. actions=%d releases=%d placements=%d", len(h.state().Actions), len(h.state().Releases), len(places))
}

const aquilaFixtureLink = "https://vrooli.com/apps/aquila?utm_source=youtube&utm_medium=organic_social&utm_campaign=aquila-first-customers&utm_content=pl_G8MumkG3LARfD_rvhou7yA#web"

func (h *releaseHarness) frame() *pb.SubmitReleaseRequest {
	req := h.draft("youtube", h.activate("youtube", ""))
	movie := core.Media{ID: "aquila-frame-36-20261231", Version: "fixture-1", SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("synthetic private footage"))), RightsRef: "test/fixture", Bytes: 25, Width: 1920, Height: 1080, MediaType: "video/mp4", Alt: "An operator demonstrates the browser handoff."}
	h.assets.reference = assetstudio.Reference{ID: movie.ID, ContentSHA256: movie.SHA256, ReleaseVersion: movie.Version, ByteLength: movie.Bytes, RightsRef: movie.RightsRef, Width: movie.Width, Height: movie.Height, MediaType: movie.MediaType}
	p := &h.source.p
	p.Route, p.Format, p.DestinationURL = "provider", "video", aquilaFixtureLink
	p.Placement, _ = core.Placement(p.DestinationURL, p.PlatformID)
	p.Media = []core.Media{movie}
	p.Body += "\n\n" + p.DestinationURL
	req.AssetIds = []string{movie.ID}
	return req
}

// [REQ:CHANMGR-P0-020] [REQ:CHANMGR-P0-021] Simulate a platform accepting
// one effect, losing the acknowledgement and returning a later observation.
func TestAquilaLostResponseAndExplicitRecovery(t *testing.T) {
	h := privateInstallation(t)
	ctx := t.Context()
	req := h.frame()
	_, err := h.client.SubmitRelease(ctx, connect.NewRequest(req))
	require.Error(t, err)
	h.assets.err = errors.New("revoked")
	_, err = h.client.SubmitReleaseV2(ctx, connect.NewRequest(req))
	require.Error(t, err)
	require.Empty(t, h.state().Actions)
	h.assets.err = nil
	r, err := h.client.SubmitReleaseV2(ctx, connect.NewRequest(req))
	require.NoError(t, err)
	ctrl := controlFor(r.Msg.Receipt)
	require.Equal(t, "wait", r.Msg.Receipt.NextAction)
	h.restart()
	h.assets.err = errors.New("offline")
	h.source.unavailable = true
	replay, err := h.client.SubmitReleaseV2(ctx, connect.NewRequest(req))
	require.NoError(t, err)
	require.Equal(t, r.Msg.Receipt.Id, replay.Msg.Receipt.Id)
	change := proto.Clone(req).(*pb.SubmitReleaseRequest)
	change.DraftRevisionId = "rev-2"
	_, err = h.client.SubmitReleaseV2(ctx, connect.NewRequest(change))
	require.Error(t, err)
	h.source.unavailable = false
	h.now.Advance(80 * time.Minute)
	_, err = h.client.BeginRelease(ctx, ctrl)
	require.Error(t, err)
	h.assets.err = nil
	h.source.p.Destination = "some-other-org"
	_, err = h.client.BeginRelease(ctx, ctrl)
	require.Error(t, err)
	h.source.p.Destination = "owned-channel"
	h.provider.denied = true
	_, err = h.client.BeginRelease(ctx, ctrl)
	require.Error(t, err)
	h.provider.denied = false
	require.NoFileExists(t, h.provider.file)
	_, err = h.client.BeginRelease(ctx, ctrl)
	require.ErrorContains(t, err, "unknown")
	h.restart()
	lookup, err := h.client.GetRelease(ctx, connect.NewRequest(&pb.GetReleaseRequest{IdempotencyKey: req.IdempotencyKey}))
	require.NoError(t, err)
	require.Equal(t, "reconcile", lookup.Msg.NextAction)
	require.Equal(t, aquilaFixtureLink, lookup.Msg.Preview.DestinationUrl)
	require.Empty(t, h.state().Due("publisher"))
	_, err = h.client.BeginRelease(ctx, ctrl)
	require.Error(t, err)
	for _, mutate := range []func(*core.PublicationObservation){
		func(o *core.PublicationObservation) { o.Visibility = "private" },
		func(o *core.PublicationObservation) { o.Subject = "someone-else" },
		func(o *core.PublicationObservation) { o.PackageDigest = "changed" },
	} {
		h.provider.mutate = mutate
		_, err = h.client.ReconcileRelease(ctx, ctrl)
		require.Error(t, err)
		require.Empty(t, h.state().Releases["work-key"].Evidence)
	}
	h.provider.mutate = nil
	for range 2 {
		verified, err := h.client.ReconcileRelease(ctx, ctrl)
		require.NoError(t, err)
		require.Equal(t, "verified_provider_receipt", verified.Msg.OutcomeSource)
	}
	require.Len(t, h.state().Releases["work-key"].Evidence, 1)
	h.source.err = errors.New("offline")
	deliver := connect.NewRequest(&pb.DeliverReleaseOutcomeRequest{ReleaseId: r.Msg.Receipt.Id})
	_, err = h.client.DeliverReleaseOutcome(ctx, deliver)
	require.Error(t, err)
	h.restart()
	require.Equal(t, "pending", h.state().Releases["work-key"].DeliveryStatus)
	h.source.err = nil
	ack, err := h.client.DeliverReleaseOutcome(ctx, deliver)
	require.NoError(t, err)
	require.Equal(t, "delivered", ack.Msg.DeliveryStatus)
	require.Equal(t, "rev-1", h.source.release.DraftRevisionID)
	require.Equal(t, lookup.Msg.AttemptId, h.source.release.AttemptID)
	raw, err := os.ReadFile(h.provider.file)
	require.NoError(t, err)
	require.Equal(t, 1, strings.Count(string(raw), "\n"))
	require.Len(t, h.state().Releases, 1)
	t.Logf("Frame 36 synthetic media, provider fixture only. link=%s attempts=1 effects=1 observations=1 delivery=%s revision=%s", lookup.Msg.Preview.DestinationUrl, ack.Msg.DeliveryStatus, h.source.release.DraftRevisionID)
}
