package control

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/evidence"
	"github.com/vrooli/vrooli/scenarios/device-control/flowbundle"
)

const (
	remoteFlowVerb = "flow run"
	// routedFlowTTL is the node-local session bound for a dispatched flow. The
	// control plane's own lease and Bridge reach remain the authority; the node
	// rechecks that reach before each step.
	routedFlowTTL = time.Duration(maxFlowDurationMS)*time.Millisecond + time.Minute
)

type remoteFlowExecution struct {
	confirmed      bool
	publish        bool
	workspaceOwner string
	workspaceActor string
	stepHook       *remoteStepHookTarget
}

// runRemoteFlow executes a multi-step flow on the trusted node that hosts the
// device. The control plane keeps the lease authority, registers the Bridge
// reach record, and dispatches one bounded command; the node verifies that
// reach, mints one local session for all steps, and returns the result plus
// evidence in a bounded bundle (D-068).
func (s *Service) runRemoteFlow(ctx context.Context, flow Flow, deviceID, actor, leaseToken string, confirmed bool) (RunResult, error) {
	if err := validateFlowConfirmation(flow, confirmed); err != nil {
		return RunResult{}, err
	}
	if err := validateFlowContract(flow); err != nil {
		return RunResult{}, err
	}
	token := strings.TrimSpace(leaseToken)
	var session Session
	if token == "" {
		var err error
		session, err = s.AcquireContext(ctx, deviceID, actor, 10*time.Minute)
		if err != nil {
			return RunResult{}, err
		}
		token = session.LeaseToken
		defer func() { _, _ = s.ReleaseContext(context.Background(), session.ID) }()
	} else {
		var err error
		session, err = s.sessionForLease(ctx, deviceID, token)
		if err != nil {
			return RunResult{}, err
		}
		token = session.LeaseToken
	}
	return s.executeRemoteFlow(ctx, flow, deviceID, actor, token, session, remoteFlowExecution{confirmed: confirmed, publish: true})
}

// executeRemoteFlow is the shared node dispatch core. Public flows publish
// their result under the caller's canonical identity; private workspace input
// uses the same lane without creating a user-visible flow run.
func (s *Service) executeRemoteFlow(ctx context.Context, flow Flow, deviceID, actor, token string, session Session, exec remoteFlowExecution) (RunResult, error) {
	if err := validateFlowConfirmation(flow, exec.confirmed); err != nil {
		return RunResult{}, err
	}
	if err := validateFlowContract(flow); err != nil {
		return RunResult{}, err
	}
	node, _, remote := s.deviceHostRoute(deviceID)
	if !remote {
		return RunResult{}, fmt.Errorf("device %q is not hosted on a remote node; run it locally", deviceID)
	}
	if _, routable := s.routableRemoteNode(deviceID); !routable {
		return RunResult{}, fmt.Errorf("device %q is hosted on a remote node but has no stable cross-node identity", deviceID)
	}
	record, ok := s.devices.Get(deviceID)
	if !ok {
		return RunResult{}, fmt.Errorf("unknown device %q", deviceID)
	}
	if strings.TrimSpace(token) == "" {
		return RunResult{}, ErrDeviceTargetLease
	}
	duration := flowDuration(flow)
	opCtx, finish, err := s.registerSessionOperation(ctx, session, deviceID, duration+time.Minute)
	if err != nil {
		return RunResult{}, err
	}
	defer finish()
	deadline, ok := opCtx.Deadline()
	if !ok {
		return RunResult{}, fmt.Errorf("remote flow has no bounded deadline")
	}
	remaining := time.Until(deadline)
	if remaining <= 0 {
		return RunResult{}, ErrDeviceTargetLease
	}
	encoded, err := encodeRemoteFlow(flow)
	if err != nil {
		return RunResult{}, err
	}
	args, err := remoteFlowArgs(record, encoded, actor, token, exec.confirmed, exec.stepHook)
	if err != nil {
		return RunResult{}, err
	}
	run, err := s.DispatchDeviceVerb(opCtx, FleetJob{
		NodeID: node, Verb: remoteFlowVerb, Args: args,
		DeviceID: deviceID, LeaseToken: token, Actor: actor,
		WorkspaceOwner: exec.workspaceOwner, WorkspaceActor: exec.workspaceActor,
		TimeoutSeconds: int64(math.Ceil(remaining.Seconds())),
	})
	if err != nil {
		return RunResult{}, err
	}
	if run.ExitCode != 0 {
		return RunResult{}, fmt.Errorf("remote flow on node %q failed (%s): %s", node, run.Status, strings.TrimSpace(run.Output))
	}
	if len(run.ArtifactRefs) != 1 {
		return RunResult{}, fmt.Errorf("remote flow on node %q returned %d result bundles; expected one", node, len(run.ArtifactRefs))
	}
	artifact, err := s.FetchFleetArtifact(opCtx, run.ArtifactRefs[0])
	if err != nil {
		return RunResult{}, err
	}
	bundle, err := flowbundle.Read(bytes.NewReader(artifact.Data))
	if err != nil {
		return RunResult{}, fmt.Errorf("decode remote flow bundle from node %q: %w", node, err)
	}
	var result RunResult
	if err := json.Unmarshal(bundle.Result, &result); err != nil {
		return RunResult{}, fmt.Errorf("decode remote flow result from node %q: %w", node, err)
	}
	if strings.TrimSpace(result.RunID) == "" {
		return RunResult{}, fmt.Errorf("remote flow on node %q returned no run id", node)
	}
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if err := s.importRemoteFlowEvidence(persistCtx, result.Evidence, bundle.Evidence, deviceID, session.ID, node); err != nil {
		return RunResult{}, err
	}
	canonicalizeRemoteFlow(&result, deviceID, session.ID, node)
	if exec.publish {
		s.mu.Lock()
		s.runs[result.RunID] = result
		s.flowRuns[result.RunID] = flow
		s.runDevices[result.RunID] = deviceID
		s.mu.Unlock()
	}
	return result, nil
}

