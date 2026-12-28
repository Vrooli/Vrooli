package releases

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	repocontract "github.com/vrooli/repo-contract-go"
)

// CloudStagingDestination binds the Web Console-owned template and DM spend
// policy into a destination revision. No provider credentials enter the UI.
func CloudStagingDestination(profileRevision, region string) (DestinationRevision, string, error) {
	var empty DestinationRevision
	policy, err := A2CloudAcquirePlan(region, "preview")
	if err != nil {
		return empty, "", err
	}
	root, err := repocontract.ResolveRepoRoot()
	if err != nil {
		return empty, "", err
	}
	dir, err := repocontract.ResolveScenarioPath(root, "web-console")
	if err != nil {
		return empty, "", err
	}
	body, err := os.ReadFile(filepath.Join(dir, "api", "staging_profile.json"))
	if err != nil {
		return empty, "", fmt.Errorf("Web Console staging template unavailable")
	}
	var source struct {
		ID       string          `json:"id"`
		Manifest json.RawMessage `json:"cloud_manifest_template"`
	}
	if json.Unmarshal(body, &source) != nil || source.ID != CloudA2ProfileID || validateAcquireManifest(StartRequest{CloudManifest: source.Manifest}) != nil {
		return empty, "", fmt.Errorf("invalid Web Console staging template")
	}
	encoded, err := json.Marshal(source.Manifest)
	if err != nil {
		return empty, "", err
	}
	config, err := json.Marshal([]any{profileRevision, policy, source.Manifest})
	if err != nil {
		return empty, "", err
	}
	return DestinationRevision{Kind: "cloud-provision", DestinationID: "staging.vrooli.com/" + policy.Region, ConfigurationDigest: fmt.Sprintf("sha256:%x", sha256.Sum256(config)), Channel: "staging"}, string(encoded), nil
}
