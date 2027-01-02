package benchmarks

import (
	"context"
	"encoding/json"
	"image"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
)

type fakeOllama struct {
	mu       sync.Mutex
	model    string
	actions  []string
	requests []ollamaChatRequest
	prompt   int
	eval     int
}

func (f *fakeOllama) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			_, _ = w.Write([]byte(`{"models":[{"name":"` + f.model + `","model":"` + f.model + `"}]}`))
		case "/api/chat":
			var req ollamaChatRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			f.mu.Lock()
			f.requests = append(f.requests, req)
			content := `{"action":"left"}`
			if len(f.actions) > 0 {
				content = f.actions[0]
				f.actions = f.actions[1:]
			}
			prompt, eval := f.prompt, f.eval
			f.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"message":           map[string]any{"role": "assistant", "content": content},
				"done":              true,
				"prompt_eval_count": prompt,
				"eval_count":        eval,
			})
		default:
			http.NotFound(w, r)
		}
	}
}

func TestOllamaConfigAndGateAreHonest(t *testing.T) {
	fake := &fakeOllama{model: "test-model", actions: []string{`{"action":"left"}`}, prompt: 11, eval: 3}
	server := httptest.NewServer(fake.handler(t))
	defer server.Close()

	_, err := resolveOllamaConfig(ControllerSpec{ID: "m", Kind: ControllerOllamaBrowser})
	require.ErrorContains(t, err, "requires a model option")
	cfg, err := resolveOllamaConfig(ControllerSpec{ID: "m", Kind: ControllerOllamaBrowser, Options: map[string]any{
		"endpoint": server.URL, "model": "test-model", "max_tokens": 32, "timeout_ms": 5000, "temperature": 0.0,
	}})
	require.NoError(t, err)
	require.Equal(t, "test-model", cfg.Model)
	require.Equal(t, 32, cfg.MaxTokens)
	require.NoError(t, probeOllama(context.Background(), cfg))

	badCfg := cfg
	badCfg.Model = "missing-model"
	require.ErrorContains(t, probeOllama(context.Background(), badCfg), "not available")

	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	game2048, _ := catalog.Benchmark("2048")
	reaction, _ := catalog.Benchmark("reaction-time")
	runner := &ScriptedRunner{Oracle: NewPlaygroundOracle(), BaseURL: "http://fixture.local", Browser: fakeBrowserFactory{session: &fakeModel2048Session{oracle: NewPlaygroundOracle()}}}
	controller := ControllerSpec{ID: "m", Kind: ControllerOllamaBrowser, Options: map[string]any{
		"endpoint": server.URL, "model": "test-model", "poll_ms": 1,
	}}
	require.NoError(t, runner.Gate(context.Background(), game2048, controller))
	require.ErrorContains(t, runner.Gate(context.Background(), reaction, controller), "supports turn-based fixtures")
	require.ErrorContains(t, runner.Gate(context.Background(), game2048, ControllerSpec{ID: "b", Kind: ControllerOllamaBrowser, Options: map[string]any{
		"endpoint": server.URL, "model": "missing-model",
	}}), "not available")
}

func TestOllamaThinkingOptionParsing(t *testing.T) {
	cfg, err := resolveOllamaConfig(ControllerSpec{ID: "m", Kind: ControllerGraphBrowser, Options: map[string]any{
		"model": "test-model", "endpoint": "http://127.0.0.1:11434", "thinking": "false",
	}})
	require.NoError(t, err)
	require.NotNil(t, cfg.Think)
	require.False(t, *cfg.Think)

	cfg, err = resolveOllamaConfig(ControllerSpec{ID: "m", Kind: ControllerGraphBrowser, Options: map[string]any{
		"model": "test-model", "endpoint": "http://127.0.0.1:11434", "thinking": true,
	}})
	require.NoError(t, err)
	require.NotNil(t, cfg.Think)
	require.True(t, *cfg.Think)

	cfg, err = resolveOllamaConfig(ControllerSpec{ID: "m", Kind: ControllerGraphBrowser, Options: map[string]any{
		"model": "test-model", "endpoint": "http://127.0.0.1:11434", "thinking": "auto",
	}})
	require.NoError(t, err)
	require.Nil(t, cfg.Think)

	_, err = resolveOllamaConfig(ControllerSpec{ID: "m", Kind: ControllerGraphBrowser, Options: map[string]any{
		"model": "test-model", "endpoint": "http://127.0.0.1:11434", "thinking": "sometimes",
	}})
	require.ErrorContains(t, err, "thinking must be auto, true or false")
}

