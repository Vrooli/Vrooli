package capacity

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func resolveDiskJobPaths(ctx context.Context, in []DiskJobPath) ([]diskJobPath, []diskJobFS, error) {
	paths, err := coalesceDiskJobPaths(ctx, in)
	if err != nil {
		return nil, nil, err
	}
	filesystems, err := summarizeDiskJobFilesystems(paths)
	if err != nil {
		return nil, nil, err
	}
	return paths, filesystems, nil
}

func coalesceDiskJobPaths(ctx context.Context, in []DiskJobPath) ([]diskJobPath, error) {
	byPath := map[string]diskJobPath{}
	for _, p := range in {
		if strings.TrimSpace(p.Path) == "" || p.PeakBytes <= 0 {
			return nil, fmt.Errorf("each disk job path needs a path and positive peak bytes")
		}
		canonical, fsid, _, probePath, err := resolveDiskJobPath(ctx, p)
		if err != nil {
			return nil, err
		}
		if err := mergeResolvedDiskJobPath(byPath, p, canonical, fsid, probePath); err != nil {
			return nil, err
		}
	}
	paths := make([]diskJobPath, 0, len(byPath))
	for _, p := range byPath {
		paths = append(paths, p)
	}
	sort.Slice(paths, func(i, j int) bool { return paths[i].path < paths[j].path })
	return paths, nil
}

func mergeResolvedDiskJobPath(byPath map[string]diskJobPath, input DiskJobPath, canonical, fsid, probePath string) error {
	old, exists := byPath[canonical]
	if !exists {
		byPath[canonical] = diskJobPath{path: canonical, role: input.Role, fsid: fsid, probe: probePath, peak: input.PeakBytes}
		return nil
	}
	if old.fsid != fsid {
		return fmt.Errorf("canonical disk job path %s resolved to conflicting filesystem identities %s and %s", canonical, old.fsid, fsid)
	}
	if input.PeakBytes > old.peak {
		old.peak = input.PeakBytes
	}
	if input.Role != "" && old.role != input.Role {
		old.role = strings.Trim(old.role+","+input.Role, ",")
	}
	byPath[canonical] = old
	return nil
}

func summarizeDiskJobFilesystems(paths []diskJobPath) ([]diskJobFS, error) {
	fsm := map[string]diskJobFS{}
	for _, p := range paths {
		probePath, fsid, free, err := diskFilesystem(p.probe)
		if err != nil {
			return nil, err
		}
		fs := fsm[fsid]
		fs.id = fsid
		if fs.path == "" {
			fs.path = probePath
		}
		fs.free = free
		if fs.peak > math.MaxInt64-p.peak {
			return nil, fmt.Errorf("filesystem %s peak overflow", fsid)
		}
		fs.peak += p.peak
		fsm[fsid] = fs
	}
	filesystems := make([]diskJobFS, 0, len(fsm))
	for _, fs := range fsm {
		filesystems = append(filesystems, fs)
	}
	sort.Slice(filesystems, func(i, j int) bool { return filesystems[i].id < filesystems[j].id })
	return filesystems, nil
}

func diskPathIdentity(path string) (string, string, int64, string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", "", 0, "", err
	}
	candidate := filepath.Clean(abs)
	suffix := []string{}
	for {
		if _, err := os.Lstat(candidate); err == nil {
			break
		} else if os.IsPermission(err) {
			return "", "", 0, "", fmt.Errorf("disk job path %s is not traversable by the capacity owner: %w", path, err)
		}
		parent := filepath.Dir(candidate)
		if parent == candidate {
			return "", "", 0, "", fmt.Errorf("no existing parent for disk job path %s", path)
		}
		suffix = append([]string{filepath.Base(candidate)}, suffix...)
		candidate = parent
	}
	resolved, fsid, free, err := diskFilesystem(candidate)
	if err != nil {
		return "", "", 0, "", err
	}
	canonical := filepath.Join(append([]string{resolved}, suffix...)...)
	return canonical, fsid, free, resolved, nil
}

func resolveDiskJobPath(ctx context.Context, p DiskJobPath) (string, string, int64, string, error) {
	if p.DockerRootDir {
		return resolveDockerRootSelection(ctx, p)
	}
	if hasDockerPathSelector(p) {
		return resolveDockerMountSelection(ctx, p)
	}
	canonical, fsid, free, probe, err := diskPathIdentity(p.Path)
	if err == nil {
		return canonical, fsid, free, probe, nil
	}
	return "", "", 0, "", err
}

func resolveDockerRootSelection(ctx context.Context, p DiskJobPath) (string, string, int64, string, error) {
	if p.DockerContainer != "" || p.DockerDestination != "" || p.DockerUpperDir {
		return "", "", 0, "", fmt.Errorf("Docker root path selector cannot be combined with a container, mount destination, or upper-directory selector")
	}
	return resolveDockerRootDir(ctx, p)
}

func hasDockerPathSelector(p DiskJobPath) bool {
	return p.DockerContainer != "" || p.DockerDestination != "" || p.DockerUpperDir
}

func resolveDockerMountSelection(ctx context.Context, p DiskJobPath) (string, string, int64, string, error) {
	if p.DockerContainer == "" || (p.DockerUpperDir == (p.DockerDestination != "")) {
		return "", "", 0, "", fmt.Errorf("Docker path identity requires a container and exactly one mount destination or upper-directory mode")
	}
	return resolveDockerDiskPath(ctx, p)
}

func newDiskReservationID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate disk reservation ID: %w", err)
	}
	return "dsk-" + hex.EncodeToString(b[:]), nil
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func newDiskJobCapability() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
