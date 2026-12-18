package onboard

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// Desktop-only, prebuilt enrollment has no reason to upload a developer's
// checkout. Ask Go for the exact source inputs, including embedded files.
// Include the cross-built entry points in the digest so a changed agent
// cannot reuse a binary cached for an earlier enrollment.
func desktopSources(ctx context.Context, root string, target NodePlatform) ([]string, error) {
	if !supportedBridgeTarget(target) {
		return nil, fmt.Errorf("unsupported desktop target %s/%s", target.OS, target.Arch)
	}
	var files []string
	list := func(dir, goos, arch, cgo string, pkgs ...string) error {
		args := []string{"list", "-deps", "-mod=readonly", "-buildvcs=false", "-json=Dir,Module,GoFiles,CgoFiles,CFiles,CXXFiles,MFiles,HFiles,SFiles,SysoFiles,EmbedFiles"}
		cmd := exec.CommandContext(ctx, "go", append(args, pkgs...)...)
		cmd.Dir = filepath.Join(root, dir)
		cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+arch, "GOWORK=off", "CGO_ENABLED="+cgo)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		data, err := cmd.Output()
		if err != nil {
			return fmt.Errorf("list desktop build inputs for %s: %w: %.512s", dir, err, stderr.String())
		}
		dec := json.NewDecoder(bytes.NewReader(data))
		for dec.More() {
			var p struct {
				Dir    string
				Module *struct {
					Main    bool
					Dir     string
					Replace *struct{ Dir, Version string }
				}
				GoFiles, CgoFiles, CFiles, CXXFiles, MFiles, HFiles, SFiles, SysoFiles, EmbedFiles []string
			}
			if err := dec.Decode(&p); err != nil {
				return err
			}
			mod := p.Module
			if mod == nil || !mod.Main && (mod.Replace == nil || mod.Replace.Version != "") {
				continue
			}
			rel, err := filepath.Rel(root, p.Dir)
			if err != nil || !filepath.IsLocal(rel) {
				return fmt.Errorf("desktop build depends on a directory outside this checkout")
			}
			for _, group := range [][]string{p.GoFiles, p.CgoFiles, p.CFiles, p.CXXFiles, p.MFiles, p.HFiles, p.SFiles, p.SysoFiles, p.EmbedFiles} {
				for _, name := range group {
					file := filepath.Join(rel, name)
					if !filepath.IsLocal(file) {
						return fmt.Errorf("desktop source exceeds package boundary")
					}
					files = append(files, filepath.ToSlash(file))
				}
			}
			moduleRoot, err := filepath.Rel(root, mod.Dir)
			if err != nil || !filepath.IsLocal(moduleRoot) {
				return fmt.Errorf("desktop module outside this checkout")
			}
			files = append(files, filepath.ToSlash(filepath.Join(moduleRoot, "go.mod")))
			if _, err := os.Stat(filepath.Join(mod.Dir, "go.sum")); err == nil {
				files = append(files, filepath.ToSlash(filepath.Join(moduleRoot, "go.sum")))
			}
		}
		return nil
	}
	if err := list(".", runtime.GOOS, runtime.GOARCH, "0", "./cmd/vrooli-dist"); err != nil {
		return nil, err
	}
	if err := list(".", target.OS, target.Arch, "0", "./cmd/vrooli", "./cmd/vrooli-watchdog"); err != nil {
		return nil, err
	}
	for _, dir := range []string{"cmd/vrooli-policy-runner", "scenarios/vrooli-bridge/cli", "scenarios/vrooli-bridge/agent", "scenarios/vrooli-autoheal/cli/loop"} {
		if err := list(dir, target.OS, target.Arch, "0", "."); err != nil {
			return nil, err
		}
	}
	cgo := "0"
	if target.OS == "darwin" {
		cgo = "1"
		if err := list(".", target.OS, target.Arch, cgo, "./cmd/vrooli"); err != nil {
			return nil, err
		}
	}
	if err := list("scenarios/device-control/api", target.OS, target.Arch, cgo, "./cmd/desktop-companion"); err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("empty desktop source selection")
	}
	return dedupeSorted(files), nil
}
