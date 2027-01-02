package benchmarks

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// The ollama-browser controller is a small, bounded model-policy harness for
// turn-based playground fixtures. It sends compact synthetic game state to a
// local Ollama chat endpoint, validates exactly one JSON action, and executes
// it through the managed browser. It is a benchmark controller, not an agent
// runtime: prompts, token bounds and turn limits stay explicit and measured.

type ollamaConfig struct {
	Backend     string
	Endpoint    string
	Model       string
	MaxTokens   int
	Timeout     time.Duration
	Temperature float64
	PromptStyle string
	History     int
	Seed        int
	HasSeed     bool
	Think       *bool
}

func resolveOllamaConfig(controller ControllerSpec) (ollamaConfig, error) {
	backend := strings.ToLower(strings.TrimSpace(controller.OptionString("backend", "ollama")))
	switch backend {
	case "", "ollama":
		backend = "ollama"
	case "openai", "llama", "llama-server", "llama_server":
		backend = "openai"
	default:
		return ollamaConfig{}, fmt.Errorf("model backend must be ollama or openai, got %q", backend)
	}
	defaultEndpoint := "http://127.0.0.1:11434"
	if backend == "openai" {
		defaultEndpoint = "http://127.0.0.1:8080"
	}
	endpoint := strings.TrimRight(controller.OptionString("endpoint", defaultEndpoint), "/")
	parsed, err := url.Parse(endpoint)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return ollamaConfig{}, fmt.Errorf("model backend endpoint must be an http(s) URL, got %q", endpoint)
	}
	model := controller.OptionString("model", "")
	if model == "" {
		model = strings.TrimSpace(os.Getenv("DEVICE_CONTROL_BENCHMARK_OLLAMA_MODEL"))
	}
	if model == "" {
		return ollamaConfig{}, fmt.Errorf("ollama-browser requires a model option or DEVICE_CONTROL_BENCHMARK_OLLAMA_MODEL")
	}
	maxTokens := controller.OptionInt("max_tokens", 96)
	if maxTokens < 8 {
		maxTokens = 8
	}
	if maxTokens > 4096 {
		maxTokens = 4096
	}
	timeoutMS := controller.OptionInt("timeout_ms", 60000)
	if timeoutMS < 100 {
		timeoutMS = 100
	}
	if timeoutMS > 300000 {
		timeoutMS = 300000
	}
	temperature := 0.0
	switch value := controller.Options["temperature"].(type) {
	case float64:
		temperature = value
	case int:
		temperature = float64(value)
	}
	if temperature < 0 || temperature > 2 {
		return ollamaConfig{}, fmt.Errorf("ollama-browser temperature must be between 0 and 2")
	}
	promptStyle := strings.ToLower(strings.TrimSpace(controller.OptionString("prompt_style", "direct")))
	if promptStyle != "direct" && promptStyle != "guided" {
		return ollamaConfig{}, fmt.Errorf("ollama-browser prompt_style must be direct or guided")
	}
	history := controller.OptionInt("history", 0)
	if history < 0 || history > 8 {
		return ollamaConfig{}, fmt.Errorf("ollama-browser history must be between 0 and 8")
	}
	cfg := ollamaConfig{
		Backend: backend, Endpoint: endpoint, Model: model, MaxTokens: maxTokens,
		Timeout: time.Duration(timeoutMS) * time.Millisecond, Temperature: temperature,
		PromptStyle: promptStyle, History: history,
	}
	if raw, ok := controller.Options["seed"]; ok {
		switch value := raw.(type) {
		case float64:
			cfg.Seed, cfg.HasSeed = int(value), true
		case int:
			cfg.Seed, cfg.HasSeed = value, true
		case string:
			if parsed, err := strconv.Atoi(strings.TrimSpace(value)); err == nil {
				cfg.Seed, cfg.HasSeed = parsed, true
			}
		}
	}
	if raw, ok := controller.Options["thinking"]; ok && raw != nil {
		switch value := raw.(type) {
		case bool:
			flag := value
			cfg.Think = &flag
		case string:
			switch strings.ToLower(strings.TrimSpace(value)) {
			case "", "auto":
			case "true":
				flag := true
				cfg.Think = &flag
			case "false":
				flag := false
				cfg.Think = &flag
			default:
				return ollamaConfig{}, fmt.Errorf("ollama-browser thinking must be auto, true or false")
			}
		default:
			return ollamaConfig{}, fmt.Errorf("ollama-browser thinking must be auto, true or false")
		}
	}
	return cfg, nil
}

