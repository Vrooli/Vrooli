package measurement

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// MetricSet is a normalized, source-attributed slice of the daily archive.
// Fixture records are deliberately labeled so no consumer can mistake them
// for Search Console, Bing, or production analytics readings.
type MetricSet struct {
	Property  string         `json:"property"`
	Date      string         `json:"date"`
	Provider  string         `json:"provider"`
	Collected time.Time      `json:"collected_at"`
	Status    string         `json:"status"`
	Sources   map[string]any `json:"sources"`
}

type Adapter interface {
	Collect(context.Context, string, time.Time) (MetricSet, error)
	Name() string
}

// FixtureAdapter is a deterministic, explicitly synthetic source used until
// the operator authorizes Search Console and Bing connections.
type FixtureAdapter struct{ provider string }

func NewFixtureAdapter(provider string) *FixtureAdapter {
	if provider == "" {
		provider = "fixture-v1"
	}
	return &FixtureAdapter{provider: provider}
}
func (a *FixtureAdapter) Name() string { return a.provider }
func (a *FixtureAdapter) Collect(_ context.Context, property string, day time.Time) (MetricSet, error) {
	date := day.UTC().Format("2006-01-02")
	if property == "o14-first-site" {
		return MetricSet{Property: property, Date: date, Provider: a.Name(), Collected: time.Now().UTC(), Status: "fixture", Sources: map[string]any{
			"search_console": missing("operator connection approval required"),
			"bing_webmaster": missing("operator connection approval required"),
			"site_analytics": missing("no O14 property exists yet"),
			"citations":      missing("no public O14 property exists yet"),
		}}, nil
	}
	return MetricSet{Property: property, Date: date, Provider: a.Name(), Collected: time.Now().UTC(), Status: "fixture", Sources: map[string]any{
		"search_console": map[string]any{"status": "fixture", "queries": []map[string]any{
			{"query": "Vrooli automation", "clicks": 12, "impressions": 146, "position": 8.4},
			{"query": "Vrooli AI tools", "clicks": 7, "impressions": 91, "position": 11.2},
			{"query": "workflow automation platform", "clicks": 3, "impressions": 58, "position": 16.1},
		}},
		"index_status":   map[string]any{"status": "fixture", "indexed": 18, "not_indexed": 4, "inspection_date": date},
		"site_analytics": map[string]any{"status": "fixture", "sessions": 126, "engaged_sessions": 83, "conversions": 5},
		"citations": map[string]any{"status": "fixture", "citations": []map[string]any{
			{"source": "Example AI answer", "url": "https://example.invalid/answer/1", "observed_at": date, "kind": "fixture"},
			{"source": "Example search summary", "url": "https://example.invalid/summary/2", "observed_at": date, "kind": "fixture"},
		}},
	}}, nil
}

func missing(reason string) map[string]string {
	return map[string]string{"status": "missing", "reason": reason}
}

type Archive struct {
	path string
	mu   sync.Mutex
}

func NewArchive(path string) *Archive { return &Archive{path: path} }
func (a *Archive) Append(row MetricSet) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(a.path), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(a.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	return json.NewEncoder(f).Encode(row)
}
func (a *Archive) Latest(property string) (MetricSet, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	f, err := os.Open(a.path)
	if errors.Is(err, os.ErrNotExist) {
		return MetricSet{}, os.ErrNotExist
	}
	if err != nil {
		return MetricSet{}, err
	}
	defer f.Close()
	var latest MetricSet
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		var row MetricSet
		if err := json.Unmarshal(scanner.Bytes(), &row); err != nil {
			return MetricSet{}, fmt.Errorf("archive row: %w", err)
		}
		if row.Property == property && (latest.Date == "" || row.Date > latest.Date || (row.Date == latest.Date && row.Collected.After(latest.Collected))) {
			latest = row
		}
	}
	if err := scanner.Err(); err != nil {
		return MetricSet{}, err
	}
	if latest.Date == "" {
		return MetricSet{}, os.ErrNotExist
	}
	return latest, nil
}

type Service struct {
	archive    *Archive
	adapter    Adapter
	properties []string
	mu         sync.RWMutex
}

func NewService(archive *Archive, adapter Adapter, properties []string) *Service {
	return &Service{archive: archive, adapter: adapter, properties: append([]string(nil), properties...)}
}
func (s *Service) Provider() string { s.mu.RLock(); defer s.mu.RUnlock(); return s.adapter.Name() }
func (s *Service) SwapFixture(provider string) error {
	if provider != "fixture-v1" && provider != "fixture-v2" {
		return fmt.Errorf("unsupported measurement provider %q", provider)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.adapter = NewFixtureAdapter(provider)
	return nil
}
func yesterdayUTC(now time.Time) time.Time {
	return time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1)
}
func (s *Service) CollectYesterday(ctx context.Context) error {
	day := yesterdayUTC(time.Now())
	var errs []string
	s.mu.RLock()
	adapter := s.adapter
	s.mu.RUnlock()
	for _, property := range s.properties {
		row, err := adapter.Collect(ctx, property, day)
		if err == nil {
			err = s.archive.Append(row)
		}
		if err != nil {
			errs = append(errs, property+": "+err.Error())
		}
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}
func (s *Service) Summary(property string) (MetricSet, error) { return s.archive.Latest(property) }
func (s *Service) AllowsHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if host == "" || !strings.Contains(host, ".") {
		return false
	}
	for _, property := range s.properties {
		candidate := strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(property)), "https://"), "http://")
		candidate = strings.TrimSuffix(strings.Split(candidate, "/")[0], ".")
		if candidate != "" && strings.Contains(candidate, ".") && (host == candidate || strings.HasSuffix(host, "."+candidate)) {
			return true
		}
	}
	return false
}

// FileAlertSink keeps a durable local alert receipt. A notification-hub sender
// can be wired behind the same AlertSink contract after its service identity is
// provisioned; the fixture/rehearsal path remains useful without credentials.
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

func ProviderFromEnv() Adapter {
	provider := os.Getenv("SEO_MEASUREMENT_PROVIDER")
	// Providers are interchangeable behind Adapter; fixture-v2 is a swap-drill
	// implementation with the same normalized contract.
	if provider != "fixture-v2" {
		provider = "fixture-v1"
	}
	return NewFixtureAdapter(provider)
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
