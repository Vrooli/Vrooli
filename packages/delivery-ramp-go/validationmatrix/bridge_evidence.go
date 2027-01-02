package validationmatrix

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/vrooli/api-core/nodereach/jobcase"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
	"google.golang.org/protobuf/encoding/protojson"
)

const (
	launchTrace   = "launch-trace.json"
	launchMachine = "machine-assertion.json"
	launchSidecar = "journey-sidecar.json"
)

func bundleRef(runID string) string { return "bridge://run/" + runID + "/" + jobcase.Bundle }

// The desktop validator can emit only three small JSON documents. Validate
// compressed size, total expansion, member types and uniqueness before use.
func readEvidenceBundle(data []byte) (map[string][]byte, error) {
	if len(data) > jobcase.MaxBundleBytes {
		return nil, fmt.Errorf("launch archive exceeds size limit")
	}
	input := bytes.NewReader(data)
	gz, err := gzip.NewReader(input)
	if err != nil {
		return nil, fmt.Errorf("open launch archive: %w", err)
	}
	defer gz.Close()
	gz.Multistream(false)
	raw, err := io.ReadAll(io.LimitReader(gz, jobcase.MaxBundleBytes+1))
	if err != nil || len(raw) > jobcase.MaxBundleBytes || input.Len() != 0 {
		return nil, fmt.Errorf("invalid or oversized launch archive")
	}
	contents := bytes.NewReader(raw)
	reader := tar.NewReader(contents)
	members := make(map[string][]byte, 3)
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil || header.Typeflag != tar.TypeReg || header.Size <= 0 || header.Size > 64<<10 ||
			(header.Name != launchTrace && header.Name != launchSidecar && header.Name != launchMachine) || members[header.Name] != nil {
			return nil, fmt.Errorf("unexpected, duplicate or invalid launch archive member")
		}
		payload, err := io.ReadAll(io.LimitReader(reader, header.Size+1))
		if err != nil || int64(len(payload)) != header.Size {
			return nil, fmt.Errorf("incomplete launch archive member")
		}
		members[header.Name] = payload
	}
	if len(members) != 3 || contents.Len() != 0 {
		return nil, fmt.Errorf("incomplete or ambiguous launch archive")
	}
	return members, nil
}

func validSHA256(value string) bool { return validDigestID(value, "sha256:") }

func validDigestID(value, prefix string) bool {
	digest, ok := strings.CutPrefix(value, prefix)
	if !ok || len(digest) != sha256.Size*2 || strings.ToLower(digest) != digest {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}

func validateLaunchRequest(nodeID string, request CellRequest) error {
	cell := request.Cell
	if request.Journey.ExecutionMode != "platform" || cell.GetEnvironmentProfile() != domainv1.ValidationEnvironmentProfile_VALIDATION_ENVIRONMENT_PROFILE_NORMAL {
		return fmt.Errorf("desktop launch is limited to normal platform smoke, a workflow requires a provider run")
	}
	if nodeID == "" || request.MatrixID == "" || request.RunID == "" || cell.GetCellId() == "" || cell.GetScenarioName() == "" ||
		"bridge:"+nodeID != cell.GetTargetId() || request.Target.GetTargetId() != cell.GetTargetId() || !request.Target.GetAvailable() ||
		request.Target.GetOs() == "" || request.Target.GetArchitecture() == "" || cell.GetJourneyId() == "" || cell.GetJourneyId() != request.Journey.JourneyID ||
		!validSHA256(request.ArtifactDigest) || request.ArtifactDigest != cell.GetArtifactDigest() {
		return fmt.Errorf("missing or inconsistent desktop launch identity")
	}
	return nil
}

func checksum(data []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(data)) }

// A filename cannot determine the evidence kind. Decode the entire bounded
// projection with unknown and duplicate fields rejected. No raw command line
// or process output can be marked redacted, even on an otherwise passing run.
func expandEvidenceBundle(bundle map[string][]byte, nodeID, runID string, request CellRequest) ([]*domainv1.LayeredEvidence, error) {
	if err := validateLaunchRequest(nodeID, request); err != nil {
		return nil, err
	}
	var trace domainv1.DesktopLaunchTrace
	var machine domainv1.DesktopMachineAssertion
	var sidecar domainv1.DesktopLaunchSidecar
	if runID == "" || len(bundle) != 3 || protojson.Unmarshal(bundle[launchTrace], &trace) != nil ||
		protojson.Unmarshal(bundle[launchMachine], &machine) != nil || protojson.Unmarshal(bundle[launchSidecar], &sidecar) != nil {
		return nil, fmt.Errorf("launch receipt has missing, malformed or unredacted fields")
	}
	cell := request.Cell
	if trace.RunId != request.RunID || trace.MatrixId != request.MatrixID || trace.CellId != cell.GetCellId() ||
		trace.TargetId != cell.GetTargetId() || trace.Digest != request.ArtifactDigest || trace.Scenario != cell.GetScenarioName() ||
		trace.Journey != cell.GetJourneyId() || trace.Profile != "normal" || trace.Status != "passed" ||
		trace.ExitCode == nil || trace.GetExitCode() != 0 || trace.DurationMs == nil || trace.GetDurationMs() < 0 {
		return nil, fmt.Errorf("launch trace did not pass for the selected matrix, cell, target and artifact")
	}
	if machine.Status != trace.Status || !machine.TargetOwned || machine.Os != request.Target.GetOs() ||
		machine.Architecture != request.Target.GetArchitecture() || machine.TraceDigest != checksum(bundle[launchTrace]) ||
		!machine.ObservedAt.IsValid() || machine.ObservedAt.AsTime().IsZero() {
		return nil, fmt.Errorf("machine assertion does not identify the selected target and trace")
	}
	if sidecar.Status != trace.Status || sidecar.Scenario != trace.Scenario || sidecar.Journey != trace.Journey ||
		sidecar.Profile != trace.Profile || !slices.Equal(sidecar.Steps, []string{"launch"}) {
		return nil, fmt.Errorf("launch sidecar does not match its trace")
	}
	// The sidecar duplicates launch identity for the reviewed-case reader.
	// Only the trace and actual machine assertion supply evidence layers.
	item := func(name string, kind domainv1.LayeredEvidence_Kind) *domainv1.LayeredEvidence {
		media := "application/json"
		return &domainv1.LayeredEvidence{Kind: kind, EvidenceId: strings.TrimSuffix(name, ".json") + "-" + runID,
			Uri: bundleRef(runID) + "#" + name, Sha256: checksum(bundle[name]), MediaType: &media, Redacted: true}
	}
	return []*domainv1.LayeredEvidence{item(launchTrace, domainv1.LayeredEvidence_KIND_DESKTOP_RUNTIME), item(launchMachine, domainv1.LayeredEvidence_KIND_MACHINE_ASSERTION)}, nil
}
