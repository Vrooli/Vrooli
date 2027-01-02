package nodebundle

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	repocontract "github.com/vrooli/repo-contract-go"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
	setupcontract "github.com/vrooli/vrooli/packages/setup-contract"
)

// WriteRuntimeInfo consumes the already-built target. The index is then
// authenticated by the same release signature as the files it describes.
func WriteRuntimeInfo(root, out, version string, target Target) error {
	if !publicbundle.RuntimeTarget(target) {
		return errors.New("unsupported runtime target")
	}
	if version == "" {
		version = "unversioned"
	}
	info := publicbundle.RuntimeInfo{
		SchemaVersion: publicbundle.RuntimeSchema, Target: target, Version: version,
		Profile: setupcontract.ProfileMinimal, Assets: map[string]publicbundle.RuntimeAsset{}, Documents: map[string][]byte{},
	}
	digests := map[string]string{}
	for _, f := range publicbundle.RuntimeFiles(target) {
		path := filepath.Join(out, f.Asset)
		stat, err := os.Lstat(path)
		if err != nil || !stat.Mode().IsRegular() {
			return fmt.Errorf("missing or redirected runtime asset %s", f.Asset)
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		hash := sha256.New()
		count, readErr := io.Copy(hash, file)
		if err := errors.Join(readErr, file.Close()); err != nil {
			return err
		}
		digest := fmt.Sprintf("%x", hash.Sum(nil))
		info.Assets[f.Asset] = publicbundle.RuntimeAsset{Bytes: count, SHA256: digest}
		digests[f.Asset] = digest
	}
	for _, name := range publicbundle.RuntimeDocuments() {
		doc, err := runtimeDocument(root, name)
		if err != nil {
			return fmt.Errorf("prepare runtime contract %s: %w", name, err)
		}
		info.Documents[name] = doc
	}
	raw, err := json.Marshal(info)
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if _, err := publicbundle.ReadRuntimeInfo(raw, target, version, digests); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, publicbundle.RuntimeAssetName(target)), raw, 0644)
}

func runtimeDocument(root, name string) ([]byte, error) {
	path := filepath.Join(root, filepath.FromSlash(name))
	stat, err := os.Lstat(path)
	if err != nil || !stat.Mode().IsRegular() || stat.Size() > publicbundle.MaxRuntimeInfoBytes {
		return nil, errors.New("missing, redirected or oversized public manifest")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	service, _ := repocontract.ScenarioServiceManifestRel("")
	bridgeService, _ := repocontract.ScenarioWellKnownRepoRel("", "vrooli-bridge", repocontract.ScenarioPathService)
	switch name {
	case ".vrooli/repo-contract.json":
		// A runtime is identified by its public contracts. Never stage an
		// empty checkout or invent a Go module to pass source discovery.
		cli, _ := repocontract.ScenarioCLIManifestRel("")
		doc["root"], err = json.Marshal(map[string]any{"markers": map[string][]string{
			"required_dirs":  {".vrooli", "cli", "scenarios"},
			"required_files": {cli, ".vrooli/schemas/cli-manifest.schema.json"},
		}})
		if err != nil {
			return nil, err
		}
	case service:
		doc = projectDocument(doc, "version", "service", "hostTools", "hostSafeguards")
	case bridgeService:
		doc = projectDocument(doc, "version", "service", "cli")
	default:
		return raw, nil
	}
	return json.Marshal(doc)
}

func projectDocument(doc map[string]json.RawMessage, fields ...string) map[string]json.RawMessage {
	result := make(map[string]json.RawMessage, len(fields))
	for _, field := range fields {
		if data, ok := doc[field]; ok {
			result[field] = data
		}
	}
	return result
}
