package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"audio-tools/internal/duplex"
	"audio-tools/internal/logx"
	"github.com/vrooli/api-core/discovery"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

// duplexCredentialSource resolves one credential through Vrooli's canonical
// credential authority on every call. It never writes or caches secrets.
type duplexCredentialSource struct{}

func (duplexCredentialSource) Resolve(_ context.Context, identity, field string) (string, error) {
	authority, err := credentialauthority.Default()
	if err != nil || authority == nil {
		return "", err
	}
	id, err := credentialauthority.ParseIdentity(identity)
	if err != nil {
		return "", err
	}
	value, err := authority.Require(id, field)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(value) == "" {
		return "", err
	}
	return strings.TrimSpace(value), nil
}

// duplexOllamaTimeout bounds the optional local LLM responder so a shared-host
// Ollama queue cannot push a conversation turn past the response budget. The
// bounded responder falls back to the deterministic local dialog responder
// when this deadline is missed.
func duplexOllamaTimeout() time.Duration {
	// 100 ms is the measured remaining headroom on the streaming chain
	// (VAD+STT+TTS with shared-host contention measured 750-1070 ms of the
	// 1200 ms turn budget). A slower local LLM response falls back to the
	// deterministic dialog responder so the turn budget is never violated.
	timeoutMs := 100
	if ms, err := strconv.Atoi(strings.TrimSpace(Or("AUDIO_DUPLEX_OLLAMA_TIMEOUT_MS", "100"))); err == nil && ms >= 25 && ms <= 5000 {
		timeoutMs = ms
	}
	return time.Duration(timeoutMs) * time.Millisecond
}

