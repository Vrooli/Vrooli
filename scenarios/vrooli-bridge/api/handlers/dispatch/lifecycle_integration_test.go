package dispatch_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/api-core/nodereach/jobcase"
	"github.com/vrooli/platform-go/nodestate"
	artifactsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts"
	artifactsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts/artifacts_v1connect"
	dispatchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/dispatch"
	dispatchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/dispatch/dispatch_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"

	"vrooli-bridge/internal/presence"
	"vrooli-bridge/internal/runs"
)

func lifecycleJob() jobcase.Job {
	return jobcase.Job{NodeID: "win-trial", OS: "windows", Arch: "amd64", RequestID: "lifecycle-1",
		Scenario: "scenario-to-desktop", Verb: jobcase.LifecycleQualify, TimeoutSeconds: 300,
		Args: []string{
			"--installer", "C:/Vrooli Lab/hello-desktop-setup.exe", "--installer-digest", "sha256:" + strings.Repeat("c", 64),
			"--scenario", "hello-desktop", "--run-id", "lab-run-1", "--synthetic-profile", "disposable-synthetic",
			"--guest-case", "C:/Vrooli Lab/attended/case.json", "--guest-case-digest", "sha256:" + strings.Repeat("b", 64),
			"--guest-evidence", "C:/Vrooli Lab/attended/evidence", "--guest-subject", "guest-worker-1",
		}}
}

func lifecycleHealth() presence.HealthSnapshot {
	return presence.HealthSnapshot{OwnLimit: nodestate.LevelOperate, Details: map[string]string{
		jobcase.Capability: jobcase.CapabilityVersion, jobcase.LabProfile: jobcase.DisposableLab,
	}}
}

func lifecycleResult(job jobcase.Job, status string, exitCode int32) jobcase.LifecycleResult {
	target, _ := job.LifecycleCase()
	phases := []jobcase.LifecyclePhase{
		{Phase: "install", Status: "passed", DurationMs: 10},
		{Phase: "launch", Status: "passed", DurationMs: 11},
		{Phase: "update", Status: "passed", DurationMs: 12},
		{Phase: "restore", Status: "passed", DurationMs: 13},
		{Phase: "removal", Status: "passed", DurationMs: 14},
	}
	return jobcase.LifecycleResult{SchemaVersion: jobcase.LifecycleSchema, Scenario: target.Scenario, RunID: target.RunID,
		InstallerSHA256: target.InstallerDigest, Status: status, ExitCode: exitCode, OS: "windows", Arch: "amd64",
		SyntheticProfile: target.SyntheticProfile, Target: "windows-x64", Authority: jobcase.LifecycleAuthority, Phases: phases}
}

type archiveMember struct{ name, data string }

func lifecycleArchiveFrom(t *testing.T, result jobcase.LifecycleResult, status string, mutate func([]archiveMember) []archiveMember) []byte {
	t.Helper()
	rawResult, err := json.Marshal(result)
	require.NoError(t, err)
	assertion := jobcase.LifecycleMachineAssertion{SchemaVersion: jobcase.LifecycleSchema, Status: status, OS: "windows", Architecture: "amd64",
		TargetOwned: true, DisposableWorker: true, ObservedAt: time.Now().UTC().Truncate(time.Second),
		ResultDigest: fmt.Sprintf("sha256:%x", sha256.Sum256(rawResult))}
	rawAssertion, err := json.Marshal(assertion)
	require.NoError(t, err)
	members := []archiveMember{
		{"machine-assertion.json", string(rawAssertion)},
		{"lifecycle-qualification-result.json", string(rawResult)},
	}
	if mutate != nil {
		members = mutate(members)
	}
	var bundle bytes.Buffer
	gz := gzip.NewWriter(&bundle)
	tw := tar.NewWriter(gz)
	for _, member := range members {
		require.NoError(t, tw.WriteHeader(&tar.Header{Name: member.name, Mode: 0600, Size: int64(len(member.data))}))
		_, err := tw.Write([]byte(member.data))
		require.NoError(t, err)
	}
	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())
	return bundle.Bytes()
}

func lifecycleArchive(t *testing.T, job jobcase.Job, status string, exitCode int32) []byte {
	return lifecycleArchiveFrom(t, lifecycleResult(job, status, exitCode), status, nil)
}

