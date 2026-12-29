package channel

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/nodereach/jobcase"
	"github.com/vrooli/platform-go/nodestate"
	artifactsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts"
	"github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts/artifacts_v1connect"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
	presencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/presence"
	"github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/presence/presence_v1connect"
	runsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/runs"
	"github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/runs/runs_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"
	"google.golang.org/protobuf/proto"

	"vrooli-bridge/agent/internal/config"
	"vrooli-bridge/agent/internal/health"
	"vrooli-bridge/agent/internal/nodecred"
)

// The same fixture values are used by
// api/handlers/dispatch/windows_lifecycle_network_integration_test.go. The
// archive digest is asserted on both sides so the fixture cannot drift.
const (
	matchedLifecycleBundleSHA256 = "sha256:9f8482d47b9be8f08e6979feffab9bebc03f982a0586f8f42fae5a0b4baf7276"
	matchedLifecycleObservedAt   = "2026-12-29T00:00:00Z"
)

func matchedLifecycleJob() jobcase.Job {
	return jobcase.Job{
		NodeID: "win-trial", OS: "windows", Arch: "amd64", EnrollmentGeneration: 3,
		RequestID: "lifecycle-1", Scenario: "scenario-to-desktop", Verb: jobcase.LifecycleQualify, TimeoutSeconds: 300,
		Args: []string{
			"--installer", "C:/Vrooli Lab/hello-desktop-setup.exe", "--installer-digest", "sha256:" + strings.Repeat("c", 64),
			"--scenario", "hello-desktop", "--run-id", "lab-run-1", "--synthetic-profile", "disposable-synthetic",
			"--guest-case", "C:/Vrooli Lab/attended/case.json", "--guest-case-digest", "sha256:" + strings.Repeat("b", 64),
			"--guest-evidence", "C:/Vrooli Lab/attended/evidence", "--guest-subject", "guest-worker-1",
		},
	}
}

func matchedLifecycleBundle(t *testing.T, job jobcase.Job) []byte {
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
	observed, err := time.Parse(time.RFC3339, matchedLifecycleObservedAt)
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
	require.Equal(t, matchedLifecycleBundleSHA256, fmt.Sprintf("sha256:%x", sha256.Sum256(raw)))
	decoded, _, err := jobcase.DecodeLifecycleBundle(raw)
	require.NoError(t, err)
	require.Equal(t, "hello-desktop", decoded.Scenario)
	return raw
}

func matchedLifecycleReview(t *testing.T, job jobcase.Job, node *nodecred.Credential, until time.Time) *channelv1.ReviewedJob {
	t.Helper()
	pub, err := base64.StdEncoding.DecodeString(node.PublicKeyBase64())
	require.NoError(t, err)
	job.EnrollmentKeyDigest = jobcase.KeyDigest(pub)
	scope, err := job.Scope("worker", until)
	require.NoError(t, err)
	return &channelv1.ReviewedJob{
		Scope: scope, Subject: "worker", RequestId: job.RequestID, EnrollmentGeneration: job.EnrollmentGeneration,
		Job: &channelv1.JobPush{
			RunId: "run-1", Scenario: job.Scenario, Verb: job.Verb, Args: append([]string(nil), job.Args...),
			TimeoutSeconds: job.TimeoutSeconds,
			Outputs: []*channelv1.ArtifactOutput{{
				Name: jobcase.LifecycleBundle, MediaType: "application/gzip",
				OutputFlag: "--lifecycle-output", MaxBytes: jobcase.MaxLifecycleBytes,
			}},
		},
	}
}

// matchedControllerFixture is a loopback controller implementing the public
// node-facing HTTP/SSE/Connect contract used by the real agent client. It
// verifies node auth, signs server frames with its own key, records run events
// and validates uploaded lifecycle archives with jobcase.DecodeLifecycleBundle.
type matchedControllerFixture struct {
	t       *testing.T
	nodeID  string
	nodePub ed25519.PublicKey
	cpPriv  ed25519.PrivateKey
	server  *httptest.Server

	mu          sync.Mutex
	sseOut      chan string
	sseOpened   atomic.Int32
	sseConnected atomic.Bool
	pending     map[string]string
	acks        []string
	heartbeats  []*sharedv1.Heartbeat
	events      []*runsv1.ReportRunEventRequest
	uploads     map[string][]byte
	uploadCount int
	rejectExit  atomic.Bool
}

