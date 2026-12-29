package dispatch_test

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
	"fmt"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/api-core/nodereach/jobcase"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/platform-go/nodestate"
	artifactsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts"
	artifactsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts/artifacts_v1connect"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
	dispatchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/dispatch"
	dispatchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/dispatch/dispatch_v1connect"
	runsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/runs"
	runsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/runs/runs_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"

	artifactsH "vrooli-bridge/handlers/artifacts"
	dispatchH "vrooli-bridge/handlers/dispatch"
	queueH "vrooli-bridge/handlers/queue"
	"vrooli-bridge/handlers/runaccess"
	runsH "vrooli-bridge/handlers/runs"
	"vrooli-bridge/internal/artifacts"
	"vrooli-bridge/internal/audit"
	"vrooli-bridge/internal/auth"
	"vrooli-bridge/internal/channelsign"
	"vrooli-bridge/internal/compat"
	"vrooli-bridge/internal/cpkeys"
	localdb "vrooli-bridge/internal/database"
	"vrooli-bridge/internal/nodeauth"
	"vrooli-bridge/internal/presence"
	"vrooli-bridge/internal/queue"
	"vrooli-bridge/internal/registry"
	rmocks "vrooli-bridge/internal/registry/mocks"
	"vrooli-bridge/internal/runs"
	"vrooli-bridge/internal/server"
)

type caseTokens map[string]auth.Identity

func (v caseTokens) Validate(_ context.Context, token string) (auth.Identity, error) {
	if token == "brief" {
		id := v["trial"]
		id.ExpiresAt = time.Now().Add(100 * time.Millisecond)
		return id, nil
	}
	id, ok := v[token]
	if !ok {
		return auth.Identity{}, auth.ErrUnauthenticated
	}
	return id, nil
}

type caseKeys struct{ key ed25519.PublicKey }

func (c caseKeys) ActivePublicKey(context.Context, string) (ed25519.PublicKey, bool, error) {
	return c.key, true, nil
}

// Only the node and issuer are fixtures. Registration checks, the signed
// channel, Connect handlers, durable queue, run, artifact and audit paths
// use production code against isolated SQLite.
type caseFixture struct {
	hub       *presence.Hub
	scheduler *queue.Scheduler
	keys      *caseKeys
	t         *testing.T
	job       jobcase.Job
	scope     string
	frameID   string
	client    *nodereach.Client
	url       string
	channel   *presence.Conn
	control   ed25519.PublicKey
	node      ed25519.PrivateKey
	nodes     *rmocks.FakeRepository
	runs      runs.Service
	audit     audit.Store
}

func inventoryJob() jobcase.Job {
	return jobcase.Job{NodeID: "win-trial", OS: "windows", Arch: "amd64", RequestID: "trial-attempt-1", Scenario: "vrooli", Verb: jobcase.Inventory, Args: []string{"--json"}, TimeoutSeconds: 120}
}

