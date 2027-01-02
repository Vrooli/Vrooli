//go:build peer

package channelmanager

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"channel-manager/integrations/assetstudio"
	core "channel-manager/internal/channelmanager"
	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	media "github.com/vrooli/vrooli/packages/proto/gen/go/asset-studio/v1/studio"
	studio "github.com/vrooli/vrooli/packages/proto/gen/go/asset-studio/v1/studio/studio_v1connect"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/channel-manager/v1/channelmanager"
)

func temporaryAssetOwner(t *testing.T) string {
	t.Helper()
	dir := "../../../../asset-studio/api/handlers/studio"
	exe := filepath.Join(t.TempDir(), "asset-studio.test")
	build := exec.CommandContext(t.Context(), "go", "test", "-tags=peer", "-c", "-o", exe, ".")
	build.Dir = dir
	out, err := build.CombinedOutput()
	require.NoError(t, err, string(out))
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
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
	base := strings.TrimSpace(line)
	u, err := url.Parse(base)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", u.Hostname())
	require.NotEmpty(t, u.Port())
	require.Equal(t, "http://"+u.Host, base)
	return base
}

func ingestReviewCopy(t *testing.T, client studio.StudioServiceClient, raw []byte, mime, work, role string, width, height int32) *media.AssetReference {
	t.Helper()
	uploaded, err := client.IngestExternalAsset(t.Context(), connect.NewRequest(&media.IngestExternalAssetRequest{Image: raw, MediaType: mime, Width: width, Height: height, AltText: "Private " + role, IdempotencyKey: work + "-" + role,
		Provenance: &media.ExternalProvenance{ProducingScenario: "video-studio", ProducerVersion: work, Strategy: "private-review-fixture"}}))
	require.NoError(t, err)
	a := uploaded.Msg.Asset
	require.Equal(t, "in_review", a.Status)
	require.Equal(t, fmt.Sprintf("%x", sha256.Sum256(raw)), a.ContentSha256)
	require.EqualValues(t, len(raw), a.ByteLength)
	require.Equal(t, width, a.Width)
	require.Equal(t, height, a.Height)
	return a
}

// Real review copies stop at intake. This function has no path to ReleaseAsset,
// activation, scheduling, or operator approval. Each copy is deleted on exit.
func TestPrivateMediaIntakeOnly(t *testing.T) {
	manifest := os.Getenv("CHANNEL_PRIVATE_MEDIA_MANIFEST")
	if manifest == "" {
		t.Skip("optional exact private review manifest")
	}
	raw, err := os.ReadFile(manifest)
	require.NoError(t, err)
	var cases []struct {
		Work, Title, Placement, Role, MIME, Path string
		Width, Height                            int32
	}
	require.NoError(t, json.Unmarshal(raw, &cases))
	require.NotEmpty(t, cases)
	base := temporaryAssetOwner(t)
	client := studio.NewStudioServiceClient(http.DefaultClient, base)
	adapter := assetstudio.NewClientWithResolver(privatePeerURL(base))
	for _, work := range cases {
		data, err := os.ReadFile(work.Path)
		require.NoError(t, err)
		placement, err := core.Placement(work.Placement, "youtube")
		require.NoError(t, err)
		a := ingestReviewCopy(t, client, data, work.MIME, work.Work, work.Role, work.Width, work.Height)
		_, err = adapter.ResolveReleasedAsset(t.Context(), a.Id)
		require.Error(t, err, "an in-review candidate cannot be transferred as a released asset")
		t.Logf("%s | %s | %s | %dx%d | bytes=%d | digest=%s | %s | status=in_review released-transfer=refused", work.Title, work.Work, work.Role, a.Width, a.Height, a.ByteLength, a.ContentSha256, placement)
	}
}

