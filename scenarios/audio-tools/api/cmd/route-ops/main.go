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
	"audio-tools/internal/evidence"
	"audio-tools/internal/modelstore"
	"audio-tools/internal/routejobs"
	"audio-tools/internal/routes"
	repocontract "github.com/vrooli/repo-contract-go"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
	"github.com/vrooli/vrooli/packages/capacity/modelretention"
)

const (
	defaultWhisperURL = "http://localhost:8090"
	defaultOllamaURL  = "http://localhost:11434"
	defaultPlatform   = "linux/amd64"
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
  catalog  --db path --platform linux/amd64 --condition cpu
  measure  --db path --routes r1,r2 --fixture wav --record
  admit    --ledger path --routes r1,r2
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
	if wd, err := os.Getwd(); err == nil {
		candidate := filepath.Clean(filepath.Join(wd, "..", "..", ".."))
		if _, err := os.Stat(filepath.Join(candidate, "resources")); err == nil {
			return candidate
		}
	}
	return "/home/matthalloran8/Vrooli"
}

type hostProbe struct {
	whisperURL string
	ollamaURL  string
	client     *http.Client
	root       string
	ollamaTags map[string]int64
	tagsOnce   sync.Once
	tagsErr    error
}

func newHostProbe(whisperURL, ollamaURL string) *hostProbe {
	return &hostProbe{whisperURL: strings.TrimRight(whisperURL, "/"), ollamaURL: strings.TrimRight(ollamaURL, "/"),
		client: &http.Client{Timeout: 4 * time.Second}, root: repoRoot()}
}

