package assessment

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"

	repocontract "github.com/vrooli/repo-contract-go"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/assessment"
)

//go:embed receipt.json
var recorded []byte

type handlerResult struct {
	Status      int `json:"status"`
	IfForwarded int `json:"if_relay_copied_all_fields"`
}

func field(ctx context.Context) (*pb.AssessReleaseResponse, error) {
	var receipt struct {
		Sources map[string]string `json:"sources_sha256"`
		Runs    map[string]struct {
			Web       handlerResult `json:"web_console_share"`
			Device    handlerResult `json:"device_control_attach"`
			Candidate handlerResult `json:"experimental_device_control_attach"`
		} `json:"runs"`
	}
	if json.Unmarshal(recorded, &receipt) != nil || len(receipt.Sources) == 0 || len(receipt.Runs) != 4 {
		return nil, errors.New("invalid recorded control set")
	}
	trial := receipt.Runs["proposed"]
	if trial.Web.Status == 0 || trial.Device.Status == 0 {
		return nil, errors.New("recording missing the proposed field")
	}
	out := &pb.AssessReleaseResponse{Producer: "agent-manager", Target: "seat-handoff", Operation: "POST /api/v1/device/targets/authorize", Environment: "Isolated Go handlers", Subject: "Add handoff_id to the authorization reply", Coverage: "partial", ReceiptSha256: fingerprint(recorded), ReplayJson: string(recorded),
		Limitations: []string{"Recorded handler replay with synthetic authorization. No live device or grant.", "Private status readers were not assessed. The captured import graph is incomplete."}}
	for _, row := range []struct {
		owner, op, path string
		status          int
	}{
		{"web-console", "Share device", "scenarios/web-console/api/device_target_handoff.go", trial.Web.Status},
		{"device-control", "Attach agent", "scenarios/device-control/api/handlers/deviceworkspace/agent_authority.go", trial.Device.Status},
	} {
		state := "fail"
		if row.status == 200 {
			state = "pass"
		}
		rev := receipt.Sources[row.path]
		if rev == "" {
			return nil, errors.New("incomplete reader pin")
		}
		out.Readers = append(out.Readers, &pb.ReaderResult{
			Reader: &pb.Reader{Id: row.owner, Owner: row.owner, Operation: row.op, Revision: rev}, State: state,
			Considered: []*pb.Observation{{ReaderId: row.owner, Revision: rev, Subject: out.Subject, Environment: out.Environment, Result: state, Detail: fmt.Sprintf("HTTP %d", row.status), Source: "test/field/replay.py"}},
		})
	}
	resolve(out, false)
	if out.Outcome == "blocked" && trial.Candidate.Status == 200 {
		out.Next = "Update Device Control’s attach reader first. Validate the complete handoff before changing Agent Manager."
	}
	// Only hash the fixed files pinned by the build. Caller input never selects a path.
	if diff := drift(ctx, receipt.Sources); len(diff) > 0 {
		out.Limitations = append(out.Limitations, diff...)
	}
	return out, ctx.Err()
}

func drift(ctx context.Context, pins map[string]string) []string {
	missing := []string{"Current checkout unavailable. Evidence applies only to the recorded sources."}
	_, root, err := repocontract.LoadDefaultFromEnvOrCWD()
	if err != nil {
		return missing
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return missing
	}
	defer dir.Close()
	var changed []string
	for name, pin := range pins {
		if ctx.Err() != nil {
			break
		}
		f, e := dir.Open(name)
		if e == nil {
			b, err := io.ReadAll(io.LimitReader(f, 2<<20))
			f.Close()
			if err == nil && fingerprint(b) == pin {
				continue
			}
		}
		changed = append(changed, "Changed or missing since replay · "+name)
	}
	sort.Strings(changed)
	return changed
}
