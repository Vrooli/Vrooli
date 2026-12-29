package deployments

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"time"

	matrix "github.com/vrooli/vrooli/packages/delivery-ramp-go/validationmatrix"
)

var windowsMatrixRunID = regexp.MustCompile(`^run-[0-9a-f]{1,24}$`)

// ReadDesktopMatrix reads the existing redacted matrix view. The consumer
// checks its projection against the original authenticated target verdict.
// No builder, stager or user credential is sent to this public read endpoint.
func (c *DesktopPackagerClient) ReadDesktopMatrix(ctx context.Context, id string) (*matrix.MatrixRun, error) {
	if c == nil || c.httpClient == nil || !windowsMatrixRunID.MatchString(id) {
		return nil, errors.New("invalid desktop matrix readback")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	url, err := c.endpoint(ctx, "/api/v1/validation/matrices/"+id)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	client := http.Client{Transport: c.httpClient.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(req)
	if err != nil {
		return nil, errors.New("desktop validation owner did not respond")
	}
	defer response.Body.Close()
	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	const limit = 8 << 20
	if err != nil || response.StatusCode != http.StatusOK || mediaType != "application/json" || response.ContentLength > limit {
		return nil, errors.New("desktop validation owner did not return the retained matrix")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	var run matrix.MatrixRun
	if err != nil || len(data) > limit || json.Unmarshal(data, &run) != nil || run.RunID != id {
		return nil, errors.New("invalid retained desktop matrix")
	}
	return &run, nil
}
