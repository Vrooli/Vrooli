package channel

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vrooli-bridge/agent/internal/nodecred"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/nodereach/jobcase"
	"github.com/vrooli/platform-go/nodestate"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
	runsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/runs"
	"github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/runs/runs_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func reviewedFixture(t *testing.T, desktop bool) (*Client, *channelv1.ReviewedJob, time.Time) {
	t.Helper()
	c, _ := signedClient(t)
	c.cfg.NodeID, c.cfg.StateDir, c.machineArch, c.now = "win", t.TempDir(), "amd64", time.Now
	key, err := nodecred.LoadOrCreate(filepath.Join(c.cfg.StateDir, "fixture"))
	require.NoError(t, err)
	c.cred = key
	pub, err := base64.StdEncoding.DecodeString(key.PublicKeyBase64())
	require.NoError(t, err)
	j := jobcase.Job{EnrollmentKeyDigest: jobcase.KeyDigest(pub), EnrollmentGeneration: 3, NodeID: c.cfg.NodeID, OS: "windows", Arch: c.machineArch,
		RequestID: "attempt", Scenario: "vrooli", Verb: jobcase.Inventory, Args: []string{"--json"}, TimeoutSeconds: 30}
	var outputs []*channelv1.ArtifactOutput
	if desktop {
		j.Scenario, j.Verb = "scenario-to-desktop", jobcase.Validate
		j.Args = []string{"--artifact", "C:/Test/fixture.exe", "--artifact-digest", "sha256:" + strings.Repeat("a", 64), "--scenario", "fixture", "--journey", "launch"}
		outputs = []*channelv1.ArtifactOutput{{Name: jobcase.Bundle, MediaType: "application/gzip", OutputFlag: "--evidence-output", MaxBytes: jobcase.MaxBundleBytes}}
	}
	until := c.now().UTC().Truncate(time.Second).Add(time.Minute)
	scope, err := j.Scope("worker", until)
	require.NoError(t, err)
	return c, &channelv1.ReviewedJob{Scope: scope, Subject: "worker", RequestId: j.RequestID, EnrollmentGeneration: j.EnrollmentGeneration,
		Job: &channelv1.JobPush{RunId: "run-1", Scenario: j.Scenario, Verb: j.Verb, Args: j.Args, TimeoutSeconds: j.TimeoutSeconds, Outputs: outputs}}, until
}

func TestReviewedJobChecksLocalIdentityAndEveryInput(t *testing.T) {
	c, review, end := reviewedFixture(t, false)
	got, err := c.checkReview(review, "windows")
	require.NoError(t, err)
	require.Equal(t, end, got)
	_, err = c.checkReview(review, "linux")
	require.Error(t, err)
	other, _, _ := reviewedFixture(t, false)
	_, err = other.checkReview(review, "windows")
	require.Error(t, err, "the same node ID with another key cannot run an old assignment")
	for name, mutate := range map[string]func(*channelv1.ReviewedJob){
		"subject":    func(r *channelv1.ReviewedJob) { r.Subject = "other" },
		"request":    func(r *channelv1.ReviewedJob) { r.RequestId = "other" },
		"generation": func(r *channelv1.ReviewedJob) { r.EnrollmentGeneration++ },
		"output":     func(r *channelv1.ReviewedJob) { r.Job.Outputs = []*channelv1.ArtifactOutput{{Name: "screen.png"}} },
		"credential": func(r *channelv1.ReviewedJob) {
			r.Job.CredentialInjections = []*channelv1.CredentialInjection{{EnvName: "TOKEN"}}
		},
		"arguments": func(r *channelv1.ReviewedJob) { r.Job.Args = []string{"--other"} },
		"run id":    func(r *channelv1.ReviewedJob) { r.Job.RunId = "../other" },
		"budget":    func(r *channelv1.ReviewedJob) { r.Job.TimeoutSeconds++ },
	} {
		t.Run(name, func(t *testing.T) {
			input := proto.Clone(review).(*channelv1.ReviewedJob)
			mutate(input)
			_, err := c.checkReview(input, "windows")
			require.Error(t, err)
		})
	}
	require.True(t, reviewedLevel(jobcase.Inventory, nodestate.LevelLook))
	require.False(t, reviewedLevel(jobcase.Inventory, nodestate.LevelFull))
	require.False(t, reviewedLevel(jobcase.Validate, nodestate.LevelLook))
	require.False(t, reviewedLevel(jobcase.QualifyWindows, nodestate.LevelLook))
	require.True(t, reviewedLevel(jobcase.QualifyWindows, nodestate.LevelOperate))
	c, review, _ = reviewedFixture(t, true)
	_, err = c.checkReview(review, "windows")
	require.NoError(t, err)
	review.Job.Outputs[0].MaxBytes++
	_, err = c.checkReview(review, "windows")
	require.Error(t, err)
	review.Job.Outputs[0].MaxBytes--
	review.Job.Outputs[0].OutputFlag = "--other"
	_, err = c.checkReview(review, "windows")
	require.Error(t, err)
}

