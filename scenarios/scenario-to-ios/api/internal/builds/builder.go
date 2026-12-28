// Package builds owns deterministic Linux-side iOS shell generation and the
// Apple-hosted xcodebuild boundary.
package builds

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

const MinimumSDK = 26

// RunCommand is injectable for build tests.
type RunCommand func(context.Context, string, ...string) ([]byte, error)

// Builder generates a native SwiftUI iOS project before
// delegating Apple-only compilation to xcodebuild on a qualifying host.
type Builder struct {
	BuildRoot string
	GOOS      string
	Run       RunCommand
	Now       func() time.Time
}

// GeneratedProject describes deterministic source output and contains no
// credentials or signing material.
type GeneratedProject struct {
	AppName     string    `json:"app_name"`
	VersionName string    `json:"version_name"`
	VersionCode string    `json:"version_code"`
	Branded     bool      `json:"branded_icon"`
	ProjectPath string    `json:"project_path"`
	SourceRef   string    `json:"source_ref"`
	BundleID    string    `json:"bundle_id"`
	SDK         int       `json:"sdk"`
	GeneratedAt time.Time `json:"generated_at"`
}

// UnavailableError identifies a missing Apple capability and its recovery.
type UnavailableError struct {
	MissingCapability string
	NextAction        string
}

func (e UnavailableError) Error() string {
	return "iOS build unavailable: " + e.MissingCapability + "; next action: " + e.NextAction
}

var _ deliveryramp.Builder = Builder{}

// Generate renders a deterministic SwiftUI iOS project on any host.
func (b Builder) Generate(ctx context.Context, request deliveryramp.BuildRequest) (GeneratedProject, error) {
	if ctx == nil {
		return GeneratedProject{}, fmt.Errorf("iOS generation context is required")
	}
	if strings.TrimSpace(request.SourceRef) == "" {
		return GeneratedProject{}, fmt.Errorf("iOS source reference is required")
	}
	info, err := os.Stat(request.SourceRef)
	if err != nil || !info.IsDir() {
		return GeneratedProject{}, fmt.Errorf("iOS web bundle %q is unavailable", request.SourceRef)
	}
	icon, err := deliveryramp.MobileIdentity(request, "bundle_id")
	if err != nil {
		return GeneratedProject{}, err
	}
	bundleDigest, err := digest(request.SourceRef)
	if err != nil {
		return GeneratedProject{}, fmt.Errorf("fingerprint iOS web bundle: %w", err)
	}
	bundleID := strings.TrimSpace(request.Parameters["bundle_id"])
	if bundleID == "" {
		bundleID = "com.vrooli.generated.app"
	}
	if !validBundleID(bundleID) {
		return GeneratedProject{}, fmt.Errorf("invalid iOS bundle id %q", bundleID)
	}
	sdk := MinimumSDK
	if raw := strings.TrimSpace(request.Parameters["ios_sdk"]); raw != "" {
		sdk, err = strconv.Atoi(raw)
		if err != nil || sdk < MinimumSDK {
			return GeneratedProject{}, fmt.Errorf("iOS SDK must be at least %d", MinimumSDK)
		}
	}
	root := b.BuildRoot
	if root == "" {
		root = filepath.Join(os.TempDir(), "vrooli-ios-builds")
	}
	channel, err := deliveryramp.MobileDistribution(request.Parameters["distribution"], "apple-store")
	if err != nil {
		return GeneratedProject{}, err
	}
	p := request.Parameters
	id := identity{bundleID, cmp.Or(strings.TrimSpace(p["app_name"]), filepath.Base(request.SourceRef)), cmp.Or(p["version_name"], "1.0.0"), cmp.Or(p["version_code"], "1"), sdk}
	if strings.Contains(id.Name, "$(") || strings.Contains(id.Name, "${") {
		return GeneratedProject{}, fmt.Errorf("invalid display name")
	}
	data, err := json.Marshal(id)
	if err != nil {
		return GeneratedProject{}, err
	}
	hash := sha256.Sum256([]byte(channel + "\x00" + bundleDigest + "\x00" + string(data)))
	projectRoot := filepath.Join(root, hex.EncodeToString(hash[:8]))
	if err := render(projectRoot, request.SourceRef, id, icon); err != nil {
		return GeneratedProject{}, err
	}
	now := time.Now
	if b.Now != nil {
		now = b.Now
	}
	if err := deliveryramp.StampMobileDistribution(filepath.Join(projectRoot, "public"), channel); err != nil {
		return GeneratedProject{}, err
	}
	return GeneratedProject{AppName: id.Name, VersionName: id.Version, VersionCode: id.Build, Branded: icon != nil, ProjectPath: projectRoot, SourceRef: request.SourceRef, BundleID: bundleID, SDK: sdk, GeneratedAt: now().UTC()}, nil
}

// Build generates the project and reports an explicit unavailable error until
// a macOS node provides xcodebuild. It never fabricates an Apple artifact.
func (b Builder) Build(ctx context.Context, request deliveryramp.BuildRequest) (deliveryramp.Artifact, error) {
	generated, err := b.Generate(ctx, request)
	if err != nil {
		return deliveryramp.Artifact{}, err
	}
	goos := b.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	if goos != "darwin" {
		return deliveryramp.Artifact{}, UnavailableError{MissingCapability: "macOS xcodebuild host", NextAction: "register a macOS bridge node and run the generated project there"}
	}
	run := b.Run
	if run == nil {
		run = func(ctx context.Context, name string, args ...string) ([]byte, error) {
			return exec.CommandContext(ctx, name, args...).CombinedOutput()
		}
	}
	if request.Parameters["store_prep"] != "true" {
		return deliveryramp.Artifact{}, fmt.Errorf("IPA export requires store_prep=true and a complete store identity")
	}
	return archive(ctx, run, generated, request.Parameters["team_id"])
}

func copyDir(dst, src string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return os.MkdirAll(dst, 0o755)
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode().Perm())
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, in)
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
}

func digest(root string) (string, error) {
	h := sha256.New()
	var paths []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			if !info.Mode().IsRegular() {
				return fmt.Errorf("web assets must be regular files: %s", path)
			}
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return relErr
			}
			paths = append(paths, rel)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(paths)
	for _, rel := range paths {
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			return "", err
		}
		_, _ = h.Write([]byte(rel))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write(data)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func validBundleID(value string) bool {
	parts := strings.Split(value, ".")
	if len(parts) < 3 {
		return false
	}
	for _, part := range parts {
		if part == "" {
			return false
		}
		for _, r := range part {
			if !(r == '-' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
				return false
			}
		}
	}
	return true
}
