package models

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type writingBase struct {
	ID    string `json:"id"`
	Model string `json:"model"`
	pin   map[string]any
}

// Only reviewed, locally acquired text checkpoints can become training bases.
// Forge rehashes all files against the acquisition receipt before creating a job.
func writingBases() []writingBase {
	bases := []writingBase{}
	if !filepath.IsAbs(forgeRoot()) {
		return bases
	}
	root := filepath.Join(forgeRoot(), "models")
	dirs, _ := os.ReadDir(root)
	for _, dir := range dirs {
		if !dir.IsDir() || !resourceID.MatchString(dir.Name()) {
			continue
		}
		base, err := loadBase(filepath.Join(root, dir.Name()))
		if err == nil {
			bases = append(bases, base)
		}
	}
	return bases
}

type acquisition struct {
	Repo     string
	Revision string `json:"resolved_revision"`
	Files    []struct {
		Path   string
		SHA256 string
		Bytes  int64
	}
}

func loadBase(dir string) (writingBase, error) {
	var receipt acquisition
	var rights struct{ License, Classification, Reviewed string }
	var config struct{ Architectures []string }
	invalid := errors.New("missing reviewed local causal language model")

	if readModelMetadata(dir, "acquisition-receipt.json", &receipt) == nil || readModelMetadata(dir, "config.json", &config) == nil || len(config.Architectures) == 0 || !strings.HasSuffix(config.Architectures[0], "ForCausalLM") {
		return writingBase{}, invalid
	}
	data := readModelMetadata(dir, "rights.json", &rights)
	if data == nil || rights.Classification != "unrestricted" || rights.Reviewed == "" || rights.License == "" {
		return writingBase{}, invalid
	}
	rp := map[string]any{"ref": filepath.Join(dir, "rights.json"), "sha256": fmt.Sprintf("%x", sha256.Sum256(data)), "license": rights.License, "classification": rights.Classification, "uses": []string{"model_training", "local_inference"}}
	files := receipt.localFiles(dir)
	if len(files) == 0 {
		return writingBase{}, invalid
	}
	return writingBase{filepath.Base(dir), receipt.Repo, map[string]any{"model_id": receipt.Repo, "revision": receipt.Revision, "source": "file://" + dir, "format": "safetensors", "files": files, "rights": rp}}, nil
}

func readModelMetadata(dir, name string, target any) []byte {
	path, ok := safeManifestPath(filepath.Join(dir, name), dir)
	if !ok {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, target) != nil {
		return nil
	}
	return data
}

func (receipt acquisition) localFiles(dir string) []object {
	files := []map[string]any{}
	hasWeights := false
	for _, f := range receipt.Files {
		path, ok := safeManifestPath(f.Path, dir)
		if !ok || path != f.Path {
			return nil
		}
		hasWeights = hasWeights || strings.HasSuffix(path, ".safetensors")
		files = append(files, map[string]any{"path": path, "sha256": f.SHA256, "bytes": f.Bytes})
	}
	if !hasWeights {
		return nil
	}
	// Forge uses the first step input as the evaluation identity. Acquisition
	// receipts often list LICENSE first. Keep the weight shards first in
	// receipt order, followed by the rest of the verified files.
	isWeight := func(index int) bool { return strings.HasSuffix(files[index]["path"].(string), ".safetensors") }
	sort.SliceStable(files, func(i, j int) bool { return isWeight(i) && !isWeight(j) })
	return files
}