func TestLifecycleQualificationControllerWorkerEndToEnd(t *testing.T) {
	job := lifecycleJob()
	f := newCase(t, job)
	f.hub.Heartbeat(job.NodeID, lifecycleHealth())
	ctx := t.Context()
	push := f.start()
	id := push.GetRunId()
	require.Equal(t, jobcase.LifecycleQualify, push.GetVerb())
	require.Equal(t, jobcase.LifecycleQualify, f.job.Verb)
	require.Len(t, push.Outputs, 1)
	require.Equal(t, jobcase.LifecycleBundle, push.Outputs[0].Name)
	require.Equal(t, "--lifecycle-output", push.Outputs[0].OutputFlag)
	require.EqualValues(t, jobcase.MaxLifecycleBytes, push.Outputs[0].MaxBytes)
	require.Equal(t, "running", func() string {
		f.report(id, &sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_STATUS, Sequence: 1, Status: "running"})
		return "running"
	}())
	bundle := lifecycleArchive(t, job, "passed", 0)
	uploads := artifactsconnect.NewArtifactsServiceClient(http.DefaultClient, f.url)
	req := connect.NewRequest(&artifactsv1.UploadRunArtifactRequest{RunId: id, Name: jobcase.LifecycleBundle, MediaType: "application/gzip", Data: bundle})
	f.sign(req.Header(), "wrong-node")
	_, err := uploads.UploadRunArtifact(ctx, req)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	f.sign(req.Header(), job.NodeID)
	req.Msg.Name = jobcase.QualificationBundle
	_, err = uploads.UploadRunArtifact(ctx, req)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	req.Msg.Name = jobcase.LifecycleBundle
	req.Msg.Data = make([]byte, jobcase.MaxLifecycleBytes+1)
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
	require.Nil(t, receipt.Qualification)
	require.NotNil(t, receipt.LifecycleQualification)
	require.Equal(t, "hello-desktop", receipt.LifecycleQualification.Scenario)
	require.Equal(t, "lab-run-1", receipt.LifecycleQualification.RunID)
	require.Len(t, receipt.LifecycleQualification.Phases, 5)
	require.Equal(t, fmt.Sprintf("sha256:%x", sha256.Sum256(bundle)), receipt.SourceDigest)
	body, err := json.Marshal(receipt)
	require.NoError(t, err)
	require.NotContains(t, string(body), "Vrooli Lab")
	require.NotContains(t, string(body), "setup.exe")
	// Revocation closes evidence access immediately.
	_, err = f.nodes.Revoke(ctx, job.NodeID)
	require.NoError(t, err)
	_, err = f.client.CaseEvidence(ctx, id, time.Second)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
}

