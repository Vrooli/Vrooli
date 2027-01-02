//go:build peer

package artifacts

import (
	"bufio"
	"content-desk/handlers/campaigns"
	"content-desk/handlers/projects"
	"content-desk/handlers/relationships"
	rel "content-desk/internal/relationships"
	"context"
	"fmt"
	"github.com/vrooli/api-core/database"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"content-desk/handlers/review"
	"content-desk/integrations/assetstudio"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	media "github.com/vrooli/vrooli/packages/proto/gen/go/asset-studio/v1/studio"
	mediaclient "github.com/vrooli/vrooli/packages/proto/gen/go/asset-studio/v1/studio/studio_v1connect"
	api "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/artifacts"
	artifactclient "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/artifacts/artifacts_v1connect"
	reviewclient "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/review/review_v1connect"
)

func privateMediaPeer(t *testing.T) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "asset-studio.test")
	build := exec.CommandContext(t.Context(), "go", "test", "-tags=peer", "-c", "-o", exe, ".")
	build.Dir = "../../../../asset-studio/api/handlers/studio"
	out, err := build.CombinedOutput()
	require.NoError(t, err, string(out))
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	proc := exec.CommandContext(ctx, exe, "-test.run=^TestPrivateMediaPeer$")
	proc.Env = append(os.Environ(), "CONTENT_DESK_PRIVATE_FIXTURE=yes")
	proc.Stderr = os.Stderr
	stdout, err := proc.StdoutPipe()
	require.NoError(t, err)
	stdin, err := proc.StdinPipe()
	require.NoError(t, err)
	require.NoError(t, proc.Start())
	t.Cleanup(func() { _ = stdin.Close(); require.NoError(t, proc.Wait()) })
	line, err := bufio.NewReader(stdout).ReadString('\n')
	require.NoError(t, err)
	peer := strings.TrimSpace(line)
	parsed, err := url.Parse(peer)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", parsed.Hostname())
	require.Equal(t, "http://"+parsed.Host, peer)
	return peer
}

