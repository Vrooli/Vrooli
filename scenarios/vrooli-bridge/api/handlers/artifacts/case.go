package artifacts

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"

	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/nodereach/jobcase"
	artifactsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts"

	"vrooli-bridge/handlers/runaccess"
	"vrooli-bridge/internal/auth"
	"vrooli-bridge/internal/dispatch"
	"vrooli-bridge/internal/runs"
)

var errCaseEvidence = errors.New("no matching terminal case evidence")

// caseReceipt is an explicit, read-only projection. Never return a log,
// archive, operator reason, file path, command, or target-provided error.
func (h *connectHandler) caseReceipt(ctx context.Context, id, name string) (*connect.Response[artifactsv1.GetRunArtifactResponse], error) {
	c, err := h.deps.Cases.Check(ctx, id)
	if err != nil {
		return nil, err
	}
	if name != jobcase.Receipt {
		return nil, auth.ToConnectError(auth.ErrCaseDenied)
	}
	ctx, cancel := context.WithDeadline(ctx, c.Until)
	defer cancel()
	receipt, err := h.evidence(ctx, c)
	if err != nil || receipt.Check(c.Job, c.Run.OwnerID, c.Run.RequestFingerprint, c.Run.ID) != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errCaseEvidence)
	}
	data, err := json.Marshal(receipt)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errCaseEvidence)
	}
	if _, err = h.deps.Cases.Check(ctx, id); err != nil {
		return nil, err
	}
	if err = h.deps.Cases.Record(ctx, c, "case evidence read "+receipt.SourceDigest); err != nil {
		return nil, err
	}
	return connect.NewResponse(&artifactsv1.GetRunArtifactResponse{
		RunId: id, Name: name, MediaType: "application/json", Data: data, ArtifactRef: "bridge://run/" + id + "/" + name,
	}), nil
}

func (h *connectHandler) evidence(ctx context.Context, c runaccess.Case) (jobcase.Evidence, error) {
	r, j := c.Run, c.Job
	if r.StartedAt.IsZero() || r.FinishedAt.Before(r.StartedAt) || r.Status != runs.StatusPassed && r.Status != runs.StatusFailed ||
		(r.Status == runs.StatusPassed) != (r.ExitCode == 0) {
		return jobcase.Evidence{}, errCaseEvidence
	}
	result := jobcase.Evidence{Scope: r.RequestFingerprint, RunID: r.ID, NodeID: r.NodeID, RequestID: r.RequestID, OS: j.OS, Arch: j.Arch, Verb: r.Verb,
		Status: r.Status.String(), ExitCode: r.ExitCode, FinishedAt: r.FinishedAt}
	_, events, err := h.deps.Cases.Runs.Get(ctx, r.ID)
	if err != nil {
		return result, err
	}
	log, err := caseEvents(r, events)
	if err != nil {
		return result, err
	}
	switch j.Verb {
	case jobcase.Inventory:
		if r.Status != runs.StatusPassed {
			return result, errCaseEvidence
		}
		var facts struct{ OS, Arch string }
		if json.Unmarshal(log, &facts) != nil || facts.OS != j.OS || facts.Arch != j.Arch {
			return result, errCaseEvidence
		}
		result.SourceDigest = fmt.Sprintf("sha256:%x", sha256.Sum256(log))
	case jobcase.Validate:
		ref := "bridge://run/" + r.ID + "/" + jobcase.Bundle
		_, outputs, err := dispatch.BuildManifest()
		if err != nil {
			return result, err
		}
		output, ok := dispatch.CaseOutput(outputs[j.Verb])
		if !ok {
			return result, errCaseEvidence
		}
		file, err := h.deps.Service.GetRunArtifact(ctx, r.ID, jobcase.Bundle)
		if err != nil || file.RunID != r.ID || file.Name != jobcase.Bundle || file.ArtifactRef != ref || file.MediaType != output.MediaType ||
			file.SizeBytes != int64(len(file.Data)) || file.SizeBytes > output.MaxBytes ||
			file.CreatedAt.Before(r.StartedAt) || file.CreatedAt.After(r.FinishedAt) {
			return result, errCaseEvidence
		}
		v, err := j.Desktop()
		if err != nil || !matchesLaunch(file.Data, v, result) {
			return result, errCaseEvidence
		}
		result.Launch = &v
		result.SourceDigest = fmt.Sprintf("sha256:%x", sha256.Sum256(file.Data))
	default:
		return result, errCaseEvidence
	}
	return result, nil
}