type reviewedReceiver struct {
	runs_v1connect.RunsServiceClient
	received []*runsv1.ReportRunEventRequest
	fail     bool
	accepted bool
}

func (r *reviewedReceiver) ReportRunEvent(_ context.Context, req *connect.Request[runsv1.ReportRunEventRequest]) (*connect.Response[runsv1.ReportRunEventResponse], error) {
	if r.fail {
		return nil, errors.New("disconnected")
	}
	r.received = append(r.received, req.Msg)
	return connect.NewResponse(&runsv1.ReportRunEventResponse{Accepted: r.accepted}), nil
}

func TestReviewedExitSurvivesRestartWithoutReplayingACommand(t *testing.T) {
	c, review, end := reviewedFixture(t, false)
	receiver := &reviewedReceiver{fail: true}
	c.runsRPC = receiver
	reporter, err := c.reserveReview(review, end)
	require.NoError(t, err)
	exit := &sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_EXIT, Sequence: 4, RunId: review.Job.RunId, ExitCode: 130,
		EmittedAt: timestamppb.Now(), Status: "private reason", LogChunk: "private log"}
	require.Error(t, reporter.Report(t.Context(), exit))
	record, err := os.ReadFile(reporter.path)
	require.NoError(t, err)
	require.NotContains(t, string(record), "private")
	require.NotContains(t, string(record), "--json")
	restarted := &Client{cfg: c.cfg, cred: c.cred, cpVerifier: c.cpVerifier, logger: c.logger, now: time.Now, runsRPC: receiver}
	_, err = restarted.reserveReview(review, end)
	require.ErrorIs(t, err, os.ErrExist)
	receiver.fail = false
	receiver.accepted = true
	require.NoError(t, restarted.flushReceipts(t.Context()))
	require.NoFileExists(t, reporter.path)
	require.NoError(t, restarted.flushReceipts(t.Context()))
	require.Len(t, receiver.received, 1)
	require.Equal(t, review.Scope, receiver.received[0].CaseScope)
	require.EqualValues(t, 130, receiver.received[0].Event.ExitCode)
	require.EqualValues(t, 4, receiver.received[0].Event.Sequence)
	_, err = restarted.reserveReview(review, end)
	require.ErrorIs(t, err, os.ErrExist, "delivery confirmation cannot reset an unexpired approval")
	restarted.now = func() time.Time { return end }
	require.NoError(t, restarted.flushReceipts(t.Context()))
	require.NoDirExists(t, filepath.Dir(reporter.path))
}

func TestReviewedReporterRequiresAcceptedStartAndStopsOversizeOutput(t *testing.T) {
	c, review, end := reviewedFixture(t, false)
	receiver := &reviewedReceiver{}
	c.runsRPC = receiver
	reporter, err := c.reserveReview(review, end)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	reporter.cancel = cancel
	require.Error(t, reporter.Report(ctx, &sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_STATUS, Status: "running"}))
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	receiver.accepted = true
	ctx, cancel = context.WithCancel(t.Context())
	defer cancel()
	reporter.cancel = cancel
	event := &sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_LOG, LogChunk: strings.Repeat("a", jobcase.MaxInventoryBytes)}
	require.NoError(t, reporter.Report(ctx, event))
	require.Error(t, reporter.Report(ctx, event))
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	require.Len(t, receiver.received, 2, "extra bytes must never reach the server")
}

func TestReviewedExitOnlyDropsAnAffirmativelyRecordedFact(t *testing.T) {
	c, review, end := reviewedFixture(t, false)
	receiver := &reviewedReceiver{}
	c.runsRPC = receiver
	reporter, err := c.reserveReview(review, end)
	require.NoError(t, err)
	ev := &sharedv1.RunEvent{RunId: review.Job.RunId, Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_EXIT,
		EmittedAt: timestamppb.Now(), Sequence: 1, ExitCode: 126, Status: "local detail"}
	err = reporter.Report(t.Context(), ev)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.FileExists(t, reporter.path, "an unknown or declined exit still needs a local record")
	require.False(t, c.receiptsPending.Load(), "wait for another session after a refusal")
	require.NoError(t, c.flushReceipts(t.Context()))
	require.FileExists(t, reporter.path)
	receiver.accepted = true
	require.NoError(t, c.flushReceipts(t.Context()))
	require.NoFileExists(t, reporter.path)
	require.Len(t, receiver.received, 3)
	for _, report := range receiver.received {
		require.Empty(t, report.Event.Status)
		require.True(t, proto.Equal(receiver.received[0], report), "the first send and retry attest the same exit")
	}
}

