package verification

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/localhttp"
)

// OwnerClient is shared by the local CLI and MCP. The transport follows the
// selected scenario instance and cannot fall back to TCP or a remote API.
type OwnerClient struct{ http *http.Client }

func NewOwnerClient() OwnerClient {
	return OwnerClient{&http.Client{
		Timeout:       MaxExecution + 10*time.Second,
		Transport:     localhttp.NewScenarioTransport("device-control", false),
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func ValidID(id string) bool {
	value, err := uuid.Parse(id)
	return err == nil && value != uuid.Nil && value.String() == id
}

func (c OwnerClient) request(ctx context.Context, path, key string, body []byte, media string) ([]byte, error) {
	method := http.MethodGet
	if len(body) > 0 {
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, localhttp.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("invalid owner path")
	}
	req.Header.Set("Accept", media)
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, errors.New("Device Control owner socket unavailable, check the selected scenario instance")
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, MaxImage+1))
	if err != nil || len(raw) > MaxImage || len(raw) == 0 {
		return nil, errors.New("invalid verification response size")
	}
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusAccepted {
		var refusal struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(raw, &refusal) == nil && refusal.Message != "" {
			return nil, errors.New(refusal.Message)
		}
		return nil, fmt.Errorf("verification returned HTTP %d", res.StatusCode)
	}
	kind, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if kind != media {
		return nil, errors.New("unexpected verification response type")
	}
	return raw, nil
}

// Start returns a running receipt when an identical claim is already in flight.
func (c OwnerClient) Start(ctx context.Context, in Input, key string) (Report, error) {
	var r Report
	if err := in.Validate(); err != nil {
		return r, err
	}
	if !ValidKey(key) {
		return r, errors.New("invalid verification request key")
	}
	body, _ := json.Marshal(in)
	raw, err := c.request(ctx, Path, key, body, "application/json")
	if err != nil {
		return r, fmt.Errorf("verification %s: %w", key, err)
	}
	if json.Unmarshal(raw, &r) != nil || !ValidID(r.ID) || r.InputSHA256 != in.Fingerprint() || r.Key != key ||
		(r.Status != Running && r.Status != Unavailable && !r.ValidFor(in, key)) {
		return Report{}, errors.New("verification reply does not match the requested check")
	}
	return r, nil
}

func (c OwnerClient) Get(ctx context.Context, id string) (Report, error) {
	var r Report
	if !ValidID(id) {
		return r, errors.New("provide a verification id")
	}
	raw, err := c.request(ctx, Path+"/"+id, "", nil, "application/json")
	if err != nil {
		return r, err
	}
	if json.Unmarshal(raw, &r) != nil || r.ID != id {
		return Report{}, errors.New("invalid verification report")
	}
	return r, nil
}

type History struct {
	Verifications []Report `json:"verifications"`
	NextCursor    string   `json:"next_cursor,omitempty"`
}

func (c OwnerClient) List(ctx context.Context, cursor string) (History, error) {
	var history History
	path := Path
	if cursor != "" {
		if !ValidID(cursor) {
			return history, errors.New("provide a valid history cursor")
		}
		path += "?cursor=" + cursor
	}
	raw, err := c.request(ctx, path, "", nil, "application/json")
	if err != nil {
		return history, err
	}
	if json.Unmarshal(raw, &history) != nil || history.Verifications == nil {
		return History{}, errors.New("invalid verification list")
	}
	return history, nil
}

func (c OwnerClient) Screenshot(ctx context.Context, r Report, view string) (Evidence, []byte, error) {
	if ValidID(r.ID) && (view == "desktop" || view == "mobile") {
		for _, e := range r.Evidence {
			if e.Viewport != view {
				continue
			}
			data, err := c.request(ctx, Path+"/"+r.ID+"/evidence/"+view, "", nil, "image/jpeg")
			if err != nil {
				return Evidence{}, nil, err
			}
			if !e.ValidJPEG(data) {
				return Evidence{}, nil, errors.New("screenshot does not match report")
			}
			return e, data, nil
		}
	}
	return Evidence{}, nil, errors.New("no retained evidence for this viewport")
}
