package storepackage

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"deployment-manager/internal/storepackage"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

// Reports are references, not a license to read arbitrary host files.
func (host appleHost) openIPA(path string) (*os.File, error) {
	rel, err := filepath.Rel(host.output, path)
	if err != nil || !iosOutput.MatchString(rel) || filepath.Clean(path) != path {
		return nil, errors.New("unexpected export path")
	}
	root, err := os.OpenRoot(host.output)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Lstat(rel)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4<<30 {
		return nil, errors.New("invalid export file")
	}
	return root.Open(rel)
}

func (host appleHost) inspect(ctx context.Context, artifact ramp.Artifact, plan storepackage.IOSPlan, source string) (*storepackage.IOSReceipt, error) {
	f, err := host.openIPA(artifact.LocalPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, f)
	sum := hex.EncodeToString(hash.Sum(nil))
	if err != nil || sum != artifact.Metadata["sha256"] {
		return nil, errors.New("IPA checksum mismatch")
	}
	dest, err := os.MkdirTemp("", "dm-verify-ios-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dest)
	app := filepath.Join(dest, "App.app")
	if err = extractApp(f, size, app); err != nil {
		return nil, err
	}
	if err = host.verify(ctx, app, plan); err != nil {
		return nil, err
	}
	if err = verifyPublicAssets(ctx, source, filepath.Join(app, "public"), plan.Source); err != nil {
		return nil, err
	}
	return &storepackage.IOSReceipt{SHA256: sum, Path: artifact.LocalPath, Bytes: size, Created: artifact.CreatedAt}, nil
}

func extractApp(f *os.File, size int64, dir string) error {
	z, err := zip.NewReader(f, size)
	if err != nil {
		return err
	}
	var total uint64
	for _, file := range z.File {
		rel, ok := strings.CutPrefix(file.Name, "Payload/App.app/")
		if !ok || file.FileInfo().IsDir() {
			continue
		}
		if !filepath.IsLocal(rel) || !file.Mode().IsRegular() || file.UncompressedSize64 > 4<<30-total {
			return errors.New("unsafe IPA entry")
		}
		total += file.UncompressedSize64
		if err = extractFile(file, filepath.Join(dir, rel)); err != nil {
			return err
		}
	}
	return checkBundleFiles(dir)
}

func checkBundleFiles(dir string) error {
	for _, item := range []string{"App", "Info.plist", "_CodeSignature/CodeResources", "public/index.html"} {
		stat, err := os.Stat(filepath.Join(dir, item))
		if err != nil || stat.Size() == 0 {
			return errors.New("incomplete IPA")
		}
	}
	return nil
}

func extractFile(file *zip.File, path string) error {
	if file.UncompressedSize64 > 4<<30 {
		return errors.New("oversized IPA entry")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	in, err := file.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600|file.Mode().Perm()&0100)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, io.LimitReader(in, int64(file.UncompressedSize64)+1))
	return errors.Join(err, out.Close())
}

func verifyPublicAssets(ctx context.Context, source, packaged, approved string) error {
	before, _, err := snapshotFiles(ctx, source, "")
	if err != nil || before != approved {
		return errors.New("staged source no longer matches what was approved")
	}
	if err = ramp.StampMobileDistribution(source, "apple-store"); err != nil {
		return err
	}

	expected, _, err := snapshotFiles(ctx, source, "")
	if err != nil {
		return err
	}
	actual, _, err := snapshotFiles(ctx, packaged, "")
	if err != nil || expected != actual {
		return errors.New("the embedded web app differs from the reviewed bundle")
	}
	return nil
}

func verifyAppleSignature(ctx context.Context, app string, plan storepackage.IOSPlan) error {
	// The owner checks structure. Confirm the actual signed application and
	// certificate independently before attributing this export to the team.
	// Use the private extraction directory as the working directory. Archive
	// names, team identifiers and approved inputs never become command options.
	if filepath.Base(app) != "App.app" {
		return errors.New("unexpected app directory")
	}
	dir := filepath.Dir(app)
	check, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	verify := exec.CommandContext(check, "/usr/bin/codesign", "--verify", "--deep", "--strict", "-R=anchor apple generic", "./App.app")
	verify.Dir = dir
	if err := verify.Run(); err != nil {
		return err
	}
	extract := exec.CommandContext(check, "/usr/bin/codesign", "--display", "--extract-certificates=cert", "./App.app")
	extract.Dir = dir
	if err := extract.Run(); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	der, err := root.ReadFile("cert0")
	if err != nil {
		return err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(der)) != plan.Signer || !slices.Contains(cert.Subject.OrganizationalUnit, plan.Team) {
		return errors.New("wrong signing certificate")
	}
	read := exec.CommandContext(check, "/usr/bin/plutil", "-convert", "json", "-o", "-", "./App.app/Info.plist")
	read.Dir = dir
	data, err := read.Output()
	var info map[string]any
	if err != nil || json.Unmarshal(data, &info) != nil {
		return errors.New("unreadable bundle metadata")
	}
	return checkAppleIdentity(info, plan)
}

func checkAppleIdentity(info map[string]any, plan storepackage.IOSPlan) error {
	for field, want := range map[string]string{"CFBundleIdentifier": plan.Bundle, "CFBundleShortVersionString": plan.Version, "CFBundleVersion": plan.Code, "CFBundleDisplayName": plan.Name} {
		if info[field] != want {
			return errors.New("wrong bundle identity")
		}
	}
	return nil
}