func TestUnknownAbortAfterRestartCannotConfirmTermination(t *testing.T) {
	c, key := signedClient(t)
	c.now = time.Now
	receiver := &reviewedReceiver{accepted: true}
	c.runsRPC = receiver
	c.handleServerFrame(signFrame(t, key, abortFrame("unknown")))
	require.Empty(t, receiver.received)
}

func TestReviewedExitReplayOnlyReadsBoundedRegularReceipts(t *testing.T) {
	for _, fault := range []string{"symlink", "unknown fields", "oversized", "missing timestamp", "missing sequence"} {
		t.Run(fault, func(t *testing.T) {
			c, review, end := reviewedFixture(t, false)
			receiver := &reviewedReceiver{accepted: true}
			c.runsRPC = receiver
			reporter, err := c.reserveReview(review, end)
			require.NoError(t, err)
			ev := &sharedv1.RunEvent{RunId: review.Job.RunId, Sequence: 2, Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_EXIT, EmittedAt: timestamppb.Now()}
			if fault == "missing sequence" {
				ev.Sequence = 0
			}
			if fault == "missing timestamp" {
				ev.EmittedAt = nil
			}
			if fault == "unknown fields" {
				ev.ProtoReflect().SetUnknown([]byte{0x52, 1, 'x'})
			}
			if fault == "oversized" {
				ev.ProtoReflect().SetUnknown(append([]byte{0x52, 0x80, 0x40}, make([]byte, 8192)...))
			}
			record, err := proto.Marshal(&runsv1.ReportRunEventRequest{CaseScope: review.Scope, Event: ev})
			require.NoError(t, err)
			path := reporter.path
			if fault == "symlink" {
				path = filepath.Join(t.TempDir(), "outside")
				if err := os.Symlink(path, reporter.path); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			}
			require.NoError(t, os.WriteFile(path, record, 0600))
			require.NoError(t, c.flushReceipts(t.Context()))
			require.Empty(t, receiver.received)
			require.FileExists(t, path)
		})
	}
}

type refusingReceiver struct {
	runs_v1connect.RunsServiceClient
	code connect.Code
}

func (r *refusingReceiver) ReportRunEvent(context.Context, *connect.Request[runsv1.ReportRunEventRequest]) (*connect.Response[runsv1.ReportRunEventResponse], error) {
	return nil, connect.NewError(r.code, errors.New("trial"))
}