func newCase(t *testing.T, j jobcase.Job) *caseFixture {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	j.EnrollmentKeyDigest = jobcase.KeyDigest(pub)
	clock := schedule.System()
	deadline := time.Now().Add(time.Hour)
	principal := func(subject string, job jobcase.Job) auth.Identity {
		scope, err := job.Scope(subject, deadline)
		require.NoError(t, err)
		return auth.Identity{OwnerID: subject, Kind: identity.ActorService, Scopes: []string{scope}, ExpiresAt: deadline}
	}
	second := j
	second.RequestID = "second"
	expired := principal("trial", j)
	expired.ExpiresAt = time.Now().Add(-time.Minute)
	lapsed := principal("trial", j)
	lapsedScope, err := j.Scope("trial", time.Now().Add(-time.Minute))
	require.NoError(t, err)
	lapsed.Scopes = []string{lapsedScope}
	tokens := caseTokens{
		"trial": principal("trial", j), "another": principal("another", j), "second": principal("trial", second),
		"expired":  expired,
		"lapsed":   lapsed,
		"dispatch": {OwnerID: "trial", Kind: identity.ActorService, Scopes: []string{auth.DispatchServiceScope}},
		"agent":    {OwnerID: "trial", Kind: identity.ActorAgent, Scopes: principal("trial", j).Scopes, ExpiresAt: deadline},
		"wildcard": {OwnerID: "trial", Kind: identity.ActorService, Scopes: []string{"vrooli-bridge:*"}, ExpiresAt: deadline},
		"owner":    {OwnerID: "human", Kind: identity.ActorHuman},
	}
	db := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(t.Context(), db, database.SchemaProviderFunc(localdb.SystemSchema),
		database.SchemaProviderFunc(runs.Schema), database.SchemaProviderFunc(audit.Schema), database.SchemaProviderFunc(artifacts.Schema)))
	nodes := rmocks.NewFakeRepository()
	scopes := []string{"vrooli:read", "vrooli-bridge:read"}
	if j.Verb == jobcase.Validate || j.Verb == jobcase.QualifyWindows || j.Verb == jobcase.LifecycleQualify {
		scopes = append(scopes, "vrooli-bridge:write", "scenario-to-desktop:write")
	}
	nodes.Seed(registry.Node{ID: j.NodeID, Kind: registry.KindAgent, OS: j.OS, Arch: j.Arch, Scopes: scopes})
	keys := &caseKeys{pub}
	reg := registry.NewService(nodes, registry.WithEnrollmentKeys(keys))
	hub := presence.NewHub(clock)
	conn := hub.Connect(j.NodeID)
	t.Cleanup(conn.Close)
	hub.SetCompatibility(j.NodeID, compat.StatusOK)
	hub.Heartbeat(j.NodeID, presence.HealthSnapshot{Details: map[string]string{jobcase.Capability: jobcase.CapabilityVersion}})
	control, err := cpkeys.LoadOrCreate(t.TempDir())
	require.NoError(t, err)
	verifier := nodeauth.NewVerifier(caseKeys{pub})
	store := audit.NewSQLiteStore(db, clock)
	var scheduler *queue.Scheduler
	rs := runs.NewService(runs.NewSQLiteRepository(db, clock), clock,
		runs.WithCanceller(queueH.NewChannelCanceller(hub, control)),
		runs.WithTerminalHook(func(ctx context.Context, r runs.Run) { scheduler.Complete(ctx, r.NodeID, r.ID) }))
	scheduler, err = queue.NewSchedulerWithStore(queueH.NewChannelPusher(hub, control, dispatchH.NodeReader(reg)), queueH.NewAborter(rs), clock, 1, queueH.NewDurableStore(rs))
	require.NoError(t, err)
	hub.SetWorkReadyHook(func(id string) { scheduler.Promote(t.Context(), id) })
	access := &runaccess.Access{Runs: rs, Nodes: dispatchH.NodeReader(reg), Audit: store}
	logger := log.New(io.Discard, "", 0)
	am, _, _, _ := artifactsH.Module(db, clock, reg, rs, verifier, logger, nil, nil, access)
	srv := server.New(server.Deps{Clock: clock, Logger: logger},
		dispatchH.Module(dispatchH.NewService(reg, rs, store, hub, scheduler), logger), runsH.Module(rs, verifier, logger, access), am)
	httpServer := httptest.NewServer(auth.Middleware(tokens, logger)(srv.Handler()))
	t.Cleanup(httpServer.Close)
	f := &caseFixture{hub: hub, scheduler: scheduler, keys: keys, t: t, job: j, url: httpServer.URL, channel: conn, control: control.PublicKey(), node: key, nodes: nodes, runs: rs, audit: store}
	f.client = f.as("trial")
	return f
}

func (f *caseFixture) as(token string) *nodereach.Client {
	return nodereach.New(nodereach.Config{BridgeURL: f.url, Token: token})
}

func (f *caseFixture) frame() *channelv1.ServerFrame {
	f.t.Helper()
	select {
	case data := <-f.channel.Out():
		frame, err := channelsign.Open(f.control, data)
		require.NoError(f.t, err)
		return frame
	case <-time.After(time.Second):
		f.t.Fatal("missing signed frame")
		return nil
	}
}
func (f *caseFixture) start() *channelv1.JobPush {
	f.t.Helper()
	result, err := f.client.Dispatch(f.t.Context(), nodereach.CaseRequest(f.job))
	require.NoError(f.t, err)
	require.NotEmpty(f.t, result.RunID)
	require.False(f.t, result.Replayed)
	frame := f.frame()
	require.Nil(f.t, frame.GetJob(), "older agents must not execute reviewed jobs")
	review := frame.GetReviewedJob()
	require.NotNil(f.t, review)
	require.Equal(f.t, f.job.RequestID, review.RequestId)
	require.Equal(f.t, "trial", review.Subject)
	_, err = f.job.Check(review.Subject, review.Scope)
	require.NoError(f.t, err)
	f.scope, f.frameID = review.Scope, frame.FrameId
	job := review.GetJob()
	require.Equal(f.t, result.RunID, job.GetRunId())
	require.Equal(f.t, f.job.Args, job.GetArgs())
	entries, err := queueH.NewDurableStore(f.runs).Load(f.t.Context())
	require.NoError(f.t, err)
	require.Len(f.t, entries, 1)
	require.False(f.t, entries[0].Job.CaseDeadline.IsZero())
	return job
}

func (f *caseFixture) sign(h http.Header, node string) {
	now := time.Now().UTC()
	h.Set(nodeauth.HeaderNode, node)
	h.Set(nodeauth.HeaderTS, strconv.FormatInt(now.Unix(), 10))
	h.Set(nodeauth.HeaderSig, base64.StdEncoding.EncodeToString(ed25519.Sign(f.node, nodeauth.SigningPayload(node, now))))
}

