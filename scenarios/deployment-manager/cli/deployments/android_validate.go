package deployments

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"deployment-manager/cli/cmdutil"
	"github.com/vrooli/cli-core/cliutil"
)

// AndroidValidate sends one immutable Android artifact through the
// scenario-to-android physical-device journey and waits through short status
// requests for the Deployment Manager evidence receipt.
func (c *Commands) AndroidValidate(args []string) error {
	fs := flag.NewFlagSet("android-validate", flag.ContinueOnError)
	profile := fs.String("profile", "", "deployment profile ID (required)")
	commit := fs.String("commit", "", "full source git commit hash (required)")
	artifactRef := fs.String("artifact-ref", "", "scenario-to-android immutable artifact ref (required)")
	targetID := fs.String("target", "", "exact physical Android target; omitted when exactly one is available")
	format := fs.String("format", "", "output format (json)")
	timeout := fs.Duration("timeout", 20*time.Minute, "maximum time to wait for device validation")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: deployment-manager android-validate --profile ID --commit SHA --artifact-ref REF [--target DEVICE_ID]\n")
		fs.PrintDefaults()
	}
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	if strings.TrimSpace(*profile) == "" || strings.TrimSpace(*commit) == "" || strings.TrimSpace(*artifactRef) == "" {
		fs.Usage()
		return errors.New("--profile, --commit, and --artifact-ref are required")
	}
	if c.api == nil {
		return errors.New("deployment-manager API client is unavailable")
	}
	payload := map[string]string{"profile_id": strings.TrimSpace(*profile), "git_commit_hash": strings.TrimSpace(*commit), "artifact_ref": strings.TrimSpace(*artifactRef)}
	if strings.TrimSpace(*targetID) != "" {
		payload["target_id"] = strings.TrimSpace(*targetID)
	}
	body, err := c.api.Request("POST", "/api/v1/android/validate", url.Values{}, payload)
	if err != nil {
		return fmt.Errorf("Android deployment validation failed: %w", err)
	}
	var accepted androidIdentity
	if err := json.Unmarshal(body, &accepted); err != nil || !accepted.matches(payload) {
		return errors.New("deployment-manager returned an incomplete or mismatched Android validation identity")
	}
	return c.waitForAndroid(accepted, *format, *timeout)
}

// Keep the selected device and immutable bytes bound to the original request
// across every poll, including when the producer selected the sole device.
type androidIdentity struct {
	RunID    string `json:"run_id"`
	Profile  string `json:"profile_id"`
	Commit   string `json:"git_commit_hash"`
	Artifact string `json:"artifact_ref"`
	Digest   string `json:"artifact_digest"`
	Target   string `json:"target_id"`
	Matrix   string `json:"matrix_id"`
	Scenario string `json:"scenario"`
}

func (id androidIdentity) matches(request map[string]string) bool {
	return id.RunID != "" && id.Matrix != "" && id.Scenario != "" && id.Digest != "" && id.Target != "" &&
		id.Profile == request["profile_id"] && id.Commit == request["git_commit_hash"] && id.Artifact == request["artifact_ref"] &&
		(request["target_id"] == "" || id.Target == request["target_id"])
}

func (id androidIdentity) outcome(status []byte) (bool, error) {
	var result struct {
		androidIdentity
		State      string `json:"state"`
		GatePassed bool   `json:"gate_passed"`
		Confirmed  *bool  `json:"receipt_confirmed"`
	}
	if err := json.Unmarshal(status, &result); err != nil {
		return false, fmt.Errorf("decode Android validation status: %w", err)
	}
	if result.androidIdentity != id {
		return false, errors.New("Android validation identity changed while waiting for a receipt")
	}
	if result.Confirmed == nil {
		return false, errors.New("deployment-manager did not supply an Android receipt decision")
	}
	if !*result.Confirmed {
		return false, nil
	}
	if result.State != "completed" || !result.GatePassed {
		return true, fmt.Errorf("Android validation run %s did not pass its release gate", id.RunID)
	}
	return true, nil
}

func (c *Commands) waitForAndroid(accepted androidIdentity, format string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		status, err := c.api.Get("/api/v1/android/validate/"+url.PathEscape(accepted.RunID), nil)
		if err != nil {
			return fmt.Errorf("Android validation run %s did not produce a confirmed evidence receipt: %w", accepted.RunID, err)
		}
		done, err := accepted.outcome(status)
		if done {
			cmdutil.PrintByFormat(format, status)
		}
		if done || err != nil {
			return err
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return fmt.Errorf("Android validation run %s is still running or waiting for its evidence receipt; inspect it with scenario-to-android android matrix-get %s", accepted.RunID, accepted.RunID)
		}
		time.Sleep(min(remaining, 3*time.Second))
	}
}
