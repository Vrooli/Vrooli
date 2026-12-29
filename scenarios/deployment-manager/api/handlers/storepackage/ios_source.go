package storepackage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"deployment-manager/internal/storepackage"
	repocontract "github.com/vrooli/repo-contract-go"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

var appleTeam = regexp.MustCompile(`^[A-Z0-9]{10}$`)
var appleBundle = regexp.MustCompile(`^[A-Za-z0-9-]+(\.[A-Za-z0-9-]+){2,}$`)

func iosSource(app string) (string, error) {
	root, err := repocontract.ResolveRepoRoot()
	if err != nil {
		return "", err
	}
	dir := repocontract.ScenarioRoot(root, app)
	path := filepath.Join(dir, "ui", "dist")
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil || real != filepath.Join(resolved, "ui", "dist") {
		return "", errors.New("unexpected web bundle location")
	}
	return real, nil
}

func mobileRequest(dir string, id storepackage.IOSIdentity) ramp.BuildRequest {
	return ramp.BuildRequest{SourceRef: dir, Parameters: map[string]string{
		"store_prep": "true", "distribution": "apple-store", "team_id": id.Team, "bundle_id": id.Bundle, "app_name": id.Name, "version_code": id.Code, "version_name": id.Version,
	}}
}

func validateIdentity(id storepackage.IOSIdentity) error {
	if !appleTeam.MatchString(id.Team) {
		return errors.New("Enter the 10-character Apple team ID.")
	}
	if len(id.Bundle) > 255 || !appleBundle.MatchString(id.Bundle) {
		return errors.New("Enter the registered reverse-domain bundle ID.")
	}
	if strings.TrimSpace(id.Name) != id.Name || len(id.Name) > 128 || strings.Contains(id.Name, "$(") || strings.Contains(id.Name, "${") {
		return errors.New("Check the app display name.")
	}
	return nil
}

// Snapshot the exact regular files before approval and again on export.
// Signing receives a private copy, never a caller-selected path or live dist.
func (host appleHost) snapshot(ctx context.Context, app, dir string, id storepackage.IOSIdentity, signer storepackage.Signer) (storepackage.IOSPlan, error) {
	var plan storepackage.IOSPlan
	if err := validateIdentity(id); err != nil {
		return plan, err
	}
	source := host.source
	if source == nil {
		source = iosSource
	}
	path, err := source(app)
	if err != nil {
		return plan, errors.New("Build the app’s ui/dist web bundle first.")
	}
	plan = storepackage.IOSPlan{IOSIdentity: id, Signer: signer.Fingerprint, SignerRevision: signer.Revision}
	plan.Source, plan.Icon, err = snapshotFiles(ctx, path, dir)
	if err != nil {
		return plan, errors.New("Check ui/dist for unreadable files or symbolic links.")
	}
	_, err = ramp.MobileIdentity(mobileRequest(dir, id), "bundle_id")
	return plan, err
}

func snapshotFiles(ctx context.Context, source, dest string) (string, string, error) {
	root, err := os.OpenRoot(source)
	if err != nil {
		return "", "", err
	}
	defer root.Close()
	tree := sha256.New()
	icon := ""
	err = fs.WalkDir(root.FS(), ".", func(rel string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if entry.IsDir() {
			if dest == "" {
				return nil
			}
			return os.MkdirAll(filepath.Join(dest, rel), 0700)
		}
		if !entry.Type().IsRegular() {
			return errors.New("unexpected web asset")
		}
		sum, err := copyAsset(root, rel, dest)
		if err != nil {
			return err
		}
		if rel == "mobile-icon.png" {
			icon = sum
		}
		fmt.Fprintf(tree, "%s\x00%s\n", rel, sum)
		return nil
	})
	return hex.EncodeToString(tree.Sum(nil)), icon, err
}

func copyAsset(root *os.Root, rel, dest string) (string, error) {
	src, err := root.Open(rel)
	if err != nil {
		return "", err
	}
	defer src.Close()
	hash := sha256.New()
	if dest == "" {
		_, err = io.Copy(hash, src)
		return hex.EncodeToString(hash.Sum(nil)), err
	}
	out, err := os.OpenFile(filepath.Join(dest, rel), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	_, err = io.Copy(io.MultiWriter(out, hash), src)
	closeErr := out.Close()
	return hex.EncodeToString(hash.Sum(nil)), errors.Join(err, closeErr)
}