func TestOllamaActionParsingAndMinesweeperValidation(t *testing.T) {
	action, err := parseModelAction("```json\n{\"action\":\"reveal\",\"row\":\"1\",\"col\":2}\n```")
	require.NoError(t, err)
	revealed := [][]int{{1, -1, -1}, {-1, -1, -1}, {-1, -1, -1}}
	flagged := [][]bool{{false, true, false}, {false, false, false}, {false, false, false}}
	parsed, err := validateMineAction(action, revealed, flagged)
	require.NoError(t, err)
	require.Equal(t, "reveal", parsed.Action)
	require.Equal(t, 1, parsed.Row)
	require.Equal(t, 2, parsed.Col)

	_, err = validateMineAction(map[string]any{"action": "reveal", "row": 0.0, "col": 0.0}, revealed, flagged)
	require.ErrorContains(t, err, "already revealed")
	_, err = validateMineAction(map[string]any{"action": "flag", "row": 0.0, "col": 1.0}, revealed, flagged)
	require.ErrorContains(t, err, "already flagged")
	_, err = validateMineAction(map[string]any{"action": "reveal", "row": 9.0, "col": 0.0}, revealed, flagged)
	require.ErrorContains(t, err, "out of bounds")
}

type fakeModel2048Session struct {
	mu     sync.Mutex
	oracle *PlaygroundOracle
	token  string
	moves  int
	keys   []string
}

func (s *fakeModel2048Session) Navigate(_ context.Context, address string) error {
	if _, tail, found := strings.Cut(address, "token="); found {
		s.token, _, _ = strings.Cut(tail, "&")
	}
	s.oracle.ReportState(s.token, PlaygroundState{
		Phase: "active", Sequence: 1,
		Data: map[string]any{
			"grid":  []any{[]any{0.0, 2.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}},
			"moves": 0.0, "score": 0.0, "max_tile": 2.0,
		},
	})
	return nil
}

func (s *fakeModel2048Session) Click(context.Context, float64, float64) error { return nil }
func (s *fakeModel2048Session) Text(context.Context, string) error            { return nil }
func (s *fakeModel2048Session) Frame(context.Context) (image.Image, error) {
	return image.NewRGBA(image.Rect(0, 0, 800, 600)), nil
}
func (s *fakeModel2048Session) Close(context.Context) error { return nil }
func (s *fakeModel2048Session) Key(_ context.Context, key string) error {
	s.mu.Lock()
	s.moves++
	s.keys = append(s.keys, key)
	moves := s.moves
	s.mu.Unlock()
	if moves >= 2 {
		s.oracle.ReportState(s.token, PlaygroundState{Phase: "done", Sequence: 3, Data: map[string]any{"moves": float64(moves)}})
		metric := 128.0
		s.oracle.ReportResult(s.token, PlaygroundResult{Metric: &metric, Success: true, Details: map[string]any{"tile": metric}})
		return nil
	}
	s.oracle.ReportState(s.token, PlaygroundState{
		Phase: "active", Sequence: 2,
		Data: map[string]any{
			"grid":  []any{[]any{2.0, 0.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 0.0}},
			"moves": float64(moves), "score": 0.0, "max_tile": 2.0,
		},
	})
	return nil
}

func TestScriptedRunnerExecutesOllamaModel2048WithTokenAccounting(t *testing.T) {
	fake := &fakeOllama{model: "test-model", actions: []string{`{"action":"left"}`, `{"action":"right"}`}, prompt: 11, eval: 3}
	server := httptest.NewServer(fake.handler(t))
	defer server.Close()
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	benchmark, _ := catalog.Benchmark("2048")
	oracle := NewPlaygroundOracle()
	session := &fakeModel2048Session{oracle: oracle}
	runner := &ScriptedRunner{
		Oracle: oracle, BaseURL: "http://fixture.local", Owner: "owner",
		Browser: fakeBrowserFactory{session: session},
	}
	result, err := runner.Execute(context.Background(), TrialSpec{
		Benchmark: benchmark,
		Controller: ControllerSpec{ID: "model", Kind: ControllerOllamaBrowser, Options: map[string]any{
			"endpoint": server.URL, "model": "test-model", "poll_ms": 1,
		}},
		Seed: 1, Timeout: 5 * time.Second,
	})
	require.NoError(t, err)
	require.True(t, result.Success)
	require.NotNil(t, result.Metric)
	require.Equal(t, 128.0, *result.Metric)
	require.Equal(t, 2, result.Actions)
	require.Equal(t, 2, result.InferenceCalls)
	require.Equal(t, 22, result.InputTokens)
	require.Equal(t, 6, result.OutputTokens)
	require.Equal(t, "test-model", result.Evidence["model"])
	require.Equal(t, []string{"ArrowLeft", "ArrowRight"}, session.keys)
	fake.mu.Lock()
	require.Len(t, fake.requests, 2)
	require.False(t, fake.requests[0].Stream)
	require.Equal(t, "json", fake.requests[0].Format)
	require.Equal(t, "test-model", fake.requests[0].Model)
	require.Contains(t, fake.requests[0].Messages[1].Content, "Legal actions")
	fake.mu.Unlock()
}