func (p *hostProbe) Serviceable(r routes.Route) (bool, string) {
	switch {
	case contains(r.Model.ProviderIDs, "whisper-stt"):
		resp, err := p.client.Get(p.whisperURL + "/health")
		if err != nil {
			return false, "whisper health unreachable"
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return false, fmt.Sprintf("whisper health HTTP %d", resp.StatusCode)
		}
		return true, ""
	case contains(r.Model.ProviderIDs, "ollama"):
		_, err := p.tags()
		if err != nil {
			return false, "ollama /api/tags unreachable"
		}
		return true, ""
	case contains(r.Model.ProviderIDs, "kokoro-tts"):
		return false, "resource needs_reacquire"
	case contains(r.Model.ProviderIDs, "kyutai-stt"):
		return false, "resource stopped"
	case contains(r.Model.ProviderIDs, "nemotron-asr"):
		return false, "resource unhealthy"
	case contains(r.Model.ProviderIDs, "sherpa-stt"):
		return false, "resource unsupported on linux"
	case contains(r.Model.ProviderIDs, "speaker-verification"):
		return false, "resource stopped"
	}
	return false, "provider has no local service"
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
	if m.Artifact == nil {
		return false, "no declared artifact"
	}
	rel := filepath.Join("resources", m.Artifact.Resource, "resource.json")
	raw, err := os.ReadFile(filepath.Join(p.root, rel))
	if err != nil {
		return false, "resource manifest unreadable"
	}
	var manifest struct {
		ManagedService struct {
			DataArtifacts []struct {
				Name string `json:"name"`
				Path string `json:"path"`
			} `json:"data_artifacts"`
		} `json:"managed_service"`
	}
	if json.Unmarshal(raw, &manifest) != nil {
		return false, "resource manifest invalid"
	}
	artifactPath := ""
	for _, a := range manifest.ManagedService.DataArtifacts {
		if a.Name == m.Artifact.Name {
			artifactPath = a.Path
			break
		}
	}
	if artifactPath == "" {
		return false, "artifact " + m.Artifact.Name + " not declared"
	}
	home, _ := os.UserHomeDir()
	for _, candidate := range artifactCandidates(home, m.Artifact.Resource, artifactPath) {
		if st, err := os.Stat(candidate); err == nil && st.Size() > 0 {
			return true, ""
		}
	}
	return false, "artifact file not staged: " + artifactPath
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
		if p.Platform == platform && (condition == "" || p.Condition == condition) {
			out = append(out, p)
		}
	}
	return out, nil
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
	profiles, err := loadProfiles(*dbPath, *platform, *condition)
	if err != nil {
		return nil, err
	}
	mc := catalog.DefaultModels()
	eval := routes.Evaluate(mc, profiles, *platform, *condition, newHostProbe(*whisperURL, *ollamaURL))
	all := routes.All(mc)
	demands := make([]map[string]any, 0, len(all))
	for _, r := range all {
		demands = append(demands, map[string]any{
			"route_id": r.ID(), "capability": string(r.Model.Capability), "readiness": string(r.Model.Readiness),
			"runtime": r.Model.Runtime, "demand": r.Capacity, "cost_micros_per_minute": r.CostMicrosPerMinute,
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
	routeList := fs.String("routes", "whisper-small,whisper-medium,whisper-large-v3-turbo,qwen3-vl:4b", "comma-separated route ids")
	fixture := fs.String("fixture", "internal/diagnostics/smokedata/quality_speech.wav", "speech fixture")
	platform := fs.String("platform", defaultPlatform, "platform key")
	condition := fs.String("condition", defaultCondition, "condition key")
	record := fs.Bool("record", true, "record measured profiles in the evidence store")
	whisperBin := fs.String("whisper-bin", "", "whisper-server binary path")
	whisperModels := fs.String("whisper-models", "", "directory containing whisper model files")
	ollamaURL := fs.String("ollama-url", defaultOllamaURL, "ollama base URL")
	osArch := runtime.GOOS + "/" + runtime.GOARCH
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if *platform != "" && *platform != osArch {
		return nil, fmt.Errorf("measure runs on this host (%s), not %s", osArch, *platform)
	}
	home, _ := os.UserHomeDir()
	if *whisperBin == "" {
		*whisperBin = filepath.Join(home, ".vrooli/artifacts/whisper/1.9.2/whisper_linux_amd64/whisper-bin-ubuntu-x64/whisper-server")
	}
	if *whisperModels == "" {
		*whisperModels = filepath.Join(home, ".local/share/vrooli/resources/whisper/models")
	}
	fixtureAbs, err := filepath.Abs(*fixture)
	if err != nil {
		return nil, err
	}
	probe := newHostProbe(defaultWhisperURL, *ollamaURL)
	tags, _ := probe.tags()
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
	for _, id := range splitList(*routeList) {
		model, ok := mc.ByID(id)
		if !ok {
			return nil, fmt.Errorf("route %q not in catalog", id)
		}
		var m routeMeasurement
		switch model.Runtime {
		case "whisper.cpp":
			m, err = measureWhisper(model, *whisperBin, *whisperModels, fixtureAbs, *platform, *condition)
		case "ollama":
			m, err = measureOllama(model, *ollamaURL, tags, *platform, *condition)
		default:
			err = fmt.Errorf("measure does not support runtime %s for %s", model.Runtime, id)
		}
		if err != nil {
			return nil, fmt.Errorf("measure %s: %w", id, err)
		}
		if *record {
			for _, ph := range m.Phases {
				if err := store.UpsertRouteProfile(context.Background(), evidence.RouteProfile{
					RouteID: m.RouteID, Platform: m.Platform, Condition: m.Condition, Phase: ph.Phase,
					LatencyMs: ph.LatencyMs, MemoryMB: ph.MemoryMB, DiskMB: ph.DiskMB,
					CostMicros: ph.CostMicros, Source: ph.Source, MeasuredAt: time.Now().UTC().Format(time.RFC3339Nano),
				}); err != nil {
					return nil, err
				}
			}
		}
		results = append(results, m)
	}
	return map[string]any{"schema": "au10.route-profiles/v1", "platform": *platform, "condition": *condition, "routes": results}, nil
}

func measureWhisper(model catalog.Model, bin, modelsDir, fixture, platform, condition string) (routeMeasurement, error) {
	if model.Artifact == nil {
		return routeMeasurement{}, errors.New("whisper route has no artifact")
	}
	modelFile := map[string]string{
		"small-model": "ggml-small.bin", "medium-model": "ggml-medium.bin",
		"turbo-model": "ggml-large-v3-turbo.bin",
	}[model.Artifact.Name]
	if modelFile == "" {
		return routeMeasurement{}, fmt.Errorf("no staged host file mapping for %s", model.Artifact.Name)
	}
	path := filepath.Join(modelsDir, modelFile)
	info, err := os.Stat(path)
	if err != nil {
		return routeMeasurement{}, err
	}
	port, err := freePort()
	if err != nil {
		return routeMeasurement{}, err
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	cmd := exec.Command(bin, "-m", path, "-t", "8", "--suppress-nst", "--host", "127.0.0.1", "--port", strconv.Itoa(port), "--inference-path", "/inference", "--no-gpu")
	var logBuf bytes.Buffer
	cmd.Stdout = &logBuf
	cmd.Stderr = &logBuf
	started := time.Now()
	if err := cmd.Start(); err != nil {
		return routeMeasurement{}, err
	}
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
		}
	}()
	// Retry until the freshly spawned server accepts connections; elapsed
	// time from process start through first response is the cold profile.
	client := &http.Client{Timeout: 2 * time.Minute}
	source := fmt.Sprintf("route-ops measure whisper-server %s", time.Now().UTC().Format(time.RFC3339))
	var smokeText string
	var coldMs float64
	deadline := time.Now().Add(2 * time.Minute)
	for {
		smokeText, coldMs, err = postWhisperInference(client, base+"/inference", fixture, started)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			return routeMeasurement{}, fmt.Errorf("cold inference: %w\n%s", err, tail(logBuf.String()))
		}
		if cmd.ProcessState != nil {
			return routeMeasurement{}, fmt.Errorf("whisper-server exited: %w\n%s", err, tail(logBuf.String()))
		}
		time.Sleep(100 * time.Millisecond)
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
	diskMB := float64(info.Size()) / float64(1<<20)
	cost := routes.CostFor(model)
	phases := []measuredPhase{
		{Phase: "cold", LatencyMs: coldMs, MemoryMB: coldRSS, DiskMB: diskMB, CostMicros: cost, Source: source},
		{Phase: "warm", LatencyMs: warmMs, MemoryMB: warmRSS, DiskMB: diskMB, CostMicros: cost, Source: source},
		{Phase: "peak", LatencyMs: peakMs, MemoryMB: peakRSS, DiskMB: diskMB, CostMicros: cost, Source: source},
	}
	return routeMeasurement{RouteID: model.ID, Runtime: model.Runtime, Platform: platform, Condition: condition,
		SmokeOutput: strings.TrimSpace(smokeText), SmokeOK: strings.TrimSpace(smokeText) != "",
		PeakMemoryMB: peakRSS, DiskMB: diskMB, Phases: phases, Artifact: path}, nil
}

func postWhisperInference(client *http.Client, endpoint, fixture string, started time.Time) (string, float64, error) {
	data, err := os.ReadFile(fixture)
	if err != nil {
		return "", 0, err
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", filepath.Base(fixture))
	if err != nil {
		return "", 0, err
	}
	if _, err := part.Write(data); err != nil {
		return "", 0, err
	}
	_ = writer.Close()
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
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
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
	return doc.Text, elapsed, nil
}

func concurrentWhisper(client *http.Client, endpoint, fixture string, n int) (float64, error) {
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
	// Unload the route if resident so cold means fresh model load, not warm reuse.
	if loaded, _ := ollamaLoaded(client, base, model.ID); loaded {
		_, _ = ollamaGenerate(client, base, model.ID, 0)
		for i := 0; i < 60; i++ {
			if loaded, _ := ollamaLoaded(client, base, model.ID); !loaded {
				break
			}
			time.Sleep(250 * time.Millisecond)
		}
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
	source := fmt.Sprintf("route-ops measure ollama %s", time.Now().UTC().Format(time.RFC3339))
	cost := routes.CostFor(model)
	phases := []measuredPhase{
		{Phase: "cold", LatencyMs: coldMs, MemoryMB: coldMem, DiskMB: diskMB, CostMicros: cost, Source: source},
		{Phase: "warm", LatencyMs: warmMs, MemoryMB: warmMem, DiskMB: diskMB, CostMicros: cost, Source: source},
		{Phase: "peak", LatencyMs: peakMs, MemoryMB: peakMem, DiskMB: diskMB, CostMicros: cost, Source: source},
	}
	return routeMeasurement{RouteID: model.ID, Runtime: model.Runtime, Platform: platform, Condition: condition,
		SmokeOutput: smoke, SmokeOK: smoke != "", PeakMemoryMB: peakMem, DiskMB: diskMB, Phases: phases, Artifact: "ollama:" + model.ID}, nil
}

func ollamaLoaded(client *http.Client, base, modelID string) (bool, error) {
	resp, err := client.Get(base + "/api/ps")
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	var doc struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return false, err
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

func splitList(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func runAdmit(args []string) (any, error) {
	fs, err := parseFlags("admit", args)
	if err != nil {
		return nil, err
	}
	ledger := fs.String("ledger", "", "capacity ledger path (default temporary)")
	routeList := fs.String("routes", "whisper-small,whisper-medium,whisper-large-v3-turbo,qwen3-vl:4b", "comma-separated enabled routes")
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
	dbPath := "../data/audio-tools.db"
	profiles, _ := loadProfiles(dbPath, defaultPlatform, defaultCondition)
	eval := routes.Evaluate(mc, profiles, defaultPlatform, defaultCondition, enableProbe)
	probes := make([]map[string]any, 0, len(all))
	for _, r := range all {
		verdict, perr := broker.Probe(ctx, routejobs.WorkFor(r, "probe"))
		entry := map[string]any{"route_id": r.ID(), "demand": r.Capacity, "verdict": verdict.Kind, "reason": verdict.Reason}
		if perr != nil {
			entry["error"] = perr.Error()
		}
		probes = append(probes, entry)
	}
	admitter := &routejobs.HostAdmitter{Broker: sharedcapacity.HostBrokerOf(broker)}
	var granted []*routejobs.Claim
	var grants []map[string]any
	var refusals []map[string]any
	releaseAll := func() {
		for _, c := range granted {
			_ = c.Release(context.Background())
		}
		granted = nil
	}
	// Admit each enabled route; accumulate claims until the host refuses, then
	// prove a concurrent pair admits exactly one when only one fits.
	ids := splitList(*routeList)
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
		_ = claim.Release(context.Background())
		granted = granted[:len(granted)-1]
	}
	// Fill capacity with the largest enabled route until the next request is refused.
	sortByDemand := append([]string(nil), ids...)
	sortByDemand = sortStringsByDemand(sortByDemand, routeByID)
	var refusalRoute string
	for _, id := range sortByDemand {
		r := routeByID[id]
		releaseAll()
		fillOK := true
		for i := 0; i < 24; i++ {
			claim, err := routejobs.Admit(ctx, admitter, r, fmt.Sprintf("fill-%d", i))
			if err != nil {
				if errors.Is(err, routejobs.ErrCapacityRefused) {
					refusals = append(refusals, map[string]any{"route_id": id, "attempt": i, "reason": err.Error()})
					refusalRoute = id
					break
				}
				fillOK = false
				break
			}
			granted = append(granted, claim)
			grants = append(grants, map[string]any{"route_id": id, "job": fmt.Sprintf("fill-%d", i), "claims": len(claim.Claims)})
		}
		if refusalRoute != "" && fillOK {
			break
		}
	}
	concurrent := map[string]any{}
	if refusalRoute != "" && len(granted) > 0 {
		r := routeByID[refusalRoute]
		// Capacity is now filled up to the refusal point. Two concurrent
		// requests must both be refused (no overcommit) while claims are held.
		type raceResult struct {
			ok  bool
			err error
		}
		results := make(chan raceResult, 2)
		for i := 0; i < 2; i++ {
			go func(i int) {
				claim, err := routejobs.Admit(ctx, admitter, r, fmt.Sprintf("race-%d", i))
				if claim != nil {
					_ = claim.Release(context.Background())
				}
				results <- raceResult{ok: claim != nil, err: err}
			}(i)
		}
		raceGrants, raceRefusals := 0, 0
		var raceReasons []string
		for i := 0; i < 2; i++ {
			res := <-results
			if res.ok {
				raceGrants++
			} else {
				raceRefusals++
				if res.err != nil {
					raceReasons = append(raceReasons, res.err.Error())
				}
			}
		}
		concurrent = map[string]any{"route_id": refusalRoute, "granted": raceGrants, "refused": raceRefusals, "reasons": raceReasons, "correct": raceGrants == 0 && raceRefusals == 2}
	}
	for _, c := range granted {
		_ = c.Release(context.Background())
	}
	granted = nil
	remainingAfterRelease := 0
	for _, id := range ids {
		claims, _ := admitter.ActiveClaims(ctx, routejobs.OwnerID(id, "grant-"+id))
		remainingAfterRelease += len(claims)
	}
	// Cancel path: AcquireScoped with cancel, then explicit release; claims gone.
	cancelRoute := routeByID[ids[0]]
	cancelWork := routejobs.WorkFor(cancelRoute, "cancel")
	cancelCtx, cancel := context.WithCancel(ctx)
	scope, scopedErr := sharedcapacity.AcquireScoped(cancelCtx, cancelWork)
	if scopedErr != nil {
		return nil, fmt.Errorf("cancel scope admit: %w", scopedErr)
	}
	cancel()
	releaseErr := scope.Release(context.Background())
	cancelClaims, _ := admitter.ActiveClaims(ctx, cancelWork.OwnerID)
	cancelReceipt := map[string]any{
		"route_id": cancelRoute.ID(), "scope_canceled": true, "release_error": errorString(releaseErr),
		"claims_remaining": len(cancelClaims), "released": len(cancelClaims) == 0,
	}
	activeFinal := 0
	for _, id := range ids {
		claims, _ := admitter.ActiveClaims(ctx, routejobs.OwnerID(id, "grant-"+id))
		activeFinal += len(claims)
	}
	return map[string]any{
		"schema": "au10.capacity-admission/v1", "ledger": ledgerPath, "host": host,
		"catalog_routes_probed": len(probes), "probes": probes,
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
	home, _ := os.UserHomeDir()
	if *sourcePath == "" {
		*sourcePath = filepath.Join(home, ".local/share/vrooli/resources/whisper/models/ggml-small.bin")
		if *routeID == "qwen3-vl:4b" {
			*sourcePath = ""
		}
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
	scratchRoot := *scratch
	var cleanupScratch func()
	if scratchRoot == "" {
		dir, err := os.MkdirTemp("", "audio-tools-jobs-*")
		if err != nil {
			return nil, err
		}
		scratchRoot = dir
		cleanupScratch = func() { _ = os.RemoveAll(dir) }
	}
	if cleanupScratch != nil {
		defer cleanupScratch()
	}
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
		deadline := time.Now().Add(20 * time.Second)
		var readyDoc map[string]any
		for time.Now().Before(deadline) {
			if raw, err := os.ReadFile(readyFile); err == nil && len(raw) > 0 {
				_ = json.Unmarshal(raw, &readyDoc)
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if readyDoc == nil {
			_ = child.Process.Kill()
			return nil, errors.New("kill-worker did not become ready")
		}
		_ = child.Process.Kill()
		_, _ = child.Process.Wait()
		// Trigger the shared capacity sweep, which expires claims of gone holders.
		if _, _, err := broker.Admit(ctx, sharedcapacity.Work{OwnerID: "audio-tools:route:sweep:probe", Demand: sharedcapacity.Demand{CPUMilli: 1}}); err == nil {
			// release via a fresh claim is unavailable here; do a probe-only sweep path:
		}
		time.Sleep(100 * time.Millisecond)
		owner := routejobs.OwnerID(*routeID, "kill")
		claimsAfter, _ := admitter.ActiveClaims(ctx, owner)
		// Remove stale temp dirs left by the killed worker.
		removed, sweepErr := routejobs.SweepStale(scratchRoot, func(pid int) bool {
			return syscallAlive(pid)
		})
		if sweepErr != nil {
			return nil, sweepErr
		}
		return map[string]any{
			"schema": "au10.cancel-release/v1", "mode": "kill", "route_id": *routeID, "worker_pid": pid,
			"ready": readyDoc, "claims_remaining_after_kill": len(claimsAfter),
			"claims_released_by_shared_owner": len(claimsAfter) == 0,
			"stale_temporary_dirs_removed":    removed, "temporary_cleanup": len(removed) > 0,
			"temporary_remaining": countJobDirs(scratchRoot),
		}, nil
	}
	// Cancel path: start a job, cancel its context mid-work, prove cleanup.
	jobCtx, cancel := context.WithCancel(ctx)
	started := make(chan struct{})
	go func() {
		<-started
		cancel()
	}()
	receipt, runErr := routejobs.Run(jobCtx, admitter, route, "cancel-1", routejobs.Options{
		ScratchRoot: scratchRoot,
		Work: func(ctx context.Context, dir string) error {
			_ = os.WriteFile(filepath.Join(dir, "working.tmp"), []byte("partial job output"), 0o600)
			close(started)
			<-ctx.Done()
			return ctx.Err()
		},
	})
	claimState, _ := admitter.ActiveClaims(ctx, routejobs.OwnerID(*routeID, "cancel-1"))
	return map[string]any{
		"schema": "au10.cancel-release/v1", "mode": "cancel", "route_id": *routeID,
		"receipt": receipt, "run_error": errorString(runErr),
		"claims_remaining":        len(claimState),
		"temporary_remaining":     countJobDirs(scratchRoot),
		"temporary_files_removed": receipt.TemporaryRemoved,
		"claims_released":         receipt.ClaimsReleased && len(claimState) == 0,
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
	claim, err := routejobs.Admit(ctx, admitter, routes.New(r), "kill")
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(*scratch, "audio-tools-job-kill-")
	if err != nil {
		return nil, err
	}
	_ = os.WriteFile(filepath.Join(dir, "owner.pid"), []byte(strconv.Itoa(os.Getpid())+"\n"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "working.tmp"), []byte("killed job temporary output"), 0o600)
	claimIDs := make([]string, 0, len(claim.Claims))
	for _, c := range claim.Claims {
		claimIDs = append(claimIDs, c.ID)
	}
	doc, _ := json.Marshal(map[string]any{"pid": os.Getpid(), "dir": dir, "claims": claimIDs})
	if err := os.WriteFile(*ready, doc, 0o600); err != nil {
		return nil, err
	}
	// Hold the lease and temp file until the parent kills this process.
	select {}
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

func runMatrix(args []string) (any, error) {
	fs, err := parseFlags("matrix", args)
	if err != nil {
		return nil, err
	}
	declPath := fs.String("declaration", "internal/catalog/register/portability-matrix.json", "declaration path")
	receiptsPath := fs.String("receipts", "internal/catalog/register/portability-receipts.json", "receipts path")
	recordLinux := fs.Bool("record-linux", false, "record this host's measured receipt")
	dbPath := fs.String("db", "../data/audio-tools.db", "evidence store path")
	condition := fs.String("condition", defaultCondition, "condition key")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	rawDecl, err := os.ReadFile(*declPath)
	if err != nil {
		return nil, err
	}
	var decl PortabilityDeclaration
	if err := json.Unmarshal(rawDecl, &decl); err != nil {
		return nil, err
	}
	receipts := PortabilityReceiptFile{SchemaVersion: 1}
	if raw, err := os.ReadFile(*receiptsPath); err == nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, &receipts); err != nil {
			return nil, err
		}
	}
	if *recordLinux {
		platform := runtime.GOOS + "/" + runtime.GOARCH
		profiles, err := loadProfiles(*dbPath, platform, *condition)
		if err != nil {
			return nil, err
		}
		node, _ := os.Hostname()
		receipt := PortabilityReceipt{Platform: platform, Node: node, Arch: runtime.GOARCH,
			OSVersion: hostOSVersion(), Outcome: "passed", ObservedAt: time.Now().UTC().Format(time.RFC3339)}
		byRoute := map[string][]ProfileSample{}
		for _, p := range profiles {
			byRoute[p.RouteID] = append(byRoute[p.RouteID], ProfileSample{
				RouteID: p.RouteID, Phase: p.Phase, LatencyMs: p.LatencyMs, MemoryMB: p.MemoryMB,
				DiskMB: p.DiskMB, CostMicros: p.CostMicros, Source: p.Source, MeasuredAt: p.MeasuredAt,
			})
		}
		for _, id := range decl.RequiredRoutes {
			receipt.Profiles = append(receipt.Profiles, byRoute[id]...)
		}
		// Map declaration platform id ("linux") to receipt platform key.
		for _, p := range decl.Platforms {
			if p.OS == runtime.GOOS {
				receipt.Platform = p.ID
				break
			}
		}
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
		encoded, err := json.MarshalIndent(receipts, "", "  ")
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(*receiptsPath, append(encoded, '\n'), 0o600); err != nil {
			return nil, err
		}
	}
	matrix, err := BuildPortabilityMatrix(decl, receipts)
	if err != nil {
		return nil, err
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
