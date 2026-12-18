// Package toolprofiles resolves the finite renderer packages declared by a
// desktop bundle. It never searches PATH or accepts caller-supplied paths.
package toolprofiles

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	blenderrenderer "github.com/vrooli/vrooli/internal/tools/blender-renderer"
	ffmpegvideo "github.com/vrooli/vrooli/internal/tools/ffmpeg-video"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
	rendererprofile "github.com/vrooli/vrooli/packages/resource-deployment/rendererprofile"
	"google.golang.org/protobuf/proto"
)

// Resolve returns the typed owner observation for one supported selector.
func Resolve(ctx context.Context, bundleRoot, selector string, declarations []resourcedeployment.ToolProfilePackage) (proto.Message, error) {
	if ctx == nil {
		return nil, errors.New("tool profile context is nil")
	}
	if !filepath.IsAbs(bundleRoot) {
		return nil, errors.New("bundle root must be absolute")
	}
	bundleRoot, err := canonicalRoot(bundleRoot)
	if err != nil {
		return nil, err
	}
	pin, _, ok := rendererprofile.PinnedDeclaration(selector)
	if !ok {
		return nil, fmt.Errorf("unsupported renderer profile %q", selector)
	}
	if err := resourcedeployment.ValidateToolProfiles(declarations); err != nil {
		return nil, err
	}
	declared := false
	for _, item := range declarations {
		if item.ToolID == selector {
			if item != pin {
				return nil, fmt.Errorf("bundle renderer profile %q does not match its release pin", selector)
			}
			declared = true
		}
	}
	root, err := selectedToolRoot(bundleRoot, selector)
	if err != nil {
		return nil, err
	}
	switch selector {
	case resourcedeployment.BlenderToolID:
		observation, err := blenderrenderer.Resolve(ctx, root, declared, blenderrenderer.PinnedArtifact(), runtime.GOOS, runtime.GOARCH, nil)
		if err != nil {
			return nil, err
		}
		return rendererprofile.Blender(observation), nil
	case resourcedeployment.FFmpegToolID:
		return ffmpegvideo.ResolveBundleProfile(ctx, root, declared)
	default:
		return nil, fmt.Errorf("missing renderer profile adapter for %q", selector)
	}
}

// canonicalRoot resolves existing symlink ancestors while preserving a
// missing bundle tail, which is a valid way to report an absent optional tool.
func canonicalRoot(root string) (string, error) {
	root = filepath.Clean(root)
	var missing []string
	candidate := root
	for {
		_, err := os.Lstat(candidate)
		if err == nil {
			break
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("inspect bundle root: %w", err)
		}
		parent := filepath.Dir(candidate)
		if parent == candidate {
			return "", errors.New("bundle root has no existing ancestor")
		}
		missing = append(missing, filepath.Base(candidate))
		candidate = parent
	}
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", fmt.Errorf("resolve bundle root: %w", err)
	}
	for i := len(missing) - 1; i >= 0; i-- {
		resolved = filepath.Join(resolved, missing[i])
	}
	return filepath.Clean(resolved), nil
}

// selectedToolRoot rejects indirection in the bundle-controlled selector
// path while leaving payload-internal symlinks to the pinned tree owner.
func selectedToolRoot(bundleRoot, selector string) (string, error) {
	rootInfo, err := os.Lstat(bundleRoot)
	if err == nil && (!rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0) {
		return "", errors.New("bundle root is not a directory")
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("inspect bundle root: %w", err)
	}
	tools := filepath.Join(bundleRoot, "tools")
	toolsInfo, err := os.Lstat(tools)
	if err == nil && (!toolsInfo.IsDir() || toolsInfo.Mode()&os.ModeSymlink != 0) {
		return "", errors.New("bundle tools path must be a real directory")
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("inspect bundle tools path: %w", err)
	}
	selected := filepath.Join(tools, selector)
	selectedInfo, err := os.Lstat(selected)
	if err == nil && (!selectedInfo.IsDir() || selectedInfo.Mode()&os.ModeSymlink != 0) {
		return "", errors.New("selected renderer package must be a real directory")
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("inspect selected renderer package: %w", err)
	}
	return selected, nil
}