func flowDuration(flow Flow) time.Duration {
	ms := flow.MaxDurationMS
	if ms <= 0 || ms > maxFlowDurationMS {
		ms = maxFlowDurationMS
	}
	return time.Duration(ms) * time.Millisecond
}

func encodeRemoteFlow(flow Flow) (string, error) {
	raw, err := json.Marshal(flow)
	if err != nil {
		return "", fmt.Errorf("encode remote flow: %w", err)
	}
	if len(raw) > flowbundle.MaxFlowJSONBytes {
		return "", fmt.Errorf("remote flow exceeds %d bytes", flowbundle.MaxFlowJSONBytes)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func remoteFlowArgs(record devicedomain.Record, encoded, actor, leaseToken string, confirmed bool, stepHook *remoteStepHookTarget) ([]string, error) {
	identity := strings.TrimSpace(remoteDeviceIdentity(record))
	if identity == "" {
		return nil, fmt.Errorf("remote flow requires a stable cross-node device identity")
	}
	args := []string{"--encoded-flow", encoded, "--device", identity, "--actor", actor, "--lease", leaseToken}
	if confirmed {
		args = append(args, "--confirmed")
	}
	if stepHook != nil {
		url := strings.TrimSpace(stepHook.URL)
		token := strings.TrimSpace(stepHook.Token)
		if url == "" || token == "" {
			return nil, fmt.Errorf("remote flow step hook requires a URL and token")
		}
		args = append(args, "--step-hook-url", url, "--step-hook-token", token)
	}
	return append(args, "--json"), nil
}

// importRemoteFlowEvidence verifies every evidence reference against the
// bundle bytes and retains those bytes in this control plane's evidence store.
// A missing, extra, oversized or digest-mismatched payload fails closed.
func (s *Service) importRemoteFlowEvidence(ctx context.Context, refs []evidence.Reference, payloads map[string][]byte, deviceID, leaseID, node string) error {
	if len(refs) != len(payloads) {
		return fmt.Errorf("remote flow bundle has %d evidence payloads for %d references", len(payloads), len(refs))
	}
	seen := make(map[string]bool, len(refs))
	for _, ref := range refs {
		if !artifactID.MatchString(ref.ID) {
			return fmt.Errorf("remote flow returned invalid evidence id %q", ref.ID)
		}
		if seen[ref.ID] {
			return fmt.Errorf("remote flow returned duplicate evidence id %q", ref.ID)
		}
		seen[ref.ID] = true
		data, ok := payloads[ref.ID]
		if !ok {
			return fmt.Errorf("remote flow bundle is missing evidence %q", ref.ID)
		}
		if ref.SizeBytes > 0 && int64(len(data)) != ref.SizeBytes {
			return fmt.Errorf("remote flow evidence %q size is %d, reference declared %d", ref.ID, len(data), ref.SizeBytes)
		}
		sum := sha256.Sum256(data)
		digest := hex.EncodeToString(sum[:])
		for _, expected := range []string{strings.TrimSpace(ref.SHA256), strings.TrimSpace(ref.Checksum)} {
			if expected != "" && !strings.EqualFold(expected, digest) {
				return fmt.Errorf("remote flow evidence %q digest does not match its reference", ref.ID)
			}
		}
		var err error
		if ref.Kind == "video" {
			err = s.persistRecording(ctx, ref.ID, data, deviceID, leaseID)
		} else {
			err = s.persistArtifact(ctx, ref.ID, data, firstNonEmpty(ref.Kind, "image"))
		}
		if err != nil {
			return fmt.Errorf("persist remote flow evidence %q: %w", ref.ID, err)
		}
	}
	return nil
}

func canonicalizeRemoteFlow(result *RunResult, deviceID, leaseID, node string) {
	result.Binding.DeviceID = deviceID
	result.Binding.LeaseID = leaseID
	for index := range result.Evidence {
		producer := strings.TrimSpace(result.Evidence[index].Producer)
		if producer == "" || producer == "device-control" {
			result.Evidence[index].Producer = "device-control@" + node
		}
	}
}
