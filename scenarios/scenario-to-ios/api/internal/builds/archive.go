package builds

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

func archive(ctx context.Context, run RunCommand, generated GeneratedProject, team string) (ramp.Artifact, error) {
	if !regexp.MustCompile(`^[A-Z0-9]{10}$`).MatchString(team) {
		return ramp.Artifact{}, UnavailableError{MissingCapability: "Apple developer team", NextAction: "supply team_id on a provisioned macOS host"}
	}
	ios := filepath.Join(generated.ProjectPath, "ios")
	work, err := os.MkdirTemp(ios, "archive-")
	if err != nil {
		return ramp.Artifact{}, err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(work)
		}
	}()
	project := filepath.Join(ios, "App.xcodeproj")
	bundle := filepath.Join(work, "App.xcarchive")
	export := filepath.Join(work, "export")
	if _, err := run(ctx, "xcodebuild", "-project", project, "-scheme", "App", "-configuration", "Release", "-destination", "generic/platform=iOS", "-archivePath", bundle, "DEVELOPMENT_TEAM="+team, "archive"); err != nil {
		return ramp.Artifact{}, fmt.Errorf("archive iOS project: %w", err)
	}
	if _, err := run(ctx, "xcodebuild", "-exportArchive", "-archivePath", bundle, "-exportPath", export, "-exportOptionsPlist", filepath.Join(ios, "ExportOptions.plist")); err != nil {
		return ramp.Artifact{}, fmt.Errorf("export iOS archive: %w", err)
	}
	path := filepath.Join(export, "App.ipa")
	hash, err := inspectIPA(path)
	if err != nil {
		return ramp.Artifact{}, err
	}
	keep = true
	return ramp.Artifact{ImmutableRef: "ios-build:sha256:" + hash, Kind: "ipa", LocalPath: path, Metadata: map[string]string{"sdk": strconv.Itoa(generated.SDK), "bundle_id": generated.BundleID, "app_name": generated.AppName, "sha256": hash, "version_name": generated.VersionName, "version_code": generated.VersionCode}, CreatedAt: time.Now().UTC()}, nil
}

func inspectIPA(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("missing exported IPA: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("invalid exported IPA")
	}
	z, err := zip.NewReader(file, info.Size())
	if err != nil {
		return "", fmt.Errorf("invalid IPA: %w", err)
	}
	for _, name := range []string{"App", "Info.plist", "_CodeSignature/CodeResources", "public/index.html"} {
		entry, err := z.Open("Payload/App.app/" + name)
		if err != nil {
			return "", fmt.Errorf("IPA missing %s", name)
		}
		n, err := io.Copy(io.Discard, entry)
		_ = entry.Close()
		if err != nil || n == 0 {
			return "", fmt.Errorf("IPA contains incomplete %s", name)
		}
	}
	h := sha256.New()
	if _, err = io.Copy(h, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