func newMatchedControllerFixture(t *testing.T, nodeID string, nodePub ed25519.PublicKey, cpPriv ed25519.PrivateKey) *matchedControllerFixture {
	t.Helper()
	f := &matchedControllerFixture{t: t, nodeID: nodeID, nodePub: nodePub, cpPriv: cpPriv,
		sseOut: make(chan string, 8), pending: map[string]string{}, uploads: map[string][]byte{}}
	mux := http.NewServeMux()
	presPath, presHandler := presence_v1connect.NewPresenceServiceHandler(&matchedPresence{fixture: f})
	runsPath, runsHandler := runs_v1connect.NewRunsServiceHandler(&matchedRuns{fixture: f})
	artPath, artHandler := artifacts_v1connect.NewArtifactsServiceHandler(&matchedArtifacts{fixture: f})
	mux.Handle(presPath, presHandler)
	mux.Handle(runsPath, runsHandler)
	mux.Handle(artPath, artHandler)
	mux.HandleFunc(channelEventsPath, f.serveSSE)
	f.server = httptest.NewServer(mux)
	t.Cleanup(f.server.Close)
	return f
}

func (f *matchedControllerFixture) verifyNode(header http.Header) error {
	nodeID := header.Get(nodecred.HeaderNode)
	tsRaw := header.Get(nodecred.HeaderTS)
	sigRaw := header.Get(nodecred.HeaderSig)
	if nodeID != f.nodeID || tsRaw == "" || sigRaw == "" {
		return errors.New("missing or mismatched node proof")
	}
	secs, err := strconv.ParseInt(tsRaw, 10, 64)
	if err != nil {
		return err
	}
	ts := time.Unix(secs, 0)
	if delta := time.Since(ts); delta > 5*time.Minute || delta < -5*time.Minute {
		return errors.New("stale node proof")
	}
	sig, err := base64.StdEncoding.DecodeString(sigRaw)
	if err != nil {
		return err
	}
	if !ed25519.Verify(f.nodePub, []byte(nodeID+"\n"+strconv.FormatInt(secs, 10)), sig) {
		return errors.New("bad node signature")
	}
	return nil
}

func (f *matchedControllerFixture) serveSSE(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != f.nodeID {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	secs, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	sig, err := base64.StdEncoding.DecodeString(parts[2])
	if err != nil || !ed25519.Verify(f.nodePub, []byte(f.nodeID+"\n"+strconv.FormatInt(secs, 10)), sig) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if delta := time.Since(time.Unix(secs, 0)); delta > 5*time.Minute || delta < -5*time.Minute {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "no flush", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, ": connected\n\n")
	flusher.Flush()
	f.sseOpened.Add(1)
	f.sseConnected.Store(true)
	defer f.sseConnected.Store(false)
	for {
		select {
		case <-r.Context().Done():
			return
		case payload := <-f.sseOut:
			_, _ = io.WriteString(w, "data: "+payload+"\n\n")
			flusher.Flush()
		}
	}
}

func (f *matchedControllerFixture) pushFrame(frame *channelv1.ServerFrame) {
	f.mu.Lock()
	f.pending[frame.GetFrameId()] = frame.GetReviewedJob().GetJob().GetRunId()
	f.mu.Unlock()
	require.Eventually(f.t, f.sseConnected.Load, 3*time.Second, 5*time.Millisecond, "agent SSE connected")
	f.sseOut <- signFrame(f.t, f.cpPriv, frame)
}

func (f *matchedControllerFixture) expectFrame(frameID, runID string) {
	f.mu.Lock()
	f.pending[frameID] = runID
	f.mu.Unlock()
}

func (f *matchedControllerFixture) eventSnapshot() []*runsv1.ReportRunEventRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]*runsv1.ReportRunEventRequest, 0, len(f.events))
	for _, ev := range f.events {
		out = append(out, proto.Clone(ev).(*runsv1.ReportRunEventRequest))
	}
	return out
}

func (f *matchedControllerFixture) ackCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.acks)
}

func (f *matchedControllerFixture) heartbeatCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.heartbeats)
}

