package resources

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/internal/resources/activitynetwork"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"
)

func hasManagedWhisperInference(manifest ResourceManifest) bool {
	return manifest.Name == "whisper" && manifest.ActivityNetwork != nil && runtime.GOOS == "linux"
}

// verifyManagedWhisperServing applies the inference owner proof to running
// status. Native HTTP health is also used before the owner is published, so
// the lifecycle's bootstrap health probe must remain independent.
func verifyManagedWhisperServing(ctx context.Context, manifest ResourceManifest, state ManagedServiceState) error {
	if !hasManagedWhisperInference(manifest) {
		return nil
	}
	generation := managedLaunchDataGeneration(state)
	if generation == "" {
		return nil // legacy or deliberately unpinned worker
	}
	dir, err := resolveCompanionDir(manifest.Name)
	if err != nil {
		return fmt.Errorf("resolve managed Whisper inference owner: %w", err)
	}
	path := filepath.Join(dir, activityedge.WhisperInferenceOwnerFile)
	owner, err := activityedge.ReadWhisperInferenceOwner(path)
	if err != nil {
		return fmt.Errorf("read managed Whisper inference owner: %w", err)
	}
	if owner.Pending {
		return fmt.Errorf("managed Whisper inference owner is pending publication")
	}
	modelNameRequired := owner.Edge.PID > 1 || owner.ModelArtifact != ""
	if owner.Generation != generation || owner.Owner.PID != state.PID ||
		(modelNameRequired && owner.ModelArtifact != state.SelectedData.Name) || owner.ModelSHA256 != state.SelectedData.SHA256 ||
		owner.RuntimeSHA256 != state.ArtifactSHA256 {
		return fmt.Errorf("managed Whisper inference owner does not match the running generation")
	}
	if err := owner.VerifyListener(); err != nil {
		return fmt.Errorf("verify managed Whisper inference listener: %w", err)
	}
	if owner.Edge.PID > 1 {
		binding, err := cliutil.ObserveProcessBinding(owner.Edge.PID)
		if err != nil || binding != owner.Edge {
			return fmt.Errorf("managed Whisper private inference edge changed")
		}
		probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		ready, err := activityedge.ControlSocketSupportsWhisperInference(probeCtx, filepath.Join(dir, "activity-edge.control.sock"), owner.Edge)
		if err != nil {
			return fmt.Errorf("probe managed Whisper private inference edge: %w", err)
		}
		if !ready {
			return fmt.Errorf("managed Whisper private inference route is unavailable")
		}
	}
	current, err := activityedge.ReadWhisperInferenceOwner(path)
	if err != nil || current != owner {
		return fmt.Errorf("managed Whisper inference owner changed during readiness")
	}
	return nil
}

