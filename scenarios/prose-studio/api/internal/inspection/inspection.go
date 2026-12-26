// Package inspection provides recipient-facing, explainable document checks.
package inspection

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"prose-studio/internal/formats"
)

const pangramBaseURL = "https://text.external-api.pangram.com"

type Finding struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Detail   string `json:"detail"`
	Severity string `json:"severity"`
	Line     int    `json:"line,omitempty"`
	Evidence string `json:"evidence,omitempty"`
}
type Provider struct {
	Name      string `json:"name"`
	Available bool   `json:"available"`
}
type Analysis struct {
	Providers   []Provider       `json:"providers"`
	ReaderText  string           `json:"readerText"`
	WordCount   int              `json:"wordCount"`
	Readability string           `json:"readability"`
	Findings    []Finding        `json:"findings"`
	Detectors   []DetectorResult `json:"detectors"`
	Limitations []string         `json:"limitations"`
}
type DetectorResult struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Summary string `json:"summary,omitempty"`
	Detail  string `json:"detail,omitempty"`
	TaskID  string `json:"taskId,omitempty"`
}

// Detector is intentionally small so additional organization-approved detectors can be registered.
type Detector interface {
	Name() string
	Detect(context.Context, string) DetectorResult
}
type Pangram struct {
	Client *http.Client
	APIKey string
}

func (p Pangram) Available() bool { return strings.TrimSpace(p.APIKey) != "" }
func (p Pangram) Name() string    { return "pangram" }
func (p Pangram) Detect(ctx context.Context, text string) DetectorResult {
	if !p.Available() {
		return DetectorResult{Name: p.Name(), Status: "unavailable", Detail: "PANGRAM_API_KEY is not configured; no text was sent."}
	}
	c := detectorClient(p.Client)
	body, _ := json.Marshal(map[string]any{"text": text, "public_dashboard_link": false})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, pangramBaseURL+"/task", bytes.NewReader(body))
	if err != nil {
		return DetectorResult{Name: p.Name(), Status: "error", Detail: "Could not prepare request."}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", p.APIKey)
	resp, err := c.Do(req)
	if err != nil {
		return DetectorResult{Name: p.Name(), Status: "error", Detail: "Pangram request failed."}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return DetectorResult{Name: p.Name(), Status: "error", Detail: "Pangram returned HTTP " + resp.Status}
	}
	var accepted struct {
		TaskID string `json:"task_id"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&accepted) != nil {
		return DetectorResult{Name: p.Name(), Status: "error", Detail: "Pangram response was not understood."}
	}
	if accepted.TaskID != "" {
		if !validPangramTaskID(accepted.TaskID) {
			return DetectorResult{Name: p.Name(), Status: "error", Detail: "Pangram response contained an invalid task ID."}
		}
		deadline := time.NewTimer(8 * time.Second)
		defer deadline.Stop()
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			result, status := p.readTask(ctx, c, accepted.TaskID)
			result.TaskID = accepted.TaskID
			if status != "running" {
				return result
			}
			select {
			case <-ctx.Done():
				return DetectorResult{Name: p.Name(), Status: "pending", TaskID: accepted.TaskID, Detail: "Pangram accepted the scan, but the request ended before a result was ready. Task " + accepted.TaskID}
			case <-deadline.C:
				return DetectorResult{Name: p.Name(), Status: "pending", TaskID: accepted.TaskID, Detail: "Pangram scan is still processing. Task " + accepted.TaskID}
			case <-ticker.C:
			}
		}
	}
	return DetectorResult{Name: p.Name(), Status: "error", Detail: "Pangram response contained no task ID."}
}

func (p Pangram) readTask(ctx context.Context, c *http.Client, taskID string) (DetectorResult, string) {
	url := pangramBaseURL + "/task/" + taskID
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return DetectorResult{Name: p.Name(), Status: "error", Detail: "Could not prepare result request."}, "error"
	}
	req.Header.Set("x-api-key", p.APIKey)
	resp, err := c.Do(req)
	if err != nil {
		return DetectorResult{Name: p.Name(), Status: "error", Detail: "Pangram result request failed."}, "error"
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return DetectorResult{Name: p.Name(), Status: "error", Detail: "Pangram result returned HTTP " + resp.Status}, "error"
	}
	var result struct {
		Stage            string   `json:"stage"`
		Headline         string   `json:"headline"`
		Prediction       string   `json:"prediction"`
		FractionAI       *float64 `json:"fraction_ai"`
		FractionAssisted *float64 `json:"fraction_ai_assisted"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result) != nil {
		return DetectorResult{Name: p.Name(), Status: "error", Detail: "Pangram result was not understood."}, "error"
	}
	switch result.Stage {
	case "STAGE_SUCCESS":
		if (result.FractionAI != nil && (*result.FractionAI < 0 || *result.FractionAI > 1)) ||
			(result.FractionAssisted != nil && (*result.FractionAssisted < 0 || *result.FractionAssisted > 1)) ||
			(strings.TrimSpace(result.Headline) == "" && strings.TrimSpace(result.Prediction) == "" && result.FractionAI == nil && result.FractionAssisted == nil) {
			return DetectorResult{Name: p.Name(), Status: "error", Detail: "Pangram returned an incomplete or invalid result. Check the task again."}, "error"
		}
		detail := result.Headline
		if detail == "" {
			detail = result.Prediction
		}
		if result.FractionAI != nil {
			detail += " · AI segments " + formatPercent(*result.FractionAI)
		}
		if result.FractionAssisted != nil {
			detail += " · AI-assisted segments " + formatPercent(*result.FractionAssisted)
		}
		return DetectorResult{Name: p.Name(), Status: "complete", Summary: "Pangram result", Detail: detail}, "complete"
	case "STAGE_FAILED":
		return DetectorResult{Name: p.Name(), Status: "error", Detail: "Pangram could not complete the scan."}, "error"
	case "":
		return DetectorResult{Name: p.Name(), Status: "error", Detail: "Pangram returned no task stage. Check the task again."}, "error"
	default:
		return DetectorResult{Name: p.Name(), Status: "pending", Detail: "Pangram is processing the scan."}, "running"
	}
}
func formatPercent(v float64) string { return strconv.FormatFloat(v*100, 'f', 1, 64) + "%" }