func (f *caseFixture) report(id string, events ...*sharedv1.RunEvent) {
	f.t.Helper()
	client := runsconnect.NewRunsServiceClient(http.DefaultClient, f.url)
	for _, ev := range events {
		ev.RunId = id
		if ev.Status == "running" {
			require.NoError(f.t, f.runs.RecordDeliveryAck(f.t.Context(), runs.DeliveryAck{RunID: id, NodeID: f.job.NodeID, FrameID: f.frameID}))
		}
		req := connect.NewRequest(&runsv1.ReportRunEventRequest{Event: ev, CaseScope: f.scope})
		f.sign(req.Header(), f.job.NodeID)
		resp, err := client.ReportRunEvent(f.t.Context(), req)
		require.NoError(f.t, err)
		require.True(f.t, resp.Msg.Accepted)
	}
}

func TestCaseInventoryRoundTrip(t *testing.T) {
	f := newCase(t, inventoryJob())
	ctx := t.Context()
	id := f.start().GetRunId()
	replayed, err := f.client.Dispatch(ctx, nodereach.CaseRequest(f.job))
	require.NoError(t, err)
	require.Equal(t, id, replayed.RunID)
	require.True(t, replayed.Replayed)
	require.Empty(t, f.channel.Out(), "recovery must not push a second job")
	_, err = f.client.CaseEvidence(ctx, id, time.Second)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	f.report(id,
		&sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_STATUS, Sequence: 1, Status: "running"},
		&sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_LOG, Sequence: 2, LogChunk: `{"os":"windows","arch":"amd64","private":"keep local"}`})
	get := func(token string) *runsv1.GetRunResponse {
		client := runsconnect.NewRunsServiceClient(f.as(token).ConnectTransport(ctx, f.url), f.url)
		reply, err := client.GetRun(ctx, connect.NewRequest(&runsv1.GetRunRequest{Id: id}))
		require.NoError(t, err)
		return reply.Msg
	}
	snapshot := get("trial")
	require.Equal(t, runsv1.RunStatus_RUN_STATUS_RUNNING, snapshot.Run.Status)
	require.Empty(t, snapshot.Run.Args)
	require.Empty(t, snapshot.Events)
	require.Contains(t, get("owner").Events[1].LogChunk, "keep local")
	f.report(id, &sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_EXIT, Sequence: 3})
	state, timeout, err := f.client.Wait(ctx, id, 2*time.Second)
	require.NoError(t, err)
	require.False(t, timeout)
	require.Equal(t, runsv1.RunStatus_RUN_STATUS_PASSED, state.Status)
	evidence, err := f.client.CaseEvidence(ctx, id, time.Second)
	require.NoError(t, err)
	require.NoError(t, evidence.Check(f.job, "trial", f.scope, id))
	require.Equal(t, "windows", evidence.OS)
	require.Equal(t, "amd64", evidence.Arch)
	require.Equal(t, "passed", evidence.Status)
	require.Nil(t, evidence.Launch)
	require.Equal(t, f.job.RequestID, evidence.RequestID)
	auditRows, err := f.audit.List(ctx, audit.ListFilter{RunID: id})
	require.NoError(t, err)
	require.Len(t, auditRows, 2)
	require.Contains(t, auditRows[0].Detail, evidence.SourceDigest)
	require.Equal(t, "trial", auditRows[1].Actor)
}

