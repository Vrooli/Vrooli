package bundles

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"deployment-manager/internal/releasefiles"
)

// ExpandUIAssets is shared by export and deployment. A peer's distribution
// lives under its own scenario on the host and under peers/<name> in the
// bundle. Never use the primary app as a fallback for a missing peer.
func ExpandUIAssets(manifest *Manifest, scenarioRoot string) error {
	if manifest == nil {
		return nil
	}
	peers := map[string]bool{}
	for _, peer := range manifest.Peers {
		if peer.BundlePolicy == "embed" || peer.BundlePolicy == "either" {
			peers[peer.Scenario] = true
		}
	}
	for _, peer := range manifest.ProgramBindingPeers {
		if peer.BundlePolicy == "embed" || peer.BundlePolicy == "either" {
			peers[peer.Scenario] = true
		}
	}
	for i := range manifest.Services {
		svc := &manifest.Services[i]
		if !strings.EqualFold(svc.Type, "ui-bundle") {
			continue
		}
		owner, prefix := scenarioRoot, ""
		if peer, _, embedded := strings.Cut(svc.ID, "--"); embedded {
			if !peers[peer] || !filepath.IsLocal(peer) || strings.ContainsAny(peer, `/\`) || peer == "." {
				return fmt.Errorf("UI service %s has no embedded owner", svc.ID)
			}
			owner = filepath.Join(filepath.Dir(scenarioRoot), peer)
			info, err := os.Lstat(owner)
			if err != nil || !info.IsDir() {
				return fmt.Errorf("embedded UI %s needs a local scenario directory", svc.ID)
			}
			prefix = "peers/" + peer + "/"
		}
		expected := prefix + "ui/dist"
		if svc.DistRoot != "" && filepath.ToSlash(filepath.Clean(svc.DistRoot)) != expected {
			return fmt.Errorf("UI service %s needs distribution %q", svc.ID, expected)
		}
		entries, err := distribution(owner, prefix)
		if err != nil {
			return fmt.Errorf("UI service %s: %w", svc.ID, err)
		}
		if len(entries) == 0 {
			return fmt.Errorf("UI service %s has no built files in %s", svc.ID, expected)
		}
		svc.Assets = entries
	}
	return nil
}

func distribution(owner, prefix string) ([]Asset, error) {
	root, err := os.OpenRoot(owner)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	dist, err := root.OpenRoot(filepath.Join("ui", "dist"))
	if err != nil {
		return nil, fmt.Errorf("read ui dist: %w", err)
	}
	defer dist.Close()
	var entries []Asset
	err = fs.WalkDir(dist.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		f, err := releasefiles.Regular(dist, filepath.FromSlash(name))
		if err != nil {
			return err
		}
		defer f.Close()
		digest := sha256.New()
		n, err := io.Copy(digest, f)
		if err != nil {
			return err
		}
		entries = append(entries, Asset{Path: prefix + "ui/dist/" + name, SHA256: hex.EncodeToString(digest.Sum(nil)), SizeBytes: n})
		return nil
	})
	return entries, err
}
