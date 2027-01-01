package channelmanager

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	core "channel-manager/internal/channelmanager"
	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/channel-manager/v1/channelmanager"
)

func (h *releaseHarness) editCampaign(change func(map[string]any)) {
	t := h.t
	t.Helper()
	current, err := h.store.LoadWorkspace(t.Context())
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(current.State, &doc))
	change(doc)
	current.State, err = json.Marshal(doc)
	require.NoError(t, err)
	raw, err := json.Marshal(current)
	require.NoError(t, err)
	req, err := http.NewRequestWithContext(t.Context(), "PUT", h.server.URL+"/api/v1/workspace", bytes.NewReader(raw))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	res, err := h.server.Client().Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	require.Equal(t, 200, res.StatusCode, string(body))
}

// [REQ:CHANMGR-P0-021] An opaque tracking key must not hide a broken
// reviewed destination, including after switching the active campaign.
func TestWorkspaceDestinationAndPlacementFence(t *testing.T) {
	ctx := t.Context()
	h := privateInstallation(t)
	const destination = "https://vrooli.com/apps/aquila#web"
	draft := strings.Replace(approved, "Scheduled", "Draft", 1)
	draft = strings.Replace(draft, `"st":`, `"campaign":"Launch","link":"`+destination+`","st":`, 1)
	doc := strings.Replace(fmt.Sprintf(initialWorkspace, draft, ""), "https://shop.example/launch", destination, 1)
	_, err := h.store.SaveWorkspace(ctx, core.Workspace{State: json.RawMessage(doc)})
	require.NoError(t, err)
	rev := h.activate("linkedin", "new:0")
	m := &pb.WorkspaceReleaseRequest{WorkspaceRevision: 2, PostId: 1, IdentityId: "publisher", Lane: "launch", ScheduledAt: "2028-01-01T10:20:00Z", ExpiresAt: "2028-01-01T11:00:00Z"}
	preview, err := h.client.PrepareWorkspaceRelease(ctx, connect.NewRequest(m))
	require.NoError(t, err)
	m.PackageDigest, m.IdempotencyKey = preview.Msg.PackageDigest, "first"
	admitted, err := h.client.AdmitWorkspaceRelease(ctx, connect.NewRequest(m))
	require.NoError(t, err)
	ctrl := controlFor(admitted.Msg)
	key := h.state().Releases["first"].Package.Placement
	second := h.draft("linkedin", rev)
	alt := strings.Replace(admitted.Msg.Preview.DestinationUrl, key, "pl_FhRxCyDJHWHIhL_G8nd7HA", 1)
	h.source.p.ScheduledAt = "2028-01-02T10:00:00Z"
	h.source.p.ExpiresAt = h.now.Now().Add(26 * time.Hour)
	h.source.p.Body = strings.Replace(admitted.Msg.Preview.Body, key, "pl_FhRxCyDJHWHIhL_G8nd7HA", 1)
	h.source.p.DestinationURL = alt
	h.source.p.Placement = "pl_FhRxCyDJHWHIhL_G8nd7HA"
	_, err = h.client.SubmitReleaseV2(ctx, connect.NewRequest(second))
	require.ErrorContains(t, err, "existing release")
	h.editCampaign(func(doc map[string]any) {
		s := doc["s"].(map[string]any)
		s["name"], s["url"] = "Another", "https://shop.example/other"
		s["campaigns"] = []map[string]any{{"name": "Launch", "url": destination, "broken": true}}
	})
	h.now.Advance(80 * time.Minute)
	_, err = h.client.BeginRelease(ctx, ctrl)
	require.ErrorContains(t, err, "repair")
	require.Nil(t, h.state().Releases["first"].Attempt)
	h.editCampaign(func(doc map[string]any) {
		s := doc["s"].(map[string]any)
		s["campaigns"] = []map[string]any{{"name": "Launch", "url": "https://shop.example/replacement"}}
	})
	_, err = h.client.BeginRelease(ctx, ctrl)
	require.ErrorContains(t, err, "repair")
	_, err = h.client.CancelRelease(ctx, ctrl)
	require.NoError(t, err)
	current, err := h.store.LoadWorkspace(ctx)
	require.NoError(t, err)
	require.Contains(t, string(current.State), `"link":"`+destination+`"`)
	require.NotContains(t, string(current.State), "utm_content=")
	require.NoFileExists(t, h.provider.file)
}