func TestCaseIsolationAndRevocation(t *testing.T) {
	f := newCase(t, inventoryJob())
	ctx := t.Context()
	id := f.start().GetRunId()
	for _, token := range []string{"another", "second", "expired", "lapsed", "dispatch", "agent", "wildcard", "none"} {
		t.Run(token, func(t *testing.T) {
			c := f.as(token)
			expected := connect.CodePermissionDenied
			switch token {
			case "agent", "none", "expired", "lapsed":
				expected = connect.CodeUnauthenticated
			}
			_, err := c.Get(ctx, id, time.Second)
			require.Equal(t, expected, connect.CodeOf(err))
			_, _, err = c.Wait(ctx, id, time.Second)
			require.Equal(t, expected, connect.CodeOf(err))
			_, err = c.Abort(ctx, id, time.Second)
			require.Equal(t, expected, connect.CodeOf(err))
			_, err = c.CaseEvidence(ctx, id, time.Second)
			require.Equal(t, expected, connect.CodeOf(err))
		})
	}
	rpc := runsconnect.NewRunsServiceClient(f.client.ConnectTransport(ctx, f.url), f.url)
	_, err := rpc.ListRuns(ctx, connect.NewRequest(&runsv1.ListRunsRequest{}))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	drpc := dispatchconnect.NewDispatchServiceClient(f.client.ConnectTransport(ctx, f.url), f.url)
	_, err = drpc.HoldDeviceLease(ctx, connect.NewRequest(&dispatchv1.HoldDeviceLeaseRequest{DeviceId: "device", LeaseToken: "token"}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	for _, change := range []func(*dispatchv1.DispatchJobRequest){
		func(r *dispatchv1.DispatchJobRequest) { r.Args = append(r.Args, "") },
		func(r *dispatchv1.DispatchJobRequest) { r.Args = []string{" --json"} },
		func(r *dispatchv1.DispatchJobRequest) { r.NodeId += " " },
		func(r *dispatchv1.DispatchJobRequest) { r.RequestId += " " },
		func(r *dispatchv1.DispatchJobRequest) { r.Verb += " " },
		func(r *dispatchv1.DispatchJobRequest) { r.DeploymentTier = " " },
		func(r *dispatchv1.DispatchJobRequest) { r.RequestId = "other" },
		func(r *dispatchv1.DispatchJobRequest) { r.Verb = "host reboot" },
		func(r *dispatchv1.DispatchJobRequest) { r.NodeId = "other" },
		func(r *dispatchv1.DispatchJobRequest) { r.TimeoutSeconds++ },
		func(r *dispatchv1.DispatchJobRequest) { r.Args = []string{"--other"} },
		func(r *dispatchv1.DispatchJobRequest) {
			r.CredentialInjections = []*dispatchv1.CredentialInjection{{LogicalId: "other"}}
		},
	} {
		j := f.job
		req := &dispatchv1.DispatchJobRequest{NodeId: j.NodeID, Scenario: j.Scenario, Verb: j.Verb, TimeoutSeconds: j.TimeoutSeconds, RequestId: j.RequestID, Args: j.Args}
		change(req)
		_, err = drpc.DispatchJob(ctx, connect.NewRequest(req))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	}
	rows, err := f.runs.List(ctx, runs.ListFilter{})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.True(t, rows[0].CancelRequestedAt.IsZero())
	require.Empty(t, f.channel.Out())
	_, err = f.nodes.Revoke(ctx, f.job.NodeID)
	require.NoError(t, err)
	_, err = f.client.Get(ctx, id, time.Second)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	_, err = f.client.Abort(ctx, id, time.Second)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
}

func TestCaseWaitLimits(t *testing.T) {
	f := newCase(t, inventoryJob())
	id := f.start().GetRunId()
	state, _, err := f.as("brief").Wait(t.Context(), id, 3*time.Second)
	require.Nil(t, state)
	require.Equal(t, connect.CodeCanceled, connect.CodeOf(err))
	state, expired, err := f.client.Wait(t.Context(), id, time.Second)
	require.NoError(t, err)
	require.True(t, expired)
	require.Equal(t, runsv1.RunStatus_RUN_STATUS_PUSHED, state.Status)
}

func TestCaseCancellationNeedsExit(t *testing.T) {
	for _, online := range []bool{true, false} {
		t.Run(fmt.Sprintf("channel=%t", online), func(t *testing.T) {
			f := newCase(t, inventoryJob())
			ctx := t.Context()
			id := f.start().GetRunId()
			f.report(id, &sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_STATUS, Sequence: 1, Status: "running"})
			if !online {
				f.channel.Close()
			}
			state, err := f.client.Abort(ctx, id, time.Second)
			require.NoError(t, err)
			require.True(t, state.CancelRequested)
			require.False(t, state.CancellationConfirmed)
			if online {
				require.Equal(t, runsv1.RunStatus_RUN_STATUS_CANCEL_REQUESTED, state.Status)
				require.Equal(t, id, f.frame().GetAbort().GetRunId())
			} else {
				require.Equal(t, runsv1.RunStatus_RUN_STATUS_UNCERTAIN, state.Status)
			}
			f.report(id, &sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_EXIT, Sequence: 2, ExitCode: 130})
			state, timedOut, err := f.client.Wait(ctx, id, time.Second)
			require.NoError(t, err)
			require.False(t, timedOut)
			require.True(t, state.CancellationConfirmed)
			require.Equal(t, runsv1.RunStatus_RUN_STATUS_ABORTED, state.Status)
			require.Empty(t, state.StatusReason)
			_, err = f.client.CaseEvidence(ctx, id, time.Second)
			require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
		})
	}
}

