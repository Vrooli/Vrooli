package lifecycle

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/vrooli/vrooli/internal/fsx"
	"github.com/vrooli/vrooli/internal/scenario"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
)

// The descriptor builder accepts a standalone schema. Compile only captured
// bytes in the bundle's private working directory. No manifest-supplied flags,
// plugins, include search paths or output paths reach the compiler.
type descriptorProvider struct{ commandProvider }

type descriptorSnapshot struct {
	compiler string
	source   []byte
	keys     map[string]string
}

func descriptorInputs(b buildRequest) (descriptorSnapshot, error) {
	if ok, err := fsx.WithinResolved(b.item.SourcePath(), b.dir); err != nil || !ok {
		return descriptorSnapshot{}, fmt.Errorf("compiler directory %q must be inside the scenario", b.dir)
	}
	input := filepath.Join(b.dir, b.spec.Inputs[0])
	info, err := os.Lstat(input)
	if err != nil {
		return descriptorSnapshot{}, err
	}
	if !info.Mode().IsRegular() {
		return descriptorSnapshot{}, fmt.Errorf("expected a regular source file at %s", input)
	}
	data, err := os.ReadFile(input)
	if err != nil {
		return descriptorSnapshot{}, err
	}
	compiler, err := exec.LookPath(b.spec.Build[0])
	if err != nil {
		return descriptorSnapshot{}, fmt.Errorf("required compiler: %w", err)
	}
	binary, err := os.ReadFile(compiler)
	if err != nil {
		return descriptorSnapshot{}, err
	}
	argv, err := json.Marshal(b.spec.Build)
	if err != nil {
		return descriptorSnapshot{}, err
	}
	return descriptorSnapshot{compiler: compiler, source: data, keys: map[string]string{
		"compiler_sha256": fmt.Sprintf("%x", sha256.Sum256(binary)),
		"command_sha256":  fmt.Sprintf("%x", sha256.Sum256(argv)),
		"source_sha256":   fmt.Sprintf("%x", sha256.Sum256(data)),
	}}, nil
}

func (descriptorProvider) inputs(_ context.Context, b buildRequest, target componentBuildTarget) (targetInputs, error) {
	if target.Output != filepath.Join(b.dir, "schema.pb") || target.Entry != "." || len(b.component.Build.Outputs) > 0 || !isAssetComponent(b.component) {
		return targetInputs{}, fmt.Errorf("invalid standalone descriptor declaration")
	}
	snapshot, err := descriptorInputs(b)
	if err != nil {
		return targetInputs{}, err
	}
	return targetInputs{keys: snapshot.keys, files: []string{relUnder(b.root, filepath.Join(b.dir, b.spec.Inputs[0]))}}, nil
}

func (p descriptorProvider) build(ctx context.Context, b stagedBuild, run func(scenario.PhaseStep) error) error {
	snapshot, err := descriptorInputs(b.buildRequest)
	if err != nil {
		return err
	}
	if !maps.Equal(snapshot.keys, b.stamp.KeyInputs) {
		return fmt.Errorf("descriptor inputs changed before compilation")
	}
	dir := filepath.Dir(b.output)
	if err := os.WriteFile(filepath.Join(dir, b.spec.Inputs[0]), snapshot.source, 0600); err != nil {
		return err
	}
	// The child receives a relative output argument in a private directory.
	// This keeps host path characters out of manifest template expansion.
	b.output = filepath.Base(b.output)
	err = p.commandProvider.build(ctx, b, func(step scenario.PhaseStep) error {
		step.CWD, step.InternalAbsoluteCWD = dir, true
		step.Exec[0] = snapshot.compiler
		return run(step)
	})
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(filepath.Join(dir, b.output))
	if err != nil {
		return err
	}
	var set descriptorpb.FileDescriptorSet
	if err := proto.Unmarshal(raw, &set); err != nil {
		return fmt.Errorf("decode descriptor output: %w", err)
	}
	if len(set.File) != 1 || set.File[0].GetName() != b.spec.Inputs[0] || len(set.File[0].Dependency) > 0 {
		return fmt.Errorf("expected a standalone schema without imports")
	}
	after, err := descriptorInputs(b.buildRequest)
	if err != nil {
		return err
	}
	if !maps.Equal(snapshot.keys, after.keys) {
		return fmt.Errorf("descriptor inputs changed during compilation")
	}
	return nil
}
