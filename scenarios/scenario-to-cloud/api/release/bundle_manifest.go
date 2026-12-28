package release

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"scenario-to-cloud/domain"
)

// ReadBundleCloudManifest reads only the fixed manifest entry from the
// already-verified release archive. It never extracts arbitrary archive paths.
func ReadBundleCloudManifest(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return "", err
	}
	defer zr.Close()
	tr := tar.NewReader(zr)
	const target = ".vrooli/cloud/manifest.json"
	var result string
	found := false
	for {
		h, nextErr := tr.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			return "", nextErr
		}
		if h.Name != target {
			continue
		}
		if found {
			return "", fmt.Errorf("duplicate %s entries", target)
		}
		if h.Typeflag != tar.TypeReg || h.Size <= 0 || h.Size > 1<<20 {
			return "", fmt.Errorf("cloud manifest entry has invalid type or size")
		}
		data, readErr := io.ReadAll(io.LimitReader(tr, (1<<20)+1))
		if readErr != nil {
			return "", readErr
		}
		if len(data) > 1<<20 {
			return "", fmt.Errorf("cloud manifest exceeds size limit")
		}
		result, found = string(data), true
	}
	if !found {
		return "", fmt.Errorf("%s is missing", target)
	}
	return result, nil
}

// ResolveRootScenario reads the exact bundled manifest, including for releases
// that predate the scenario_id projection. A dependency list cannot attest the
// root app. Cross-check the digest committed to by the release manifest.
func (r Release) ResolveRootScenario() (string, error) {
	raw, err := ReadBundleCloudManifest(r.BundlePath())
	if err != nil {
		return "", err
	}
	var m domain.CloudManifest
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return "", err
	}
	digest, err := ConfigurationDigest(m)
	if err != nil || digest != r.Manifest.ConfigurationDigest || m.Scenario.ID == "" || r.Inputs.ScenarioID != "" && r.Inputs.ScenarioID != m.Scenario.ID {
		return "", fmt.Errorf("root scenario differs from the release configuration")
	}
	return m.Scenario.ID, nil
}
