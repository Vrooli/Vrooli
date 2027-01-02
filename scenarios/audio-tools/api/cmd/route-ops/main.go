// Command route-ops is the operator surface for AU10 route operations:
// catalog enablement, measured cold/warm/peak profiles, shared capacity
// admission/refusal/cancel release, TTL disk lifecycle/refetch, cancelled and
// killed job cleanup, and the receipt-driven portability matrix.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"audio-tools/internal/catalog"
	"audio-tools/internal/controlplane"
	"audio-tools/internal/evidence"
	"audio-tools/internal/modelstore"
	"audio-tools/internal/routejobs"
	"audio-tools/internal/routes"
	"audio-tools/internal/stt/pipeline"
	repocontract "github.com/vrooli/repo-contract-go"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
	"github.com/vrooli/vrooli/packages/capacity/modelretention"
)

const (
	defaultWhisperURL = "http://localhost:8090"
	defaultOllamaURL  = "http://localhost:11434"
	defaultPlatform   = runtime.GOOS + "/" + runtime.GOARCH
	defaultCondition  = "cpu"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	var out any
	var err error
	switch cmd {
	case "verify-worker":
		out, err = verifyWorker(args)
	case "catalog":
		out, err = runCatalog(args)
	case "measure":
		out, err = runMeasure(args)
	case "admit":
		out, err = runAdmit(args)
	case "store":
		out, err = runStore(args)
	case "cancel":
		out, err = runCancel(args)
	case "kill-worker":
		out, err = runKillWorker(args)
	case "matrix":
		out, err = runMatrix(args)
	case "help", "-h", "--help":
		usage()
		return
	default:
		err = fmt.Errorf("unknown command %q", cmd)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "route-ops:", err)
		os.Exit(1)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(out)
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage: route-ops <command> [flags]
  verify-worker [--condition gpu|cpu] [--require-speaker]
  catalog  --db path --platform linux/amd64 --condition cpu
  measure  --db path --routes r1,r2 [--fixture wav --reference text-file] --record
  admit    --ledger path --db path --routes r1,r2
  store    --route whisper-small --source path [--root dir] [--ttl 100ms]
  cancel   --route whisper-small --mode cancel|kill --scratch dir
  matrix   --declaration file --receipts file [--record-linux --db path]`)
}

func parseFlags(name string, _ []string) (*flag.FlagSet, error) {
	fs := flag.NewFlagSet("route-ops "+name, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	return fs, nil
}

func repoRoot() string {
	if env := strings.TrimSpace(os.Getenv("VROOLI_REPO_ROOT")); env != "" {
		return env
	}
	root, _ := repocontract.ResolveRepoRoot()
	return root
}

type hostProbe struct {
	plane         *controlplane.Client
	health        map[string]string
	condition     string
	whisperOnce   sync.Once
	whisperStatus controlplane.ResourceStatus
	whisperError  string
	whisperURL    string
	ollamaURL     string
	client        *http.Client
	root          string
	ollamaTags    map[string]int64
	tagsOnce      sync.Once
	tagsErr       error
}

func newHostProbe(whisperURL, ollamaURL string) *hostProbe {
	return &hostProbe{
		condition: defaultCondition, plane: controlplane.New(), health: make(map[string]string),
		whisperURL: strings.TrimRight(whisperURL, "/"),
		ollamaURL:  strings.TrimRight(ollamaURL, "/"),
		client:     &http.Client{Timeout: 4 * time.Second}, root: repoRoot(),
	}
}

func (p *hostProbe) Serviceable(r routes.Route) (bool, string) {
	switch {
	case contains(r.Model.ProviderIDs, "whisper-stt"):
		p.whisperOnce.Do(func() { p.whisperError = p.observeWhisper() })
		if p.whisperError != "" {
			return false, p.whisperError
		}
		selected := p.whisperStatus.Resource.Raw.SelectedData
		if r.Model.Artifact == nil || r.Model.Artifact.Resource != "whisper" || selected.Name != r.Model.Artifact.Name {
			return false, "Whisper worker selected " + selected.Name
		}
		return true, ""
	case contains(r.Model.ProviderIDs, "ollama"):
		_, err := p.tags()
		if err != nil {
			return false, "ollama /api/tags unreachable"
		}
		return true, ""
	}
	for _, id := range r.Model.ProviderIDs {
		provider, ok := catalog.DefaultProviders().ByID(id)
		if !ok || provider.Kind != catalog.KindLocalResource || provider.ResourceSlug == "" {
			continue
		}
		slug := provider.ResourceSlug
		if r.Model.Artifact != nil && r.Model.Artifact.Resource != slug {
			continue
		}
		// Evaluate walks the catalog once. Share one observation across model sizes.
		detail, seen := p.health[slug]
		if !seen {
			detail = p.resourceHealth(slug)
			p.health[slug] = detail
		}
		return detail == "", detail
	}
	return false, "no matching local resource declaration"
}

// A health response belongs to an endpoint, not every installed weight file.
// Bind the catalog to one supervised selection for this entire evaluation.
func (p *hostProbe) observeWhisper() string {
	s := &p.whisperStatus
	if detail := p.readHealth(s, "whisper", "--json"); detail != "" {
		return detail
	}
	if !s.Resource.Serving || s.Resource.Raw.SelectedData.Name == "" || s.Resource.Raw.SelectedData.SHA256 == "" {
		return "Whisper serving model unconfirmed"
	}
	mode := s.Resource.ObservedMode
	if !(p.condition == "cpu" && mode == "cpu" || p.condition == "gpu" && (mode == "cuda" || mode == "vulkan" || mode == "metal")) {
		return fmt.Sprintf("observed Whisper mode %q does not match condition %q", mode, p.condition)
	}
	for _, edge := range s.Resource.Raw.Companions {
		if edge.Name != "activity-edge" || !edge.Alive || edge.Port <= 0 {
			continue
		}
		for _, host := range []string{"localhost", "127.0.0.1", "[::1]"} {
			if p.whisperURL == "http://"+host+":"+strconv.Itoa(edge.Port) {
				return ""
			}
		}
	}
	return "Whisper endpoint does not match the supervised worker"
}

func (p *hostProbe) resourceHealth(slug string) string {
	return p.readHealth(&controlplane.ResourceStatus{}, slug, "--health-only", "--json")
}

func (p *hostProbe) readHealth(s *controlplane.ResourceStatus, slug string, flags ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), p.client.Timeout)
	defer cancel()
	raw, err := p.plane.Run(ctx, append([]string{"resource", "status", slug}, flags...)...)
	if err != nil {
		return "control-plane health unavailable"
	}
	if json.Unmarshal(raw, s) != nil || s.Name != slug || s.Success == nil || !*s.Success {
		return "control-plane health unconfirmed"
	}
	if !s.Installed || !s.Running || !s.Healthy || s.Code() != "ok" {
		return fmt.Sprintf("%s installed=%t running=%t healthy=%t status=%s", slug, s.Installed, s.Running, s.Healthy, s.Code())
	}
	return ""
}

func (p *hostProbe) ArtifactPresent(r routes.Route) (bool, string) {
	m := r.Model
	if len(m.ProviderIDs) == 0 {
		return false, "no provider id"
	}
	if contains(m.ProviderIDs, "ollama") {
		tags, err := p.tags()
		if err != nil {
			return false, err.Error()
		}
		if _, ok := tags[m.ID]; ok {
			return true, ""
		}
		// Ollama catalog ids are the exact tag names for local models.
		return false, "ollama tag " + m.ID + " not installed"
	}
	weights, err := p.stagedArtifact(m.Artifact, "")
	if err != nil {
		return false, err.Error()
	}
	if contains(m.ProviderIDs, "whisper-stt") {
		if ok, detail := p.Serviceable(r); !ok {
			return false, detail
		}
		if err := weights.verify(p.whisperStatus.Resource.Raw.SelectedData.SHA256); err != nil {
			return false, err.Error()
		}
	}
	return true, ""
}

// artifactCandidates lists where a staged resource artifact may be.
func artifactCandidates(home, resource, artifactPath string) []string {
	candidates := []string{filepath.Join(home, ".local", "share", "vrooli", "resources", resource, artifactPath)}
	if data, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyData); err == nil {
		candidates = append(candidates,
			filepath.Join(data, "resources", resource, artifactPath),
			filepath.Join(data, "vrooli", resource, artifactPath))
	}
	return candidates
}

func (p *hostProbe) tags() (map[string]int64, error) {
	p.tagsOnce.Do(func() {
		p.ollamaTags = map[string]int64{}
		resp, err := p.client.Get(p.ollamaURL + "/api/tags")
		if err != nil {
			p.tagsErr = err
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			p.tagsErr = fmt.Errorf("ollama /api/tags HTTP %d", resp.StatusCode)
			return
		}
		var doc struct {
			Models []struct {
				Name string `json:"name"`
				Size int64  `json:"size"`
			} `json:"models"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
			p.tagsErr = err
			return
		}
		for _, m := range doc.Models {
			p.ollamaTags[m.Name] = m.Size
		}
	})
	return p.ollamaTags, p.tagsErr
}

