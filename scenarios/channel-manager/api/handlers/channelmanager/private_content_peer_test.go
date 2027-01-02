//go:build peer

package channelmanager

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"channel-manager/integrations/contentdesk"
	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/channel-manager/v1/channelmanager"
)

// The peer is another real test binary on a different module and SQLite
// store. All discovery is replaced with temporary loopback targets.
type privatePeerURL string

func (u privatePeerURL) ResolveScenarioURLDefault(context.Context, string) (string, error) {
	return string(u), nil
}

func TestPrivateContentDeskHandoff(t *testing.T) {
	dir := filepath.Clean("../../../../content-desk/api/handlers/artifacts")
	executable := filepath.Join(t.TempDir(), "content-desk.test")
	build := exec.CommandContext(t.Context(), "go", "test", "-c", "-o", executable, ".")
	build.Dir = dir
	log, err := build.CombinedOutput()
	require.NoError(t, err, string(log))
	h := privateInstallation(t)
	h.now.SetNow(time.Now().UTC())
	h.activate("linkedin", "")
	var mu sync.Mutex
	var receipt string
	ready := false
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if !strings.HasPrefix(r.URL.Path, "/fixture/") {
			h.now.SetNow(time.Now().UTC())
			h.server.Config.Handler.ServeHTTP(w, r)
			return
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, 512))
		if err != nil || r.Method != "POST" {
			http.Error(w, "invalid fixture", 400)
			return
		}
		value := strings.TrimSpace(string(raw))
		switch r.URL.Path {
		case "/fixture/ready":
			u, err := url.Parse(value)
			if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.User != nil || u.Path != "" || ready {
				http.Error(w, "invalid private peer", 400)
				return
			}
			h.peer = contentdesk.NewClientWithResolver(privatePeerURL(value))
			h.restart()
			ready = true
		case "/fixture/execute":
			if !ready || receipt != "" {
				http.Error(w, "fixture state conflict", 409)
				return
			}
			h.restart()
			if err := h.executePeerReport(r.Context(), value); err != nil {
				t.Errorf("private report: %v", err)
				http.Error(w, err.Error(), 409)
				return
			}
			receipt = value
		default:
			http.NotFound(w, r)
		}
	}))
	defer front.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, executable, "-test.v", "-test.run=^TestPrivateChannelPeer$")
	child.Dir = dir
	child.Env = append(os.Environ(), "CHANNEL_MANAGER_PRIVATE_PEER_URL="+front.URL)
	log, err = child.CombinedOutput()
	t.Log(string(log))
	require.NoError(t, err)
	mu.Lock()
	defer mu.Unlock()
	require.True(t, ready)
	require.NotEmpty(t, receipt)
	h.restart()
	s := h.state()
	require.Len(t, s.Releases, 1)
	r := s.FindRelease(receipt)
	require.NotNil(t, r)
	require.Equal(t, "manual_owner_report", r.OutcomeSource)
	require.Equal(t, "delivered", r.DeliveryStatus)
	require.Len(t, r.Evidence, 1)
	t.Logf("Separate Channel Manager and Content Desk stores. Restarted before handoff and after acknowledgement. release=%s revision=%s source=%s delivery=%s", receipt, r.DraftRevisionID, r.OutcomeSource, r.DeliveryStatus)
}

func (h *releaseHarness) executePeerReport(ctx context.Context, id string) error {
	info, err := h.client.GetRelease(ctx, connect.NewRequest(&pb.GetReleaseRequest{ReleaseId: id}))
	if err != nil {
		return err
	}
	if info.Msg.Preview == nil || info.Msg.Preview.Route != "manual" || info.Msg.Preview.Origin != "content-desk" {
		return errors.New("missing exact manual package")
	}
	slot, err := time.Parse(time.RFC3339Nano, info.Msg.ScheduledAt)
	if err != nil {
		return err
	}
	h.now.SetNow(slot.Add(time.Second))
	started, err := h.client.BeginRelease(ctx, controlFor(info.Msg))
	if err != nil {
		return err
	}
	_, err = h.client.ReportPublication(ctx, connect.NewRequest(&pb.ReportPublicationRequest{
		ReleaseId: id, AttemptId: started.Msg.AttemptId, PlatformPostId: "private123", PublishedUrl: "https://linkedin.com/posts/private123",
		PublishedAt: stamp(h.now.Now()), FirstCommentStatus: "not_requested"}))
	if err != nil {
		return err
	}
	ack, err := h.client.DeliverReleaseOutcome(ctx, connect.NewRequest(&pb.DeliverReleaseOutcomeRequest{ReleaseId: id}))
	if err != nil {
		return err
	}
	if ack.Msg.DeliveryStatus != "delivered" {
		return fmt.Errorf("unexpected delivery %s", ack.Msg.DeliveryStatus)
	}
	return nil
}
