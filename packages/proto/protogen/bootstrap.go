package protogen

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/packages/proto/genmanifest"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
)

// bootstrapCommitted runs under the generation lock after every checkout
// owner passed the change check. A complete source update can bring its own
// current locks and outputs while the previous selection still serves old code.
func (g *Generator) bootstrapCommitted(ctx context.Context, owners []string) error {
	store, err := NewArtifactStore(g.cfg.ArtifactRoot)
	if err != nil {
		return err
	}
	selected, err := store.Resolve(ctx)
	if err != nil && !errors.Is(err, ErrArtifactNotFound) {
		return fmt.Errorf("inspect Proto selection: %w", err)
	}
	parent := ""
	if selected != nil {
		defer selected.Close()
		// Only whole-tree generation can replace a healthy active selection.
		// Last-known-good readers and scoped no-ops keep their snapshot.
		if selected.Degraded || len(g.cfg.Scenarios) != 0 {
			return nil
		}
		stale, err := genmanifest.ChangedScenarios(genmanifest.Options{
			RepoRoot: g.cfg.RepoRoot, ProtoRoot: g.cfg.ProtoRoot, OutputRoot: selected.GenRoot(),
		})
		if err != nil {
			return fmt.Errorf("check selected Proto generation: %w", err)
		}
		if len(stale) == 0 && g.checkDescriptorLock(selected.GenRoot()) == nil {
			return nil
		}
		parent = selected.ArtifactID
	}

	files, digest, err := g.captureInputState(owners)
	if err != nil {
		return err
	}
	stage, err := g.newStage(generationStagePrefix)
	if err != nil {
		return err
	}
	defer stage.Remove()
	generated := filepath.Join(stage.Dir, "gen")
	if err := copyTree(ctx, filepath.Join(g.cfg.ProtoRoot, "gen"), generated); err != nil {
		return fmt.Errorf("stage committed Proto output: %w", err)
	}
	if err := os.Remove(filepath.Join(generated, CompatibilityStampName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("discard checkout selection stamp: %w", err)
	}
	// Validate the private copy, including its own locks. The checkout may
	// have changed while it was being copied.
	changed, err := genmanifest.ChangedScenarios(genmanifest.Options{RepoRoot: g.cfg.RepoRoot, ProtoRoot: g.cfg.ProtoRoot, OutputRoot: generated})
	if err != nil {
		return err
	}
	if len(changed) > 0 {
		return fmt.Errorf("%w: committed outputs no longer match locks for %s", ErrArtifactSourceDrift, strings.Join(changed, ", "))
	}
	if err := g.checkDescriptorLock(generated); err != nil {
		return fmt.Errorf("%w: %v", ErrArtifactIncomplete, err)
	}
	if err := checkCommittedDescriptor(generated, files); err != nil {
		return fmt.Errorf("%w: %v", ErrArtifactIncomplete, err)
	}
	if _, current, err := g.captureInputState(owners); err != nil {
		return err
	} else if current != digest {
		return ErrArtifactSourceDrift
	}
	return g.publishArtifact(ctx, generated, digest, files, owners, parent, "committed-manifests", "descriptor-lock", "descriptor-coverage")
}

// The descriptor belongs to the whole tree, outside any one owner's lock.
func checkCommittedDescriptor(generated string, inputs []string) error {
	raw, err := os.ReadFile(filepath.Join(generated, "descriptor", "image.binpb"))
	if err != nil {
		return err
	}
	var image descriptorpb.FileDescriptorSet
	if err := proto.Unmarshal(raw, &image); err != nil {
		return fmt.Errorf("read committed descriptor: %w", err)
	}
	names := make(map[string]bool, len(image.File))
	for _, file := range image.File {
		names[file.GetName()] = true
	}
	for _, input := range inputs {
		if schema, ok := strings.CutPrefix(input, "schemas/"); ok && !names[schema] {
			return fmt.Errorf("committed descriptor is missing %s", schema)
		}
	}
	return nil
}
