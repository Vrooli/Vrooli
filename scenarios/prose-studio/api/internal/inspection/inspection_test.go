package inspection

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type doerFunc func(*http.Request) (*http.Response, error)

func (f doerFunc) Do(r *http.Request) (*http.Response, error) { return f(r) }

func TestAnalyzeReaderAndLimitations(t *testing.T) {
	got := Analyze("I led a team and delivered results-driven improvements.", "resume")
	if got.WordCount == 0 || got.ReaderText == "" || len(got.Findings) == 0 || len(got.Limitations) < 2 {
		t.Fatalf("incomplete analysis: %#v", got)
	}
}
func TestResumeParseAndMatchAreExplicitlyHeuristic(t *testing.T) {
	parsed := ParseResume("Morgan Lee\nmorgan@example.com\nExperience\nBuilt Go and React services")
	if parsed.Name != "Morgan Lee" || parsed.Email != "morgan@example.com" || len(parsed.Sections) == 0 || len(parsed.Skills) != 2 || len(parsed.Limitations) == 0 {
		t.Fatalf("unexpected parse: %#v", parsed)
	}
	matched := MatchResume("Built Go services", "Go React engineering")
	if matched.Score != 50 || len(matched.Matched) != 1 || len(matched.Missing) != 1 || len(matched.Limitations) == 0 {
		t.Fatalf("unexpected match: %#v", matched)
	}
}
func TestPangramRequiresKeyAndDoesNotCall(t *testing.T) {
	called := false
	p := Pangram{APIKey: "", Client: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) { called = true; return nil, nil })}}
	got := p.Detect(context.Background(), "sample")
	if called || got.Status != "unavailable" {
		t.Fatalf("unexpected detector result %#v called=%v", got, called)
	}
}
func TestPangramRequestAndResult(t *testing.T) {
	requests := 0
	p := Pangram{APIKey: "secret", Client: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		requests++
		if r.Header.Get("x-api-key") != "secret" {
			t.Fatalf("bad request: %#v", r)
		}
		if r.Method == http.MethodPost {
			if r.URL.String() != pangramBaseURL+"/task" {
				t.Fatalf("bad submit URL %s", r.URL)
			}
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), `"public_dashboard_link":false`) || strings.Contains(string(b), `"model"`) {
				t.Fatalf("unexpected submit body: %s", b)
			}
			return &http.Response{StatusCode: 200, Status: "200 OK", Body: io.NopCloser(strings.NewReader(`{"task_id":"task-1"}`)), Header: make(http.Header)}, nil
		}
		if r.Method != http.MethodGet || r.URL.String() != pangramBaseURL+"/task/task-1" {
			t.Fatalf("bad poll request %#v", r)
		}
		return &http.Response{StatusCode: 200, Status: "200 OK", Body: io.NopCloser(strings.NewReader(`{"stage":"STAGE_SUCCESS","headline":"AI Detected","fraction_ai":0.42,"fraction_ai_assisted":0.1}`)), Header: make(http.Header)}, nil
	})}}
	got := p.Detect(context.Background(), "sample")
	if got.Status != "complete" || !strings.Contains(got.Detail, "42.0%") || requests != 2 {
		t.Fatalf("unexpected result %#v", got)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRegisterEndpointsAndConsent(t *testing.T) {
	mux := http.NewServeMux()
	called := 0
	RegisterConfigured(mux, Config{Detectors: []Detector{&recordingDetector{name: "detector-a", called: &called}, &recordingDetector{name: "detector-b", called: &called}}})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/inspection/analyze", strings.NewReader(`{"text":"A useful paragraph.","situation":"resume"}`))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != 200 || called != 0 || strings.Count(w.Body.String(), `"status":"skipped"`) != 2 {
		t.Fatalf("consent not enforced: %d %s called=%v", w.Code, w.Body.String(), called)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/v1/inspection/analyze", strings.NewReader(`{"text":"A useful paragraph.","consentExternal":true,"detectors":["detector-a","detector-b"]}`))
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != 200 || called != 2 || !strings.Contains(w.Body.String(), `"name":"detector-b"`) {
		t.Fatalf("multiple configured detectors were not called: %d %s calls=%d", w.Code, w.Body.String(), called)
	}
}

func TestRegisterUsesDocumentedAPIPaths(t *testing.T) {
	t.Setenv("PANGRAM_API_KEY", "")
	t.Setenv("PROSE_STUDIO_INSPECTION_DETECTORS", "pangram")
	mux := http.NewServeMux()
	Register(mux)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/inspection/resume/parse", strings.NewReader(`{"text":"Taylor Doe\ntaylor@example.com\nSkills\nPython"}`))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"email":"taylor@example.com"`) {
		t.Fatalf("resume parse endpoint failed: %d %s", w.Code, w.Body.String())
	}
	req = httptest.NewRequest(http.MethodPost, "/api/v1/inspection/resume/match", strings.NewReader(`{"resume":"Python SQL","job":"Python SQL Go"}`))
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"score":66`) {
		t.Fatalf("resume match endpoint failed: %d %s", w.Code, w.Body.String())
	}
}

type recordingDetector struct {
	name   string
	called *int
}

func (d *recordingDetector) Name() string { return d.name }
func (d *recordingDetector) Detect(context.Context, string) DetectorResult {
	*d.called++
	return DetectorResult{Name: d.name, Status: "complete"}
}

func TestResumeExtractionAndEvidence(t *testing.T) {
	text := "\n**Ana María** | ana@example.org\nProfessional Experience\nMarch 2020 – Jun 2024\nLed projects using C++, C#, .NET, Node.js and Golang.\nSkills:\nPostgres"
	got := ParseResume(text)
	if got.Name != "Ana María" || got.Phone != "" || len(got.Dates) != 1 || len(got.Sections) != 2 || len(got.Warnings) > 0 || len(got.Skills) != 6 {
		t.Fatalf("%+v", got)
	}
	match := MatchResume(text, "Required skills: Go, C#, C++, NodeJS, PostgreSQL, Java")
	if match.Score != 83 || len(match.Missing) != 1 || match.Missing[0] != "java" || len(match.Evidence) != 2 || match.Evidence[0].Line != 5 {
		t.Fatalf("%+v", match)
	}
	bad := ParseResume("Experience\n2020 - 2024\nGolang")
	if bad.Name != "" || bad.Phone != "" || len(bad.Warnings) != 2 {
		t.Fatal(bad)
	}
}

func TestRecipientSelectionIsExplicitAndAtomic(t *testing.T) {
	a, b := 0, 0
	first := &recordingDetector{name: "first", called: &a}
	h := New(first, first, &recordingDetector{name: "other", called: &b}, Pangram{})
	check := func(body string, want int) string {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/inspection/analyze", strings.NewReader(body)))
		if w.Code != want {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	local := check(`{"text":"Only here"}`, 200)
	if !strings.Contains(local, `"name":"pangram","available":false`) {
		t.Fatal(local)
	}
	check(`{"text":"Only here","consentExternal":true}`, 400)
	check(`{"text":"Only here","detectors":["first"]}`, 400)
	check(`{"text":"Only here","consentExternal":true,"detectors":["first","unknown"]}`, 400)
	check(`{"text":"Only here","consentExternal":true,"detectors":["first","pangram"]}`, 400)
	if a+b != 0 {
		t.Fatal("sent text without complete authorization")
	}
	check(`{"text":"One destination","consentExternal":true,"detectors":["first","first"]}`, 200)
	if a != 1 || b != 0 {
		t.Fatalf("calls %d, %d", a, b)
	}
}

func TestReviewEvidenceUsesOriginalLineNumbers(t *testing.T) {
	notes := reviewLines("Unleveraged assets\n\nIt’s important to note that we tested this checkout.\n[Company Name]\nIT’S IMPORTANT TO NOTE THAT WE TESTED THIS CHECKOUT!")
	if len(notes) != 4 || notes[0].Evidence != "It’s important to note" || notes[0].Line != 3 || notes[1].Evidence != "[Company Name]" || notes[3].Line != 5 || !strings.Contains(notes[3].Detail, "line 3") {
		t.Fatalf("%+v", notes)
	}
}

func TestGPTZeroDocumentClassesAndRequestBoundary(t *testing.T) {
	calls := 0
	g := GPTZero{Client: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"document":"Draft"}` || r.URL.String() != "https://api.gptzero.me/v2/predict/text" || r.Header.Get("x-api-key") != "test-key" || r.Method != "POST" {
			t.Fatal("unexpected provider request")
		}
		response := `{"documents":[{"predicted_class":"mixed","class_probabilities":{"ai":0.12,"human":0.13,"mixed":0.75}}]}`
		if calls == 2 {
			response = `{"documents":[{"predicted_class":"human","class_probabilities":{}}]}`
		}
		if calls == 3 {
			return &http.Response{StatusCode: 307, Status: "307 Temporary Redirect", Header: http.Header{"Location": []string{"https://example.org"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(response))}, nil
	})}}
	if g.Detect(t.Context(), "Draft").Status != "unavailable" || calls != 0 {
		t.Fatal("sent without key")
	}
	g.APIKey = "test-key"
	result := g.Detect(t.Context(), "Draft")
	if result.Status != "complete" || !strings.Contains(result.Summary, "mixed") || !strings.Contains(result.Detail, "mixed 75.0%") {
		t.Fatal(result)
	}
	if g.Detect(t.Context(), "Draft").Status != "error" {
		t.Fatal("accepted empty probabilities")
	}
	if g.Detect(t.Context(), "Draft").Status != "error" || calls != 3 {
		t.Fatal("followed redirect")
	}
}

