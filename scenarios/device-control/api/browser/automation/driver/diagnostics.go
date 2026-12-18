package driver

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/structpb"
)

type DiagnosticView uint8

const (
	Snapshot DiagnosticView = iota
	RefreshSnapshot
	Occupancy
	MetricFamilies
)

// Diagnostics shares the process-bound command transport with browser
// operations. No upstream body, driver address or recovery capability is
// copied into errors. The separate administrative inventory is unavailable.
func (c *Client) Diagnostics(ctx context.Context, view DiagnosticView, depth string, fresh bool) (*structpb.Struct, error) {
	const operation = "diagnostics"
	method, path, timeout := http.MethodGet, "/observability", 10*time.Second
	switch view {
	case Snapshot:
		timeout = 30 * time.Second
		query := url.Values{}
		if depth != "" {
			switch depth {
			case "quick", "standard", "deep":
				query.Set("depth", depth)
			default:
				return nil, &Error{Op: operation, Status: http.StatusBadRequest, Message: "unknown diagnostic depth"}
			}
		}
		if fresh {
			query.Set("no_cache", "true")
		}
		if len(query) > 0 {
			path += "?" + query.Encode()
		}
	case RefreshSnapshot:
		method, path = http.MethodPost, path+"/refresh"
	case Occupancy:
		path += "/occupancy"
	case MetricFamilies:
		path += "/metrics"
	default:
		return nil, &Error{Op: operation, Status: http.StatusBadRequest, Message: "unknown diagnostic view"}
	}

	unavailable := &Error{Op: operation, Message: "browser diagnostics unavailable"}
	if c == nil || c.httpClient == nil || c.transportKey == "" {
		return nil, unavailable
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, nil)
	if err != nil {
		return nil, unavailable
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, unavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		unavailable.Status = resp.StatusCode
		return nil, unavailable
	}
	const limit = 4 << 20
	payload, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	var out structpb.Struct
	if err != nil || len(payload) > limit || protojson.Unmarshal(payload, &out) != nil {
		return nil, &Error{Op: operation, Status: http.StatusBadGateway, Message: "invalid browser diagnostics"}
	}
	return &out, nil
}