// The positive path below only uses literal synthetic fixture payloads.
func TestSyntheticManualVideoWithCompanions(t *testing.T) {
	base := temporaryAssetOwner(t)
	peer := studio.NewStudioServiceClient(http.DefaultClient, base)
	h := privateInstallation(t)
	h.assetPeer = assetstudio.NewClientWithResolver(privatePeerURL(base))
	h.restart()
	ctx := t.Context()
	request := h.draft("youtube", h.activate("youtube", ""))
	p := &h.source.p
	p.Format, p.DestinationURL = "video", aquilaFixtureLink
	p.Placement, _ = core.Placement(p.DestinationURL, p.PlatformID)
	p.Body = "Private package fixture\n\n" + p.DestinationURL
	work := "private-take-1"
	for _, item := range []struct {
		role, payload, mime, language string
		width, height                 int32
	}{
		{"film", "synthetic video", "video/mp4", "", 1920, 1080},
		{"thumbnail", "synthetic thumbnail", "image/jpeg", "", 1280, 720},
		{"captions", "WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nExample\n", "text/vtt", "en", 0, 0},
	} {
		a := ingestReviewCopy(t, peer, []byte(item.payload), item.mime, work, item.role, item.width, item.height)
		release, err := peer.ReleaseAsset(ctx, connect.NewRequest(&media.ReleaseAssetRequest{AssetId: a.Id, ExpectedContentSha256: a.ContentSha256, RightsRef: "rights:synthetic"}))
		require.NoError(t, err)
		a = release.Msg.Asset
		request.AssetIds = append(request.AssetIds, a.Id)
		p.Media = append(p.Media, core.Media{ID: a.Id, Version: a.ReleaseVersion, SHA256: a.ContentSha256, Bytes: a.ByteLength, Alt: a.AltText, Role: item.role, MediaType: a.MediaType, Language: item.language, ProducingScenario: a.ProducingScenario, ProducerVersion: a.ProducerVersion, Width: int(a.Width), Height: int(a.Height), RightsRef: a.RightsRef, AI: a.AiGenerated, Disclosure: a.Disclosure})
		transfer := base + "/api/v1/assets/" + url.PathEscape(a.Id) + "/content?release_version=" + url.QueryEscape(a.ReleaseVersion) + "&content_sha256="
		for _, pin := range []string{strings.Repeat("0", 64), a.ContentSha256} {
			response, err := http.Get(transfer + pin)
			require.NoError(t, err)
			data, err := io.ReadAll(response.Body)
			response.Body.Close()
			require.NoError(t, err)
			if pin != a.ContentSha256 {
				require.GreaterOrEqual(t, response.StatusCode, 400)
				continue
			}
			require.Equal(t, 200, response.StatusCode)
			require.Equal(t, item.payload, string(data))
		}
	}
	p.Media[1].Role = "portrait-thumbnail"
	_, err := h.client.SubmitReleaseV2(ctx, connect.NewRequest(request))
	require.Error(t, err)
	p.Media[1].Role = "thumbnail"
	release, err := h.client.SubmitReleaseV2(ctx, connect.NewRequest(request))
	require.NoError(t, err)
	r := release.Msg.Receipt
	h.now.Advance(80 * time.Minute)
	h.restart()
	started, err := h.client.BeginRelease(ctx, controlFor(r))
	require.NoError(t, err)
	require.Len(t, started.Msg.Preview.Media, 3)
	require.Equal(t, "en", started.Msg.Preview.Media[2].Language)
	require.Equal(t, "thumbnail", started.Msg.Preview.Media[1].Role)
	attempt := started.Msg.AttemptId
	// The fake destination persists the public observation independently of
	// the owner report. No browser or network provider is opened.
	require.Error(t, h.provider.Submit(ctx, *p, attempt))
	report, err := h.client.ReportPublication(ctx, connect.NewRequest(&pb.ReportPublicationRequest{ReleaseId: r.Id, AttemptId: attempt, PlatformPostId: "private123", PublishedUrl: "https://youtu.be/private123", PublishedAt: stamp(h.now.Now()), FirstCommentStatus: "not_requested"}))
	require.NoError(t, err)
	require.Equal(t, "manual_owner_report", report.Msg.OutcomeSource)
	h.restart()
	verified, err := h.client.ReconcileRelease(ctx, controlFor(r))
	require.NoError(t, err)
	require.Equal(t, "verified_provider_receipt", verified.Msg.OutcomeSource)
	require.Len(t, verified.Msg.Observations, 2)
	for i, expected := range []string{"pending", "delivered"} {
		ack, err := h.client.DeliverReleaseOutcome(ctx, connect.NewRequest(&pb.DeliverReleaseOutcomeRequest{ReleaseId: r.Id}))
		require.NoError(t, err)
		require.Equal(t, expected, ack.Msg.DeliveryStatus)
		require.Equal(t, verified.Msg.Observations[i].Id, h.source.release.ObservationID)
	}
	h.restart()
	stored := h.state().FindRelease(r.Id)
	require.Len(t, stored.Evidence, 2)
	for _, o := range stored.Evidence {
		require.Equal(t, "delivered", o.DeliveryStatus)
	}
	t.Log("Literal synthetic media only. Asset Studio validated 3 exact transfers and rejected 3 wrong digests. One owner report and one independent private observation. Per-observation delivery acknowledged.")
}