func TestLifecycleQualificationNeedsExplicitDisposableOperateWorker(t *testing.T) {
	for name, health := range map[string]presence.HealthSnapshot{
		"look only":           {OwnLimit: nodestate.LevelLook, ReadingsOnly: true, Details: map[string]string{jobcase.Capability: jobcase.CapabilityVersion}},
		"operate no marker":   {OwnLimit: nodestate.LevelOperate, Details: map[string]string{jobcase.Capability: jobcase.CapabilityVersion}},
		"empty limit":         {Details: map[string]string{jobcase.Capability: jobcase.CapabilityVersion, jobcase.LabProfile: jobcase.DisposableLab}},
		"full control":        {OwnLimit: nodestate.LevelFull, Details: map[string]string{jobcase.Capability: jobcase.CapabilityVersion, jobcase.LabProfile: jobcase.DisposableLab}},
		"readings only":       {OwnLimit: nodestate.LevelOperate, ReadingsOnly: true, Details: map[string]string{jobcase.Capability: jobcase.CapabilityVersion, jobcase.LabProfile: jobcase.DisposableLab}},
		"managed inventory":   {OwnLimit: nodestate.LevelLook, ReadingsOnly: true, Details: map[string]string{jobcase.Capability: jobcase.CapabilityVersion, jobcase.ManagedProfile: jobcase.InventoryProfile}},
		"managed no profile":  {OwnLimit: nodestate.LevelOperate, Details: map[string]string{jobcase.Capability: jobcase.CapabilityVersion, jobcase.LabProfile: jobcase.DisposableLab, jobcase.ManagedProfile: jobcase.InventoryProfile}},
		"missing capability":  {OwnLimit: nodestate.LevelOperate, Details: map[string]string{jobcase.LabProfile: jobcase.DisposableLab}},
		"unknown lab profile": {OwnLimit: nodestate.LevelOperate, Details: map[string]string{jobcase.Capability: jobcase.CapabilityVersion, jobcase.LabProfile: "other"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newCase(t, lifecycleJob())
			ctx := t.Context()
			f.hub.Heartbeat(f.job.NodeID, health)
			_, err := f.client.Dispatch(ctx, nodereach.CaseRequest(f.job))
			require.Error(t, err)
			require.Empty(t, f.channel.Out())
			rows, err := f.runs.List(ctx, runs.ListFilter{})
			require.NoError(t, err)
			require.Empty(t, rows)
			require.Empty(t, f.scheduler.Snapshot(f.job.NodeID))
		})
	}
	// Case mutation, another token and a changed worker haystack remain refused.
	f := newCase(t, lifecycleJob())
	ctx := t.Context()
	f.hub.Heartbeat(f.job.NodeID, lifecycleHealth())
	drpc := dispatchconnect.NewDispatchServiceClient(f.as("trial").ConnectTransport(ctx, f.url), f.url)
	for _, change := range []func(*dispatchv1.DispatchJobRequest){
		func(r *dispatchv1.DispatchJobRequest) { r.Args[3] = "sha256:" + strings.Repeat("d", 64) },
		func(r *dispatchv1.DispatchJobRequest) { r.Args[13] = "sha256:" + strings.Repeat("e", 64) },
		func(r *dispatchv1.DispatchJobRequest) { r.Args = append(r.Args, "--record", "install") },
		func(r *dispatchv1.DispatchJobRequest) { r.Verb = "host reboot" },
		func(r *dispatchv1.DispatchJobRequest) { r.Args = r.Args[:10] },
		func(r *dispatchv1.DispatchJobRequest) { r.Args = r.Args[:16] },
		func(r *dispatchv1.DispatchJobRequest) { r.Args[17] = "other-guest" },
		func(r *dispatchv1.DispatchJobRequest) {
			r.Args[11], r.Args[15] = r.Args[15], r.Args[11]
		},
		func(r *dispatchv1.DispatchJobRequest) { r.Args[1] = "C:/workspace/hello-desktop-setup.exe" },
		func(r *dispatchv1.DispatchJobRequest) { r.Args[15] = "C:/repos/attended/evidence" },
	} {
		j := f.job
		req := &dispatchv1.DispatchJobRequest{NodeId: j.NodeID, Scenario: j.Scenario, Verb: j.Verb, TimeoutSeconds: j.TimeoutSeconds, RequestId: j.RequestID, Args: j.Args}
		change(req)
		_, err := drpc.DispatchJob(ctx, connect.NewRequest(req))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	}
	require.Empty(t, f.channel.Out())
	for _, token := range []string{"expired", "lapsed", "another"} {
		_, err := f.as(token).Dispatch(ctx, nodereach.CaseRequest(f.job))
		require.Error(t, err, token)
	}
	// A mismatched worker machine cannot receive an exact Windows amd64 case.
	machine := newCase(t, lifecycleJob())
	machine.hub.Heartbeat(machine.job.NodeID, lifecycleHealth())
	node, err := machine.nodes.Get(ctx, machine.job.NodeID)
	require.NoError(t, err)
	node.OS, node.Arch = "linux", "arm64"
	machine.nodes.Seed(node)
	_, err = machine.client.Dispatch(ctx, nodereach.CaseRequest(machine.job))
	require.Error(t, err)
	require.Empty(t, machine.channel.Out())
	// Removing the lab profile while queued refuses the wake.
	f.channel.Close()
	queued, err := f.as("owner").Dispatch(ctx, nodereach.CaseRequest(f.job))
	require.NoError(t, err)
	run, err := f.runs.Lookup(ctx, queued.RunID)
	require.NoError(t, err)
	require.Equal(t, runs.StatusQueued, run.Status)
	f.channel = f.hub.Connect(f.job.NodeID)
	defer f.channel.Close()
	f.hub.Heartbeat(f.job.NodeID, presence.HealthSnapshot{OwnLimit: nodestate.LevelOperate, Details: map[string]string{jobcase.Capability: jobcase.CapabilityVersion}})
	require.Empty(t, f.channel.Out())
	stopped, err := f.runs.Lookup(ctx, queued.RunID)
	require.NoError(t, err)
	require.True(t, stopped.Status.Terminal())
}