func contains(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}

func loadProfiles(dbPath, platform, condition string) ([]evidence.RouteProfile, error) {
	if strings.TrimSpace(condition) == "" {
		return nil, errors.New("measurement condition is required")
	}
	if _, err := os.Stat(dbPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	store, err := evidence.Open(dbPath)
	if err != nil {
		return nil, err
	}
	defer store.Close()
	all, err := store.ListRouteProfiles(context.Background())
	if err != nil {
		return nil, err
	}
	var out []evidence.RouteProfile
	for _, p := range all {
		if p.Platform == platform && p.Condition == condition {
			out = append(out, p)
		}
	}
	return out, nil
}

func requireHostPlatform(platform string) error {
	if platform != defaultPlatform {
		return fmt.Errorf("local probes require the host platform %s, got %s", defaultPlatform, platform)
	}
	return nil
}

func runCatalog(args []string) (any, error) {
	fs, err := parseFlags("catalog", args)
	if err != nil {
		return nil, err
	}
	dbPath := fs.String("db", "../data/audio-tools.db", "evidence store path")
	platform := fs.String("platform", defaultPlatform, "platform key")
	condition := fs.String("condition", defaultCondition, "condition key")
	whisperURL := fs.String("whisper-url", defaultWhisperURL, "whisper service base URL")
	ollamaURL := fs.String("ollama-url", defaultOllamaURL, "ollama service base URL")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if err := requireHostPlatform(*platform); err != nil {
		return nil, err
	}
	profiles, err := loadProfiles(*dbPath, *platform, *condition)
	if err != nil {
		return nil, err
	}
	mc := catalog.DefaultModels()
	probe := newHostProbe(*whisperURL, *ollamaURL)
	probe.condition = *condition
	eval := routes.Evaluate(mc, profiles, *platform, *condition, probe)
	all := routes.All(mc)
	demands := make([]map[string]any, 0, len(all))
	for _, r := range all {
		demands = append(demands, map[string]any{
			"route_id": r.ID(), "capability": string(r.Model.Capability), "readiness": string(r.Model.Readiness),
			"runtime": r.Model.Runtime, "demand": eval.ByID[r.ID()].Capacity, "cost_micros_per_minute": r.CostMicrosPerMinute,
			"profiles": eval.Routes[r.ID()],
		})
	}
	return map[string]any{
		"schema": "au10.route-catalog/v1", "platform": *platform, "condition": *condition,
		"model_rows": len(all), "enabled_count": len(eval.Enabled), "enabled": eval.Enabled,
		"disabled": eval.Disabled, "violations": eval.Violations, "routes": demands,
	}, nil
}

type measuredPhase struct {
	Phase      string  `json:"phase"`
	LatencyMs  float64 `json:"latency_ms"`
	MemoryMB   float64 `json:"memory_mb"`
	DiskMB     float64 `json:"disk_mb"`
	CostMicros int64   `json:"cost_micros"`
	Source     string  `json:"source"`
}

type routeMeasurement struct {
	GPU          *GPUObservation `json:"gpu,omitempty"`
	RouteID      string          `json:"route_id"`
	Runtime      string          `json:"runtime"`
	Platform     string          `json:"platform"`
	Condition    string          `json:"condition"`
	SmokeOutput  string          `json:"smoke_output,omitempty"`
	SmokeOK      bool            `json:"smoke_ok"`
	PeakMemoryMB float64         `json:"peak_memory_mb"`
	DiskMB       float64         `json:"disk_mb"`
	Phases       []measuredPhase `json:"phases"`
	Artifact     string          `json:"artifact"`
	SHA256       string          `json:"sha256,omitempty"`
}

func runMeasure(args []string) (any, error) {
	fs, err := parseFlags("measure", args)
	if err != nil {
		return nil, err
	}
	dbPath := fs.String("db", "../data/audio-tools.db", "evidence store path")
	routeList := fs.String("routes", "", "comma-separated route ids (default: required portability routes)")
	fixture := fs.String("fixture", "", "speech WAV (default: embedded quality fixture)")
	reference := fs.String("reference", "", "UTF-8 transcript file for custom speech")
	platform := fs.String("platform", defaultPlatform, "platform key")
	condition := fs.String("condition", defaultCondition, "condition key")
	record := fs.Bool("record", true, "record measured profiles in the evidence store")
	whisperBin := fs.String("whisper-bin", "", "whisper-server binary path")
	whisperModels := fs.String("whisper-models", "", "directory containing whisper model files")
	ollamaURL := fs.String("ollama-url", defaultOllamaURL, "ollama base URL")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if strings.TrimSpace(*condition) == "" {
		return nil, errors.New("measurement condition is required")
	}
	if err := requireHostPlatform(*platform); err != nil {
		return nil, err
	}
	ids, err := requestedRoutes(*routeList)
	if err != nil {
		return nil, err
	}
	server := whisperRuntime{bin: *whisperBin}
	var speech speechFixture
	probe := newHostProbe(defaultWhisperURL, *ollamaURL)

	mc := catalog.DefaultModels()
	var results []routeMeasurement
	var store *evidence.Store
	if *record {
		store, err = evidence.Open(*dbPath)
		if err != nil {
			return nil, err
		}
		defer store.Close()
	}
	var rows []evidence.RouteProfile
	for _, id := range ids {
		model, ok := mc.ByID(id)
		if !ok {
			return nil, fmt.Errorf("route %q not in catalog", id)
		}
		var m routeMeasurement
		switch model.Runtime {
		case "whisper.cpp":
			if speech.audio == nil {
				speech, err = loadSpeechFixture(*fixture, *reference, *record)
				if err != nil {
					return nil, err
				}
			}
			weights, pathErr := probe.stagedArtifact(model.Artifact, *whisperModels)
			if pathErr != nil {
				return nil, pathErr
			}
			if server.bin == "" {
				server, err = probe.whisperRuntime()
				if err != nil {
					return nil, err
				}
			}
			m, err = measureWhisper(model, server, weights.path, speech, *platform, *condition)
			if err == nil && *record {
				err = weights.verify(m.SHA256)
			}
		case "ollama":
			tags, tagErr := probe.tags()
			if tagErr != nil {
				return nil, tagErr
			}
			m, err = measureOllama(model, *ollamaURL, tags, *platform, *condition)
		default:
			err = fmt.Errorf("measure does not support runtime %s for %s", model.Runtime, id)
		}
		if err != nil {
			return nil, fmt.Errorf("measure %s: %w", id, err)
		}
		if *record {
			for _, ph := range m.Phases {
				rows = append(rows, evidence.RouteProfile{
					RouteID: m.RouteID, Platform: m.Platform, Condition: m.Condition, Phase: ph.Phase,
					LatencyMs: ph.LatencyMs, MemoryMB: ph.MemoryMB, DiskMB: ph.DiskMB,
					CostMicros: ph.CostMicros, Source: ph.Source, MeasuredAt: time.Now().UTC().Format(time.RFC3339Nano),
				})
			}
		}
		results = append(results, m)
	}
	if *record {
		if err := store.UpsertRouteProfiles(context.Background(), rows); err != nil {
			return nil, err
		}
	}
	return map[string]any{"schema": "au10.route-profiles/v1", "platform": *platform, "condition": *condition, "routes": results}, nil
}

func probeWhisper(ctx context.Context, model catalog.Model, server whisperRuntime, path string, fixture speechFixture, platform, condition string, gpu *GPUObservation) (routeMeasurement, error) {
	info, err := os.Stat(path)
	if err != nil {
		return routeMeasurement{}, err
	}
	if gpu != nil && info.Size() > gpu.ReservedBytes {
		return routeMeasurement{}, errors.New("Whisper weights exceed GPU reservation")
	}
	port, err := freePort()
	if err != nil {
		return routeMeasurement{}, err
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	args := []string{"-m", path, "-t", "8", "--suppress-nst", "--host", "127.0.0.1", "--port", strconv.Itoa(port), "--inference-path", "/inference"}
	if gpu == nil {
		args = append(args, "--no-gpu")
	}
	cmd := exec.CommandContext(ctx, server.bin, args...)
	cmd.Env = append(os.Environ(), server.env...)
	var logBuf bytes.Buffer
	cmd.Stdout = &logBuf
	cmd.Stderr = &logBuf
	started := time.Now()
	if err := cmd.Start(); err != nil {
		return routeMeasurement{}, err
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	defer func() {
		_ = cmd.Process.Kill()
		<-exited
	}()
	// Retry until the freshly spawned server accepts connections; elapsed
	// time from process start through first response is the cold profile.
	client := &http.Client{Timeout: 2 * time.Minute}
	source := fmt.Sprintf("route-ops measure whisper-server %s %s", time.Now().UTC().Format(time.RFC3339Nano), fixture.provenance())
	var smokeText string
	var coldMs float64
	deadline := time.Now().Add(2 * time.Minute)
	for {
		smokeText, coldMs, err = postWhisperInference(client, base+"/inference", fixture, started)
		if err == nil {
			break
		}
		// Retry only connection setup while the child binds its socket.
		// A failed response is evidence about the first request.
		var op *net.OpError
		if !errors.As(err, &op) || op.Op != "dial" || time.Now().After(deadline) {
			return routeMeasurement{}, fmt.Errorf("cold inference: %w", err)
		}
		select {
		case <-exited:
			return routeMeasurement{}, fmt.Errorf("whisper-server exited: %w\n%s", err, tail(logBuf.String()))
		case <-time.After(100 * time.Millisecond):
		}
	}
	coldRSS := readProcMemMB(cmd.Process.Pid, "VmRSS")
	warmStart := time.Now()
	_, warmMs, err := postWhisperInference(client, base+"/inference", fixture, warmStart)
	if err != nil {
		return routeMeasurement{}, fmt.Errorf("warm inference: %w", err)
	}
	warmRSS := readProcMemMB(cmd.Process.Pid, "VmRSS")
	peakMs, err := concurrentWhisper(client, base+"/inference", fixture, 2)
	if err != nil {
		return routeMeasurement{}, fmt.Errorf("peak inference: %w", err)
	}
	peakRSS := readProcMemMB(cmd.Process.Pid, "VmHWM")
	if gpu != nil {
		if err := gpu.observe(ctx, cmd.Process.Pid, info.Size()); err != nil {
			return routeMeasurement{}, err
		}
		select {
		case <-exited:
			return routeMeasurement{}, errors.New("Whisper exited during GPU verification")
		default:
		}
		source += fmt.Sprintf(" gpu_pid=%d gpu_uuid=%s gpu_used_bytes=%d gpu_reserved_bytes=%d", gpu.PID, gpu.UUID, gpu.UsedBytes, gpu.ReservedBytes)
	}
	// Hash after timing so reading the weights cannot prime the cold probe.
	digest, err := fileSHA(path)
	if err != nil {
		return routeMeasurement{}, err
	}
	after, err := os.Stat(path)
	if err != nil {
		return routeMeasurement{}, err
	}
	if !os.SameFile(info, after) || info.Size() != after.Size() || !info.ModTime().Equal(after.ModTime()) {
		return routeMeasurement{}, errors.New("Whisper weights changed during measurement")
	}
	source += " model_sha256=" + digest
	diskMB := float64(info.Size()) / float64(1<<20)
	cost := routes.CostFor(model)
	phases := []measuredPhase{
		{Phase: "cold", LatencyMs: coldMs, MemoryMB: coldRSS, DiskMB: diskMB, CostMicros: cost, Source: source},
		{Phase: "warm", LatencyMs: warmMs, MemoryMB: warmRSS, DiskMB: diskMB, CostMicros: cost, Source: source},
		{Phase: "peak", LatencyMs: peakMs, MemoryMB: peakRSS, DiskMB: diskMB, CostMicros: cost, Source: source},
	}
	return routeMeasurement{RouteID: model.ID, Runtime: model.Runtime, Platform: platform, Condition: condition,
		SmokeOutput: strings.TrimSpace(smokeText), SmokeOK: len(fixture.reference) > 0,
		GPU: gpu, PeakMemoryMB: peakRSS, DiskMB: diskMB, Phases: phases, Artifact: path, SHA256: digest}, nil
}

var errEmptyTranscript = errors.New("empty smoke transcript")

func postWhisperInference(client *http.Client, endpoint string, fixture speechFixture, started time.Time) (string, float64, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "speech.wav")
	if err != nil {
		return "", 0, err
	}
	if _, err := part.Write(fixture.audio); err != nil {
		return "", 0, err
	}
	if err := pipeline.WriteWhisperDecodeOptions(writer); err != nil {
		return "", 0, err
	}
	if err := writer.WriteField("response_format", "verbose_json"); err != nil {
		return "", 0, err
	}
	if err := writer.Close(); err != nil {
		return "", 0, err
	}
	req, err := http.NewRequest(http.MethodPost, endpoint, &body)
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", 0, err
	}
	elapsed := float64(time.Since(started).Microseconds()) / 1000.0
	if resp.StatusCode != http.StatusOK {
		return "", elapsed, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var doc struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return "", elapsed, fmt.Errorf("decode inference response: %w", err)
	}
	if err := fixture.validate(doc.Text); err != nil {
		return "", elapsed, err
	}
	return doc.Text, elapsed, nil
}

func concurrentWhisper(client *http.Client, endpoint string, fixture speechFixture, n int) (float64, error) {
	type result struct {
		ms  float64
		err error
	}
	ch := make(chan result, n)
	for i := 0; i < n; i++ {
		go func() {
			started := time.Now()
			_, ms, err := postWhisperInference(client, endpoint, fixture, started)
			ch <- result{ms, err}
		}()
	}
	maxMs := 0.0
	for i := 0; i < n; i++ {
		r := <-ch
		if r.err != nil {
			return maxMs, r.err
		}
		if r.ms > maxMs {
			maxMs = r.ms
		}
	}
	return maxMs, nil
}

func measureOllama(model catalog.Model, baseURL string, tags map[string]int64, platform, condition string) (routeMeasurement, error) {
	base := strings.TrimRight(baseURL, "/")
	client := &http.Client{Timeout: 2 * time.Minute}
	if tags[model.ID] <= 0 {
		return routeMeasurement{}, errors.New("missing installed Ollama tag or size")
	}
	if err := ensureCold(client, base, model.ID, 15*time.Second); err != nil {
		return routeMeasurement{}, err
	}
	coldStart := time.Now()
	smoke, err := ollamaGenerate(client, base, model.ID, 256)
	if err != nil {
		return routeMeasurement{}, fmt.Errorf("cold generate: %w", err)
	}
	coldMs := float64(time.Since(coldStart).Microseconds()) / 1000.0
	coldMem := ollamaMemoryMB(client, base, model.ID)
	warmStart := time.Now()
	if _, err := ollamaGenerate(client, base, model.ID, 256); err != nil {
		return routeMeasurement{}, fmt.Errorf("warm generate: %w", err)
	}
	warmMs := float64(time.Since(warmStart).Microseconds()) / 1000.0
	warmMem := ollamaMemoryMB(client, base, model.ID)
	peakStart := time.Now()
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := ollamaGenerate(client, base, model.ID, 256)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			return routeMeasurement{}, fmt.Errorf("peak generate: %w", err)
		}
	}
	peakMs := float64(time.Since(peakStart).Microseconds()) / 1000.0
	peakMem := ollamaMemoryMB(client, base, model.ID)
	if peakMem < coldMem {
		peakMem = coldMem
	}
	diskMB := float64(tags[model.ID]) / float64(1<<20)
	source := fmt.Sprintf("route-ops measure ollama %s", time.Now().UTC().Format(time.RFC3339Nano))
	cost := routes.CostFor(model)
	phases := []measuredPhase{
		{Phase: "cold", LatencyMs: coldMs, MemoryMB: coldMem, DiskMB: diskMB, CostMicros: cost, Source: source},
		{Phase: "warm", LatencyMs: warmMs, MemoryMB: warmMem, DiskMB: diskMB, CostMicros: cost, Source: source},
		{Phase: "peak", LatencyMs: peakMs, MemoryMB: peakMem, DiskMB: diskMB, CostMicros: cost, Source: source},
	}
	return routeMeasurement{RouteID: model.ID, Runtime: model.Runtime, Platform: platform, Condition: condition,
		SmokeOutput: smoke, SmokeOK: smoke != "", PeakMemoryMB: peakMem, DiskMB: diskMB, Phases: phases, Artifact: "ollama:" + model.ID}, nil
}