func TestReviewedExitDoesNotRetryARejectionOnEveryHeartbeat(t *testing.T) {
	for _, code := range []connect.Code{connect.CodePermissionDenied, connect.CodeInvalidArgument, connect.CodeUnavailable} {
		t.Run(code.String(), func(t *testing.T) {
			c, review, end := reviewedFixture(t, false)
			c.runsRPC = &refusingReceiver{code: code}
			reporter, err := c.reserveReview(review, end)
			require.NoError(t, err)
			exit := &sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_EXIT, Sequence: 2, RunId: review.Job.RunId, EmittedAt: timestamppb.Now()}
			require.Error(t, reporter.Report(t.Context(), exit))
			require.Equal(t, code == connect.CodeUnavailable, c.receiptsPending.Load())
			require.FileExists(t, reporter.path)
			err = c.flushReceipts(t.Context())
			if code == connect.CodeUnavailable {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func lifecycleReviewedFixture(t *testing.T, marker bool) (*Client, *channelv1.ReviewedJob, time.Time) {
	t.Helper()
	c, _ := signedClient(t)
	c.cfg.NodeID, c.cfg.StateDir, c.machineArch, c.now = "lab", t.TempDir(), "amd64", time.Now
	key, err := nodecred.LoadOrCreate(filepath.Join(c.cfg.StateDir, "fixture"))
	require.NoError(t, err)
	c.cred = key
	if marker {
		require.NoError(t, os.WriteFile(filepath.Join(c.cfg.StateDir, jobcase.DisposableLabMarker),
			[]byte(`{"schema_version":"vrooli-bridge-disposable-lab/v1","approved":true}`), 0o600))
	}
	pub, err := base64.StdEncoding.DecodeString(key.PublicKeyBase64())
	require.NoError(t, err)
	j := jobcase.Job{EnrollmentKeyDigest: jobcase.KeyDigest(pub), EnrollmentGeneration: 3, NodeID: c.cfg.NodeID, OS: "windows", Arch: c.machineArch,
		RequestID: "lifecycle", Scenario: "scenario-to-desktop", Verb: jobcase.LifecycleQualify,
		Args: []string{"--installer", "C:/Lab/setup.exe", "--installer-digest", "sha256:" + strings.Repeat("a", 64),
			"--scenario", "hello-desktop", "--run-id", "lab-run-1", "--synthetic-profile", "disposable-synthetic",
			"--guest-case", "C:/Lab/attended/case.json", "--guest-case-digest", "sha256:" + strings.Repeat("b", 64),
			"--guest-evidence", "C:/Lab/attended/evidence", "--guest-subject", "guest-worker-1"}, TimeoutSeconds: 300}
	outputs := []*channelv1.ArtifactOutput{{Name: jobcase.LifecycleBundle, MediaType: "application/gzip", OutputFlag: "--lifecycle-output", MaxBytes: jobcase.MaxLifecycleBytes}}
	until := c.now().UTC().Truncate(time.Second).Add(10 * time.Minute)
	scope, err := j.Scope("worker", until)
	require.NoError(t, err)
	return c, &channelv1.ReviewedJob{Scope: scope, Subject: "worker", RequestId: j.RequestID, EnrollmentGeneration: j.EnrollmentGeneration,
		Job: &channelv1.JobPush{RunId: "run-1", Scenario: j.Scenario, Verb: j.Verb, Args: j.Args, TimeoutSeconds: j.TimeoutSeconds, Outputs: outputs}}, until
}

func TestLifecycleReviewRequiresLocalDisposableMarkerAndOperateCatalog(t *testing.T) {
	c, review, end := lifecycleReviewedFixture(t, true)
	got, err := c.checkReview(review, "windows")
	require.NoError(t, err)
	require.Equal(t, end, got)
	without, _, _ := lifecycleReviewedFixture(t, false)
	_, err = without.checkReview(review, "windows")
	require.ErrorIs(t, err, jobcase.ErrInvalid)
	managed, managedReview, _ := lifecycleReviewedFixture(t, true)
	managed.cfg.ManagedConnection = true
	_, err = managed.checkReview(managedReview, "windows")
	require.ErrorIs(t, err, jobcase.ErrInvalid)
	_, err = c.checkReview(review, "linux")
	require.Error(t, err)
	require.True(t, reviewedLevel(jobcase.LifecycleQualify, nodestate.LevelOperate))
	require.False(t, reviewedLevel(jobcase.LifecycleQualify, nodestate.LevelLook))
	require.True(t, disposableLab(c.cfg.StateDir, false, "windows", "amd64"))
	require.False(t, disposableLab(c.cfg.StateDir, true, "windows", "amd64"))
	require.False(t, disposableLab(c.cfg.StateDir, false, "windows", "arm64"))
	require.False(t, disposableLab(c.cfg.StateDir, false, "linux", "amd64"))
	// Removal withdraws approval before the next assignment or execution.
	require.NoError(t, os.Remove(filepath.Join(c.cfg.StateDir, jobcase.DisposableLabMarker)))
	_, err = c.checkReview(review, "windows")
	require.ErrorIs(t, err, jobcase.ErrInvalid)
	for name, mutate := range map[string]func(*channelv1.ReviewedJob){
		"bundle": func(r *channelv1.ReviewedJob) {
			r.Job.Outputs[0].Name = jobcase.QualificationBundle
		},
		"flag": func(r *channelv1.ReviewedJob) {
			r.Job.Outputs[0].OutputFlag = "--qualification-output"
		},
		"capture": func(r *channelv1.ReviewedJob) {
			r.Job.Outputs = append(r.Job.Outputs, &channelv1.ArtifactOutput{Name: "capture.mp4"})
		},
		"profile": func(r *channelv1.ReviewedJob) {
			r.Job.Args[9] = "Other"
		},
		"missing subject": func(r *channelv1.ReviewedJob) {
			r.Job.Args = r.Job.Args[:16]
		},
	} {
		t.Run(name, func(t *testing.T) {
			require.NoError(t, os.WriteFile(filepath.Join(c.cfg.StateDir, jobcase.DisposableLabMarker),
				[]byte(`{"schema_version":"vrooli-bridge-disposable-lab/v1","approved":true}`), 0o600))
			input := proto.Clone(review).(*channelv1.ReviewedJob)
			mutate(input)
			_, err := c.checkReview(input, "windows")
			require.Error(t, err)
		})
	}
}