// caseEvents requires one ordered, complete event stream for either kind
// of receipt. A result row or an uploaded archive alone proves no exit.
func caseEvents(r runs.Run, events []runs.RunEvent) ([]byte, error) {
	if len(events) < 2 {
		return nil, errCaseEvidence
	}
	var log bytes.Buffer
	var refs []string
	for i, ev := range events {
		if ev.RunID != r.ID || ev.Sequence != uint64(i+1) {
			return nil, errCaseEvidence
		}
		switch {
		case i == 0:
			if ev.Kind != runs.EventStatus || ev.Status != "running" {
				return nil, errCaseEvidence
			}
		case i == len(events)-1:
			if ev.Kind != runs.EventExit || ev.ExitCode != r.ExitCode {
				return nil, errCaseEvidence
			}
		case ev.Kind == runs.EventLog:
			if len(ev.LogChunk) > jobcase.MaxInventoryBytes-log.Len() {
				return nil, errCaseEvidence
			}
			log.WriteString(ev.LogChunk)
		case ev.Kind == runs.EventArtifactRef && r.Verb == jobcase.Validate && len(refs) == 0:
			refs = append(refs, ev.ArtifactRef)
		default:
			return nil, errCaseEvidence
		}
	}
	if !slices.Equal(refs, r.ArtifactRefs) || (r.Verb == jobcase.Validate && (len(refs) != 1 || refs[0] != "bridge://run/"+r.ID+"/"+jobcase.Bundle)) {
		return nil, errCaseEvidence
	}
	return log.Bytes(), nil
}

// matchesLaunch accepts exactly the three JSON files written by the desktop
// validator. Read in memory with a cap on both compressed and expanded bytes.
// No archive paths are ever opened on the control plane.
func matchesLaunch(data []byte, want jobcase.Validation, r jobcase.Evidence) bool {
	const limit = jobcase.MaxBundleBytes
	if len(data) > limit {
		return false
	}
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return false
	}
	defer gz.Close()
	contents, err := io.ReadAll(io.LimitReader(gz, limit+1))
	if err != nil || len(contents) > limit {
		return false
	}
	tarball := tar.NewReader(bytes.NewReader(contents))
	// Read the same typed documents the validator emits. Accepting a
	// partial JSON projection would allow a trace from a different job,
	// a contradictory machine assertion, or an unrelated matrix cell.
	var sidecar domainv1.DesktopLaunchSidecar
	var machine domainv1.DesktopMachineAssertion
	var trace domainv1.DesktopLaunchTrace
	var traceDigest string
	remaining := map[string]proto.Message{"journey-sidecar.json": &sidecar, "machine-assertion.json": &machine, "launch-trace.json": &trace}
	for {
		header, err := tarball.Next()
		if err == io.EOF {
			break
		}
		if err != nil || header.Typeflag != tar.TypeReg || header.Size <= 0 || header.Size > 64<<10 || remaining[header.Name] == nil {
			return false
		}
		b, err := io.ReadAll(io.LimitReader(tarball, header.Size+1))
		if err != nil || int64(len(b)) != header.Size || protojson.Unmarshal(b, remaining[header.Name]) != nil {
			return false
		}
		if header.Name == "launch-trace.json" {
			traceDigest = fmt.Sprintf("sha256:%x", sha256.Sum256(b))
		}
		delete(remaining, header.Name)
	}
	return len(remaining) == 0 && sidecar.Status == r.Status && machine.Status == r.Status && trace.Status == r.Status &&
		sidecar.Scenario == want.Scenario && sidecar.Journey == want.Journey && sidecar.Profile == want.Profile &&
		slices.Equal(sidecar.Steps, []string{"launch"}) && machine.TargetOwned && machine.Os == r.OS && machine.Architecture == r.Arch &&
		machine.TraceDigest == traceDigest && machine.ObservedAt.IsValid() &&
		trace.RunId == "" && trace.TargetId == "" && trace.CellId == "" && trace.MatrixId == "" &&
		trace.Scenario == want.Scenario && trace.Journey == want.Journey && trace.Profile == want.Profile &&
		trace.Digest == want.Digest && trace.DurationMs != nil && *trace.DurationMs >= 0 &&
		trace.ExitCode != nil && (r.Status != "passed" || *trace.ExitCode == 0)
}
