package protogen

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/vrooli/vrooli/packages/proto/genmanifest"
)

const descriptorLock = "image.lock"

// The whole-tree image has its own lock. A scoped generation may rebuild it
// without changing any of the other owners' locks.
func (g *Generator) buildDescriptor(ctx context.Context, dir string) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	before, err := genmanifest.DescriptorInputDigest(g.cfg.ProtoRoot)
	if err != nil {
		return err
	}
	if err := g.cfg.RunTool(ctx, g.cfg.ProtoRoot, "buf", bufCommandArgs("build", "-o", filepath.Join(dir, "image.binpb"))...); err != nil {
		return err
	}
	current, err := genmanifest.DescriptorInputDigest(g.cfg.ProtoRoot)
	if err != nil {
		return err
	}
	if current != before {
		return ErrArtifactSourceDrift
	}
	image, err := artifactFileDigest(filepath.Join(dir, "image.binpb"))
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, descriptorLock), []byte(current+" "+image+"\n"), 0644)
}

func publishDescriptorFiles(source, target string) error {
	for _, file := range []string{"image.binpb", descriptorLock} {
		if err := publishFile(filepath.Join(source, file), filepath.Join(target, file)); err != nil {
			return err
		}
	}
	return nil
}

func (g *Generator) checkDescriptorLock(generated string) error {
	dir := filepath.Join(generated, "descriptor")
	lock, err := os.ReadFile(filepath.Join(dir, descriptorLock))
	if err != nil {
		return err
	}
	inputs, err := genmanifest.DescriptorInputDigest(g.cfg.ProtoRoot)
	if err != nil {
		return err
	}
	image, err := artifactFileDigest(filepath.Join(dir, "image.binpb"))
	if err != nil {
		return err
	}
	if string(lock) != inputs+" "+image+"\n" {
		return fmt.Errorf("descriptor does not match its inputs or image lock; run make -C packages/proto descriptor")
	}
	return nil
}
