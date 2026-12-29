package dispatch_test

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/api-core/nodereach/jobcase"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/platform-go/nodestate"
	artifactsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts"
	artifactsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts/artifacts_v1connect"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
	presencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/presence"
	presenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/presence/presence_v1connect"
	runsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/runs"
	runsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/runs/runs_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	channelH "vrooli-bridge/handlers/channel"
	"vrooli-bridge/internal/nodeauth"
	"vrooli-bridge/internal/runs"
	"vrooli-bridge/internal/server"
)

// The same fixture values are used by
// agent/internal/channel/windows_lifecycle_integration_test.go. The archive
// digest is asserted on both sides so the wire fixture cannot drift.
const (
	matchedAPIBundleSHA256 = "sha256:9f8482d47b9be8f08e6979feffab9bebc03f982a0586f8f42fae5a0b4baf7276"
	matchedAPIObservedAt   = "2026-12-29T00:00:00Z"
)

func matchedAPILifecycleBundle(t *testing.T, job jobcase.Job) []byte {
	t.Helper()
	target, err := job.LifecycleCase()
	require.NoError(t, err)
	phases := []jobcase.LifecyclePhase{
		{Phase: "install", Status: "passed", DurationMs: 10},
		{Phase: "launch", Status: "passed", DurationMs: 11},
		{Phase: "update", Status: "passed", DurationMs: 12},
		{Phase: "restore", Status: "passed", DurationMs: 13},
		{Phase: "removal", Status: "passed", DurationMs: 14},
	}
	result := jobcase.LifecycleResult{SchemaVersion: jobcase.LifecycleSchema, Scenario: target.Scenario, RunID: target.RunID,
		InstallerSHA256: target.InstallerDigest, Status: "passed", ExitCode: 0, OS: "windows", Arch: "amd64",
		SyntheticProfile: target.SyntheticProfile, Target: "windows-x64", Authority: jobcase.LifecycleAuthority, Phases: phases}
	rawResult, err := json.Marshal(result)
	require.NoError(t, err)
	observed, err := time.Parse(time.RFC3339, matchedAPIObservedAt)
	require.NoError(t, err)
	assertion := jobcase.LifecycleMachineAssertion{SchemaVersion: jobcase.LifecycleSchema, Status: "passed", OS: "windows", Architecture: "amd64",
		TargetOwned: true, DisposableWorker: true, ObservedAt: observed,
		ResultDigest: fmt.Sprintf("sha256:%x", sha256.Sum256(rawResult))}
	rawAssertion, err := json.Marshal(assertion)
	require.NoError(t, err)
	var bundle bytes.Buffer
	gz := gzip.NewWriter(&bundle)
	tw := tar.NewWriter(gz)
	for _, member := range []struct{ name, data string }{
		{"lifecycle-qualification-result.json", string(rawResult)},
		{"machine-assertion.json", string(rawAssertion)},
	} {
		require.NoError(t, tw.WriteHeader(&tar.Header{Name: member.name, Mode: 0600, Size: int64(len(member.data))}))
		_, err := tw.Write([]byte(member.data))
		require.NoError(t, err)
	}
	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())
	raw := bundle.Bytes()
	require.Equal(t, matchedAPIBundleSHA256, fmt.Sprintf("sha256:%x", sha256.Sum256(raw)))
	decoded, _, err := jobcase.DecodeLifecycleBundle(raw)
	require.NoError(t, err)
	require.Equal(t, "hello-desktop", decoded.Scenario)
	return raw
}

func matchedNodeSign(header http.Header, nodeID string, key ed25519.PrivateKey) {
	now := time.Now().UTC()
	header.Set(nodeauth.HeaderNode, nodeID)
	header.Set(nodeauth.HeaderTS, fmt.Sprintf("%d", now.Unix()))
	header.Set(nodeauth.HeaderSig, base64.StdEncoding.EncodeToString(ed25519.Sign(key, nodeauth.SigningPayload(nodeID, now))))
}