func TestCaseDesktopEvidence(t *testing.T) {
	job := inventoryJob()
	job.Scenario = "scenario-to-desktop"
	job.Verb = jobcase.Validate
	digest := "sha256:" + strings.Repeat("a", 64)
	job.Args = []string{"--artifact", "C:/Vrooli Test/desktop.exe", "--artifact-digest", digest, "--scenario", "vrooli-onboarding", "--journey", "first-launch"}
	f := newCase(t, job)
	ctx := t.Context()
	push := f.start()
	id := push.GetRunId()
	f.report(id, &sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_STATUS, Sequence: 1, Status: "running"})
	require.Len(t, push.Outputs, 1)
	require.Equal(t, jobcase.Bundle, push.Outputs[0].Name)
	require.EqualValues(t, jobcase.MaxBundleBytes, push.Outputs[0].MaxBytes)
	trace := fmt.Sprintf(`{"scenario":"vrooli-onboarding","journey":"first-launch","profile":"normal","digest":%q,"status":"passed","exit_code":0,"duration_ms":"12"}`, digest)
	var bundle bytes.Buffer
	gz := gzip.NewWriter(&bundle)
	tw := tar.NewWriter(gz)
	for name, data := range map[string]string{
		"journey-sidecar.json":   `{"scenario":"vrooli-onboarding","journey":"first-launch","profile":"normal","status":"passed","steps":["launch"]}`,
		"launch-trace.json":      trace,
		"machine-assertion.json": fmt.Sprintf(`{"status":"passed","os":"windows","architecture":"amd64","target_owned":true,"observed_at":%q,"trace_digest":"sha256:%x"}`, time.Now().UTC().Format(time.RFC3339Nano), sha256.Sum256([]byte(trace))),
	} {
		require.NoError(t, tw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: int64(len(data))}))
		_, err := tw.Write([]byte(data))
		require.NoError(t, err)
	}
	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())
	uploads := artifactsconnect.NewArtifactsServiceClient(http.DefaultClient, f.url)
	req := connect.NewRequest(&artifactsv1.UploadRunArtifactRequest{RunId: id, Name: jobcase.Bundle, MediaType: "application/gzip", Data: bundle.Bytes()})
	f.sign(req.Header(), "wrong-node")
	_, err := uploads.UploadRunArtifact(ctx, req)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	f.sign(req.Header(), job.NodeID)
	req.Msg.Name = "screenshot.png"
	_, err = uploads.UploadRunArtifact(ctx, req)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	req.Msg.Name = jobcase.Bundle
	req.Msg.Data = make([]byte, jobcase.MaxBundleBytes+1)
	_, err = uploads.UploadRunArtifact(ctx, req)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	req.Msg.Data = bundle.Bytes()
	reply, err := uploads.UploadRunArtifact(ctx, req)
	require.NoError(t, err)
	f.report(id, &sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_ARTIFACT_REF, Sequence: 2, ArtifactRef: reply.Msg.ArtifactRef},
		&sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_EXIT, Sequence: 3})
	req.Msg.Data = []byte("late replacement")
	_, err = uploads.UploadRunArtifact(ctx, req)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	for _, name := range []string{jobcase.Bundle, "../" + jobcase.Receipt, "screenshot.png"} {
		c := artifactsconnect.NewArtifactsServiceClient(f.client.ConnectTransport(ctx, f.url), f.url)
		_, err = c.GetRunArtifact(ctx, connect.NewRequest(&artifactsv1.GetRunArtifactRequest{RunId: id, Name: name}))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	}
	receipt, err := f.client.CaseEvidence(ctx, id, time.Second)
	require.NoError(t, err)
	require.NoError(t, receipt.Check(f.job, "trial", f.scope, id))
	require.NotNil(t, receipt.Launch)
	require.Equal(t, digest, receipt.Launch.Digest)
	require.Equal(t, "first-launch", receipt.Launch.Journey)
	require.Equal(t, fmt.Sprintf("sha256:%x", sha256.Sum256(bundle.Bytes())), receipt.SourceDigest)
	body, err := json.Marshal(receipt)
	require.NoError(t, err)
	require.NotContains(t, string(body), "private path")
	require.NotContains(t, string(body), "keep local")
}

func qualificationJob() jobcase.Job {
	return jobcase.Job{NodeID: "win-trial", OS: "windows", Arch: "amd64", RequestID: "trial-evidence-1", Scenario: "scenario-to-desktop", Verb: jobcase.QualifyWindows,
		Args: []string{"--pack", "C:/Vrooli Evidence/hello-desktop.zip", "--pack-digest", "sha256:" + strings.Repeat("c", 64), "--scenario", "hello-desktop", "--run-id", "install-run-1"}, TimeoutSeconds: 180}
}