func ensureCold(client *http.Client, base, id string, timeout time.Duration) error {
	loaded, err := ollamaLoaded(client, base, id)
	if err != nil || !loaded {
		return err
	}
	if _, err := ollamaGenerate(client, base, id, 0); err != nil {
		return fmt.Errorf("unload %s: %w", id, err)
	}
	deadline := time.Now().Add(timeout)
	for {
		loaded, err = ollamaLoaded(client, base, id)
		if err != nil || !loaded {
			return err
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("cannot measure cold start: %s still resident", id)
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func ollamaLoaded(client *http.Client, base, modelID string) (bool, error) {
	resp, err := client.Get(base + "/api/ps")
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("ollama /api/ps HTTP %d", resp.StatusCode)
	}
	var doc struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return false, err
	}
	if doc.Models == nil {
		return false, errors.New("missing Ollama residency list")
	}
	for _, m := range doc.Models {
		if m.Name == modelID || strings.HasPrefix(m.Name, modelID+":") {
			return true, nil
		}
	}
	return false, nil
}

func ollamaMemoryMB(client *http.Client, base, modelID string) float64 {
	resp, err := client.Get(base + "/api/ps")
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	var doc struct {
		Models []struct {
			Name     string `json:"name"`
			Size     int64  `json:"size"`
			SizeVRAM int64  `json:"size_vram"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return 0
	}
	for _, m := range doc.Models {
		if m.Name == modelID || strings.HasPrefix(m.Name, modelID+":") {
			size := m.Size
			if m.SizeVRAM > size {
				size = m.SizeVRAM
			}
			return float64(size) / float64(1<<20)
		}
	}
	return 0
}

func ollamaGenerate(client *http.Client, base, modelID string, numPredict int) (string, error) {
	payload := map[string]any{
		"model": modelID, "prompt": "Reply with the single word OK and nothing else. Do not explain.", "stream": false,
		"keep_alive": "10m",
		"options":    map[string]any{"num_predict": numPredict},
	}
	if numPredict == 0 {
		payload = map[string]any{"model": modelID, "stream": false, "keep_alive": 0}
	}
	raw, _ := json.Marshal(payload)
	resp, err := client.Post(base+"/api/generate", "application/json", bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var doc struct {
		Response string `json:"response"`
		Done     bool   `json:"done"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return "", err
	}
	if !doc.Done {
		return "", errors.New("generate did not complete")
	}
	if numPredict > 0 && strings.TrimSpace(doc.Response) == "" {
		return "", errors.New("empty generation")
	}
	return strings.TrimSpace(doc.Response), nil
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func readProcMemMB(pid int, field string) float64 {
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, field+":") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				kb, _ := strconv.ParseFloat(fields[1], 64)
				return kb / 1024.0
			}
		}
	}
	return 0
}