// buildDuplex composes the local full-duplex chain and the hosted ceiling
// adapters. Hosted admission is wired only when the shared LPBS wallet
// contract is configured (LPBS URL and explicit positive session budget);
// otherwise hosted routes stay mounted but fail closed and readiness reports
// them unconfigured.
func buildDuplex(ctx context.Context, env Env, chains Chains, logger logx.Logger) *duplex.Coordinator {
	// Prefer the real host streaming engines when their local endpoints are
	// configured: streaming Zipformer/sherpa STT and Kokoro PCM streaming TTS.
	// The unary Whisper/Kokoro chains remain the fallback when a streaming
	// endpoint is absent or invalid.
	var localStt duplex.StreamingRecognizer = &duplex.ChainSTT{Chain: chains.STT}
	if strings.TrimSpace(env.SherpaURL) != "" {
		if streamer, err := duplex.NewStreamingSTTRecognizer(duplex.StreamingSTTConfig{BaseURL: env.SherpaURL}); err == nil {
			localStt = streamer
		} else {
			logger.Printf("duplex streaming STT unavailable, using local chain: %v", err)
		}
	}
	var localTts duplex.StreamingSynthesizer = &duplex.ChainTTS{Chain: chains.TTS}
	if strings.TrimSpace(env.KokoroURL) != "" {
		if streamer, err := duplex.NewKokoroStreamingSynthesizer(duplex.KokoroTTSConfig{BaseURL: env.KokoroURL}); err == nil {
			localTts = streamer
		} else {
			logger.Printf("duplex streaming TTS unavailable, using local chain: %v", err)
		}
	}
	var responder duplex.Responder = duplex.LocalDialogResponder{}
	if strings.EqualFold(Or("AUDIO_DUPLEX_RESPONDER", "dialog"), "ollama") && strings.TrimSpace(env.OllamaURL) != "" {
		timeout := duplexOllamaTimeout()
		if llm, err := duplex.NewOllamaResponder(duplex.OllamaResponderConfig{
			BaseURL: env.OllamaURL, Model: Or("AUDIO_DUPLEX_OLLAMA_MODEL", "qwen3.5:4b"), Timeout: timeout,
		}); err == nil {
			responder = duplex.BoundedResponder{Primary: llm, Fallback: duplex.LocalDialogResponder{}, Timeout: timeout}
		} else {
			logger.Printf("duplex Ollama responder unavailable, using local dialog responder: %v", err)
		}
	}
	vadConfig := duplex.DefaultVADConfig()
	// A 600 ms silence window is the calibrated endpointing for the streaming
	// chain: it gives the 1200 ms response budget ample room while avoiding
	// clipping natural mid-sentence pauses.
	vadConfig.EndSilenceMs = 600
	local := duplex.NewLocalChain(duplex.LocalChainConfig{
		VAD: vadConfig, Recognizer: localStt, Synthesizer: localTts,
		Responder: responder,
	})
	openai := duplex.NewOpenAIRealtimeAdapter("openai-realtime", "gpt-realtime-2.1",
		duplex.NewLazyCredentialKeyResolver("vrooli/openai-realtime", "api-key"))
	gemini := duplex.NewGeminiLiveAdapter("gemini-live", "gemini-live-2.5-flash",
		duplex.NewLazyCredentialKeyResolver("vrooli/gemini-live", "api-key"))
	// Arm the hosted budget-backed spend cap and pricing when operators supply
	// the measured ceiling values. Both are unset by default because live
	// vendor pricing is not assumed; when set, the adapter closes the provider
	// at the cap and settlement enforces the reserved USD budget.
	if seconds, err := strconv.ParseFloat(strings.TrimSpace(Or("AUDIO_DUPLEX_HOSTED_SESSION_CAP_SECONDS", "")), 64); err == nil && seconds > 0 {
		openai.SessionCapSeconds = seconds
		gemini.SessionCapSeconds = seconds
	}
	if micros, err := strconv.ParseUint(strings.TrimSpace(Or("AUDIO_DUPLEX_HOSTED_ACTIVE_MICROS_PER_MINUTE", "")), 10, 64); err == nil && micros > 0 {
		pricing := &duplex.RealtimePricing{ActiveMicrosPerMinute: micros}
		openai.Pricing = pricing
		gemini.Pricing = pricing
	}
	registry, err := duplex.NewProviderRegistry(
		duplex.ProviderRegistration{ProviderID: "local-duplex", Provider: local, ModelID: "local-chain-v1"},
		duplex.ProviderRegistration{ProviderID: "openai-realtime", Provider: openai, ModelID: "gpt-realtime-2.1"},
		duplex.ProviderRegistration{ProviderID: "gemini-live", Provider: gemini, ModelID: "gemini-live-2.5-flash"},
	)
	if err != nil {
		logger.Printf("duplex registry failed: %v", err)
		return nil
	}
	routes := []duplex.Route{
		{ID: "local", ProviderID: "local-duplex", ModelID: "local-chain-v1", Kind: duplex.RouteLocal, Label: "Local chain", Default: true},
		{ID: "openai-realtime", ProviderID: "openai-realtime", ModelID: "gpt-realtime-2.1", Kind: duplex.RouteHosted, Label: "OpenAI Realtime (ceiling)", Ceiling: true, MinBudgetMicros: 1000, MaxBudgetMicros: env.GPTLiveMaxSessionBudgetMicros},
		{ID: "gemini-live", ProviderID: "gemini-live", ModelID: "gemini-live-2.5-flash", Kind: duplex.RouteHosted, Label: "Gemini Live (ceiling)", Ceiling: true, MinBudgetMicros: 1000, MaxBudgetMicros: env.GPTLiveMaxSessionBudgetMicros},
	}
	var admission duplex.ReservingAdmission
	if strings.TrimSpace(env.LPBSBaseURL) != "" && env.GPTLiveMaxSessionBudgetMicros > 0 {
		tokens, tokenErr := duplex.NewAccountCreditServiceTokensWithResolver(duplexCredentialSource{}, func(callCtx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(callCtx, "scenario-authenticator")
		}, nil)
		if tokenErr == nil {
			wallet, walletErr := duplex.NewLPBSWallet(env.LPBSBaseURL, tokens, nil)
			consent, consentErr := duplex.NewGatewayConsentVerifierWithResolver(func(callCtx context.Context) (string, error) {
				return discovery.ResolveScenarioURLDefault(callCtx, "ai-gateway")
			}, nil)
			if walletErr == nil && consentErr == nil {
				admission = duplex.NewAdmissionPolicy(env.GPTLiveMaxSessionBudgetMicros, duplex.HostedCatalogEligibility, consent, duplex.NewSharedCapacityGate(), wallet)
			} else {
				logger.Printf("duplex hosted admission not wired: wallet/consent contract unavailable")
			}
		} else {
			logger.Printf("duplex hosted admission not wired: shared service token contract unavailable")
		}
	}
	coordinator, err := duplex.NewCoordinator(duplex.CoordinatorConfig{
		Registry: registry, Admission: admission, Routes: routes,
	})
	if err != nil {
		logger.Printf("duplex coordinator failed: %v", err)
		return nil
	}
	// One-shot startup warm-up of the configured local TTS engine through the
	// same streaming endpoint the duplex chain uses. Kokoro's first real
	// streaming request otherwise pays text-processor and CUDA warm-up cost
	// (~0.6s on GPU) and would miss the 1200ms first-turn budget after a clean
	// restart. Bounded and best-effort: an unavailable local engine never
	// blocks API startup.
	if strings.TrimSpace(env.KokoroURL) != "" {
		warmLocalDuplexTTS(ctx, env.KokoroURL, logger)
	}
	return coordinator
}

// warmLocalDuplexTTS issues one discarded streaming synthesis so the local TTS
// route is warm before the first conversation turn. It never fails startup.
func warmLocalDuplexTTS(ctx context.Context, baseURL string, logger logx.Logger) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return
	}
	warmCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	body, _ := json.Marshal(map[string]any{
		"model": "kokoro", "input": "Ready.", "voice": "af_bella",
		"response_format": "pcm", "stream": true,
	})
	req, err := http.NewRequestWithContext(warmCtx, http.MethodPost, baseURL+"/v1/audio/speech", bytes.NewReader(body))
	if err != nil {
		logger.Printf("duplex local TTS warm-up skipped: %v", err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 4 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		logger.Printf("duplex local TTS warm-up skipped: %v", err)
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		logger.Printf("duplex local TTS warm-up status %d", resp.StatusCode)
		return
	}
	logger.Printf("duplex local TTS warm-up completed")
}
