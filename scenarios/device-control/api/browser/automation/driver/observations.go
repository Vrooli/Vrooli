package driver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// Browser session observation modalities. They mirror the console and network
// device modalities, but are read from the Playwright driver's own session page
// through a bounded CDP session owned by the driver. No raw CDP endpoint or
// handle is ever exposed to the browser API caller.
const (
	ObservationModalityConsole = "console"
	ObservationModalityNetwork = "network"
)

// Max driver observation line. Each projected event is bounded by the driver,
// and the default scanner limit protects the API from a malformed response.
const maxSessionObservationLine = 1 << 20

// SessionObservation is one projected CDP event streamed by the driver.
type SessionObservation struct {
	Modality string          `json:"modality"`
	Kind     string          `json:"kind"`
	Data     json.RawMessage `json:"data,omitempty"`
}

// NormalizeObservationModalities validates a browser-session observation
// selection against the two supported modalities and returns a stable,
// de-duplicated list. Unknown or empty selections fail closed.
func NormalizeObservationModalities(values []string) ([]string, error) {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, raw := range values {
		for _, part := range strings.Split(raw, ",") {
			name := strings.ToLower(strings.TrimSpace(part))
			if name == "" {
				continue
			}
			if name != ObservationModalityConsole && name != ObservationModalityNetwork {
				return nil, fmt.Errorf("modality must select console and/or network")
			}
			if seen[name] {
				continue
			}
			seen[name] = true
			out = append(out, name)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("modality must select console and/or network")
	}
	return out, nil
}

// StreamSessionObservations opens the driver's read-only NDJSON observation
// stream for one session lease and emits each projected event. The driver
// validates the lease, view permission and URL scope again before attaching a
// CDP session to the current page.
func (c *Client) StreamSessionObservations(
	ctx context.Context,
	sessionID, executionID, leaseID string,
	modalities []string,
	emit func(SessionObservation) error,
) error {
	normalized, err := NormalizeObservationModalities(modalities)
	if err != nil {
		return err
	}
	if strings.TrimSpace(sessionID) == "" {
		return fmt.Errorf("observation stream requires a session")
	}
	if err := validateSessionOwner(executionID, leaseID); err != nil {
		return err
	}
	query := url.Values{}
	for _, modality := range normalized {
		query.Add("modality", modality)
	}
	endpoint := c.baseURL + "/session/" + url.PathEscape(sessionID) + "/observations/stream?" + query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("create observation request: %w", err)
	}
	setSessionOwnerHeaders(req.Header, executionID, leaseID)
	setWorkspaceControl(req)

	response, err := c.httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return &Error{
			Op:      "GET /session/:id/observations/stream",
			URL:     c.baseURL,
			Message: "driver unavailable",
			Cause:   err,
			Hint:    "verify playwright-driver is running and PLAYWRIGHT_DRIVER_URL is correct",
		}
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		payload, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		body := strings.TrimSpace(string(payload))
		return &Error{
			Op:      "GET /session/:id/observations/stream",
			URL:     c.baseURL,
			Status:  response.StatusCode,
			Message: body,
			Hint:    hintForDriverFailure(body),
		}
	}
	contentType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || contentType != "application/x-ndjson" {
		return fmt.Errorf("unexpected driver observation content type")
	}
	scanner := bufio.NewScanner(response.Body)
	scanner.Buffer(make([]byte, 64*1024), maxSessionObservationLine)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var observation SessionObservation
		if err := json.Unmarshal(line, &observation); err != nil {
			return fmt.Errorf("invalid driver observation event")
		}
		if observation.Modality == "" || observation.Kind == "" {
			return fmt.Errorf("invalid driver observation event")
		}
		if !slices.Contains(normalized, observation.Modality) {
			continue
		}
		if err := emit(observation); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return fmt.Errorf("read driver observation stream: %w", err)
	}
	return nil
}