func TestLateHandoffCannotCrossReservedDay(t *testing.T) {
	h := privateInstallation(t)
	ctx := t.Context()
	rev := h.activate("linkedin", "")
	req := h.draft("linkedin", rev)
	h.source.p.ScheduledAt = "2028-01-02T01:15:00Z"
	h.source.p.ExpiresAt = h.now.Now().Add(19 * time.Hour)
	_, err := h.client.SubmitReleaseV2(ctx, connect.NewRequest(req))
	require.NoError(t, err)
	req = h.draft("linkedin", rev)
	req.DraftId, req.DecisionId, req.IdempotencyKey = "late", "late", "late"
	h.source.p.Body, h.source.p.DraftID, h.source.p.DecisionID = "Late handoff", "late", "late"
	h.source.p.ScheduledAt = "2028-01-01T23:50:00Z"
	h.source.p.ExpiresAt = h.now.Now().Add(16 * time.Hour)
	reserved, err := h.client.SubmitReleaseV2(ctx, connect.NewRequest(req))
	require.NoError(t, err)
	h.now.Advance(15*time.Hour + 5*time.Minute)
	_, err = h.client.BeginRelease(ctx, controlFor(reserved.Msg.Receipt))
	require.ErrorContains(t, err, "cadence")
	require.Nil(t, h.state().Releases["late"].Attempt)
}

func TestDisconnectedDestinationRemainsBound(t *testing.T) {
	h := privateInstallation(t)
	ctx := t.Context()
	req := h.frame()
	first, err := h.client.SubmitReleaseV2(ctx, connect.NewRequest(req))
	require.NoError(t, err)
	_, err = h.client.ActivateIdentity(ctx, connect.NewRequest(&pb.ActivateIdentityRequest{IdentityId: "publisher", ExpectedRevision: h.source.p.IdentityRevision, Disconnect: true}))
	require.NoError(t, err)
	h.now.Advance(80 * time.Minute)
	_, err = h.client.BeginRelease(ctx, controlFor(first.Msg.Receipt))
	require.ErrorContains(t, err, "disconnected")
	s := h.state()
	require.NoError(t, s.CreateIdentity(core.Identity{ID: "alias", Purpose: "brand", PlatformID: "youtube", Handle: "alias", EnvironmentRef: "fixture"}))
	require.NoError(t, h.store.Save(ctx, s))
	_, err = h.client.ActivateIdentity(ctx, connect.NewRequest(&pb.ActivateIdentityRequest{IdentityId: "alias", Destination: "owned-channel", Lanes: []string{"launch"}, ProofRef: "fixture", ExpiresAt: stamp(h.now.Now().Add(time.Hour))}))
	require.ErrorContains(t, err, "already bound")
	require.NoFileExists(t, h.provider.file)
}

func TestReceiptMatchesOnlyOnePost(t *testing.T) {
	li := workspaceAccount{P: "LinkedIn"}
	require.True(t, li.matchesPost("https://www.linkedin.com/posts/name_activity-activity-12345-abc", "12345"))
	require.True(t, li.matchesPost("https://linkedin.com/feed/update/urn:li:activity:12345", "12345"))
	require.False(t, li.matchesPost("https://linkedin.com/posts/a-1", "b-1"))
	require.False(t, li.matchesPost("https://linkedin.com/posts/a-1?commentUrn=comment", "a-1"))
	yt := workspaceAccount{P: "YouTube"}
	require.False(t, yt.matchesPost("https://youtube.com/watch?v=a&v=b", "a"))
	require.False(t, yt.matchesPost("https://youtube.com/watch?v=a&lc=one", "a"))
}