func modelFixtureSupported(fixture string) bool {
	switch fixture {
	case "2048", "minesweeper":
		return true
	default:
		return false
	}
}

func probeOllama(ctx context.Context, cfg ollamaConfig) error {
	if cfg.Backend == "openai" {
		return probeOpenAI(ctx, cfg)
	}
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, cfg.Endpoint+"/api/tags", nil)
	if err != nil {
		return fmt.Errorf("build ollama probe: %w", err)
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("ollama endpoint %s is unreachable: %w", cfg.Endpoint, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("read ollama tags: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("ollama endpoint %s returned HTTP %d", cfg.Endpoint, resp.StatusCode)
	}
	var tags struct {
		Models []struct {
			Name  string `json:"name"`
			Model string `json:"model"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &tags); err != nil {
		return fmt.Errorf("decode ollama tags: %w", err)
	}
	for _, model := range tags.Models {
		if model.Name == cfg.Model || model.Model == cfg.Model {
			return nil
		}
	}
	return fmt.Errorf("ollama model %q is not available at %s", cfg.Model, cfg.Endpoint)
}

type ollamaMessage struct {
	Role    string   `json:"role"`
	Content string   `json:"content"`
	Images  []string `json:"images,omitempty"`
}

type ollamaChatRequest struct {
	Model    string          `json:"model"`
	Messages []ollamaMessage `json:"messages"`
	Stream   bool            `json:"stream"`
	Format   string          `json:"format,omitempty"`
	Think    *bool           `json:"think,omitempty"`
	Options  map[string]any  `json:"options,omitempty"`
}

type ollamaChatResponse struct {
	Message struct {
		Content string `json:"content"`
	} `json:"message"`
	Done            bool   `json:"done"`
	PromptEvalCount int    `json:"prompt_eval_count"`
	EvalCount       int    `json:"eval_count"`
	TotalDuration   int64  `json:"total_duration"`
	Error           string `json:"error"`
}

func probeOpenAI(ctx context.Context, cfg ollamaConfig) error {
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, cfg.Endpoint+"/v1/models", nil)
	if err != nil {
		return fmt.Errorf("build openai probe: %w", err)
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("openai-compatible endpoint %s is unreachable: %w", cfg.Endpoint, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("read openai models: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("openai-compatible endpoint %s returned HTTP %d", cfg.Endpoint, resp.StatusCode)
	}
	var models struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
		Models []struct {
			Name  string `json:"name"`
			Model string `json:"model"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &models); err != nil {
		return fmt.Errorf("decode openai models: %w", err)
	}
	available := []string{}
	seen := map[string]bool{}
	addAvailable := func(name string) {
		name = strings.TrimSpace(name)
		if name != "" && !seen[name] {
			seen[name] = true
			available = append(available, name)
		}
	}
	for _, model := range models.Data {
		addAvailable(model.ID)
	}
	for _, model := range models.Models {
		if strings.TrimSpace(model.Name) != "" {
			addAvailable(model.Name)
		} else {
			addAvailable(model.Model)
		}
	}
	if len(available) == 0 {
		return fmt.Errorf("openai-compatible endpoint %s exposes no models", cfg.Endpoint)
	}
	for _, name := range available {
		if name == cfg.Model {
			return nil
		}
	}
	// llama-server exposes the loaded blob name rather than the request alias;
	// single-model servers accept and ignore the model field.
	if len(available) == 1 {
		return nil
	}
	return fmt.Errorf("openai-compatible model %q is not available at %s (have %s)", cfg.Model, cfg.Endpoint, strings.Join(available, ", "))
}

type openAIImageURL struct {
	URL string `json:"url"`
}

type openAIContentPart struct {
	Type     string          `json:"type"`
	Text     string          `json:"text,omitempty"`
	ImageURL *openAIImageURL `json:"image_url,omitempty"`
}

type openAIMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type openAIChatRequest struct {
	Model              string          `json:"model"`
	Messages           []openAIMessage `json:"messages"`
	Stream             bool            `json:"stream"`
	MaxTokens          int             `json:"max_tokens,omitempty"`
	Temperature        float64         `json:"temperature"`
	Seed               *int            `json:"seed,omitempty"`
	ChatTemplateKwargs map[string]any  `json:"chat_template_kwargs,omitempty"`
}

type openAIChatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func openAIMessages(messages []ollamaMessage) []openAIMessage {
	out := make([]openAIMessage, 0, len(messages))
	for _, message := range messages {
		if len(message.Images) == 0 {
			out = append(out, openAIMessage{Role: message.Role, Content: message.Content})
			continue
		}
		parts := make([]openAIContentPart, 0, len(message.Images)+1)
		if strings.TrimSpace(message.Content) != "" {
			parts = append(parts, openAIContentPart{Type: "text", Text: message.Content})
		}
		for _, image := range message.Images {
			parts = append(parts, openAIContentPart{
				Type:     "image_url",
				ImageURL: &openAIImageURL{URL: "data:image/jpeg;base64," + image},
			})
		}
		out = append(out, openAIMessage{Role: message.Role, Content: parts})
	}
	return out
}

func stripModelThinking(content string) string {
	for {
		start := strings.Index(content, "<think>")
		if start < 0 {
			break
		}
		end := strings.Index(content[start:], "</think>")
		if end < 0 {
			content = strings.TrimSpace(content[:start])
			break
		}
		content = content[:start] + content[start+end+len("</think>"):]
	}
	content = strings.TrimSpace(content)
	content = strings.TrimPrefix(content, "</think>")
	return strings.TrimSpace(content)
}

func (r *playgroundRun) askOpenAI(ctx context.Context, cfg ollamaConfig, messages []ollamaMessage) (string, error) {
	request := openAIChatRequest{
		Model: cfg.Model, Messages: openAIMessages(messages), Stream: false,
		MaxTokens: cfg.MaxTokens, Temperature: cfg.Temperature,
	}
	if cfg.HasSeed {
		seed := cfg.Seed
		request.Seed = &seed
	}
	if cfg.Think != nil {
		request.ChatTemplateKwargs = map[string]any{"enable_thinking": *cfg.Think}
	}
	raw, err := json.Marshal(request)
	if err != nil {
		return "", fmt.Errorf("encode openai-compatible request: %w", err)
	}
	callCtx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(callCtx, http.MethodPost, cfg.Endpoint+"/v1/chat/completions", bytes.NewReader(raw))
	if err != nil {
		return "", fmt.Errorf("build openai-compatible request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	r.inferenceCalls++
	client := &http.Client{Timeout: cfg.Timeout}
	resp, err := client.Do(req)
	if err != nil {
		if callCtx.Err() != nil {
			return "", fmt.Errorf("openai-compatible decision timed out: %w", callCtx.Err())
		}
		return "", fmt.Errorf("openai-compatible chat: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("read openai-compatible chat: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("openai-compatible chat returned HTTP %d: %s", resp.StatusCode, clipText(string(body), 180))
	}
	var decoded openAIChatResponse
	if err := json.Unmarshal(body, &decoded); err != nil {
		return "", fmt.Errorf("decode openai-compatible chat: %w", err)
	}
	if decoded.Error != nil && decoded.Error.Message != "" {
		return "", fmt.Errorf("openai-compatible chat error: %s", decoded.Error.Message)
	}
	if len(decoded.Choices) == 0 {
		return "", fmt.Errorf("openai-compatible chat returned no choices")
	}
	r.inputTokens += decoded.Usage.PromptTokens
	r.outputTokens += decoded.Usage.CompletionTokens
	return stripModelThinking(decoded.Choices[0].Message.Content), nil
}

func (r *playgroundRun) askModel(ctx context.Context, cfg ollamaConfig, messages []ollamaMessage) (string, error) {
	if cfg.Backend == "openai" {
		return r.askOpenAI(ctx, cfg, messages)
	}
	return r.askOllama(ctx, cfg, messages)
}

func (r *playgroundRun) askOllama(ctx context.Context, cfg ollamaConfig, messages []ollamaMessage) (string, error) {
	request := ollamaChatRequest{
		Model: cfg.Model, Messages: messages, Stream: false, Format: "json", Think: cfg.Think,
		Options: map[string]any{"temperature": cfg.Temperature, "num_predict": cfg.MaxTokens},
	}
	if cfg.HasSeed {
		request.Options["seed"] = cfg.Seed
	}
	raw, err := json.Marshal(request)
	if err != nil {
		return "", fmt.Errorf("encode ollama request: %w", err)
	}
	callCtx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(callCtx, http.MethodPost, cfg.Endpoint+"/api/chat", bytes.NewReader(raw))
	if err != nil {
		return "", fmt.Errorf("build ollama request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	r.inferenceCalls++
	client := &http.Client{Timeout: cfg.Timeout}
	resp, err := client.Do(req)
	if err != nil {
		if callCtx.Err() != nil {
			return "", fmt.Errorf("ollama decision timed out: %w", callCtx.Err())
		}
		return "", fmt.Errorf("ollama chat: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("read ollama chat: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("ollama chat returned HTTP %d: %s", resp.StatusCode, clipText(string(body), 180))
	}
	var decoded ollamaChatResponse
	if err := json.Unmarshal(body, &decoded); err != nil {
		return "", fmt.Errorf("decode ollama chat: %w", err)
	}
	if decoded.Error != "" {
		return "", fmt.Errorf("ollama chat error: %s", decoded.Error)
	}
	r.inputTokens += decoded.PromptEvalCount
	r.outputTokens += decoded.EvalCount
	return decoded.Message.Content, nil
}

func clipText(value string, limit int) string {
	value = strings.TrimSpace(value)
	if len(value) <= limit {
		return value
	}
	return value[:limit] + "…"
}

func parseModelAction(content string) (map[string]any, error) {
	trimmed := strings.TrimSpace(content)
	trimmed = strings.TrimPrefix(trimmed, "```json")
	trimmed = strings.TrimPrefix(trimmed, "```")
	trimmed = strings.TrimSuffix(trimmed, "```")
	start := strings.Index(trimmed, "{")
	end := strings.LastIndex(trimmed, "}")
	if start < 0 || end <= start {
		return nil, fmt.Errorf("response did not contain a JSON object")
	}
	var action map[string]any
	if err := json.Unmarshal([]byte(trimmed[start:end+1]), &action); err != nil {
		return nil, fmt.Errorf("response JSON was invalid: %v", err)
	}
	return action, nil
}

// askModelJSON asks for one validated JSON object. An invalid response gets
// one corrective retry with validation feedback, then fails honestly.
func (r *playgroundRun) askModelJSON(ctx context.Context, cfg ollamaConfig, messages []ollamaMessage, validate func(map[string]any) error) (map[string]any, error) {
	history := append([]ollamaMessage(nil), messages...)
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		content, err := r.askModel(ctx, cfg, history)
		if err != nil {
			return nil, err
		}
		action, err := parseModelAction(content)
		if err == nil {
			if verifyErr := validate(action); verifyErr == nil {
				return action, nil
			} else {
				lastErr = verifyErr
			}
		} else {
			lastErr = err
		}
		history = append(history,
			ollamaMessage{Role: "assistant", Content: content},
			ollamaMessage{Role: "user", Content: "Invalid response: " + lastErr.Error() + ". Reply with exactly one valid JSON object and no prose."},
		)
	}
	return nil, fmt.Errorf("model did not produce a valid JSON object after 2 attempts: %w", lastErr)
}

// askModelAction asks for one validated action. An invalid response gets one
// corrective retry with the validation feedback, then the trial fails
// honestly instead of silently substituting a scripted policy.
func (r *playgroundRun) askModelAction(ctx context.Context, cfg ollamaConfig, messages []ollamaMessage, validate func(map[string]any) (string, error)) (string, error) {
	history := append([]ollamaMessage(nil), messages...)
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		content, err := r.askModel(ctx, cfg, history)
		if err != nil {
			return "", err
		}
		action, err := parseModelAction(content)
		if err == nil {
			if canonical, verifyErr := validate(action); verifyErr == nil {
				return canonical, nil
			} else {
				lastErr = verifyErr
			}
		} else {
			lastErr = err
		}
		history = append(history,
			ollamaMessage{Role: "assistant", Content: content},
			ollamaMessage{Role: "user", Content: "Invalid action: " + lastErr.Error() + ". Reply with exactly one valid JSON action object and no prose."},
		)
	}
	return "", fmt.Errorf("model did not produce a valid action after 2 attempts: %w", lastErr)
}

func (r *playgroundRun) rememberAction(action string) {
	action = strings.TrimSpace(action)
	if action == "" {
		return
	}
	r.recentActionsList = append(r.recentActionsList, action)
	if len(r.recentActionsList) > 8 {
		r.recentActionsList = r.recentActionsList[len(r.recentActionsList)-8:]
	}
}

func (r *playgroundRun) recentActions(limit int) []string {
	if limit <= 0 || len(r.recentActionsList) == 0 {
		return nil
	}
	if limit > len(r.recentActionsList) {
		limit = len(r.recentActionsList)
	}
	return append([]string(nil), r.recentActionsList[len(r.recentActionsList)-limit:]...)
}

func legal2048Actions(grid grid2048) []string {
	actions := make([]string, 0, 4)
	for _, candidate := range []struct{ name, direction string }{
		{"left", "ArrowLeft"}, {"right", "ArrowRight"}, {"up", "ArrowUp"}, {"down", "ArrowDown"},
	} {
		if _, ok := move2048(grid, candidate.direction); ok {
			actions = append(actions, candidate.name)
		}
	}
	return actions
}

func model2048Messages(grid grid2048, legal []string, style string, history []string) []ollamaMessage {
	var board strings.Builder
	for y := 0; y < 4; y++ {
		row := make([]string, 4)
		for x := 0; x < 4; x++ {
			row[x] = strconv.Itoa(grid[y*4+x])
		}
		board.WriteString(strings.Join(row, " "))
		board.WriteString("\n")
	}
	system := "You are playing 2048. Reply with exactly one JSON object and no prose: {\"action\":\"left\"}. Use only the legal actions listed by the user. Optimize the highest tile."
	if style == "guided" {
		system = "You are playing 2048. Silently compare the legal moves for empty-cell preservation, corner stability and merge opportunities before answering. Reply with exactly one JSON object and no prose: {\"action\":\"left\"}. Use only the legal actions listed by the user. Optimize the highest tile."
	}
	user := fmt.Sprintf("Board (0 is empty):\n%sLegal actions: %s\n", board.String(), strings.Join(legal, ", "))
	if len(history) > 0 {
		user += "Recent actions: " + strings.Join(history, ", ") + "\n"
	}
	user += "Choose the best action."
	return []ollamaMessage{
		{Role: "system", Content: system},
		{Role: "user", Content: user},
	}
}

func (r *playgroundRun) model2048(ctx context.Context, cfg ollamaConfig) error {
	lastMoves := -1
	for {
		if r.resultReady() {
			return nil
		}
		state, err := r.waitForState(func(state PlaygroundState) bool {
			return state.Phase == "done" || (state.Phase == "active" && int(dataFloat(stateData(state), "moves")) != lastMoves)
		})
		if err != nil {
			return err
		}
		if state.Phase == "done" {
			return nil
		}
		data := stateData(state)
		lastMoves = int(dataFloat(data, "moves"))
		grid, ok := parseGrid2048(data["grid"])
		if !ok {
			return fmt.Errorf("2048 fixture returned an invalid grid")
		}
		legal := legal2048Actions(grid)
		if len(legal) == 0 {
			time.Sleep(r.pollInterval())
			continue
		}
		key, err := r.askModelAction(ctx, cfg, model2048Messages(grid, legal, cfg.PromptStyle, r.recentActions(cfg.History)), func(action map[string]any) (string, error) {
			name, _ := action["action"].(string)
			name = strings.ToLower(strings.TrimSpace(name))
			switch name {
			case "left":
				if containsString(legal, "left") {
					return "ArrowLeft", nil
				}
			case "right":
				if containsString(legal, "right") {
					return "ArrowRight", nil
				}
			case "up":
				if containsString(legal, "up") {
					return "ArrowUp", nil
				}
			case "down":
				if containsString(legal, "down") {
					return "ArrowDown", nil
				}
			}
			return "", fmt.Errorf("action %q is not in legal actions %v", name, legal)
		})
		if err != nil {
			return err
		}
		if r.trace != nil {
			r.trace.addState(data, map[string]any{"action": strings.ToLower(strings.TrimPrefix(key, "Arrow"))})
		}
		if err := r.pressKey(key); err != nil {
			return fmt.Errorf("2048 model key: %w", err)
		}
		r.rememberAction(strings.ToLower(strings.TrimPrefix(key, "Arrow")))
		time.Sleep(r.pollInterval())
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func formatMinesweeperBoard(revealed [][]int, flagged [][]bool, safeRevealed, safeTotal int) string {
	var out strings.Builder
	out.WriteString("    ")
	for c := 0; c < len(revealed[0]); c++ {
		out.WriteString(strconv.Itoa(c))
		out.WriteByte(' ')
	}
	out.WriteByte('\n')
	for r := range revealed {
		out.WriteString(strconv.Itoa(r) + ": ")
		for c := range revealed[r] {
			switch {
			case flagged[r][c] && revealed[r][c] == -1:
				out.WriteString("F ")
			case revealed[r][c] == -1:
				out.WriteString(". ")
			default:
				out.WriteString(strconv.Itoa(revealed[r][c]) + " ")
			}
		}
		out.WriteByte('\n')
	}
	fmt.Fprintf(&out, "Safe cells opened: %d/%d.\n", safeRevealed, safeTotal)
	return out.String()
}

func modelMinesweeperMessages(revealed [][]int, flagged [][]bool, safeRevealed, safeTotal int, style string, history []string) []ollamaMessage {
	system := "You are playing Minesweeper. Reply with exactly one JSON object and no prose: {\"action\":\"reveal\",\"row\":0,\"col\":0}, {\"action\":\"flag\",\"row\":0,\"col\":0}, or {\"action\":\"unflag\",\"row\":0,\"col\":0}. Hidden cells are '.', flagged cells are 'F', revealed numbers count adjacent mines. Reveal every safe cell without opening a mine."
	if style == "guided" {
		system = "You are playing Minesweeper. Silently deduce cells that are certainly safe or certainly mines from the revealed numbers before answering. Reply with exactly one JSON object and no prose: {\"action\":\"reveal\",\"row\":0,\"col\":0}, {\"action\":\"flag\",\"row\":0,\"col\":0}, or {\"action\":\"unflag\",\"row\":0,\"col\":0}. Hidden cells are '.', flagged cells are 'F', revealed numbers count adjacent mines. Reveal every safe cell without opening a mine."
	}
	user := "Board (rows/columns are zero-indexed):\n" + formatMinesweeperBoard(revealed, flagged, safeRevealed, safeTotal)
	if len(history) > 0 {
		user += "Recent actions: " + strings.Join(history, ", ") + "\n"
	}
	user += "Choose the next action."
	return []ollamaMessage{
		{Role: "system", Content: system},
		{Role: "user", Content: user},
	}
}

type modelMineAction struct {
	Action string
	Row    int
	Col    int
}

func actionInteger(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		if typed != float64(int(typed)) {
			return 0, false
		}
		return int(typed), true
	case int:
		return typed, true
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(typed))
		return parsed, err == nil
	default:
		return 0, false
	}
}

func validateMineAction(action map[string]any, revealed [][]int, flagged [][]bool) (modelMineAction, error) {
	name, _ := action["action"].(string)
	name = strings.ToLower(strings.TrimSpace(name))
	if name != "reveal" && name != "flag" && name != "unflag" {
		return modelMineAction{}, fmt.Errorf("action must be reveal, flag or unflag, got %q", name)
	}
	row, ok := actionInteger(action["row"])
	if !ok {
		return modelMineAction{}, fmt.Errorf("row must be an integer")
	}
	col, ok := actionInteger(action["col"])
	if !ok {
		return modelMineAction{}, fmt.Errorf("col must be an integer")
	}
	if row < 0 || row >= len(revealed) || col < 0 || col >= len(revealed[0]) {
		return modelMineAction{}, fmt.Errorf("cell (%d,%d) is out of bounds", row, col)
	}
	if revealed[row][col] != -1 {
		return modelMineAction{}, fmt.Errorf("cell (%d,%d) is already revealed", row, col)
	}
	switch name {
	case "reveal", "flag":
		if flagged[row][col] {
			return modelMineAction{}, fmt.Errorf("cell (%d,%d) is already flagged", row, col)
		}
	case "unflag":
		if !flagged[row][col] {
			return modelMineAction{}, fmt.Errorf("cell (%d,%d) is not flagged", row, col)
		}
	}
	return modelMineAction{Action: name, Row: row, Col: col}, nil
}

func (r *playgroundRun) modelMinesweeper(ctx context.Context, cfg ollamaConfig) error {
	lastSequence := -1
	var next *PlaygroundState
	for {
		if r.resultReady() {
			return nil
		}
		var state PlaygroundState
		if next != nil {
			state = *next
			next = nil
		} else {
			var err error
			state, err = r.waitForState(func(state PlaygroundState) bool {
				return state.Phase == "done" || (state.Phase == "active" && state.Sequence > lastSequence)
			})
			if err != nil {
				return err
			}
		}
		if state.Phase == "done" {
			return nil
		}
		lastSequence = state.Sequence
		data := stateData(state)
		revealed, ok := parseMineGrid(data["revealed"])
		if !ok {
			return fmt.Errorf("minesweeper fixture returned an invalid revealed grid")
		}
		rows, cols := len(revealed), len(revealed[0])
		flagged, ok := parseBoolGrid(data["flagged"], rows, cols)
		if !ok {
			return fmt.Errorf("minesweeper fixture returned an invalid flagged grid")
		}
		safeRevealed := int(dataFloat(data, "safe_revealed"))
		safeTotal := int(dataFloat(data, "safe_total"))
		messages := modelMinesweeperMessages(revealed, flagged, safeRevealed, safeTotal, cfg.PromptStyle, r.recentActions(cfg.History))
		choice, err := r.askModelAction(ctx, cfg, messages, func(action map[string]any) (string, error) {
			parsed, err := validateMineAction(action, revealed, flagged)
			if err != nil {
				return "", err
			}
			encoded, _ := json.Marshal(map[string]any{"action": parsed.Action, "row": parsed.Row, "col": parsed.Col})
			return string(encoded), nil
		})
		if err != nil {
			return err
		}
		var parsed map[string]any
		if err := json.Unmarshal([]byte(choice), &parsed); err != nil {
			return fmt.Errorf("decode validated mine action: %w", err)
		}
		move, err := validateMineAction(parsed, revealed, flagged)
		if err != nil {
			return err
		}
		if r.trace != nil {
			r.trace.addState(data, map[string]any{"action": move.Action, "row": move.Row, "col": move.Col})
		}
		targetFlagMode := move.Action != "reveal"
		flagMode := dataBool(data, "flag_mode")
		if targetFlagMode != flagMode {
			if err := r.pressKey("f"); err != nil {
				return fmt.Errorf("minesweeper model flag toggle: %w", err)
			}
			time.Sleep(r.pollInterval())
			toggled, err := r.nextState(state.Sequence)
			if err != nil {
				return err
			}
			lastSequence = toggled.Sequence
			if toggled.Phase == "done" {
				return nil
			}
		}
		cellSize := dataFloat(data, "cell_size")
		originX := dataFloat(data, "origin_x")
		originY := dataFloat(data, "origin_y")
		x := originX + (float64(move.Col)+0.5)*cellSize
		y := originY + (float64(move.Row)+0.5)*cellSize
		if err := r.click(x, y); err != nil {
			return fmt.Errorf("minesweeper model click: %w", err)
		}
		r.rememberAction(fmt.Sprintf("%s(%d,%d)", move.Action, move.Row, move.Col))
		clicked, err := r.nextState(lastSequence)
		if err != nil {
			if r.ctx.Err() != nil {
				return r.ctx.Err()
			}
			return err
		}
		lastSequence = clicked.Sequence
		if clicked.Phase == "done" {
			return nil
		}
		next = &clicked
	}
}
