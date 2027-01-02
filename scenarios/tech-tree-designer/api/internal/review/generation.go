package review

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/review"
	"github.com/vrooli/vrooli/packages/proto/genmanifest"
	"github.com/vrooli/vrooli/packages/proto/protogen"
)

// Source files and generated projections have different owners. Generation
// runs only after all selected source files have durable receipts, and has a
// separate outcome so a generator failure cannot replay a confirmed write.
const generationPath = "Proto generation"

func protocolOwners(entries []*pb.Entry) []string {
	owners := map[string]bool{}
	for _, e := range entries {
		if e.Kind == "protocol" {
			owners[strings.SplitN(strings.TrimPrefix(e.Path, schemas), "/", 2)[0]] = true
		}
	}
	names := make([]string, 0, len(owners))
	for name := range owners {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (s *Service) generate(ctx context.Context, p *pb.Proposal, r *pb.ApplySelectionRequest, entries []*pb.Entry) error {
	owners := protocolOwners(entries)
	if len(owners) == 0 {
		return nil
	}
	rec := p.Receipts[len(p.Receipts)-1]
	if rec.State == "applied" {
		return nil
	}
	if r.Action == reconcile && rec.State != "unknown" && rec.State != "applying" {
		return nil
	}
	save := func(state, detail string) error {
		rec.State, rec.Detail = state, detail
		return s.events(ctx, p, []*pb.EntryReceipt{rec}, nil, "")
	}
	for i, e := range entries {
		if e.Kind != "protocol" {
			continue
		}
		if p.Receipts[i].State != "applied" {
			return save("held", "Waiting for all selected protocol sources.")
		}
		text, _, err := s.base(e.Path)
		if err != nil || digest([]byte(text)) != e.Digest {
			return save("conflicted", "Protocol source changed. Review the new bytes before generation.")
		}
		if r.Action == dispatch {
			if err := s.authority.Check(ctx, r.GrantRef, p, e); err != nil {
				return save("held", "Generation grant is unavailable or has expired.")
			}
		}
	}
	// Manifest equality is the generator owner's observable postcondition.
	// After an interrupted acknowledgement a read can settle it without writing.
	if evidence, err := s.generated(owners); err == nil {
		rec.ReceiptRef = evidence
		return save("applied", "Generated outputs match their source and toolchain.")
	}
	if r.Action == reconcile {
		return save("held", "Generated outputs need a separately authorized refresh. Source receipts are retained.")
	}
	if err := save("applying", "Generating protocol clients."); err != nil {
		return err
	}
	cfg := protogen.DefaultConfig(s.root)
	cfg.Scenarios = owners
	generator, err := protogen.New(cfg)
	if err == nil {
		err = generator.Generate(ctx)
	}
	if err != nil {
		return save("held", "Proto generation failed. Check the selected schema and generator tools. Retry to refresh generated output only.")
	}
	evidence, err := s.generated(owners)
	if err != nil {
		return save("unknown", "Generation finished without matching output manifests. Reconcile to verify.")
	}
	rec.ReceiptRef = evidence
	return save("applied", "Generated outputs verified against owner manifests.")
}

func (s *Service) generated(owners []string) (string, error) {
	opts := genmanifest.Options{RepoRoot: s.root, ProtoRoot: filepath.Join(s.root, "packages/proto")}
	var manifests []genmanifest.Manifest
	for _, owner := range owners {
		previous, err := genmanifest.LoadManifest(opts.ProtoRoot, owner)
		if err != nil {
			return "", err
		}
		current, err := genmanifest.BuildManifest(opts, owner)
		if err != nil {
			return "", err
		}
		if len(current.Outputs) == 0 || !reflect.DeepEqual(previous, current) {
			return "", errors.New("manifest has changed")
		}
		manifests = append(manifests, current)
	}
	raw, err := json.Marshal(manifests)
	if err != nil {
		return "", err
	}
	return "protogen/" + digest(raw), nil
}