func qualificationArchive(t *testing.T, job jobcase.Job, status string, exitCode int32) []byte {
	t.Helper()
	digest := "sha256:" + strings.Repeat("c", 64)
	result := jobcase.QualificationResult{SchemaVersion: jobcase.QualificationSchema, Scenario: "hello-desktop", RunID: "install-run-1",
		PackSHA256: digest, ManifestSHA256: "sha256:" + strings.Repeat("b", 64), Status: status, ExitCode: exitCode,
		OS: "windows", Arch: "amd64", SyntheticProfile: "evidence-guest", Target: "windows-x64",
		Authority: "private_capture_only", ProofAuthority: false,
		Recordings: []jobcase.QualificationRecording{{RecordingID: "install-1", Kind: "install", Checksum: "sha256:" + strings.Repeat("d", 64),
			Bytes: 1024, DurationMs: 4200, Width: 1280, Height: 720}}}
	rawResult, err := json.Marshal(result)
	require.NoError(t, err)
	assertion := jobcase.MachineAssertion{SchemaVersion: jobcase.QualificationSchema, Status: status, OS: "windows", Architecture: "amd64",
		TargetOwned: true, ObservedAt: time.Now().UTC(), ResultDigest: fmt.Sprintf("sha256:%x", sha256.Sum256(rawResult))}
	rawAssertion, err := json.Marshal(assertion)
	require.NoError(t, err)
	var bundle bytes.Buffer
	gz := gzip.NewWriter(&bundle)
	tw := tar.NewWriter(gz)
	for name, data := range map[string][]byte{"qualification-result.json": rawResult, "machine-assertion.json": rawAssertion} {
		require.NoError(t, tw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: int64(len(data))}))
		_, err := tw.Write(data)
		require.NoError(t, err)
	}
	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())
	_ = job
	return bundle.Bytes()
}

func TestCaseQualificationEvidence(t *testing.T) {
	job := qualificationJob()
	f := newCase(t, job)
	ctx := t.Context()
	push := f.start()
	id := push.GetRunId()
	f.report(id, &sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_STATUS, Sequence: 1, Status: "running"})
	require.Len(t, push.Outputs, 1)
	require.Equal(t, jobcase.QualificationBundle, push.Outputs[0].Name)
	require.Equal(t, "--qualification-output", push.Outputs[0].OutputFlag)
	require.EqualValues(t, jobcase.MaxQualificationBytes, push.Outputs[0].MaxBytes)
	bundle := qualificationArchive(t, job, "passed", 0)
	uploads := artifactsconnect.NewArtifactsServiceClient(http.DefaultClient, f.url)
	req := connect.NewRequest(&artifactsv1.UploadRunArtifactRequest{RunId: id, Name: jobcase.QualificationBundle, MediaType: "application/gzip", Data: bundle})
	f.sign(req.Header(), "wrong-node")
	_, err := uploads.UploadRunArtifact(ctx, req)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	f.sign(req.Header(), job.NodeID)
	req.Msg.Name = jobcase.Bundle
	_, err = uploads.UploadRunArtifact(ctx, req)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	req.Msg.Name = jobcase.QualificationBundle
	req.Msg.Data = make([]byte, jobcase.MaxQualificationBytes+1)
	_, err = uploads.UploadRunArtifact(ctx, req)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	req.Msg.Data = bundle
	reply, err := uploads.UploadRunArtifact(ctx, req)
	require.NoError(t, err)
	f.report(id, &sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_ARTIFACT_REF, Sequence: 2, ArtifactRef: reply.Msg.ArtifactRef},
		&sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_EXIT, Sequence: 3})
	req.Msg.Data = []byte("late replacement")
	_, err = uploads.UploadRunArtifact(ctx, req)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	receipt, err := f.client.CaseEvidence(ctx, id, time.Second)
	require.NoError(t, err)
	require.NoError(t, receipt.Check(f.job, "trial", f.scope, id))
	require.Nil(t, receipt.Launch)
	require.NotNil(t, receipt.Qualification)
	require.Equal(t, "hello-desktop", receipt.Qualification.Scenario)
	require.Equal(t, "install-run-1", receipt.Qualification.RunID)
	require.Equal(t, jobcase.QualificationSchema, receipt.Qualification.SchemaVersion)
	require.Equal(t, fmt.Sprintf("sha256:%x", sha256.Sum256(bundle)), receipt.SourceDigest)
	for _, token := range []string{"another", "expired", "lapsed", "dispatch", "agent", "wildcard", "owner"} {
		if token == "owner" {
			continue
		}
		_, err := f.as(token).CaseEvidence(ctx, id, time.Second)
		require.Error(t, err, token)
	}
	body, err := json.Marshal(receipt)
	require.NoError(t, err)
	require.NotContains(t, string(body), "Vrooli Evidence")
	require.NotContains(t, string(body), "keep local")
	_, err = f.nodes.Revoke(ctx, job.NodeID)
	require.NoError(t, err)
	_, err = f.client.CaseEvidence(ctx, id, time.Second)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
}