func matchedSSEToken(nodeID string, key ed25519.PrivateKey, at time.Time) string {
	return nodeauth.EncodeToken(nodeID, at, ed25519.Sign(key, nodeauth.SigningPayload(nodeID, at)))
}

type matchedWirePeer struct {
	t      *testing.T
	base   string
	nodeID string
	key    ed25519.PrivateKey
	cancel context.CancelFunc
	frames chan string
}

func openMatchedWirePeer(t *testing.T, base, nodeID string, key ed25519.PrivateKey) *matchedWirePeer {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	target := base + "/api/v1/channel/events?pv=2&machine_arch=amd64&binary_arch=amd64&token=" +
		url.QueryEscape(matchedSSEToken(nodeID, key, time.Now().UTC()))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	peer := &matchedWirePeer{t: t, base: base, nodeID: nodeID, key: key, cancel: cancel, frames: make(chan string, 8)}
	go func() {
		defer resp.Body.Close()
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 64*1024), 1<<20)
		var data strings.Builder
		for scanner.Scan() {
			line := scanner.Text()
			switch {
			case line == "":
				if data.Len() > 0 {
					select {
					case peer.frames <- data.String():
					case <-ctx.Done():
						return
					}
					data.Reset()
				}
			case strings.HasPrefix(line, ":"):
			case strings.HasPrefix(line, "data:"):
				data.WriteString(strings.TrimSpace(strings.TrimPrefix(line, "data:")))
			}
		}
	}()
	t.Cleanup(cancel)
	return peer
}

func (p *matchedWirePeer) close() {
	p.cancel()
}

func (p *matchedWirePeer) heartbeat(t *testing.T, ctx context.Context, details map[string]string) (*presencev1.ReportHeartbeatResponse, error) {
	t.Helper()
	client := presenceconnect.NewPresenceServiceClient(http.DefaultClient, p.base)
	req := connect.NewRequest(&presencev1.ReportHeartbeatRequest{Heartbeat: &sharedv1.Heartbeat{
		NodeId: p.nodeID, Sequence: 1, SentAt: timestamppb.Now(),
		Health: &sharedv1.HealthSnapshot{
			OwnLimit: nodestate.LevelOperate, Details: details, ReportedAt: timestamppb.Now(),
		},
	}})
	matchedNodeSign(req.Header(), p.nodeID, p.key)
	resp, err := client.ReportHeartbeat(ctx, req)
	if err != nil {
		return nil, err
	}
	return resp.Msg, nil
}

func (p *matchedWirePeer) deliveryAck(ctx context.Context, frameID, runID string) (*presencev1.ReportDeliveryAckResponse, error) {
	client := presenceconnect.NewPresenceServiceClient(http.DefaultClient, p.base)
	req := connect.NewRequest(&presencev1.ReportDeliveryAckRequest{Ack: &sharedv1.DeliveryAck{
		FrameId: frameID, RunId: runID, ReceivedAt: timestamppb.Now(),
	}})
	matchedNodeSign(req.Header(), p.nodeID, p.key)
	resp, err := client.ReportDeliveryAck(ctx, req)
	if err != nil {
		return nil, err
	}
	return resp.Msg, nil
}

func matchedReportEvent(t *testing.T, ctx context.Context, base, nodeID string, key ed25519.PrivateKey, scope string, events ...*sharedv1.RunEvent) {
	t.Helper()
	client := runsconnect.NewRunsServiceClient(http.DefaultClient, base)
	for _, ev := range events {
		require.NotEmpty(t, ev.RunId)
		req := connect.NewRequest(&runsv1.ReportRunEventRequest{Event: ev, CaseScope: scope})
		matchedNodeSign(req.Header(), nodeID, key)
		resp, err := client.ReportRunEvent(ctx, req)
		require.NoError(t, err)
		require.True(t, resp.Msg.GetAccepted())
	}
}

func matchedUpload(ctx context.Context, base string, peer *matchedWirePeer, runID string, data []byte) (*artifactsv1.UploadRunArtifactResponse, error) {
	client := artifactsconnect.NewArtifactsServiceClient(http.DefaultClient, base)
	req := connect.NewRequest(&artifactsv1.UploadRunArtifactRequest{
		RunId: runID, Name: jobcase.LifecycleBundle, MediaType: "application/gzip", Data: data,
	})
	matchedNodeSign(req.Header(), peer.nodeID, peer.key)
	resp, err := client.UploadRunArtifact(ctx, req)
	if err != nil {
		return nil, err
	}
	return resp.Msg, nil
}

