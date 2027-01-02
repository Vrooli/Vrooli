package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// DesktopConnectorEndpoint observes the bundled listener without starting it.
// An empty result means the runtime has no ready connector.
func DesktopConnectorEndpoint(ctx context.Context) (string, error) {
	return desktopConnector(ctx, http.MethodGet)
}

// StartDesktopConnector is only for an explicit, policy-checked grant.
func StartDesktopConnector(ctx context.Context) (string, error) {
	return desktopConnector(ctx, http.MethodPost)
}

func desktopConnector(ctx context.Context, method string) (string, error) {
	u, err := desktopRuntimeURL()
	if err != nil {
		return "", err
	}
	u.Path = "/managed-connector"
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	resp, err := runtimeRequest(ctx, method, u)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("desktop connector unavailable (HTTP %d)", resp.StatusCode)
	}
	var result struct {
		Port *int `json:"port"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1024)).Decode(&result); err != nil || result.Port == nil || *result.Port < 0 || *result.Port > 65535 {
		return "", errors.New("invalid desktop connector port")
	}
	if *result.Port == 0 {
		if method == http.MethodGet {
			return "", nil
		}
		return "", errors.New("desktop connector failed to become ready")
	}
	return fmt.Sprintf("http://127.0.0.1:%d", *result.Port), nil
}