func TestCaseQualificationNeedsOperateWorkerNotManagedInventory(t *testing.T) {
	for _, change := range []string{"look-only", "managed"} {
		t.Run(change, func(t *testing.T) {
			f := newCase(t, qualificationJob())
			ctx := t.Context()
			health := presence.HealthSnapshot{OwnLimit: "look", ReadingsOnly: true, Details: map[string]string{}}
			if change == "managed" {
				health.OwnLimit = "operate"
				health.Details[jobcase.ManagedProfile] = jobcase.InventoryProfile
			}
			health.Details[jobcase.Capability] = jobcase.CapabilityVersion
			f.hub.Heartbeat(f.job.NodeID, health)
			_, err := f.client.Dispatch(ctx, nodereach.CaseRequest(f.job))
			require.Error(t, err)
			require.Empty(t, f.channel.Out())
		})
	}
}

func TestCaseReportBoundToReviewedAssignment(t *testing.T) {
	f := newCase(t, inventoryJob())
	ctx := t.Context()
	_, err := f.as("brief").Dispatch(ctx, nodereach.CaseRequest(f.job))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	require.Empty(t, f.channel.Out())
	id := f.start().GetRunId()
	client := runsconnect.NewRunsServiceClient(http.DefaultClient, f.url)
	start := &sharedv1.RunEvent{RunId: id, Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_STATUS, Sequence: 1, Status: "running"}
	for _, scope := range []string{"", f.scope + "0"} {
		req := connect.NewRequest(&runsv1.ReportRunEventRequest{Event: start, CaseScope: scope})
		f.sign(req.Header(), f.job.NodeID)
		_, err := client.ReportRunEvent(ctx, req)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	}
	f.report(id, start)
	req := connect.NewRequest(&runsv1.ReportRunEventRequest{Event: start, CaseScope: f.scope})
	f.sign(req.Header(), f.job.NodeID)
	reply, err := client.ReportRunEvent(ctx, req)
	require.NoError(t, err)
	require.False(t, reply.Msg.Accepted)
	f.report(id, &sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_EXIT, Sequence: 2, ExitCode: 126})
	req.Msg.Event = &sharedv1.RunEvent{RunId: id, Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_LOG, Sequence: 3, LogChunk: "must not enter closed evidence"}
	reply, err = client.ReportRunEvent(ctx, req)
	require.NoError(t, err)
	require.False(t, reply.Msg.Accepted)
	_, events, err := f.runs.Get(ctx, id)
	require.NoError(t, err)
	require.Len(t, events, 2)
}

func TestCaseUnmatchedWorkerCannotConsumeSlot(t *testing.T) {
	f := newCase(t, inventoryJob())
	ctx := t.Context()
	f.hub.Heartbeat(f.job.NodeID, presence.HealthSnapshot{})
	_, err := f.client.Dispatch(ctx, nodereach.CaseRequest(f.job))
	require.Error(t, err)
	require.Empty(t, f.channel.Out(), "no job or abort should be sent to an incompatible worker")
	active, err := queueH.NewDurableStore(f.runs).Load(ctx)
	require.NoError(t, err)
	require.Empty(t, active, "no remote effect to wait for")
	require.Empty(t, f.scheduler.Snapshot(f.job.NodeID))
	f.hub.Heartbeat(f.job.NodeID, presence.HealthSnapshot{Details: map[string]string{jobcase.Capability: jobcase.CapabilityVersion}})
	next := f.job
	next.RequestID = "second"
	_, err = f.as("second").Dispatch(ctx, nodereach.CaseRequest(next))
	require.NoError(t, err)
	require.NotNil(t, f.frame().GetReviewedJob())
}

func TestReviewedExitReplayConfirmsTheRecordedEventOnly(t *testing.T) {
	f := newCase(t, inventoryJob())
	id := f.start().GetRunId()
	exit := &sharedv1.RunEvent{RunId: id, Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_EXIT, Sequence: 2, ExitCode: 126, EmittedAt: timestamppb.Now()}
	f.report(id, &sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_STATUS, Sequence: 1, Status: "running"}, exit)
	client := runsconnect.NewRunsServiceClient(http.DefaultClient, f.url)
	resend := func(event *sharedv1.RunEvent) bool {
		req := connect.NewRequest(&runsv1.ReportRunEventRequest{Event: event, CaseScope: f.scope})
		f.sign(req.Header(), f.job.NodeID)
		resp, err := client.ReportRunEvent(t.Context(), req)
		require.NoError(t, err)
		return resp.Msg.Accepted
	}
	require.True(t, resend(exit), "lost acknowledgement must be recoverable")
	for name, alter := range map[string]func(*sharedv1.RunEvent){
		"sequence": func(e *sharedv1.RunEvent) { e.Sequence++ },
		"verdict":  func(e *sharedv1.RunEvent) { e.ExitCode = 0 },
		"time":     func(e *sharedv1.RunEvent) { e.EmittedAt = timestamppb.New(e.EmittedAt.AsTime().Add(time.Second)) },
		"extra":    func(e *sharedv1.RunEvent) { e.LogChunk = "not the same" },
	} {
		other := proto.Clone(exit).(*sharedv1.RunEvent)
		alter(other)
		require.False(t, resend(other), name)
	}
	run, events, err := f.runs.Get(t.Context(), id)
	require.NoError(t, err)
	require.Equal(t, runs.StatusFailed, run.Status)
	require.Len(t, events, 2)
}

