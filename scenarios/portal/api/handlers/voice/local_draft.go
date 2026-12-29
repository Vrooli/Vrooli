package voice

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/endpoints"
	common "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	stt "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	audioConnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt/stt_v1connect"

	"portal/internal/module"
)

const (
	localDraftPath    = "/api/v1/portal/voice/local-draft"
	localDraftModel   = "whisper-small"
	nativeDraftHeader = "X-Vrooli-Native-Draft"
	maxDraftPCM       = 16000 * 2 * 8
)

// LocalDraftModule is the native-only, explicitly local dictation path. It never
// inherits the general voice relay's deployment mode or provider defaults.
func LocalDraftModule(sessionAuth, bearerAuth authn.Config) module.Module {
	return localDraftModule(sessionAuth, bearerAuth, func(ctx context.Context) (string, error) {
		return discovery.ResolveScenarioURLDefault(ctx, "audio-tools")
	})
}

func localDraftModule(sessionAuth, bearerAuth authn.Config, resolve func(context.Context) (string, error)) module.Module {
	client := &http.Client{
		Transport: &http.Transport{IdleConnTimeout: 30 * time.Second},
		Timeout:   15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		human, err := authn.RequireIndependentHuman(r.Context())
		if err != nil {
			http.Error(w, "Portal session required", http.StatusUnauthorized)
			return
		}
		if _, err := authn.RequireCapability(r.Context(), "portal:write"); err != nil {
			http.Error(w, "Dictation access denied", http.StatusForbidden)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		if !human.ExpiresAt.IsZero() {
			var expire context.CancelFunc
			ctx, expire = context.WithDeadline(ctx, human.ExpiresAt)
			defer expire()
		}
		resolved, err := resolve(ctx)
		base := localDraftOwner(resolved)
		if err != nil || base == "" {
			http.Error(w, "Local dictation unavailable", http.StatusServiceUnavailable)
			return
		}
		if r.Method == http.MethodGet {
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.Header.Get("Content-Type") != "application/octet-stream" {
			http.Error(w, "Expected mono 16 kHz PCM", http.StatusUnsupportedMediaType)
			return
		}
		pcm, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxDraftPCM))
		defer clear(pcm)
		if err != nil || len(pcm) < 8000 || len(pcm)%2 != 0 {
			http.Error(w, "Invalid dictation audio", http.StatusBadRequest)
			return
		}
		request := connect.NewRequest(&stt.TranscribeRequest{
			Audio: pcm, Format: common.AudioFormat_AUDIO_FORMAT_PCM_S16LE,
		})
		request.Header().Set("X-Audio-Model-ID", localDraftModel)
		request.Header().Set("X-Audio-Provider-Tier", "local")
		owner := audioConnect.NewSTTServiceClient(client, base, connect.WithReadMaxBytes(32<<10))
		result, err := owner.Transcribe(ctx, request)
		if err != nil {
			http.Error(w, "Local dictation unavailable", http.StatusServiceUnavailable)
			return
		}
		// Audio Tools can reject a speaker before selecting a provider.
		if !draftSpeakerAccepted(result.Msg.GetPolicyDetails()) {
			http.Error(w, "Draft withheld by speaker policy", http.StatusUnprocessableEntity)
			return
		}
		if result.Msg.GetProviderTier() != common.ProviderTier_PROVIDER_TIER_LOCAL || result.Msg.GetModelId() != localDraftModel {
			http.Error(w, "Local dictation unavailable", http.StatusServiceUnavailable)
			return
		}
		text := strings.TrimSpace(result.Msg.GetText())
		if result.Msg.GetFiltered() || result.Msg.GetFilterReason() != "" ||
			text == "" || strings.IndexFunc(text, unicode.IsControl) >= 0 {
			http.Error(w, "No usable draft title", http.StatusUnprocessableEntity)
			return
		}
		// Android's String.length() counts UTF-16 code units.
		units := 0
		for _, r := range text {
			units += utf16.RuneLen(r)
		}
		if units > 240 {
			http.Error(w, "Draft title is too long", http.StatusUnprocessableEntity)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			Text string `json:"text"`
		}{Text: text})
	})
	withSession := authn.Middleware(sessionAuth)(handler)
	withBearer := authn.Middleware(bearerAuth)(handler)
	return module.Module{
		Name: "local-draft-dictation",
		Mount: func(r *mux.Router) {
			r.HandleFunc(localDraftPath, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Cache-Control", "no-store")
				if isDraftBrowserRequest(r) || r.URL.RawQuery != "" {
					http.Error(w, "Native Portal session required", http.StatusUnauthorized)
					return
				}
				if authz := r.Header.Values("Authorization"); len(authz) != 0 {
					// An explicit native bearer retains its original Portal-only
					// verifier even when an edge session is also present.
					if len(authz) != 1 || !strings.HasPrefix(authz[0], "Bearer ") {
						http.Error(w, "Native Portal session required", http.StatusUnauthorized)
						return
					}
					withBearer.ServeHTTP(w, r)
					return
				}
				// Browser forms and no-CORS fetches cannot add this header.
				// The session verifier, not the header, supplies authority.
				if native := r.Header.Values(nativeDraftHeader); len(native) != 1 || native[0] != "1" {
					http.Error(w, "Native Portal session required", http.StatusUnauthorized)
					return
				}
				withSession.ServeHTTP(w, r)
			}).Methods(http.MethodGet, http.MethodPost)
		},
		Endpoints: LocalDraftEndpoints,
	}
}

// Audio Tools omits speaker details when verification is off. The native
// text-only reply cannot mark uncertain words for review.
func draftSpeakerAccepted(details map[string]string) bool {
	for key := range details {
		if strings.HasPrefix(key, "speaker_") {
			return details["speaker_policy"] == "applied" &&
				details["speaker_verification_applied"] == "true" && details["speaker_fallback_used"] == "false"
		}
	}
	return true
}

func isDraftBrowserRequest(r *http.Request) bool {
	for _, header := range []string{"Origin", "Referer", "Sec-Fetch-Site", "Sec-Fetch-Mode", "Sec-Fetch-Dest", "Sec-Fetch-User"} {
		if len(r.Header.Values(header)) != 0 {
			return true
		}
	}
	return false
}

var LocalDraftEndpoints = []module.EndpointDescriptor{
	{ID: "voice.local_draft_ready", Path: localDraftPath, Method: http.MethodGet, Category: "voice",
		Summary:       "Check authenticated native local dictation",
		RESTException: &module.RESTException{Reason: endpoints.RESTReasonOpsProbe, Note: "Verify the native Portal session and a loopback Audio Tools route before opening the microphone."}},
	{ID: "voice.local_draft", Path: localDraftPath, Method: http.MethodPost, Category: "voice",
		Summary:       "Transcribe one native draft title using the exact local model",
		RESTException: &module.RESTException{Reason: endpoints.RESTReasonThirdPartyShape, Note: "Android sends bounded raw PCM and receives only the draft text."}},
}

func localDraftOwner(base string) string {
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil ||
		u.RawQuery != "" || u.Fragment != "" || u.Port() == "" || (u.Path != "" && u.Path != "/") {
		return ""
	}
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	if err != nil || port == 0 {
		return ""
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		host = "127.0.0.1"
	}
	address, err := netip.ParseAddr(host)
	if err != nil || !address.IsLoopback() || address.Zone() != "" {
		return ""
	}
	return u.Scheme + "://" + net.JoinHostPort(address.String(), strconv.FormatUint(port, 10))
}