func tail(s string) string {
	if len(s) > 800 {
		return s[len(s)-800:]
	}
	return s
}

func requestedRoutes(raw string) ([]string, error) {
	if raw == "" {
		decl, err := loadDeclaration(defaultDeclaration)
		if err != nil {
			return nil, err
		}
		raw = strings.Join(decl.RequiredRoutes, ",")
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("expected at least one route")
	}
	return out, nil
}

func runAdmit(args []string) (any, error) {
	fs, err := parseFlags("admit", args)
	if err != nil {
		return nil, err
	}
	ledger := fs.String("ledger", "", "capacity ledger path (default temporary)")
	dbPath := fs.String("db", "../data/audio-tools.db", "evidence store path")
	routeList := fs.String("routes", "", "comma-separated route ids (default: required portability routes)")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	ledgerPath := *ledger
	var cleanupLedger func()
	if ledgerPath == "" {
		dir, err := os.MkdirTemp("", "audio-tools-capacity-*")
		if err != nil {
			return nil, err
		}
		cleanupLedger = func() { _ = os.RemoveAll(dir) }
		ledgerPath = filepath.Join(dir, "capacity.db")
	}
	if cleanupLedger != nil {
		defer cleanupLedger()
	}
	ctx := context.Background()
	broker, err := sharedcapacity.NewBroker(ctx, ledgerPath)
	if err != nil {
		return nil, err
	}
	defer broker.Close()
	host, err := broker.ObserveHostState(ctx)
	if err != nil {
		return nil, err
	}
	mc := catalog.DefaultModels()
	all := routes.All(mc)
	routeByID := map[string]routes.Route{}
	for _, r := range all {
		routeByID[r.ID()] = r
	}
	enableProbe := newHostProbe(defaultWhisperURL, defaultOllamaURL)
	profiles, err := loadProfiles(*dbPath, defaultPlatform, defaultCondition)
	if err != nil {
		return nil, err
	}
	eval := routes.Evaluate(mc, profiles, defaultPlatform, defaultCondition, enableProbe)
	localProbes := 0
	probes := make([]map[string]any, 0, len(all))
	for _, r := range all {
		entry := map[string]any{"route_id": r.ID(), "demand": r.Capacity}
		if !catalog.UsesLocalWeights(r.Model.Runtime) {
			entry["verdict"] = "not_applicable"
			entry["reason"] = "no local model weights"
		} else {
			localProbes++
			verdict, perr := broker.Probe(ctx, routejobs.WorkFor(r, "probe"))
			if perr != nil {
				return nil, fmt.Errorf("capacity probe %s: %w", r.ID(), perr)
			}
			if !verdict.Granted() && !verdict.Refused() {
				return nil, fmt.Errorf("invalid probe verdict %q", verdict.Kind)
			}
			entry["verdict"], entry["reason"] = verdict.Kind, verdict.Reason
		}
		probes = append(probes, entry)
	}
	admitter := &routejobs.HostAdmitter{Broker: sharedcapacity.HostBrokerOf(broker)}
	var granted []*routejobs.Claim
	var grants []map[string]any
	var refusals []map[string]any
	owners := map[string]bool{}
	release := func(c *routejobs.Claim) error {
		owners[c.OwnerID] = true
		if err := c.Release(ctx); err != nil {
			return c.Release(ctx)
		}
		return nil
	}
	releaseAll := func() error {
		var errs error
		for _, c := range granted {
			errs = errors.Join(errs, release(c))
		}
		granted = nil
		return errs
	}
	defer releaseAll()
	remaining := func() (int, error) {
		active, err := broker.ActiveClaims(ctx, "")
		if err != nil {
			return 0, err
		}
		n := 0
		for _, claim := range active {
			if owners[claim.OwnerID] {
				n++
			}
		}
		return n, nil
	}
	ids, err := requestedRoutes(*routeList)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		r, ok := routeByID[id]
		if !ok {
			return nil, fmt.Errorf("admit: route %q not in catalog", id)
		}
		claim, err := routejobs.Admit(ctx, admitter, r, "grant-"+id)
		if err != nil {
			return nil, fmt.Errorf("admit enabled route %s: %w", id, err)
		}
		granted = append(granted, claim)
		grants = append(grants, map[string]any{"route_id": id, "job": "grant-" + id, "claims": len(claim.Claims)})
		if err := releaseAll(); err != nil {
			return nil, err
		}
	}
	// Fill capacity with the largest enabled route until the next request is refused.
	sortByDemand := append([]string(nil), ids...)
	sortByDemand = sortStringsByDemand(sortByDemand, routeByID)
	var refusalRoute string
	for _, id := range sortByDemand {
		r := routeByID[id]
		if err := releaseAll(); err != nil {
			return nil, err
		}
		for i := 0; i < 24; i++ {
			claim, err := routejobs.Admit(ctx, admitter, r, fmt.Sprintf("fill-%d", i))
			if err != nil {
				if errors.Is(err, routejobs.ErrCapacityRefused) {
					refusals = append(refusals, map[string]any{"route_id": id, "attempt": i, "reason": err.Error()})
					refusalRoute = id
					break
				}
				return nil, err
			}
			granted = append(granted, claim)
			grants = append(grants, map[string]any{"route_id": id, "job": fmt.Sprintf("fill-%d", i), "claims": len(claim.Claims)})
		}
		if refusalRoute != "" {
			break
		}
	}
	concurrent := map[string]any{}
	if refusalRoute != "" && len(granted) > 0 {
		r := routeByID[refusalRoute]
		// Capacity is now filled up to the refusal point. Two concurrent
		// requests must both be refused (no overcommit) while claims are held.
		type raceResult struct {
			claim *routejobs.Claim
			err   error
		}
		results := make(chan raceResult, 2)
		for i := 0; i < 2; i++ {
			go func(i int) {
				claim, err := routejobs.Admit(ctx, admitter, r, fmt.Sprintf("race-%d", i))
				results <- raceResult{claim, err}
			}(i)
		}
		raceGrants, raceRefusals := 0, 0
		var raceReasons []string
		var unexpected error
		for i := 0; i < 2; i++ {
			res := <-results
			if res.claim != nil {
				raceGrants++
				granted = append(granted, res.claim)
			} else if errors.Is(res.err, routejobs.ErrCapacityRefused) {
				raceRefusals++
				raceReasons = append(raceReasons, res.err.Error())
			} else {
				unexpected = errors.Join(unexpected, res.err)
			}
		}
		if unexpected != nil {
			return nil, unexpected
		}
		concurrent = map[string]any{"route_id": refusalRoute, "granted": raceGrants, "refused": raceRefusals, "reasons": raceReasons, "correct": raceGrants == 0 && raceRefusals == 2}
	}
	if err := releaseAll(); err != nil {
		return nil, err
	}
	remainingAfterRelease, err := remaining()
	if err != nil {
		return nil, err
	}
	cancelRoute := routeByID[ids[0]]
	cancelCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	receipt, err := routejobs.Run(cancelCtx, admitter, cancelRoute, "cancel", routejobs.Options{Work: func(workCtx context.Context, _ string) error {
		cancel()
		<-workCtx.Done()
		return workCtx.Err()
	}})
	if !errors.Is(err, context.Canceled) || !receipt.ClaimsReleased || len(receipt.ClaimIDs) == 0 {
		return nil, fmt.Errorf("cancel scope verification failed: %+v %v", receipt, err)
	}
	owners[receipt.OwnerID] = true
	cancelReceipt := map[string]any{"route_id": cancelRoute.ID(), "scope_canceled": receipt.Canceled, "release_error": "", "claims_remaining": receipt.ClaimsRemaining, "released": receipt.ClaimsReleased, "claim_ids": receipt.ClaimIDs}
	activeFinal, err := remaining()
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"schema": "au10.capacity-admission/v1", "ledger": ledgerPath, "host": host,
		"catalog_routes_probed": localProbes, "catalog_routes_total": len(probes), "probes": probes,
		"enabled_routes": eval.Enabled, "grants": grants, "refusals": refusals,
		"concurrent_refusal": concurrent, "claims_remaining_after_release": remainingAfterRelease,
		"cancel_release": cancelReceipt, "active_claims_final": activeFinal,
	}, nil
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func sortStringsByDemand(ids []string, byID map[string]routes.Route) []string {
	out := append([]string(nil), ids...)
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if byID[out[j]].Capacity.RAMBytes+byID[out[j]].Capacity.VRAMBytes > byID[out[i]].Capacity.RAMBytes+byID[out[i]].Capacity.VRAMBytes {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

func runStore(args []string) (any, error) {
	fs, err := parseFlags("store", args)
	if err != nil {
		return nil, err
	}
	routeID := fs.String("route", "whisper-small", "route id")
	root := fs.String("root", "", "store root (default temporary)")
	sourcePath := fs.String("source", "", "local source artifact path")
	sha := fs.String("sha256", "", "expected sha256")
	ttl := fs.Duration("ttl", 120*time.Millisecond, "idle TTL")
	pin := fs.Bool("pin", false, "pin route so prune must skip it")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if *sourcePath == "" {
		model, ok := catalog.DefaultModels().ByID(*routeID)
		if !ok {
			return nil, fmt.Errorf("unknown route %q", *routeID)
		}
		weights, err := newHostProbe(defaultWhisperURL, defaultOllamaURL).stagedArtifact(model.Artifact, "")
		if err != nil {
			return nil, fmt.Errorf("resolve source for %s (or specify --source): %w", *routeID, err)
		}
		*sourcePath = weights.path
	}
	rootDir := *root
	var cleanup func()
	if rootDir == "" {
		dir, err := os.MkdirTemp("", "audio-tools-modelstore-*")
		if err != nil {
			return nil, err
		}
		rootDir = dir
		cleanup = func() { _ = os.RemoveAll(dir) }
	}
	if cleanup != nil {
		defer cleanup()
	}
	pathsHome, err := os.MkdirTemp("", "audio-tools-retention-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(pathsHome)
	paths, err := modelretention.StorePathsAt(pathsHome, "audio-tools")
	if err != nil {
		return nil, err
	}
	store, err := modelstore.New(rootDir, paths, *ttl, modelstore.LocalFetcher{})
	if err != nil {
		return nil, err
	}
	src := modelstore.Source{Path: *sourcePath, SHA256: *sha}
	if src.SHA256 == "" && *sourcePath != "" {
		sum, err := fileSHA(*sourcePath)
		if err == nil {
			src.SHA256 = sum
		}
	}
	ctx := context.Background()
	firstPath, release, err := store.Ensure(ctx, *routeID, src)
	if err != nil {
		return nil, err
	}
	firstSize := fileSize(firstPath)
	// Busy prune: an active reader/request must refuse with retryable reason.
	pins := map[string]bool{}
	if *pin {
		pins[*routeID] = true
	}
	time.Sleep(*ttl + 30*time.Millisecond)
	busyPrune, err := store.Prune(ctx, pins)
	if err != nil {
		return nil, err
	}
	busyEvicted := false
	for _, r := range busyPrune {
		if r.Evicted {
			busyEvicted = true
		}
	}
	// Holding the release means the artifact is still present and protected.
	release()
	time.Sleep(*ttl + 30*time.Millisecond)
	pruneResults, err := store.Prune(ctx, pins)
	if err != nil {
		return nil, err
	}
	evicted := false
	for _, r := range pruneResults {
		if r.RouteID == *routeID && r.Evicted {
			evicted = true
		}
	}
	existsAfterEvict := fileExists(firstPath)
	// Re-fetch on demand: capability returns without catalog edits.
	secondPath, release2, err := store.Ensure(ctx, *routeID, src)
	if err != nil {
		return nil, err
	}
	refetchedSize := fileSize(secondPath)
	refetchedSHA, _ := fileSHA(secondPath)
	ready := secondPath == firstPath && refetchedSize == firstSize && (src.SHA256 == "" || strings.EqualFold(refetchedSHA, src.SHA256))
	release2()
	receipts, _ := os.ReadFile(paths.ReceiptsFile)
	return map[string]any{
		"schema": "au10.disk-lifecycle/v1", "route_id": *routeID, "root": rootDir, "ttl_ms": ttl.Milliseconds(),
		"source": *sourcePath, "source_sha256": src.SHA256,
		"first_path": firstPath, "first_size": firstSize,
		"busy_prune_refused": !busyEvicted, "busy_prune": busyPrune,
		"evicted": evicted, "exists_after_eviction": existsAfterEvict, "prune": pruneResults,
		"refetched": ready, "refetched_size": refetchedSize, "refetched_sha256": refetchedSHA,
		"ready_capability_preserved": ready, "receipts_file": paths.ReceiptsFile,
		"receipt_lines":   strings.Count(string(receipts), "\n"),
		"receipt_excerpt": tail(string(receipts)),
	}, nil
}

func fileSHA(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func fileSize(path string) int64 {
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return st.Size()
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func runCancel(args []string) (any, error) {
	fs, err := parseFlags("cancel", args)
	if err != nil {
		return nil, err
	}
	routeID := fs.String("route", "whisper-small", "enabled route id")
	mode := fs.String("mode", "cancel", "cancel|kill")
	scratch := fs.String("scratch", "", "scratch root (default temporary)")
	ledger := fs.String("ledger", "", "capacity ledger path (default temporary)")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	r, ok := catalog.DefaultModels().ByID(*routeID)
	if !ok {
		return nil, fmt.Errorf("route %q not in catalog", *routeID)
	}
	route := routes.New(r)
	if *mode != "cancel" && *mode != "kill" {
		return nil, fmt.Errorf("unknown cancellation mode %q", *mode)
	}
	if *scratch != "" {
		if err := os.MkdirAll(*scratch, 0700); err != nil {
			return nil, err
		}
	}
	scratchRoot, err := os.MkdirTemp(*scratch, "audio-tools-jobs-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratchRoot)
	jobID := filepath.Base(scratchRoot)
	ledgerPath := *ledger
	var cleanupLedger func()
	if ledgerPath == "" {
		dir, err := os.MkdirTemp("", "audio-tools-cancel-ledger-*")
		if err != nil {
			return nil, err
		}
		ledgerPath = filepath.Join(dir, "capacity.db")
		cleanupLedger = func() { _ = os.RemoveAll(dir) }
	}
	if cleanupLedger != nil {
		defer cleanupLedger()
	}
	ctx := context.Background()
	broker, err := sharedcapacity.NewBroker(ctx, ledgerPath)
	if err != nil {
		return nil, err
	}
	defer broker.Close()
	admitter := &routejobs.HostAdmitter{Broker: sharedcapacity.HostBrokerOf(broker)}
	if *mode == "kill" {
		readyFile := filepath.Join(scratchRoot, "kill-ready.json")
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		child := exec.Command(exe, "kill-worker", "--route", *routeID, "--scratch", scratchRoot, "--ledger", ledgerPath, "--ready", readyFile)
		child.Stdout = os.Stderr
		child.Stderr = os.Stderr
		if err := child.Start(); err != nil {
			return nil, err
		}
		pid := child.Process.Pid
		done := make(chan error, 1)
		go func() { done <- child.Wait() }()
		ticker := time.NewTicker(25 * time.Millisecond)
		defer ticker.Stop()
		timer := time.NewTimer(20 * time.Second)
		defer timer.Stop()
		var readyDoc workerReady
		for readyDoc.PID == 0 {
			select {
			case err := <-done:
				return nil, fmt.Errorf("worker exited before readiness: %v", err)
			case <-timer.C:
				_ = child.Process.Kill()
				<-done
				return nil, errors.New("worker readiness timeout")
			case <-ticker.C:
				raw, readErr := os.ReadFile(readyFile)
				if errors.Is(readErr, os.ErrNotExist) {
					continue
				}
				if readErr != nil || json.Unmarshal(raw, &readyDoc) != nil || readyDoc.PID != pid || len(readyDoc.Claims) == 0 || filepath.Dir(readyDoc.Dir) != scratchRoot {
					_ = child.Process.Kill()
					<-done
					return nil, errors.New("invalid worker readiness")
				}
			}
		}
		if err := child.Process.Kill(); err != nil {
			return nil, err
		}
		if err := <-done; err == nil || child.ProcessState.ExitCode() != -1 {
			return nil, fmt.Errorf("unexpected worker exit: %v", err)
		}
		// Admission sweeps dead owners. Release any resulting lease on the same ledger.
		sweepID := routejobs.OwnerID(*routeID, jobID+"-sweep")
		lease, _, err := broker.Admit(ctx, sharedcapacity.Work{OwnerID: sweepID, Demand: sharedcapacity.Demand{CPUMilli: 1}})
		if err != nil {
			return nil, err
		}
		if lease != nil {
			if err := lease.Release(ctx); err != nil {
				return nil, err
			}
		}
		for _, owner := range []string{routejobs.OwnerID(*routeID, jobID), sweepID} {
			active, err := admitter.ActiveClaims(ctx, owner)
			if err != nil {
				return nil, err
			}
			if len(active) != 0 {
				return nil, fmt.Errorf("owner %s still holds %d claims", owner, len(active))
			}
		}
		removed, sweepErr := routejobs.SweepStale(scratchRoot, syscallAlive)
		if sweepErr != nil {
			return nil, sweepErr
		}
		if len(removed) != 1 || removed[0] != readyDoc.Dir || countJobDirs(scratchRoot) != 0 {
			return nil, errors.New("worker directory cleanup unverified")
		}
		if err := os.Remove(readyFile); err != nil {
			return nil, err
		}
		return map[string]any{
			"schema": "au10.cancel-release/v1", "mode": "kill", "route_id": *routeID, "worker_pid": pid,
			"ready": readyDoc, "claims_remaining_after_kill": 0,
			"claims_released_by_shared_owner": true,
			"stale_temporary_dirs_removed":    removed, "temporary_cleanup": len(removed) > 0,
			"temporary_remaining": countJobDirs(scratchRoot),
		}, nil
	}
	// Cancel path: start a job, cancel its context mid-work, prove cleanup.
	jobCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	receipt, runErr := routejobs.Run(jobCtx, admitter, route, jobID, routejobs.Options{
		ScratchRoot: scratchRoot,
		Work: func(ctx context.Context, dir string) error {
			if err := os.WriteFile(filepath.Join(dir, "working.tmp"), []byte("partial job output"), 0600); err != nil {
				return err
			}
			cancel()
			<-ctx.Done()
			return ctx.Err()
		},
	})
	if !errors.Is(runErr, context.Canceled) || !receipt.ClaimsReleased || !receipt.TemporaryRemoved || len(receipt.ClaimIDs) == 0 || countJobDirs(scratchRoot) != 0 {
		return nil, fmt.Errorf("cancel cleanup unverified: %+v: %v", receipt, runErr)
	}
	return map[string]any{
		"schema": "au10.cancel-release/v1", "mode": "cancel", "route_id": *routeID,
		"receipt": receipt, "run_error": errorString(runErr),
		"claims_remaining":        receipt.ClaimsRemaining,
		"temporary_remaining":     countJobDirs(scratchRoot),
		"temporary_files_removed": receipt.TemporaryRemoved,
		"claims_released":         receipt.ClaimsReleased && receipt.ClaimsRemaining == 0,
		"canceled":                receipt.Canceled,
	}, nil
}

func runKillWorker(args []string) (any, error) {
	fs, err := parseFlags("kill-worker", args)
	if err != nil {
		return nil, err
	}
	routeID := fs.String("route", "whisper-small", "route")
	scratch := fs.String("scratch", "", "scratch root")
	ledger := fs.String("ledger", "", "ledger path")
	ready := fs.String("ready", "", "ready file")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	r, ok := catalog.DefaultModels().ByID(*routeID)
	if !ok {
		return nil, fmt.Errorf("route %q not in catalog", *routeID)
	}
	ctx := context.Background()
	broker, err := sharedcapacity.NewBroker(ctx, *ledger)
	if err != nil {
		return nil, err
	}
	defer broker.Close()
	admitter := &routejobs.HostAdmitter{Broker: sharedcapacity.HostBrokerOf(broker)}
	jobID := filepath.Base(*scratch)
	return routejobs.Run(ctx, admitter, routes.New(r), jobID, routejobs.Options{ScratchRoot: *scratch, Work: func(ctx context.Context, dir string) error {
		if err := os.WriteFile(filepath.Join(dir, "working.tmp"), []byte("killed job temporary output"), 0600); err != nil {
			return err
		}
		claims, err := admitter.ActiveClaims(ctx, routejobs.OwnerID(*routeID, jobID))
		if err != nil {
			return err
		}
		doc := workerReady{PID: os.Getpid(), Dir: dir}
		for _, c := range claims {
			doc.Claims = append(doc.Claims, c.ClaimID)
		}
		raw, err := json.Marshal(doc)
		if err != nil {
			return err
		}
		if err := os.WriteFile(*ready+".tmp", raw, 0600); err != nil {
			return err
		}
		if err := os.Rename(*ready+".tmp", *ready); err != nil {
			return err
		}
		<-ctx.Done()
		return ctx.Err()
	}})
}

type workerReady struct {
	PID    int      `json:"pid"`
	Dir    string   `json:"dir"`
	Claims []string `json:"claims"`
}

func countJobDirs(root string) int {
	entries, err := os.ReadDir(root)
	if err != nil {
		return -1
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), "audio-tools-job-") {
			n++
		}
	}
	return n
}

const defaultDeclaration = "internal/catalog/register/portability-matrix.json"

func loadDeclaration(path string) (PortabilityDeclaration, error) {
	var decl PortabilityDeclaration
	raw, err := os.ReadFile(path)
	if err != nil {
		return decl, err
	}
	if err := json.Unmarshal(raw, &decl); err != nil {
		return decl, err
	}
	if decl.SchemaVersion != 1 {
		return decl, errors.New("expected portability declaration version 1")
	}
	return decl, nil
}

func runMatrix(args []string) (any, error) {
	fs, err := parseFlags("matrix", args)
	if err != nil {
		return nil, err
	}
	declPath := fs.String("declaration", defaultDeclaration, "declaration path")
	receiptsPath := fs.String("receipts", "internal/catalog/register/portability-receipts.json", "receipts path")
	recordLinux := fs.Bool("record-linux", false, "record this host's measured receipt")
	dbPath := fs.String("db", "../data/audio-tools.db", "evidence store path")
	condition := fs.String("condition", defaultCondition, "condition key")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	decl, err := loadDeclaration(*declPath)
	if err != nil {
		return nil, err
	}
	receipts := PortabilityReceiptFile{SchemaVersion: 1}
	if raw, err := os.ReadFile(*receiptsPath); err == nil {
		if err := json.Unmarshal(raw, &receipts); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var recordingID string
	if *recordLinux {
		if *condition != decl.Condition {
			return nil, errors.New("measurement condition must match portability declaration")
		}
		platform := defaultPlatform
		profiles, err := loadProfiles(*dbPath, platform, *condition)
		if err != nil {
			return nil, err
		}
		node, _ := os.Hostname()
		receipt := PortabilityReceipt{Condition: *condition, Node: node, Arch: runtime.GOARCH,
			OSVersion: hostOSVersion(), Outcome: "passed", ObservedAt: time.Now().UTC().Format(time.RFC3339Nano)}
		byRoute := map[string][]ProfileSample{}
		for _, p := range profiles {
			byRoute[p.RouteID] = append(byRoute[p.RouteID], p)
		}
		for _, id := range decl.RequiredRoutes {
			receipt.Profiles = append(receipt.Profiles, byRoute[id]...)
		}
		// Map declaration platform id ("linux") to receipt platform key.
		for _, p := range decl.Platforms {
			if p.OS == runtime.GOOS && p.Arch == runtime.GOARCH {
				if recordingID != "" {
					return nil, errors.New("multiple declarations for this host")
				}
				recordingID = p.ID
			}
		}
		if recordingID == "" {
			return nil, errors.New("host platform is undeclared")
		}
		receipt.Platform = recordingID
		replaced := false
		for i := range receipts.Receipts {
			if receipts.Receipts[i].Platform == receipt.Platform {
				receipts.Receipts[i] = receipt
				replaced = true
				break
			}
		}
		if !replaced {
			receipts.Receipts = append(receipts.Receipts, receipt)
		}
	}
	matrix, err := BuildPortabilityMatrix(decl, receipts)
	if err != nil {
		return nil, err
	}
	if *recordLinux {
		qualified := false
		for _, row := range matrix.Rows {
			if row.Platform == recordingID && row.Qualified {
				qualified = true
			}
		}
		if !qualified {
			return nil, errors.New("incomplete host profiles, existing receipts preserved")
		}
		encoded, err := json.MarshalIndent(receipts, "", "  ")
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(*receiptsPath, append(encoded, '\n'), 0o600); err != nil {
			return nil, err
		}
	}
	return map[string]any{"schema": "au10.portability-matrix-output/v1", "matrix": matrix, "receipts_path": *receiptsPath}, nil
}

func hostOSVersion() string {
	if raw, err := os.ReadFile("/etc/os-release"); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(line, "PRETTY_NAME=") {
				return strings.Trim(strings.TrimPrefix(line, "PRETTY_NAME="), "\"")
			}
		}
	}
	return runtime.GOOS
}
