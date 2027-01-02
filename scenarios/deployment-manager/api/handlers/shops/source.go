package shops

import (
	"context"
	"encoding/hex"
	"errors"
	"net/http"
	"os/exec"
	"strings"
	"time"

	"deployment-manager/shared"
	repocontract "github.com/vrooli/repo-contract-go"
)

// Resolve HEAD once, on explicit request. The builder only receives a pinned
// commit. A caller cannot select a filesystem path or a mutable ref here.
func committedSource(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	root, err := repocontract.ResolveRepoRoot()
	if err == nil {
		if commit, err := sourceAtHead(root); err == nil {
			shared.JSONOK(w, map[string]string{"commit": commit})
			return
		}
	}
	shared.JSONError(w, "The server has no readable Git checkout. Paste the full commit ID to continue.", http.StatusServiceUnavailable)
}

func sourceAtHead(root string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "--no-replace-objects", "rev-parse", "--verify", "HEAD^{commit}")
	cmd.Dir = root
	data, err := cmd.Output()
	if err != nil {
		return "", err
	}
	value := strings.TrimSpace(string(data))
	if _, err := hex.DecodeString(value); err != nil || len(value) != 40 {
		return "", errors.New("expected a full commit ID")
	}
	return value, nil
}