type Handler struct{ detectors []Detector }

type Config struct{ Detectors []Detector }

func New(detectors ...Detector) *Handler {
	h := &Handler{}
	seen := map[string]bool{"local-signals": true, "": true}
	for _, d := range detectors {
		if !seen[d.Name()] {
			h.detectors = append(h.detectors, d)
			seen[d.Name()] = true
		}
	}
	return h
}

// Register mounts inspection endpoints on the supplied API mux.
func Register(mux *http.ServeMux) {
	RegisterConfigured(mux, Config{Detectors: configuredDetectors(os.Getenv("PROSE_STUDIO_INSPECTION_DETECTORS"))})
}

// RegisterConfigured accepts multiple detector implementations; every configured detector
// requires explicit per-request consent before receiving document text.
func RegisterConfigured(mux *http.ServeMux, config Config) {
	h := New(config.Detectors...)
	mux.Handle("/api/v1/inspection/pangram/task", http.HandlerFunc(h.pangramTask))
	mux.Handle("/api/v1/inspection/", h)
}

// Do not follow redirects carrying a private document or API key.
func detectorClient(client *http.Client) *http.Client {
	var c http.Client
	if client != nil {
		c = *client
	}
	if c.Timeout == 0 {
		c.Timeout = 12 * time.Second
	}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &c
}

var providers = map[string]func() Detector{
	"pangram": func() Detector { return Pangram{APIKey: os.Getenv("PANGRAM_API_KEY")} },
	"gptzero": func() Detector { return GPTZero{APIKey: os.Getenv("GPTZERO_API_KEY")} },
}