type captureDraft struct{ text string }

func (*captureDraft) Name() string { return "demo" }
func (d *captureDraft) Detect(_ context.Context, s string) DetectorResult {
	d.text = s
	return DetectorResult{Status: "complete"}
}

func TestReviewOnlySendsVisibleDraft(t *testing.T) {
	d := new(captureDraft)
	h := New(d)
	for _, tc := range []struct {
		fields, want string
		status       int
	}{
		{`"draft":"# **Offer**\n| [Work](https://example.org/?key=secret) | *Go* |"`, "Offer\nWork\tGo", 200},
		{`"text":"*literal*"`, "*literal*", 200},
		{`"draft":"public","text":"private"`, "", 400},
		{`"draft":"  "`, "", 400},
	} {
		d.text = ""
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/inspection/analyze", strings.NewReader(`{"consentExternal":true,"detectors":["demo"],`+tc.fields+`}`)))
		if w.Code != tc.status || d.text != tc.want || strings.Contains(w.Body.String(), "secret") {
			t.Errorf("status %d text %q response %s", w.Code, d.text, w.Body.String())
		}
	}
}

func TestReviewFlagsUnfinishedDetailsButNotMarkdownLinks(t *testing.T) {
	notes := reviewLines("Read [source](https://example.com), then visit [insert link].\nThe array is [status].")
	var placeholders []Finding
	for _, note := range notes {
		if strings.HasPrefix(note.ID, "placeholder-") {
			placeholders = append(placeholders, note)
		}
	}
	if len(placeholders) != 1 || placeholders[0].Evidence != "[insert link]" || placeholders[0].Line != 1 {
		t.Fatalf("unexpected placeholder notes: %#v", placeholders)
	}
}

func TestCitationChecksStayLocal(t *testing.T) {
	d := new(captureDraft)
	w := httptest.NewRecorder()
	New(d).ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/inspection/analyze", strings.NewReader(`{"text":"Checkout recovered 72% of interrupted orders [1].","source":"[1] Checkout recovered 12% of interrupted orders. Private billing recovered 72% of charges.","consentExternal":true,"detectors":["demo"]}`)))
	if d.text != "Checkout recovered 72% of interrupted orders [1]." || w.Code != 200 || !strings.Contains(w.Body.String(), "citationChecks") || strings.Contains(w.Body.String(), "Private billing") {
		t.Fatal(d.text, w.Body.String())
	}
}
