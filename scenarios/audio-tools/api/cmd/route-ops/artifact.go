package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"audio-tools/internal/catalog"
	repocontract "github.com/vrooli/repo-contract-go"
)

type resourceManifest struct {
	Service struct {
		Artifact struct {
			Version string `json:"version"`
			Bundle  string `json:"bundle_artifact"`
		} `json:"artifact"`
		Data []struct {
			Name        string `json:"name"`
			Path        string `json:"path"`
			Acquisition struct {
				Targets []struct {
					SHA256         string `json:"sha256"`
					ArtifactSHA256 string `json:"artifact_sha256"`
					Archive        string `json:"archive"`
				} `json:"targets"`
			} `json:"acquisition"`
		} `json:"data_artifacts"`
	} `json:"managed_service"`
}

func (p *hostProbe) manifest(resource string) (resourceManifest, error) {
	var doc resourceManifest
	if p.root == "" {
		return doc, errors.New("repository root unavailable")
	}
	path, err := repocontract.ResolveResourceFile(p.root, resource, "manifest")
	if err != nil {
		return doc, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return doc, errors.New("resource manifest unreadable")
	}
	if json.Unmarshal(raw, &doc) != nil {
		return doc, errors.New("resource manifest invalid")
	}
	return doc, nil
}

type stagedWeights struct{ path, digest string }

func (w stagedWeights) verify(actual string) error {
	if w.digest == "" {
		return errors.New("recording requires an unambiguous Whisper model checksum")
	}
	if !strings.EqualFold(w.digest, actual) {
		return errors.New("measured Whisper weights differ from the declared artifact")
	}
	return nil
}

func (p *hostProbe) stagedArtifact(a *catalog.Artifact, modelsDir string) (stagedWeights, error) {
	if a == nil {
		return stagedWeights{}, errors.New("no declared artifact")
	}
	doc, err := p.manifest(a.Resource)
	if err != nil {
		return stagedWeights{}, err
	}
	for _, item := range doc.Service.Data {
		if item.Name != a.Name {
			continue
		}
		if !filepath.IsLocal(item.Path) || filepath.Clean(item.Path) == "." {
			return stagedWeights{}, errors.New("invalid artifact path")
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return stagedWeights{}, err
		}
		paths := artifactCandidates(home, a.Resource, item.Path)
		if modelsDir != "" {
			rel, err := filepath.Rel("models", item.Path)
			if err != nil || !filepath.IsLocal(rel) {
				return stagedWeights{}, errors.New("expected an artifact below models")
			}
			paths = []string{filepath.Join(modelsDir, rel)}
		}
		for _, path := range paths {
			if st, err := os.Stat(path); err == nil && st.Mode().IsRegular() && st.Size() > 0 {
				w := stagedWeights{path: path}
				if len(item.Acquisition.Targets) == 1 {
					t := item.Acquisition.Targets[0]
					w.digest = t.ArtifactSHA256
					if w.digest == "" && (t.Archive == "" || t.Archive == "none") {
						w.digest = t.SHA256
					}
				}
				return w, nil
			}
		}
		return stagedWeights{}, fmt.Errorf("artifact file not staged: %s", item.Path)
	}
	return stagedWeights{}, fmt.Errorf("artifact %s not declared", a.Name)
}

type whisperRuntime struct {
	bin string
	env []string
}

// The control plane selects the host build. OCI entry paths are rooted inside
// the staged bundle, while archive entry paths are already relative.
func (p *hostProbe) whisperRuntime() (whisperRuntime, error) {
	var result whisperRuntime
	doc, err := p.manifest("whisper")
	if err != nil {
		return result, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), p.client.Timeout)
	defer cancel()
	raw, err := p.plane.Run(ctx, "resource", "acquisition", "explain", "whisper", "--json")
	if err != nil {
		return result, fmt.Errorf("resolve whisper runtime: %w", err)
	}
	var selection struct {
		Resource    string
		Resolution  struct{ Selected *int }
		Acquisition struct {
			Targets []struct {
				Bin string            `json:"bin_path"`
				Env map[string]string `json:"runtime_env"`
			}
		}
	}
	if json.Unmarshal(raw, &selection) != nil || selection.Resource != "whisper" || selection.Resolution.Selected == nil {
		return result, errors.New("invalid whisper acquisition response")
	}
	index := *selection.Resolution.Selected
	if index < 0 || index >= len(selection.Acquisition.Targets) {
		return result, errors.New("no whisper build for this host")
	}
	target := selection.Acquisition.Targets[index]
	entry := filepath.FromSlash(strings.TrimPrefix(target.Bin, "/"))
	artifact := doc.Service.Artifact
	bundle := strings.NewReplacer("${os}", runtime.GOOS, "${arch}", runtime.GOARCH).Replace(artifact.Bundle)
	if !filepath.IsLocal(entry) || !filepath.IsLocal(artifact.Version) || !filepath.IsLocal(bundle) {
		return result, errors.New("invalid whisper runtime location")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return result, err
	}
	root, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyArtifacts)
	if err != nil {
		return result, err
	}
	dir := filepath.Join(root, "whisper", artifact.Version, bundle)
	result.bin = filepath.Join(dir, entry)
	for k, v := range target.Env {
		result.env = append(result.env, k+"="+strings.ReplaceAll(v, "${RESOURCE_ARTIFACT_DIR}", dir))
	}
	return result, nil
}