func TestOwnerQueueRechecksTheCurrentEnrollmentAtWake(t *testing.T) {
	for _, change := range []string{"unchanged", "inventory", "unknown profile", "inconsistent profile", "scopes", "replacement", "generation", "version", "tier", "revoked"} {
		t.Run(change, func(t *testing.T) {
			f := newCase(t, inventoryJob())
			ctx := t.Context()
			f.channel.Close()
			response, err := f.as("owner").Dispatch(ctx, nodereach.CaseRequest(f.job))
			require.NoError(t, err)
			run, err := f.runs.Lookup(ctx, response.RunID)
			require.NoError(t, err)
			require.Equal(t, runs.StatusQueued, run.Status)
			node, err := f.nodes.Get(ctx, f.job.NodeID)
			require.NoError(t, err)
			switch change {
			case "scopes":
				node.Scopes = []string{"vrooli:read"}
			case "replacement":
				f.keys.key = make(ed25519.PublicKey, ed25519.PublicKeySize)
			case "generation":
				node.EnrollmentGeneration++
			case "version":
				node.Revision = "changed"
			case "tier":
				node.DeploymentTier = "different"
			case "revoked":
				node.RevokedAt = time.Now()
			}
			f.nodes.Seed(node)
			f.channel = f.hub.Connect(node.ID)
			defer f.channel.Close()
			require.Empty(t, f.channel.Out(), "the previous session cannot wake work")
			health := presence.HealthSnapshot{}
			switch change {
			case "inventory", "unknown profile", "inconsistent profile":
				health.OwnLimit, health.ReadingsOnly = nodestate.LevelLook, true
				health.Details = map[string]string{jobcase.ManagedProfile: jobcase.InventoryProfile}
				if change == "unknown profile" {
					health.Details[jobcase.ManagedProfile] = "other"
				}
				if change == "inconsistent profile" {
					health.OwnLimit = nodestate.LevelFull
				}
			}
			f.hub.Heartbeat(node.ID, health)
			if change == "unchanged" || change == "inventory" {
				require.Equal(t, run.ID, f.frame().GetJob().GetRunId())
			} else {
				require.Empty(t, f.channel.Out(), "an old decision cannot authorize a new delivery")
				stopped, err := f.runs.Lookup(ctx, run.ID)
				require.NoError(t, err)
				require.True(t, stopped.Status.Terminal())
				require.Empty(t, f.scheduler.Snapshot(node.ID))
			}
		})
	}
}

func TestManagedInventoryPreviewAndSubmissionAgree(t *testing.T) {
	f := newCase(t, inventoryJob())
	ctx := t.Context()
	client := dispatchconnect.NewDispatchServiceClient(f.as("owner").ConnectTransport(ctx, f.url), f.url)
	for _, change := range []string{"valid", "args", "unknown", "limit", "inconsistent", "timeout", "missing timeout"} {
		t.Run(change, func(t *testing.T) {
			health := presence.HealthSnapshot{
				OwnLimit: nodestate.LevelLook, ReadingsOnly: true,
				Details: map[string]string{jobcase.ManagedProfile: jobcase.InventoryProfile},
			}
			job := f.job
			switch change {
			case "args":
				job.Args = []string{"--version"}
			case "unknown":
				health.Details[jobcase.ManagedProfile] = "future"
			case "limit":
				health.OwnLimit = nodestate.LevelOperate
			case "inconsistent":
				health.ReadingsOnly = false
			case "timeout":
				job.TimeoutSeconds = 901
			case "missing timeout":
				job.TimeoutSeconds = 0
			}
			f.hub.Heartbeat(job.NodeID, health)
			for _, preview := range []bool{true, false} {
				req := connect.NewRequest(&dispatchv1.DispatchJobRequest{NodeId: job.NodeID, Scenario: job.Scenario, Verb: job.Verb, Args: job.Args, TimeoutSeconds: job.TimeoutSeconds})
				if preview {
					req.Header().Set("X-Dry-Run", "true")
				}
				res, err := client.DispatchJob(ctx, req)
				if change == "valid" {
					require.NoError(t, err)
					require.True(t, res.Msg.DryRun)
					require.Empty(t, res.Msg.RunId)
					break
				}
				require.ErrorContains(t, err, "managed inventory")
			}
		})
	}
	rows, err := f.runs.List(ctx, runs.ListFilter{})
	require.NoError(t, err)
	require.Empty(t, rows, "preview or a refused submission must not allocate a run")
	require.Empty(t, f.channel.Out())
}