func prepareWhisperInferenceOwner(manifest ResourceManifest, supervisor *ManagedServiceSupervisor) error {
	if !hasManagedWhisperInference(manifest) {
		return nil
	}
	state, running, err := supervisor.Status()
	if err != nil || !running {
		return fmt.Errorf("resolve managed Whisper launch for inference fence: running=%t, err=%v", running, err)
	}
	dir, err := resolveCompanionDir(manifest.Name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	path := filepath.Join(dir, activityedge.WhisperInferenceOwnerFile)
	record, err := activityedge.ReadWhisperInferenceOwner(path)
	if err != nil {
		return err
	}
	generation := managedLaunchDataGeneration(state)
	if record.Generation == generation {
		return nil
	}
	next := activityedge.WhisperInferenceOwner{}
	if generation != "" {
		next.Generation = generation
		next.Pending = true
	}
	return activityedge.WriteWhisperInferenceOwner(path, next)
}

func publishWhisperInferenceOwner(ctx context.Context, d *Controller, manifest ResourceManifest, supervisor *ManagedServiceSupervisor) error {
	proof, err := proveWhisperInferenceOwner(ctx, d, manifest, supervisor)
	if err != nil || proof == nil {
		return err
	}
	return activityedge.WriteWhisperInferenceOwner(proof.path, proof.owner)
}

type whisperInferenceProof struct {
	path  string
	owner activityedge.WhisperInferenceOwner
}

// Verify before a companion upgrade that the current worker has an eligible
// launch. Publication repeats the proof for the replacement bridge and edge.
func proveWhisperInferenceOwner(ctx context.Context, d *Controller, manifest ResourceManifest, supervisor *ManagedServiceSupervisor) (*whisperInferenceProof, error) {
	if !hasManagedWhisperInference(manifest) {
		return nil, nil
	}
	state, running, err := supervisor.Status()
	if err != nil || !running {
		return nil, fmt.Errorf("verify managed Whisper owner before inference publication: running=%t, err=%v", running, err)
	}
	generation := managedLaunchDataGeneration(state)
	if generation == "" {
		return nil, nil
	}
	network, err := readActivityEdgeNamespace(manifest)
	if err != nil {
		return nil, err
	}
	dir, err := resolveCompanionDir(manifest.Name)
	if err != nil {
		return nil, err
	}
	bridgePID, available := readCompanionPID(filepath.Join(dir, "upstream-bridge.pid"))
	edgePID, edgeAvailable := readCompanionPID(filepath.Join(dir, "activity-edge.pid"))
	if !available || !edgeAvailable || !activityBridgeMatches(bridgePID, edgePID, network) {
		return nil, fmt.Errorf("private Whisper bridge lacks current edge ownership")
	}
	kind, err := managedServiceActivityNetworkLaunch(ctx, d, manifest, state)
	if err != nil || kind != activityNetworkLaunchRootlessKit {
		return nil, fmt.Errorf("private Whisper worker launch is unverified: %v", err)
	}
	artifact, err := managedServiceArtifactForLaunch(ctx, d, manifest, state.ArtifactPath)
	if err != nil {
		return nil, err
	}
	launch, err := artifact.LaunchPath(state.ArtifactPath)
	if err != nil {
		return nil, err
	}
	workerPID, err := activitynetwork.ResolveChildPID(filepath.Join(os.TempDir(), "vra-"+manifest.Name), launch, 4)
	if err != nil {
		return nil, err
	}
	if !sameNetworkNamespace(bridgePID, workerPID) || !sameNetworkNamespace(bridgePID, network.ChildPID) {
		return nil, fmt.Errorf("private Whisper bridge and native worker do not share the owned namespace")
	}
	owner, err := cliutil.ObserveProcessBinding(state.PID)
	if err != nil || !cliutil.ProcessDescendsFrom(workerPID, owner) {
		return nil, fmt.Errorf("native Whisper worker is outside supervisor ownership")
	}
	worker, err := cliutil.ObserveProcessBinding(workerPID)
	if err != nil {
		return nil, err
	}
	bridge, err := cliutil.ObserveProcessBinding(bridgePID)
	if err != nil {
		return nil, err
	}
	edge, err := cliutil.ObserveProcessBinding(edgePID)
	if err != nil {
		return nil, err
	}
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	privateASR, err := activityedge.ControlSocketSupportsWhisperInference(probeCtx, filepath.Join(dir, "activity-edge.control.sock"), edge)
	if err != nil {
		return nil, fmt.Errorf("read managed Whisper edge readiness: %w", err)
	}
	if !privateASR {
		edge = cliutil.ProcessBinding{} // compatible retained edge from before this route
	}
	record := activityedge.WhisperInferenceOwner{
		Generation: generation, ModelSHA256: state.SelectedData.SHA256, RuntimeSHA256: state.ArtifactSHA256,
		ModelArtifact: state.SelectedData.Name,
		Owner:         owner, Worker: worker, Bridge: bridge, Edge: edge, Port: network.UpstreamPort,
	}
	if err := record.VerifyListener(); err != nil {
		return nil, fmt.Errorf("verify owned Whisper listener: %w", err)
	}
	current, stillRunning, err := supervisor.Status()
	if err != nil || !stillRunning || managedLaunchDataGeneration(current) != generation {
		return nil, fmt.Errorf("managed Whisper generation changed before publication")
	}
	return &whisperInferenceProof{path: filepath.Join(dir, activityedge.WhisperInferenceOwnerFile), owner: record}, nil
}