func TestLifecycleQualificationRejectsUnboundOrMalformedArtifacts(t *testing.T) {
	job := lifecycleJob()
	valid := lifecycleResult(job, "passed", 0)
	for name, mutate := range map[string]func([]archiveMember) []archiveMember{
		"missing assertion": func(m []archiveMember) []archiveMember { return m[1:] },
		"missing result":    func(m []archiveMember) []archiveMember { return m[:1] },
		"duplicate":         func(m []archiveMember) []archiveMember { return append(m, m[0]) },
		"traversal":         func(m []archiveMember) []archiveMember { m[0].name = "../machine-assertion.json"; return m },
		"unknown field": func(m []archiveMember) []archiveMember {
			m[1].data = strings.Replace(m[1].data, "{", `{"path":"private",`, 1)
			return m
		},
		"not disposable": func(m []archiveMember) []archiveMember {
			m[0].data = strings.Replace(m[0].data, `"disposable_worker":true`, `"disposable_worker":false`, 1)
			return m
		},
		"wrong digest": func(m []archiveMember) []archiveMember {
			m[1].data = strings.Replace(m[1].data, strings.Repeat("c", 64), strings.Repeat("e", 64), 1)
			return m
		},
		"wrong result digest": func(m []archiveMember) []archiveMember {
			m[0].data = strings.Replace(m[0].data, `"result_digest":"sha256:`, `"result_digest":"sha256:0`, 1)
			return m
		},
		"proof authority": func(m []archiveMember) []archiveMember {
			m[1].data = strings.Replace(m[1].data, `"proof_authority":false`, `"proof_authority":true`, 1)
			return m
		},
		"missing phase": func(m []archiveMember) []archiveMember {
			m[1].data = strings.Replace(m[1].data, `,{"phase":"removal","status":"passed","exit_code":0,"duration_ms":14}`, ``, 1)
			return m
		},
		"out of order": func(m []archiveMember) []archiveMember {
			m[1].data = strings.Replace(m[1].data, `"phase":"install"`, `"phase":"launch"`, 1)
			return m
		},
		"capture field": func(m []archiveMember) []archiveMember {
			m[1].data = strings.Replace(m[1].data, "{", `{"recording":"private",`, 1)
			return m
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newCase(t, job)
			f.hub.Heartbeat(job.NodeID, lifecycleHealth())
			ctx := t.Context()
			id := f.start().GetRunId()
			f.report(id, &sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_STATUS, Sequence: 1, Status: "running"})
			bundle := lifecycleArchiveFrom(t, valid, "passed", mutate)
			uploads := artifactsconnect.NewArtifactsServiceClient(http.DefaultClient, f.url)
			req := connect.NewRequest(&artifactsv1.UploadRunArtifactRequest{RunId: id, Name: jobcase.LifecycleBundle, MediaType: "application/gzip", Data: bundle})
			f.sign(req.Header(), job.NodeID)
			reply, err := uploads.UploadRunArtifact(ctx, req)
			if err != nil {
				require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
				return
			}
			f.report(id, &sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_ARTIFACT_REF, Sequence: 2, ArtifactRef: reply.Msg.ArtifactRef},
				&sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_EXIT, Sequence: 3})
			_, err = f.client.CaseEvidence(ctx, id, time.Second)
			require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
		})
	}
	// The final read-only owner never emits a failed bundle; a consistent failed
	// lifecycle result must still be refused by Bridge attestation.
	t.Run("failed result rejected", func(t *testing.T) {
		f := newCase(t, job)
		f.hub.Heartbeat(job.NodeID, lifecycleHealth())
		ctx := t.Context()
		id := f.start().GetRunId()
		f.report(id, &sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_STATUS, Sequence: 1, Status: "running"})
		failed := lifecycleResult(job, "failed", 7)
		bundle := lifecycleArchiveFrom(t, failed, "failed", nil)
		uploads := artifactsconnect.NewArtifactsServiceClient(http.DefaultClient, f.url)
		req := connect.NewRequest(&artifactsv1.UploadRunArtifactRequest{RunId: id, Name: jobcase.LifecycleBundle, MediaType: "application/gzip", Data: bundle})
		f.sign(req.Header(), job.NodeID)
		reply, err := uploads.UploadRunArtifact(ctx, req)
		require.NoError(t, err)
		f.report(id, &sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_ARTIFACT_REF, Sequence: 2, ArtifactRef: reply.Msg.ArtifactRef},
			&sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_EXIT, Sequence: 3, ExitCode: 7})
		_, err = f.client.CaseEvidence(ctx, id, time.Second)
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	})
	// Case isolation and expiry handling use the same scope as evidence review.
	f := newCase(t, job)
	f.hub.Heartbeat(job.NodeID, lifecycleHealth())
	ctx := t.Context()
	id := f.start().GetRunId()
	f.report(id, &sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_STATUS, Sequence: 1, Status: "running"})
	bundle := lifecycleArchive(t, job, "passed", 0)
	uploads := artifactsconnect.NewArtifactsServiceClient(http.DefaultClient, f.url)
	req := connect.NewRequest(&artifactsv1.UploadRunArtifactRequest{RunId: id, Name: jobcase.LifecycleBundle, MediaType: "application/gzip", Data: bundle})
	f.sign(req.Header(), job.NodeID)
	reply, err := uploads.UploadRunArtifact(ctx, req)
	require.NoError(t, err)
	f.report(id, &sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_ARTIFACT_REF, Sequence: 2, ArtifactRef: reply.Msg.ArtifactRef},
		&sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_EXIT, Sequence: 3})
	for _, token := range []string{"another", "expired", "lapsed", "dispatch", "agent", "wildcard", "none"} {
		_, err := f.as(token).CaseEvidence(ctx, id, time.Second)
		require.Error(t, err, token)
	}
	_, err = f.nodes.Revoke(ctx, job.NodeID)
	require.NoError(t, err)
	_, err = f.client.CaseEvidence(ctx, id, time.Second)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
}
