package measurement

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// FileAlertSink keeps a durable local alert receipt. A notification-hub sender
// can be wired behind the same AlertSink contract after its service identity is
// provisioned; delivery is local until a sender is configured.
type FileAlertSink struct {
	path string
	mu   sync.Mutex
}

func NewFileAlertSink(path string) *FileAlertSink { return &FileAlertSink{path: path} }
func (s *FileAlertSink) NotFound(_ context.Context, u string, status int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(s.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	return json.NewEncoder(f).Encode(map[string]any{"kind": "http_404", "url": u, "status": status, "detected_at": time.Now().UTC()})
}

func alertURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

type AlertSink interface {
	NotFound(context.Context, string, int) error
}
type AlertFunc func(context.Context, string, int) error

func (f AlertFunc) NotFound(ctx context.Context, u string, status int) error {
	return f(ctx, u, status)
}

func CheckURL(ctx context.Context, client *http.Client, sink AlertSink, rawURL string) (int, error) {
	u, err := url.ParseRequestURI(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return 0, fmt.Errorf("url must be an absolute http or https URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return 0, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound && sink != nil {
		if err := sink.NotFound(ctx, alertURL(u.String()), resp.StatusCode); err != nil {
			return resp.StatusCode, err
		}
	}
	return resp.StatusCode, nil
}