func TestWindowsLifecycleNetworkControllerIntegration(t *testing.T) {
	job := lifecycleJob()
	f := newCase(t, job)
	job = f.job
	f.channel.Close()
	require.Eventually(t, func() bool { return !f.hub.IsOnline(job.NodeID) }, time.Second, 5*time.Millisecond)

	logger := log.New(io.Discard, "", 0)
	verifier := nodeauth.NewVerifier(f.keys)
	channelServer := httptest.NewServer(server.New(server.Deps{Clock: schedule.System(), Logger: logger},
		channelH.Module(f.hub, nil, verifier, logger, channelH.WithDeliveryAckRecorder(f.runs))).Handler())
	t.Cleanup(channelServer.Close)

	// Stale and wrong-key dial-out proofs close the network boundary before a
	// channel is held.
	for name, token := range map[string]string{
		"stale":              matchedSSEToken(job.NodeID, f.node, time.Now().UTC().Add(-10*time.Minute)),
		"wrong-key":          matchedSSEToken(job.NodeID, mustKey(t), time.Now().UTC()),
		"mismatched-node-id": matchedSSEToken("someone-else", mustKey(t), time.Now().UTC()),
	} {
		t.Run("dial-"+name, func(t *testing.T) {
			resp, err := http.Get(channelServer.URL + "/api/v1/channel/events?pv=2&machine_arch=amd64&binary_arch=amd64&token=" + url.QueryEscape(token))
			require.NoError(t, err)
			defer resp.Body.Close()
			require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		})
	}
	require.False(t, f.hub.IsOnline(job.NodeID))
	require.Empty(t, f.hub.OnlineNodes())

	peer := openMatchedWirePeer(t, channelServer.URL, job.NodeID, f.node)
	require.Eventually(t, func() bool { return f.hub.IsOnline(job.NodeID) }, 2*time.Second, 5*time.Millisecond)

	// A heartbeat signed by a different node key is refused over Connect RPC.
	badPeer := &matchedWirePeer{base: channelServer.URL, nodeID: job.NodeID, key: mustKey(t)}
	_, err := badPeer.heartbeat(t, t.Context(), map[string]string{
		jobcase.Capability: jobcase.CapabilityVersion, jobcase.LabProfile: jobcase.DisposableLab,
	})
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	require.False(t, f.hub.WorkReady(job.NodeID))

	// An operate worker that has not been granted the disposable lab profile
	// cannot receive the reviewed lifecycle case; nothing is queued or pushed.
	_, err = peer.heartbeat(t, t.Context(), map[string]string{jobcase.Capability: jobcase.CapabilityVersion})
	require.NoError(t, err)
	require.Eventually(t, func() bool { return f.hub.WorkReady(job.NodeID) }, 2*time.Second, 5*time.Millisecond)
	_, err = f.as("trial").Dispatch(t.Context(), nodereach.CaseRequest(job))
	require.Error(t, err)
	rows, err := f.runs.List(t.Context(), runs.ListFilter{})
	require.NoError(t, err)
	require.Empty(t, rows)
	select {
	case payload := <-peer.frames:
		t.Fatalf("ineligible worker received pushed frame: %s", payload)
	case <-time.After(150 * time.Millisecond):
	}

	// Approved disposable operate heartbeat, then one reviewed dispatch over
	// the real HTTP/SSE controller boundary.
	_, err = peer.heartbeat(t, t.Context(), map[string]string{
		jobcase.Capability: jobcase.CapabilityVersion, jobcase.LabProfile: jobcase.DisposableLab,
	})
	require.NoError(t, err)
	require.Eventually(t, func() bool { return f.hub.WorkReady(job.NodeID) }, 2*time.Second, 5*time.Millisecond)
	pushed, err := f.as("trial").Dispatch(t.Context(), nodereach.CaseRequest(job))
	require.NoError(t, err)
	require.NotEmpty(t, pushed.RunID)
	runID := pushed.RunID

	var payload string
	select {
	case payload = <-peer.frames:
	case <-time.After(3 * time.Second):
		t.Fatal("matching worker did not receive signed reviewed frame over SSE")
	}
	var envelope channelv1.SignedServerFrame
	require.NoError(t, protojson.Unmarshal([]byte(payload), &envelope))
	require.True(t, ed25519.Verify(f.control, envelope.GetFrame(), envelope.GetSignature()))
	var frame channelv1.ServerFrame
	require.NoError(t, proto.Unmarshal(envelope.GetFrame(), &frame))
	require.Nil(t, frame.GetJob(), "reviewed case must not arrive as an ordinary legacy job")
	review := frame.GetReviewedJob()
	require.NotNil(t, review)
	require.Equal(t, job.RequestID, review.RequestId)
	require.Equal(t, "trial", review.Subject)
	require.Equal(t, job.Args, review.GetJob().GetArgs())
	require.Equal(t, runID, review.GetJob().GetRunId())
	require.Len(t, review.GetJob().GetOutputs(), 1)
	require.Equal(t, jobcase.LifecycleBundle, review.GetJob().GetOutputs()[0].Name)
	require.Equal(t, "--lifecycle-output", review.GetJob().GetOutputs()[0].OutputFlag)
	_, err = job.Check(review.Subject, review.Scope)
	require.NoError(t, err)
	beforeStart, err := f.client.CaseEvidence(t.Context(), runID, time.Second)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Nil(t, beforeStart)

	// Mismatched node identity / bad keys cannot acknowledge or upload.
	ack, err := badPeer.deliveryAck(t.Context(), frame.FrameId, runID)
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	require.Nil(t, ack)
	ack, err = peer.deliveryAck(t.Context(), frame.FrameId, runID)
	require.NoError(t, err)
	require.True(t, ack.GetAccepted())

	matchedReportEvent(t, t.Context(), f.url, job.NodeID, f.node, review.Scope,
		&sharedv1.RunEvent{RunId: runID, Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_STATUS, Sequence: 1, Status: "running", EmittedAt: timestamppb.Now()})

	bundle := matchedAPILifecycleBundle(t, job)
	_, wrongKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	uploads := artifactsconnect.NewArtifactsServiceClient(http.DefaultClient, f.url)
	badRequest := connect.NewRequest(&artifactsv1.UploadRunArtifactRequest{
		RunId: runID, Name: jobcase.LifecycleBundle, MediaType: "application/gzip", Data: bundle,
	})
	matchedNodeSign(badRequest.Header(), job.NodeID, wrongKey)
	_, err = uploads.UploadRunArtifact(t.Context(), badRequest)
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	wrongNode := connect.NewRequest(&artifactsv1.UploadRunArtifactRequest{
		RunId: runID, Name: jobcase.LifecycleBundle, MediaType: "application/gzip", Data: bundle,
	})
	matchedNodeSign(wrongNode.Header(), "another-node", f.node)
	_, err = uploads.UploadRunArtifact(t.Context(), wrongNode)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	_, err = f.client.CaseEvidence(t.Context(), runID, time.Second)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	uploaded, err := matchedUpload(t.Context(), f.url, peer, runID, bundle)
	require.NoError(t, err)
	require.EqualValues(t, len(bundle), uploaded.SizeBytes)
	require.Equal(t, "bridge://run/"+runID+"/"+jobcase.LifecycleBundle, uploaded.ArtifactRef)
	matchedReportEvent(t, t.Context(), f.url, job.NodeID, f.node, review.Scope,
		&sharedv1.RunEvent{RunId: runID, Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_ARTIFACT_REF, Sequence: 2, ArtifactRef: uploaded.ArtifactRef, EmittedAt: timestamppb.Now()},
		&sharedv1.RunEvent{RunId: runID, Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_EXIT, Sequence: 3, ExitCode: 0, EmittedAt: timestamppb.Now()})

	state, timedOut, err := f.client.Wait(t.Context(), runID, 2*time.Second)
	require.NoError(t, err)
	require.False(t, timedOut)
	require.Equal(t, runsv1.RunStatus_RUN_STATUS_PASSED, state.Status)
	receipt, err := f.client.CaseEvidence(t.Context(), runID, time.Second)
	require.NoError(t, err)
	require.NoError(t, receipt.Check(job, "trial", review.Scope, runID))
	require.Equal(t, review.Scope, receipt.Scope)
	require.Equal(t, "passed", receipt.Status)
	require.Zero(t, receipt.ExitCode)
	require.Equal(t, matchedAPIBundleSHA256, receipt.SourceDigest)
	require.Nil(t, receipt.Launch)
	require.Nil(t, receipt.Qualification)
	require.NotNil(t, receipt.LifecycleQualification)
	result := receipt.LifecycleQualification
	require.Equal(t, jobcase.LifecycleSchema, result.SchemaVersion)
	require.Equal(t, "hello-desktop", result.Scenario)
	require.Equal(t, "lab-run-1", result.RunID)
	require.Equal(t, "sha256:"+strings.Repeat("c", 64), result.InstallerSHA256)
	require.Equal(t, "disposable-synthetic", result.SyntheticProfile)
	require.Equal(t, "windows-x64", result.Target)
	require.Equal(t, jobcase.LifecycleAuthority, result.Authority)
	require.False(t, result.ProofAuthority)
	require.Len(t, result.Phases, 5)
	for i, phase := range []string{"install", "launch", "update", "restore", "removal"} {
		require.Equal(t, phase, result.Phases[i].Phase)
		require.Equal(t, "passed", result.Phases[i].Status)
		require.Zero(t, result.Phases[i].ExitCode)
	}
	redacted, err := json.Marshal(receipt)
	require.NoError(t, err)
	for _, private := range []string{"Vrooli Lab", "setup.exe", "attended/case.json", "attended/evidence"} {
		require.NotContains(t, string(redacted), private)
	}

	// The owner can load the actual uploaded output artifact and the same
	// strict decoder verifies the exact bytes bound by the redacted receipt.
	ownerHTTP := f.as("owner").ConnectTransport(t.Context(), f.url)
	ownerArtifacts := artifactsconnect.NewArtifactsServiceClient(ownerHTTP, f.url)
	artifact, err := ownerArtifacts.GetRunArtifact(t.Context(), connect.NewRequest(&artifactsv1.GetRunArtifactRequest{
		RunId: runID, Name: jobcase.LifecycleBundle,
	}))
	require.NoError(t, err)
	require.Equal(t, bundle, artifact.Msg.GetData())
	require.Equal(t, uploaded.ArtifactRef, artifact.Msg.GetArtifactRef())
	decoded, assertion, err := jobcase.DecodeLifecycleBundle(artifact.Msg.GetData())
	require.NoError(t, err)
	require.Equal(t, "hello-desktop", decoded.Scenario)
	require.True(t, assertion.DisposableWorker)
	require.True(t, assertion.TargetOwned)
	require.Equal(t, matchedAPIBundleSHA256, fmt.Sprintf("sha256:%x", sha256.Sum256(artifact.Msg.GetData())))

	// Closed/disconnected path: closing the only held channel refuses fresh
	// work without events, and revocation closes both evidence access and late
	// artifact writes.
	peer.close()
	require.Eventually(t, func() bool { return !f.hub.IsOnline(job.NodeID) }, 2*time.Second, 5*time.Millisecond)
	second := job
	second.RequestID = "second"
	_, err = f.as("second").Dispatch(t.Context(), nodereach.CaseRequest(second))
	require.Error(t, err)
	rows, err = f.runs.List(t.Context(), runs.ListFilter{})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	_, err = f.nodes.Revoke(t.Context(), job.NodeID)
	require.NoError(t, err)
	_, err = f.client.CaseEvidence(t.Context(), runID, time.Second)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	_, err = matchedUpload(t.Context(), f.url, peer, runID, bundle)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

func mustKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	return key
}