func (f *matchedControllerFixture) uploaded(runID string) ([]byte, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]byte(nil), f.uploads[runID]...), f.uploadCount
}

type matchedPresence struct {
	presence_v1connect.UnimplementedPresenceServiceHandler
	fixture *matchedControllerFixture
}

func (h *matchedPresence) ReportHeartbeat(_ context.Context, req *connect.Request[presencev1.ReportHeartbeatRequest]) (*connect.Response[presencev1.ReportHeartbeatResponse], error) {
	if err := h.fixture.verifyNode(req.Header()); err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, err)
	}
	h.fixture.mu.Lock()
	h.fixture.heartbeats = append(h.fixture.heartbeats, proto.Clone(req.Msg.GetHeartbeat()).(*sharedv1.Heartbeat))
	h.fixture.mu.Unlock()
	return connect.NewResponse(&presencev1.ReportHeartbeatResponse{Compatibility: sharedv1.CompatibilityStatus_COMPATIBILITY_STATUS_OK}), nil
}

func (h *matchedPresence) ReportDeliveryAck(_ context.Context, req *connect.Request[presencev1.ReportDeliveryAckRequest]) (*connect.Response[presencev1.ReportDeliveryAckResponse], error) {
	if err := h.fixture.verifyNode(req.Header()); err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, err)
	}
	ack := req.Msg.GetAck()
	if ack == nil || ack.GetFrameId() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("frame id required"))
	}
	h.fixture.mu.Lock()
	defer h.fixture.mu.Unlock()
	runID, ok := h.fixture.pending[ack.GetFrameId()]
	if !ok || runID != ack.GetRunId() {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("unknown frame"))
	}
	h.fixture.acks = append(h.fixture.acks, ack.GetFrameId())
	return connect.NewResponse(&presencev1.ReportDeliveryAckResponse{Accepted: true}), nil
}

type matchedRuns struct {
	runs_v1connect.UnimplementedRunsServiceHandler
	fixture *matchedControllerFixture
}

func (h *matchedRuns) ReportRunEvent(_ context.Context, req *connect.Request[runsv1.ReportRunEventRequest]) (*connect.Response[runsv1.ReportRunEventResponse], error) {
	if err := h.fixture.verifyNode(req.Header()); err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, err)
	}
	ev := req.Msg.GetEvent()
	if ev == nil || ev.GetRunId() == "" || req.Msg.GetCaseScope() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("reviewed event and scope required"))
	}
	if ev.GetKind() == sharedv1.RunEventKind_RUN_EVENT_KIND_EXIT && h.fixture.rejectExit.Load() {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("controller disconnected"))
	}
	cloned := proto.Clone(req.Msg).(*runsv1.ReportRunEventRequest)
	h.fixture.mu.Lock()
	h.fixture.events = append(h.fixture.events, cloned)
	h.fixture.mu.Unlock()
	return connect.NewResponse(&runsv1.ReportRunEventResponse{Accepted: true}), nil
}

type matchedArtifacts struct {
	artifacts_v1connect.UnimplementedArtifactsServiceHandler
	fixture *matchedControllerFixture
}

func (h *matchedArtifacts) UploadRunArtifact(_ context.Context, req *connect.Request[artifactsv1.UploadRunArtifactRequest]) (*connect.Response[artifactsv1.UploadRunArtifactResponse], error) {
	if err := h.fixture.verifyNode(req.Header()); err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, err)
	}
	msg := req.Msg
	if msg.GetName() != jobcase.LifecycleBundle || msg.GetMediaType() != "application/gzip" || len(msg.GetData()) == 0 || len(msg.GetData()) > jobcase.MaxLifecycleBytes {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("unexpected lifecycle bundle upload"))
	}
	if _, _, err := jobcase.DecodeLifecycleBundle(msg.GetData()); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	h.fixture.mu.Lock()
	h.fixture.uploads[msg.GetRunId()] = append([]byte(nil), msg.GetData()...)
	h.fixture.uploadCount++
	h.fixture.mu.Unlock()
	return connect.NewResponse(&artifactsv1.UploadRunArtifactResponse{
		ArtifactRef: "bridge://run/" + msg.GetRunId() + "/" + msg.GetName(), SizeBytes: int64(len(msg.GetData())),
	}), nil
}

func matchedLifecycleRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	repo, err := filepath.Abs("../../../../..")
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".vrooli", "schemas"), 0o755))
	schemas, err := filepath.Glob(filepath.Join(repo, ".vrooli", "schemas", "*.json"))
	require.NoError(t, err)
	require.NotEmpty(t, schemas)
	for _, name := range schemas {
		data, err := os.ReadFile(name)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(root, ".vrooli", "schemas", filepath.Base(name)), data, 0o644))
	}
	manifest, err := os.ReadFile(filepath.Join(repo, "scenarios", "scenario-to-desktop", "cli", "manifest.json"))
	require.NoError(t, err)
	dest := filepath.Join(root, "scenarios", "scenario-to-desktop", "cli", "manifest.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(dest), 0o755))
	require.NoError(t, os.WriteFile(dest, manifest, 0o644))
	project := []byte(`{"name":"vrooli","description":"fixture root CLI","groups":[{"name":"fixture","description":"fixture","flat":true,"commands":[{"name":"help","description":"help","binding":{"kind":"connect-rpc","service":"FixtureService","method":"Help"},"governance":{"effect":"read","run_eligible":true,"permissions":[]}}]}]}`)
	require.NoError(t, os.MkdirAll(filepath.Join(root, "cli"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "cli", "manifest.json"), project, 0o644))
	return root
}

type matchedCommandRunner struct {
	mu       sync.Mutex
	calls    [][]string
	outPath  string
	bundle   []byte
	onRun    func(path string)
	blocking chan struct{}
}

func (c *matchedCommandRunner) Run(ctx context.Context, argv []string, _ string, onLog func(string)) (int, error) {
	c.mu.Lock()
	c.calls = append(c.calls, append([]string(nil), argv...))
	c.mu.Unlock()
	if c.blocking != nil {
		close(c.blocking)
		<-ctx.Done()
		return 130, ctx.Err()
	}
	path := ""
	for i := 0; i+1 < len(argv); i++ {
		if argv[i] == "--lifecycle-output" {
			path = argv[i+1]
		}
	}
	if path == "" {
		return 127, errors.New("missing --lifecycle-output")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return 127, err
	}
	if err := os.WriteFile(path, c.bundle, 0o600); err != nil {
		return 127, err
	}
	c.mu.Lock()
	c.outPath = path
	c.mu.Unlock()
	if onLog != nil {
		onLog("validated handled guest case\n")
	}
	if c.onRun != nil {
		c.onRun(path)
	}
	return 0, nil
}

func (c *matchedCommandRunner) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.calls)
}

func (c *matchedCommandRunner) lastCall() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.calls) == 0 {
		return nil
	}
	return append([]string(nil), c.calls[len(c.calls)-1]...)
}

