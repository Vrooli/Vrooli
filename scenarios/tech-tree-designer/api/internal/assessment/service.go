// Package assessment distinguishes a supported planning claim from permission
// to ship. Both humans and agents read the same revision and the same verdict.
package assessment

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"connectrpc.com/connect"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/assessment"
	world "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
	"google.golang.org/protobuf/encoding/protojson"
	"tech-tree-designer/internal/atlas"
)

type Reader interface {
	LoadWorld(context.Context, *world.LoadWorldRequest) (*world.LoadWorldResponse, error)
}

type Service struct{ Worlds Reader }
type claim struct {
	ID           string            `json:"id"`
	Producer     string            `json:"producer"`
	Operation    string            `json:"operation"`
	Subject      string            `json:"subject"`
	Environment  string            `json:"environment"`
	Coverage     string            `json:"coverage"`
	Readers      []json.RawMessage `json:"readers"`
	Observations []json.RawMessage `json:"observations"`
}

func invalid(msg string) error       { return connect.NewError(connect.CodeInvalidArgument, errors.New(msg)) }
func fingerprint(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func (s Service) Assess(ctx context.Context, req *pb.AssessReleaseRequest, now time.Time) (*pb.AssessReleaseResponse, error) {
	if req.WorldId == "" {
		if req.Target != "" || req.Revision != 0 || req.AsOf != "" {
			return nil, invalid("Provide a world with a scoped assessment")
		}
		return field(ctx)
	}
	if req.Revision == 0 || req.Target == "" {
		return nil, invalid("Pin the target and world revision")
	}
	if req.AsOf != "" {
		t, err := time.Parse(time.RFC3339, req.AsOf)
		if err != nil || t.After(now) {
			return nil, invalid("Use an RFC3339 observation cutoff no later than now")
		}
		now = t
	}
	page, err := s.Worlds.LoadWorld(ctx, &world.LoadWorldRequest{WorldId: req.WorldId, Revision: req.Revision, Kind: "release-check", Id: req.Target, Limit: 1})
	if err != nil {
		if errors.Is(err, atlas.ErrMissing) {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}
		if errors.Is(err, atlas.ErrInvalid) {
			return nil, invalid("Invalid world or target")
		}
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("World unavailable"))
	}
	out := &pb.AssessReleaseResponse{WorldId: req.WorldId, Revision: req.Revision, Target: req.Target, AsOf: now.UTC().Format(time.RFC3339Nano), Outcome: "unknown", Coverage: "missing", Next: "Define the affected readers and a joint check."}
	if len(page.Documents) == 0 {
		return out, nil
	}
	raw := []byte(page.Documents[0].Json)
	var c claim
	if json.Unmarshal(raw, &c) != nil || c.ID != req.Target || strings.TrimSpace(c.Producer) == "" || strings.TrimSpace(c.Operation) == "" || strings.TrimSpace(c.Subject) == "" || strings.TrimSpace(c.Environment) == "" || len(c.Readers) > 100 || len(c.Observations) > 500 || (c.Coverage != "partial" && c.Coverage != "complete") {
		return nil, invalid("Check needs a producer, operation, pinned subject, environment, coverage, at most 100 readers and 500 observations")
	}
	out.ReceiptSha256 = fingerprint(raw)
	out.Subject, out.Environment, out.Coverage, out.Operation, out.Producer = c.Subject, c.Environment, c.Coverage, c.Operation, c.Producer
	out.Limitations = []string{"Authored evidence only. No independent verification of the issuer, completeness or authority to deploy."}
	byID := make(map[string]*pb.ReaderResult)
	joint, individual := false, false
	for _, raw := range c.Readers {
		r := new(pb.Reader)
		if protojson.Unmarshal(raw, r) != nil || strings.TrimSpace(r.Id) == "" || strings.TrimSpace(r.Owner) == "" || strings.TrimSpace(r.Operation) == "" || strings.TrimSpace(r.Revision) == "" || byID[r.Id] != nil {
			return nil, invalid("Every reader needs a distinct ID, owner, operation and revision")
		}
		joint = joint || r.Joint
		individual = individual || !r.Joint
		result := &pb.ReaderResult{Reader: r, State: "unknown"}
		out.Readers = append(out.Readers, result)
		byID[r.Id] = result
	}
	for _, raw := range c.Observations {
		o := new(pb.Observation)
		if protojson.Unmarshal(raw, o) != nil || strings.TrimSpace(o.Source) == "" || (o.Result != "pass" && o.Result != "fail") || byID[o.ReaderId] == nil {
			return nil, invalid("Every observation must identify a required reader, source and pass or fail result")
		}
		entry := byID[o.ReaderId]
		known, err := time.Parse(time.RFC3339, o.KnownAt)
		expires, expiryErr := time.Parse(time.RFC3339, o.ExpiresAt)
		if err != nil || expiryErr != nil || !expires.After(known) {
			return nil, invalid("Every observation needs a valid RFC3339 evidence window")
		}
		if known.After(now) {
			continue
		}
		if !sameScope(o.Scope, c, byID) || !expires.After(now) || o.Subject != c.Subject || o.Environment != c.Environment || o.Revision != entry.Reader.Revision {
			entry.Excluded = append(entry.Excluded, o)
			continue
		}
		entry.Considered = append(entry.Considered, o)
		if entry.State == "unknown" {
			entry.State = o.Result
		} else if entry.State != o.Result {
			entry.State = "disputed"
		}
	}
	resolve(out, joint && individual)
	return out, nil
}

// Every observation freezes the operation and its participants. A changed
// reader invalidates the joint check even if the joint task ID did not change.
// Order is a presentation choice, so compare reader sets by identity.
func sameScope(scope *pb.EvidenceScope, c claim, readers map[string]*pb.ReaderResult) bool {
	if scope == nil || scope.Target != c.ID || scope.Producer != c.Producer ||
		scope.Operation != c.Operation || len(scope.Readers) != len(readers) {
		return false
	}
	seen := make(map[string]bool, len(readers))
	for _, pin := range scope.Readers {
		if pin == nil || seen[pin.Id] || readers[pin.Id] == nil {
			return false
		}
		seen[pin.Id] = true
		r := readers[pin.Id].Reader
		if pin.Owner != r.Owner || pin.Operation != r.Operation || pin.Revision != r.Revision || pin.Joint != r.Joint {
			return false
		}
	}
	return true
}

func resolve(out *pb.AssessReleaseResponse, hasChecks bool) {
	all := hasChecks && out.Coverage == "complete"
	disputed, blocked := false, false
	for _, r := range out.Readers {
		blocked = blocked || r.State == "fail"
		disputed = disputed || r.State == "disputed"
		all = all && r.State == "pass"
	}
	switch {
	case disputed:
		out.Outcome = "disputed"
		out.Next = "Resolve the conflicting observations with the evidence owner. Hold this change."
	case blocked:
		out.Outcome = "blocked"
		out.Next = "Repair the failing reader and rerun the joint check."
	case all:
		out.Outcome = "supported"
		out.Next = "All declared checks agree for this subject. Seek independent owner review before release."
	default:
		out.Outcome = "unknown"
		out.Next = "Supply current evidence for all affected readers and the joint operation."
	}
}
