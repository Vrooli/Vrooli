package control

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/scenarios/device-control/flowbundle"
)

type flowEvidenceRef struct {
	ID        string `json:"id"`
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"size_bytes"`
}

// writeFlowBundle collects the result's retained evidence from the local API
// and writes one bounded bundle for a remote dispatcher. Any missing or
// corrupt evidence fails the command before an artifact is published.
func writeFlowBundle(ctx cliapp.RunContext, core *cliapp.ScenarioApp, result []byte, output string) error {
	var envelope struct {
		Evidence []flowEvidenceRef `json:"evidence"`
	}
	if err := json.Unmarshal(result, &envelope); err != nil {
		return fmt.Errorf("parse flow result for evidence bundle: %w", err)
	}
	seen := make(map[string]bool, len(envelope.Evidence))
	files := make([]flowbundle.EvidenceFile, 0, len(envelope.Evidence))
	cleanup := make([]string, 0, len(envelope.Evidence))
	defer func() {
		for _, path := range cleanup {
			_ = os.Remove(path)
		}
	}()
	for _, ref := range envelope.Evidence {
		if !flowbundle.ValidEvidenceID(ref.ID) {
			return fmt.Errorf("flow result contains invalid evidence id %q", ref.ID)
		}
		if seen[ref.ID] {
			return fmt.Errorf("flow result contains duplicate evidence id %q", ref.ID)
		}
		seen[ref.ID] = true
		file, err := os.CreateTemp("", "device-control-flow-evidence-*")
		if err != nil {
			return fmt.Errorf("create evidence scratch file: %w", err)
		}
		path := file.Name()
		cleanup = append(cleanup, path)
		hash := sha256.New()
		downloadCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		written, downloadErr := core.APIClient.DownloadTo(downloadCtx, core.APIPath("/evidence/"+url.PathEscape(ref.ID)), io.MultiWriter(file, hash))
		cancel()
		closeErr := file.Close()
		if downloadErr != nil {
			return fmt.Errorf("download evidence %q: %w", ref.ID, downloadErr)
		}
		if closeErr != nil {
			return fmt.Errorf("close evidence %q: %w", ref.ID, closeErr)
		}
		if ref.SizeBytes > 0 && written != ref.SizeBytes {
			return fmt.Errorf("evidence %q size is %d bytes, result declared %d", ref.ID, written, ref.SizeBytes)
		}
		if expected := strings.ToLower(strings.TrimSpace(ref.SHA256)); expected != "" && expected != hex.EncodeToString(hash.Sum(nil)) {
			return fmt.Errorf("evidence %q digest does not match the flow result", ref.ID)
		}
		files = append(files, flowbundle.EvidenceFile{ID: ref.ID, Path: path})
	}
	if err := writeAtomicFile(output, func(w io.Writer) error {
		return flowbundle.WriteFiles(w, result, files)
	}); err != nil {
		return fmt.Errorf("write flow bundle: %w", err)
	}
	return nil
}

func writeAtomicFile(path string, write func(io.Writer) error) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("output path is required")
	}
	dir := filepath.Dir(path)
	file, err := os.CreateTemp(dir, ".flow-bundle-*")
	if err != nil {
		return err
	}
	temp := file.Name()
	defer func() { _ = os.Remove(temp) }()
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return err
	}
	writeErr := write(file)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(temp, path)
}
