package vault

import (
	"bytes"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/vrooli/cli-core/cliapp"
	"secrets-manager/cli/internal/support"
)

type envReceipt struct {
	Committed bool `json:"committed"`
	Items     []struct {
		Name string `json:"name"`
		ID   string `json:"id,omitempty"`
	} `json:"items"`
	Redacted bool `json:"redacted"`
}

var referenceID = regexp.MustCompile(`^[a-zA-Z0-9-]+$`)

func redactSource(path string, source []byte, receipt envReceipt) error {
	if !receipt.Committed || len(receipt.Items) == 0 {
		return fmt.Errorf("missing commit confirmation")
	}
	redacted, err := receipt.redactedText(source)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".vault-receipt-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(redacted)
	if err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if !sourceUnchanged(path, source) {
		return fmt.Errorf("source changed during import")
	}
	return os.Rename(tmp.Name(), path)
}

func readPassphrase(in io.Reader) (string, error) {
	data, err := io.ReadAll(io.LimitReader(in, 75))
	if err != nil {
		return "", err
	}
	passphrase := strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
	if len(passphrase) == 0 || len(passphrase) > 72 {
		return "", fmt.Errorf("expected a passphrase of at most 72 bytes")
	}
	return passphrase, nil
}

func runEnvImport(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("vault import-env")
	vault := fs.String("vault", "personal", "Vault identifier")
	path := fs.String("file", "", "Environment file")
	commit := fs.Bool("commit", false, "Save each assignment as a private API key")
	redact := fs.Bool("redact-source", false, "Replace imported assignments with comments after vault verification. This disables file-based consumers.")
	proof := fs.Bool("passphrase-stdin", false, "Read vault passphrase from standard input for commit")
	jsonFlag, format := support.JSONFlags(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	output, err := support.ResolveJSONOutput(*jsonFlag, *format)
	if err != nil {
		return err
	}
	if *path == "" || *commit != *proof || (*redact && !*commit) {
		return fmt.Errorf("provide --file for preview or add --commit --passphrase-stdin to save before optional --redact-source")
	}
	source, err := readEnvSource(*path)
	if err != nil {
		return err
	}
	return importEnv(core, *vault, *path, source, *commit, *redact, output)
}

func readEnvSource(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 256*1024 {
		return nil, fmt.Errorf("expected a regular file up to 256 KiB")
	}
	source, err := os.ReadFile(path)
	if err != nil || !utf8.Valid(source) {
		return nil, fmt.Errorf("expected a readable UTF-8 file")
	}
	return source, nil
}

func importEnv(core *cliapp.ScenarioApp, vault, path string, source []byte, commit, redact, output bool) error {
	body := map[string]any{"source": string(source), "commit": commit}
	if commit {
		passphrase, err := readPassphrase(os.Stdin)
		if err != nil {
			return err
		}
		body["passphrase"] = passphrase
	}
	var result envReceipt
	if err := support.RequestJSON(core, "POST", "/vaults/"+url.PathEscape(vault)+"/imports/env", nil, body, &result); err != nil {
		return fmt.Errorf("vault import failed. Source unchanged")
	}
	if redact {
		if err := redactSource(path, source, result); err != nil {
			return fmt.Errorf("keys stored but source unchanged: %w", err)
		}
		result.Redacted = true
	}
	labels := make([]string, 0, len(result.Items))
	for _, entry := range result.Items {
		labels = append(labels, strings.TrimSpace(entry.Name+" "+entry.ID))
	}
	return support.PrintList(output, result, cliapp.ListReport{Summary: []string{fmt.Sprintf("Saved: %t. Source redacted: %t.", result.Committed, result.Redacted)}, ResultsHeading: "Environment keys", Results: labels})
}

func (receipt envReceipt) redactedText(source []byte) (string, error) {
	lines := strings.Split(string(source), "\n")
	n := 0
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, _, ok := strings.Cut(strings.TrimSpace(strings.TrimPrefix(line, "export ")), "=")
		if !ok || n >= len(receipt.Items) || receipt.Items[n].Name != strings.TrimSpace(name) || !referenceID.MatchString(receipt.Items[n].ID) {
			return "", fmt.Errorf("vault receipt does not match the source")
		}
		lines[i] = "# " + receipt.Items[n].Name + " moved to vault item " + receipt.Items[n].ID
		n++
	}
	if n != len(receipt.Items) {
		return "", fmt.Errorf("unexpected vault receipt")
	}
	return strings.Join(lines, "\n"), nil
}

func sourceUnchanged(path string, source []byte) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(source)) {
		return false
	}
	current, err := os.ReadFile(path)
	return err == nil && bytes.Equal(current, source)
}