func TestWindowsLifecycleSignedTransportIntegration(t *testing.T) {
	stateDir := t.TempDir()
	cred, err := nodecred.LoadOrCreate(filepath.Join(stateDir, "node.key"))
	require.NoError(t, err)
	pub, err := base64.StdEncoding.DecodeString(cred.PublicKeyBase64())
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(stateDir, jobcase.DisposableLabMarker),
		[]byte(`{"schema_version":"vrooli-bridge-disposable-lab/v1","approved":true}`), 0o600))
	require.NoError(t, nodestate.LimitAccess(stateDir, nodestate.LevelOperate, "test-owner", time.Now()))
	root := matchedLifecycleRoot(t)
	job := matchedLifecycleJob()
	bundle := matchedLifecycleBundle(t, job)
	controllerPriv, verifier := testCPKeys(t)
	controller := newMatchedControllerFixture(t, job.NodeID, ed25519.PublicKey(pub), controllerPriv)

	runner := &matchedCommandRunner{bundle: bundle}
	client := NewClient(config.Config{
		ControlPlaneURL: controller.server.URL, NodeID: job.NodeID, StateDir: stateDir,
		WorkDir: root, HeartbeatInterval: 20 * time.Millisecond, VrooliBin: "vrooli",
	}, WithCredential(cred), WithCPVerifier(verifier), WithCommandRunner(runner),
		WithSampler(health.Fixed{}), WithLogger(log.New(io.Discard, "", 0)),
		WithBackoff(20*time.Millisecond, 40*time.Millisecond))
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 2)
	go func() { done <- client.Dial(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	})
	require.Eventually(t, func() bool { return controller.sseConnected.Load() }, 3*time.Second, 10*time.Millisecond)
	require.Eventually(t, func() bool { return controller.heartbeatCount() > 0 }, 3*time.Second, 10*time.Millisecond,
		"real agent heartbeat reached the controller over HTTP")

	// A validly signed reviewed frame that does not match local identity or
	// scope is refused before delivery acknowledgement, reservation or execution.
	mismatch := matchedLifecycleReview(t, job, cred, time.Now().UTC().Truncate(time.Second).Add(10*time.Minute))
	mismatch.Job.RunId = "run-mismatch"
	mismatch.Job.Args = append([]string(nil), mismatch.Job.Args...)
	mismatch.Job.Args[1] = "C:/Vrooli Lab/other-setup.exe"
	controller.pushFrame(&channelv1.ServerFrame{FrameId: "mismatch-frame",
		Payload: &channelv1.ServerFrame_ReviewedJob{ReviewedJob: mismatch}})
	time.Sleep(200 * time.Millisecond)
	require.Zero(t, runner.count(), "a mismatched signed assignment never executes")
	require.Zero(t, controller.ackCount(), "a mismatched signed assignment is not acknowledged")
	require.Empty(t, controller.eventSnapshot())
	require.False(t, fileExists(filepath.Join(stateDir, "reviewed")), "no reservation directory for a refused assignment")

	// An impostor-signed frame over the same live SSE transport is dropped
	// before the reviewed handler.
	impostorPub, impostorPriv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	require.NotEqual(t, controllerPriv, impostorPriv)
	require.Len(t, impostorPub, ed25519.PublicKeySize)
	impostor := matchedLifecycleReview(t, job, cred, time.Now().UTC().Truncate(time.Second).Add(10*time.Minute))
	controller.sseOut <- signFrame(t, impostorPriv, &channelv1.ServerFrame{FrameId: "impostor-frame",
		Payload: &channelv1.ServerFrame_ReviewedJob{ReviewedJob: impostor}})
	require.Eventually(t, func() bool { return client.rejectedFrames.Load() == 1 }, 2*time.Second, 10*time.Millisecond)
	require.Zero(t, runner.count())
	require.Zero(t, controller.ackCount())

	// The approved matched case: real agent verifies scope, reserves locally,
	// acknowledges delivery over the authenticated HTTP contract, runs the
	// approved argv only through the local fake runner, uploads the produced
	// lifecycle archive and reports its events. The controller is temporarily
	// disconnected for the terminal event so the receipt must retry without
	// replaying the command.
	review := matchedLifecycleReview(t, job, cred, time.Now().UTC().Truncate(time.Second).Add(10*time.Minute))
	frame := &channelv1.ServerFrame{FrameId: "matched-frame",
		Payload: &channelv1.ServerFrame_ReviewedJob{ReviewedJob: review}}
	controller.expectFrame(frame.GetFrameId(), review.GetJob().GetRunId())
	until, err := client.checkReview(review, "windows")
	require.NoError(t, err)
	require.True(t, jobcase.AllowsStart(client.now(), until, review.GetJob().GetTimeoutSeconds()))
	receipt, err := client.reserveReview(review, until)
	require.NoError(t, err)
	require.True(t, client.sendDeliveryAck(frame))
	require.Equal(t, 1, controller.ackCount())

	controller.rejectExit.Store(true)
	client.startJob(review.GetJob(), receipt, until)

	require.Eventually(t, func() bool {
		data, count := controller.uploaded(review.GetJob().GetRunId())
		return count == 1 && bytes.Equal(data, bundle)
	}, 5*time.Second, 10*time.Millisecond, "real agent uploaded the produced lifecycle archive")
	require.Eventually(t, func() bool {
		data, err := os.ReadFile(receipt.path)
		return err == nil && len(data) > 0
	}, 3*time.Second, 10*time.Millisecond, "terminal exit is durably held while disconnected")
	require.Equal(t, 1, runner.count())
	argv := runner.lastCall()
	require.Len(t, argv, 5+len(job.Args)+2)
	require.Equal(t, append([]string{"vrooli", "scenario-to-desktop", "lifecycle", "qualify-windows", "scenario-to-desktop"}, job.Args...), argv[:len(argv)-2],
		"the real runner preserves the reviewed arguments exactly")
	require.Equal(t, "--lifecycle-output", argv[len(argv)-2])
	require.True(t, strings.HasPrefix(argv[len(argv)-1], filepath.Join(stateDir, nodestate.ArtifactsDirName)+string(filepath.Separator)),
		"the worker owns the output path under its private artifact directory")

	beforeExit := len(controller.eventSnapshot())
	controller.rejectExit.Store(false)
	require.Eventually(t, func() bool {
		events := controller.eventSnapshot()
		if len(events) <= beforeExit {
			return false
		}
		last := events[len(events)-1]
		return last.GetEvent().GetKind() == sharedv1.RunEventKind_RUN_EVENT_KIND_EXIT && last.GetEvent().GetExitCode() == 0
	}, 5*time.Second, 10*time.Millisecond, "heartbeat retry delivers the held exit after reconnect")
	require.Eventually(t, func() bool { _, err := os.Stat(receipt.path); return errors.Is(err, os.ErrNotExist) },
		3*time.Second, 10*time.Millisecond, "accepted terminal receipt is removed locally")
	require.Equal(t, 1, runner.count(), "reconnect retry never replays the command")
	_, uploadCount := controller.uploaded(review.GetJob().GetRunId())
	require.Equal(t, 1, uploadCount)

	events := controller.eventSnapshot()
	require.NotEmpty(t, events)
	for i, got := range events {
		require.Equal(t, review.GetJob().GetRunId(), got.GetEvent().GetRunId())
		require.Equal(t, review.Scope, got.GetCaseScope())
		require.EqualValues(t, i+1, got.GetEvent().GetSequence())
	}
	require.Contains(t, eventKinds(events), sharedv1.RunEventKind_RUN_EVENT_KIND_STATUS)
	require.Contains(t, eventKinds(events), sharedv1.RunEventKind_RUN_EVENT_KIND_ARTIFACT_REF)
	last := events[len(events)-1].GetEvent()
	require.Equal(t, sharedv1.RunEventKind_RUN_EVENT_KIND_EXIT, last.GetKind())
	require.Zero(t, last.GetExitCode())
	require.Equal(t, "bridge://run/"+review.GetJob().GetRunId()+"/"+jobcase.LifecycleBundle, events[len(events)-2].GetEvent().GetArtifactRef())

	// A stale assignment whose approval window has closed is refused over the
	// real transport without invoking the runner or uploading evidence.
	expired := matchedLifecycleReview(t, job, cred, time.Now().UTC().Truncate(time.Second).Add(-time.Minute))
	expired.Job.RunId = "run-expired"
	expiredUntil, err := client.checkReview(expired, "windows")
	require.NoError(t, err)
	require.False(t, jobcase.AllowsStart(client.now(), expiredUntil, expired.GetJob().GetTimeoutSeconds()))
	client.refuseJob(client.baseCtxOrBackground(), client.jobReporter(expired.Scope), expired.Job, errors.New("reviewed assignment unavailable or expired"))
	require.Eventually(t, func() bool {
		for _, ev := range controller.eventSnapshot() {
			if ev.GetEvent().GetRunId() == "run-expired" && ev.GetEvent().GetKind() == sharedv1.RunEventKind_RUN_EVENT_KIND_EXIT {
				return ev.GetEvent().GetExitCode() == refusedExitCode && ev.GetCaseScope() == expired.Scope
			}
		}
		return false
	}, 3*time.Second, 10*time.Millisecond)
	require.Equal(t, 1, runner.count(), "an expired assignment never executes")
	expiredUpload, _ := controller.uploaded("run-expired")
	require.Empty(t, expiredUpload)

}

func eventKinds(events []*runsv1.ReportRunEventRequest) []sharedv1.RunEventKind {
	out := make([]sharedv1.RunEventKind, 0, len(events))
	for _, ev := range events {
		out = append(out, ev.GetEvent().GetKind())
	}
	return out
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
