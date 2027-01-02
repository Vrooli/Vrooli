package media

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
)

func Blob(ctx context.Context, core *cliapp.ScenarioApp, ref string, limit int64) ([]byte, error) {
	if ref == "" {
		return nil, fmt.Errorf("missing result reference")
	}
	client, base := cliapp.NewConnectHTTPClient(core)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/api/v1/blobs/"+ref, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download result: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download result failed (%d)", resp.StatusCode)
	}
	data, err := payload(resp.Body, limit)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("result is empty")
	}
	return data, nil
}

func Save(core *cliapp.ScenarioApp, ref, path string) error {
	data, err := Blob(context.Background(), core, ref, 0)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		return fmt.Errorf("write output %q: %w", path, err)
	}
	return nil
}