func TestPrivateStudioReturn(t *testing.T) {
	peer := privateMediaPeer(t)
	ctx := t.Context()
	studio := mediaclient.NewStudioServiceClient(http.DefaultClient, peer)
	repo, db := fixtureRepository(t)
	queue := &localQueue{}
	path, h := artifactclient.NewArtifactsServiceHandler(handler{repo: repo, assets: assetstudio.NewClientWithResolver(fixtureResolver(peer)), submitter: queue, eligibility: queue})
	router := mux.NewRouter()
	router.PathPrefix(path).Handler(h)
	review.Module(db).Mount(router)
	server := httptest.NewServer(router)
	defer server.Close()
	c := artifactclient.NewArtifactsServiceClient(http.DefaultClient, server.URL)
	reviewer := reviewclient.NewReviewServiceClient(http.DefaultClient, server.URL)
	draft, err := c.CreateDraft(ctx, connect.NewRequest(&api.CreateDraftRequest{PostTypeId: "dev-log", Body: "The click failed 🔎", Channel: "linkedin", Format: "text", IdempotencyKey: "private-test"}))
	require.NoError(t, err)
	id := draft.Msg.Draft.Id
	current := func() *api.DraftCurrentRevision {
		res, err := c.GetDraftCurrentRevision(ctx, connect.NewRequest(&api.GetDraftCurrentRevisionRequest{Id: id}))
		require.NoError(t, err)
		return res.Msg.CurrentRevision
	}
	guard := func(base *api.DraftCurrentRevision, key string) *api.DraftRevisionGuard {
		return &api.DraftRevisionGuard{DraftId: id, RevisionId: base.RevisionId, BodySha256: base.BodySha256, IdempotencyKey: key}
	}
	original, wording, _ := reviewFixture(t, ctx, c, reviewer, draft.Msg.Draft)
	now := time.Now().UTC()
	intent := &api.ReleaseIntent{IdentityId: "account", Lane: "launch", Destination: "owned-channel", Route: "manual", Visibility: "public", TimeZone: "UTC", EditorialPackageId: wording, ScheduledAt: now.Add(time.Hour).Format(time.RFC3339), ExpiresAt: now.Add(2 * time.Hour).Format(time.RFC3339)}
	ready, err := c.GetReleaseReadiness(ctx, connect.NewRequest(&api.GetReleaseReadinessRequest{DraftId: id, Intent: intent}))
	require.NoError(t, err)
	approved, err := c.ApproveDraft(ctx, connect.NewRequest(&api.ApproveDraftRequest{Id: id, Intent: intent, ExpectedBody: original.Body, ExpectedRevisionId: original.RevisionId, ExpectedPackageDigest: ready.Msg.Preview.PackageDigest}))
	require.NoError(t, err)
	old := connect.NewRequest(&api.ResolveApprovedReleaseRequest{DraftId: id, DraftRevisionId: original.RevisionId, DecisionId: approved.Msg.DecisionId, PackageDigest: approved.Msg.PackageDigest})
	_, err = c.ResolveApprovedRelease(ctx, old)
	require.NoError(t, err)

	type candidate struct {
		take *api.StudioReturn
		pin  *media.AssetReference
	}
	record := func(base *api.DraftCurrentRevision, producer, version, mime string) candidate {
		width, height := int32(1280), int32(720)
		role, lang, slot := "hero", "", int32(0)
		if mime == "image/jpeg" {
			role, slot = "thumbnail", 1
		}
		if mime == "text/vtt" {
			role, slot, lang, width, height = "captions", 2, "en", 0, 0
		}
		key := version + ":" + role
		t.Helper()
		payload := []byte("fixture bytes for " + key)
		if mime == "text/vtt" {
			payload = []byte("WEBVTT\n\n00:00:00.000 --> 00:00:01.000\n[Click]\n")
		}
		uploaded, err := studio.IngestExternalAsset(ctx, connect.NewRequest(&media.IngestExternalAssetRequest{Image: payload, MediaType: mime, Width: width, Height: height, AltText: "Private comparison", IdempotencyKey: key,
			Provenance: &media.ExternalProvenance{ProducingScenario: producer, ProducerVersion: version, Strategy: "synthetic-test"}}))
		require.NoError(t, err)
		a := uploaded.Msg.Asset
		req := &api.RecordStudioReturnRequest{Guard: guard(base, "stage-"+key), ProjectId: "wrong", AssetId: a.Id, ExpectedContentSha256: a.ContentSha256, ProducingScenario: producer, ProducerVersion: version, Role: role, Position: slot, Language: lang, AltText: a.AltText, AspectRatio: "16:9"}
		_, err = c.RecordStudioReturn(ctx, connect.NewRequest(req))
		require.Error(t, err)
		req.ProjectId = draft.Msg.Draft.ProjectId
		req.ProducerVersion = "different"
		_, err = c.RecordStudioReturn(ctx, connect.NewRequest(req))
		require.Error(t, err)
		req.ProducerVersion = version
		staged, err := c.RecordStudioReturn(ctx, connect.NewRequest(req))
		require.NoError(t, err)
		again, err := c.RecordStudioReturn(ctx, connect.NewRequest(req))
		require.NoError(t, err)
		require.Equal(t, staged.Msg.Result.Id, again.Msg.Result.Id)
		require.Equal(t, "in_review", staged.Msg.Result.AssetStatus)
		_, err = c.DecideStudioReturn(ctx, connect.NewRequest(&api.DecideStudioReturnRequest{ReturnId: staged.Msg.Result.Id, Guard: guard(base, "too-early-"+version), Disposition: "adopted", ExpectedReleaseVersion: "none"}))
		require.Error(t, err)
		released, err := studio.ReleaseAsset(ctx, connect.NewRequest(&media.ReleaseAssetRequest{AssetId: a.Id, ExpectedContentSha256: a.ContentSha256, RightsRef: "rights:synthetic"}))
		require.NoError(t, err)
		return candidate{staged.Msg.Result, released.Msg.Asset}
	}
	decide := func(base *api.DraftCurrentRevision, item candidate, key string) (*api.StudioReturn, error) {
		t.Helper()
		got, err := c.DecideStudioReturn(ctx, connect.NewRequest(&api.DecideStudioReturnRequest{ReturnId: item.take.Id, Guard: guard(base, key), Disposition: "adopted", ExpectedReleaseVersion: item.pin.ReleaseVersion}))
		if err != nil {
			return nil, err
		}
		return got.Msg.Result, nil
	}
	graphic := record(original, "graphics-studio", "surface-1", "image/png")
	stale := record(original, "video-studio", "cut-1", "video/mp4")
	require.True(t, current().HasApplicableApproval, "private candidates cannot replace the selected version")
	first, err := decide(original, graphic, "select-graphic")
	require.NoError(t, err)
	again, err := decide(original, graphic, "select-graphic")
	require.NoError(t, err)
	require.Equal(t, first.RevisionId, again.RevisionId)
	middle := current()
	require.Equal(t, original.Body, middle.Body)
	require.NotEqual(t, original.RevisionId, middle.RevisionId)
	require.False(t, middle.HasApplicableApproval)
	require.False(t, middle.HasApplicableReview)
	_, err = c.ResolveApprovedRelease(ctx, old)
	require.Error(t, err)
	_, err = decide(original, stale, "stale")
	require.Error(t, err)
	film := record(middle, "video-studio", "cut-2", "video/mp4")
	cover := record(middle, "video-studio", "cut-2", "image/jpeg")
	captions := record(middle, "video-studio", "cut-2", "text/vtt")
	other := record(middle, "video-studio", "wrong-cut", "text/vtt")
	companion := func(item candidate) *api.CompanionSelection {
		return &api.CompanionSelection{ReturnId: item.take.Id, ExpectedReleaseVersion: item.pin.ReleaseVersion}
	}
	selectCut := &api.DecideStudioReturnRequest{ReturnId: film.take.Id, Guard: guard(middle, "select-film"), Disposition: "adopted", ExpectedReleaseVersion: film.pin.ReleaseVersion, Companions: []*api.CompanionSelection{companion(cover), companion(other)}}
	_, err = c.DecideStudioReturn(ctx, connect.NewRequest(selectCut))
	require.Error(t, err, "cross-cut captions must roll back the entire operation")
	require.Equal(t, middle.RevisionId, current().RevisionId)
	selectCut.Companions[1] = companion(captions)
	saved, err := c.DecideStudioReturn(ctx, connect.NewRequest(selectCut))
	require.NoError(t, err)
	second := saved.Msg.Result
	require.Equal(t, second.RevisionId, current().RevisionId)
	savedAgain, err := c.DecideStudioReturn(ctx, connect.NewRequest(selectCut))
	require.NoError(t, err)
	require.Equal(t, second.RevisionId, savedAgain.Msg.Result.RevisionId)
	selected, err := c.GetDraftRevision(ctx, connect.NewRequest(&api.GetDraftRevisionRequest{DraftId: id, RevisionId: second.RevisionId}))
	require.NoError(t, err)
	slots := selected.Msg.Revision.Attachments
	require.Len(t, slots, 3)
	require.Equal(t, cover.pin.ContentSha256, slots[1].ContentSha256)
	require.Equal(t, captions.pin.ContentSha256, slots[2].ContentSha256)
	require.Equal(t, "en", slots[2].Language)
	takes, err := c.ListStudioReturns(ctx, connect.NewRequest(&api.ListStudioReturnsRequest{DraftId: id}))
	require.NoError(t, err)
	var count int
	for _, row := range takes.Msg.Results {
		if row.RevisionId == second.RevisionId {
			count++
			require.Equal(t, "released", row.AssetStatus)
			require.Equal(t, "adopted", row.Disposition)
			require.NotEmpty(t, row.Candidate.ReleaseVersion)
		}
	}
	require.Equal(t, 3, count)
	t.Log("Mixed-version sidecar refused, matching thumbnail and English captions saved with one film revision and replayed.")
	history, err := c.GetDraftRevision(ctx, connect.NewRequest(&api.GetDraftRevisionRequest{DraftId: id, RevisionId: first.RevisionId}))
	require.NoError(t, err)
	require.Equal(t, graphic.pin.ContentSha256, history.Msg.Revision.Attachments[0].ContentSha256)
	_, err = studio.WithdrawRelease(ctx, connect.NewRequest(&media.WithdrawReleaseRequest{AssetId: film.pin.Id, ReleaseVersion: film.pin.ReleaseVersion, Reason: "fixture rights expired"}))
	require.NoError(t, err)
	check, err := c.GetReleaseReadiness(ctx, connect.NewRequest(&api.GetReleaseReadinessRequest{DraftId: id}))
	require.NoError(t, err)
	var withdrawn bool
	for _, reason := range check.Msg.Reasons {
		if reason.Code == "media_withdrawn" && reason.Evidence == "0" {
			withdrawn = true
		}
	}
	require.True(t, withdrawn, check.Msg.Reasons)
	require.Equal(t, "hold", check.Msg.Decision)
	require.Zero(t, queue.calls)
	t.Logf("Same body. Approved revision %s -> image %s -> video %s. Slot 0 withdrawn, zero queue calls.", original.RevisionId, first.RevisionId, second.RevisionId)
}

// TestPrivateCampaignPeer admits real client rehearsal against temporary
// owner databases. No registry discovery, account or publishing adapter.
func TestPrivateCampaignPeer(t *testing.T) {
	if os.Getenv("CONTENT_DESK_COMPARISON_FIXTURE") != "yes" {
		t.Skip("requires a private comparison client")
	}
	peer := privateMediaPeer(t)
	repo, db := fixtureRepository(t)
	require.NoError(t, database.EnsureSchemas(t.Context(), db, database.SchemaProviderFunc(rel.Schema)))
	route, h := artifactclient.NewArtifactsServiceHandler(handler{repo: repo, assets: assetstudio.NewClientWithResolver(fixtureResolver(peer))})
	router := mux.NewRouter()
	router.PathPrefix(route).Handler(h)
	projects.Module(db).Mount(router)
	relationships.Module(db).Mount(router)
	campaigns.Module(db).Mount(router)
	review.Module(db).Mount(router)
	server := httptest.NewServer(router)
	defer server.Close()
	fmt.Println(server.URL, peer)
	_, err := io.Copy(io.Discard, os.Stdin)
	require.NoError(t, err)
}