func configuredDetectors(raw string) []Detector {
	if strings.TrimSpace(raw) == "" {
		raw = "pangram,gptzero"
	}
	var detectors []Detector
	for _, name := range strings.Split(raw, ",") {
		if build := providers[strings.TrimSpace(name)]; build != nil {
			detectors = append(detectors, build())
		}
	}
	return detectors
}
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		Draft           string   `json:"draft"`
		Text            string   `json:"text"`
		Situation       string   `json:"situation"`
		ConsentExternal bool     `json:"consentExternal"`
		Detectors       []string `json:"detectors"`
		Resume          string   `json:"resume"`
		Job             string   `json:"job"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in) != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/inspection/"), "/")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	switch path {
	case "analyze":
		if in.Draft != "" {
			if in.Text != "" {
				http.Error(w, "provide draft source or plain text, not both", http.StatusBadRequest)
				return
			}
			in.Text = formats.ReaderText(in.Draft)
		}
		if strings.TrimSpace(in.Text) == "" {
			http.Error(w, "text is required", http.StatusBadRequest)
			return
		}
		out := Analyze(in.Text, in.Situation)
		out.Findings = append(out.Findings, spellingFindings(r.Context(), in.Text)...)
		out.Findings = append(out.Findings, grammarFindings(r.Context(), in.Text)...)
		// The local detector is consent-free: it runs on the host and sends
		// nothing. External detectors below stay behind explicit consent.
		out.Detectors = append(out.Detectors, LocalDetect(r.Context(), in.Text))
		available := map[string]bool{}
		out.Providers = []Provider{}
		for _, d := range h.detectors {
			ready := true
			if status, ok := d.(interface{ Available() bool }); ok {
				ready = status.Available()
			}
			available[d.Name()] = ready
			out.Providers = append(out.Providers, Provider{Name: d.Name(), Available: ready})
		}
		// Validate every destination before sending anything. A configuration
		// change between review and submission must never widen the recipient list.
		selected := map[string]bool{}
		if in.ConsentExternal && len(in.Detectors) == 0 {
			http.Error(w, "choose the external detectors for this scan", 400)
			return
		}
		for _, name := range in.Detectors {
			if !in.ConsentExternal || !available[name] {
				http.Error(w, "choose available detectors and confirm this scan", 400)
				return
			}
			selected[name] = true
		}
		for _, d := range h.detectors {
			if !selected[d.Name()] {
				out.Detectors = append(out.Detectors, DetectorResult{Name: d.Name(), Status: "skipped", Detail: "No text sent."})
				continue
			}
			result := d.Detect(r.Context(), in.Text)
			result.Name = d.Name()
			out.Detectors = append(out.Detectors, result)
		}
		_ = json.NewEncoder(w).Encode(out)
	case "resume/parse":
		if strings.TrimSpace(in.Text) == "" {
			http.Error(w, "text is required", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(ParseResume(in.Text))
	case "resume/match":
		if in.Resume == "" || in.Job == "" {
			http.Error(w, "resume and job are required", 400)
			return
		}
		_ = json.NewEncoder(w).Encode(MatchResume(in.Resume, in.Job))
	default:
		http.NotFound(w, r)
	}
}

var wordsRE = regexp.MustCompile(`[\p{L}\p{N}][\p{L}\p{N}\'-]*`)

func Analyze(text, situation string) Analysis {
	ws := wordsRE.FindAllString(text, -1)
	findings := []Finding{}
	if len(ws) < 80 {
		findings = append(findings, Finding{ID: "short-sample", Label: "Short sample", Detail: "AI detection is especially unreliable on short text. Treat detector output as inconclusive.", Severity: "info"})
	}
	if strings.Contains(strings.ToLower(situation), "resume") || situation == "cover-letter" {
		findings = append(findings, Finding{ID: "recipient-context", Label: "Hiring review", Detail: "A recruiter may skim for role fit, specific evidence, dates, and readable structure.", Severity: "info"})
	}
	if situation == "resume" {
		findings = append(findings, employmentGapFindings(text)...)
	}
	if situation == "resume" || situation == "cover-letter" {
		findings = append(findings, employerFindings(text, situation)...)
	}
	findings = append(findings, reviewLines(text)...)
	findings = append(findings, openingContextFinding(text)...)
	if situation == "social-post" {
		findings = append(findings, personalClaimFindings(text)...)
	}
	return Analysis{ReaderText: strings.TrimSpace(text), WordCount: len(ws), Readability: "Plain text reader view; formatting, links, and document layout are not represented.", Findings: findings, Detectors: []DetectorResult{{Name: "local-signals", Status: "complete", Summary: "Heuristic review only", Detail: "No authorship verdict. Patterns can occur in human or AI-assisted writing."}}, Limitations: []string{"This review does not verify facts, sources or catch every unfinished detail; check the draft against its evidence before sharing.", "AI detectors can produce false positives and false negatives; do not use results as proof of authorship.", "Reader view contains extracted plain text only; it does not reproduce PDF or Word layout.", "Resume checks are structural and keyword based, not an employer ATS simulation."}}
}