func TestOllamaModelRetriesOneInvalidActionThenFails(t *testing.T) {
	fake := &fakeOllama{model: "test-model", actions: []string{`{"action":"up"}`, `{"action":"up"}`, `{"action":"up"}`, `{"action":"up"}`}}
	server := httptest.NewServer(fake.handler(t))
	defer server.Close()
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	benchmark, _ := catalog.Benchmark("2048")
	oracle := NewPlaygroundOracle()
	session := &fakeModel2048Session{oracle: oracle}
	runner := &ScriptedRunner{Oracle: oracle, BaseURL: "http://fixture.local", Owner: "owner", Browser: fakeBrowserFactory{session: session}}
	_, err = runner.Execute(context.Background(), TrialSpec{
		Benchmark: benchmark,
		Controller: ControllerSpec{ID: "model", Kind: ControllerOllamaBrowser, Options: map[string]any{
			"endpoint": server.URL, "model": "test-model", "poll_ms": 1,
		}},
		Seed: 1, Timeout: 5 * time.Second,
	})
	require.ErrorContains(t, err, "did not produce a valid action")
	require.Empty(t, session.keys, "an invalid model action must never reach the browser")
}

func TestPlaygroundBootAcceptsBoundedMaxMoves(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	router := mux.NewRouter()
	PlaygroundModule(catalog, NewPlaygroundOracle()).Mount(router)
	request := func(path string) string {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusOK, recorder.Code)
		return recorder.Body.String()
	}
	require.Contains(t, request("/benchmarks/playground/2048?max_moves=7"), `"max_moves":7`)
	require.Contains(t, request("/benchmarks/playground/2048?max_moves=999999"), `"max_moves":0`)
}

func TestOllamaConfigPromptStyleAndHistoryOptions(t *testing.T) {
	cfg, err := resolveOllamaConfig(ControllerSpec{ID: "m", Kind: ControllerOllamaBrowser, Options: map[string]any{
		"model": "test-model", "prompt_style": "guided", "history": 3,
	}})
	require.NoError(t, err)
	require.Equal(t, "guided", cfg.PromptStyle)
	require.Equal(t, 3, cfg.History)

	_, err = resolveOllamaConfig(ControllerSpec{ID: "m", Kind: ControllerOllamaBrowser, Options: map[string]any{
		"model": "test-model", "prompt_style": "verbose",
	}})
	require.ErrorContains(t, err, "prompt_style must be direct or guided")
	_, err = resolveOllamaConfig(ControllerSpec{ID: "m", Kind: ControllerOllamaBrowser, Options: map[string]any{
		"model": "test-model", "history": 9,
	}})
	require.ErrorContains(t, err, "history must be between 0 and 8")
}

func TestScriptedRunnerSendsConfiguredPromptStyleAndHistory(t *testing.T) {
	fake := &fakeOllama{model: "test-model", actions: []string{`{"action":"left"}`, `{"action":"right"}`, `{"action":"up"}`, `{"action":"down"}`}, prompt: 11, eval: 3}
	server := httptest.NewServer(fake.handler(t))
	defer server.Close()
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	benchmark, _ := catalog.Benchmark("2048")
	oracle := NewPlaygroundOracle()
	session := &fakeModel2048Session{oracle: oracle}
	runner := &ScriptedRunner{Oracle: oracle, BaseURL: "http://fixture.local", Owner: "owner", Browser: fakeBrowserFactory{session: session}}
	result, err := runner.Execute(context.Background(), TrialSpec{
		Benchmark: benchmark,
		Controller: ControllerSpec{ID: "model", Kind: ControllerOllamaBrowser, Options: map[string]any{
			"endpoint": server.URL, "model": "test-model", "poll_ms": 1,
			"prompt_style": "guided", "history": 1,
		}},
		Seed: 1, Timeout: 5 * time.Second,
	})
	require.NoError(t, err)
	require.True(t, result.Success)
	require.Equal(t, "guided", result.Evidence["prompt_style"])
	require.Equal(t, 1, result.Evidence["history"])
	fake.mu.Lock()
	require.Len(t, fake.requests, 2)
	require.Contains(t, fake.requests[0].Messages[0].Content, "Silently compare")
	require.Contains(t, fake.requests[1].Messages[1].Content, "Recent actions: left")
	fake.mu.Unlock()
}

type fakeOpenAI struct {
	mu       sync.Mutex
	models   []string
	content  string
	requests []openAIChatRequest
	prompt   int
	eval     int
}

func (f *fakeOpenAI) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			models := make([]map[string]any, 0, len(f.models))
			for _, name := range f.models {
				models = append(models, map[string]any{"id": name, "name": name, "model": name})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"models": models, "data": models})
		case "/v1/chat/completions":
			var req openAIChatRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			f.mu.Lock()
			f.requests = append(f.requests, req)
			content := f.content
			if content == "" {
				content = `{"found":true}`
			}
			prompt, eval := f.prompt, f.eval
			f.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": content}}},
				"usage":   map[string]any{"prompt_tokens": prompt, "completion_tokens": eval},
			})
		default:
			http.NotFound(w, r)
		}
	}
}

func TestOpenAIBackendConfigProbeAndVisionRequest(t *testing.T) {
	fake := &fakeOpenAI{models: []string{"sha256-loaded-blob"}, content: "<think>hidden</think>\n{\"found\":true,\"x\":400,\"y\":300}", prompt: 123, eval: 7}
	server := httptest.NewServer(fake.handler(t))
	defer server.Close()

	cfg, err := resolveOllamaConfig(ControllerSpec{ID: "m", Kind: ControllerGraphBrowser, Options: map[string]any{
		"backend": "llama-server", "endpoint": server.URL, "model": "qwen3.5:4b",
		"max_tokens": 256, "timeout_ms": 5000, "temperature": 0.0, "thinking": "false", "seed": 42,
	}})
	require.NoError(t, err)
	require.Equal(t, "openai", cfg.Backend)
	require.Equal(t, 256, cfg.MaxTokens)
	require.NoError(t, probeOllama(context.Background(), cfg))

	_, err = resolveOllamaConfig(ControllerSpec{ID: "m", Kind: ControllerGraphBrowser, Options: map[string]any{
		"backend": "unknown", "model": "qwen3.5:4b",
	}})
	require.ErrorContains(t, err, "backend must be ollama or openai")

	badProbe := cfg
	badProbe.Model = "missing"
	fake.mu.Lock()
	fake.models = []string{"first", "second"}
	fake.mu.Unlock()
	require.ErrorContains(t, probeOllama(context.Background(), badProbe), "not available")

	run := &playgroundRun{}
	messages := []ollamaMessage{
		{Role: "system", Content: "JSON only"},
		{Role: "user", Content: "Locate target", Images: []string{"base64-image"}},
	}
	content, err := run.askModel(context.Background(), cfg, messages)
	require.NoError(t, err)
	require.Equal(t, `{"found":true,"x":400,"y":300}`, content)
	require.Equal(t, 1, run.inferenceCalls)
	require.Equal(t, 123, run.inputTokens)
	require.Equal(t, 7, run.outputTokens)
	fake.mu.Lock()
	require.Len(t, fake.requests, 1)
	request := fake.requests[0]
	require.Equal(t, "qwen3.5:4b", request.Model)
	require.Equal(t, 256, request.MaxTokens)
	require.Equal(t, false, request.ChatTemplateKwargs["enable_thinking"])
	require.NotNil(t, request.Seed)
	require.Equal(t, 42, *request.Seed)
	require.Len(t, request.Messages, 2)
	parts, ok := request.Messages[1].Content.([]any)
	require.True(t, ok, "multimodal message content is encoded as parts")
	require.Len(t, parts, 2)
	first := parts[0].(map[string]any)
	require.Equal(t, "text", first["type"])
	second := parts[1].(map[string]any)
	require.Equal(t, "image_url", second["type"])
	imageURL := second["image_url"].(map[string]any)
	require.Equal(t, "data:image/jpeg;base64,base64-image", imageURL["url"])
	fake.mu.Unlock()
}
