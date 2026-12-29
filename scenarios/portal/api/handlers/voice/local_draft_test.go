package voice

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	common "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	stt "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	audioConnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt/stt_v1connect"
	accounts "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts"

	"portal/internal/voicesession"
)

func TestNativeLocalDraftKeepsAuthenticationAndRoutingBound(t *testing.T) {
	pcm := bytes.Repeat([]byte{1, 0}, 4800)
	var ownerCalls atomic.Int32
	var ownerTier atomic.Int32
	ownerTier.Store(int32(common.ProviderTier_PROVIDER_TIER_LOCAL))
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler := connect.NewUnaryHandler(audioConnect.STTServiceTranscribeProcedure,
			func(_ context.Context, req *connect.Request[stt.TranscribeRequest]) (*connect.Response[stt.TranscribeResponse], error) {
				ownerCalls.Add(1)
				require.Equal(t, "", req.Header().Get("Authorization"))
				require.Equal(t, "", req.Header().Get("Cookie"))
				require.Equal(t, "local", req.Header().Get("X-Audio-Provider-Tier"))
				require.Equal(t, localDraftModel, req.Header().Get("X-Audio-Model-ID"))
				require.Equal(t, common.AudioFormat_AUDIO_FORMAT_PCM_S16LE, req.Msg.GetFormat())
				require.False(t, req.Msg.GetSkipSpeakerVerification())
				require.False(t, req.Msg.GetDiarizeSpeakers())
				require.Equal(t, pcm, req.Msg.GetAudio())
				return connect.NewResponse(&stt.TranscribeResponse{
					Text: "  Put the recycling out  ", ProviderTier: common.ProviderTier(ownerTier.Load()), ModelId: localDraftModel,
				}), nil
			})
		handler.ServeHTTP(w, r)
	}))
	defer owner.Close()

	router := mux.NewRouter()
	bearer := authn.Config{Providers: []authn.Provider{draftTestProvider{}}}
	session := voicesession.WithCookie(authn.Config{
		Providers: []authn.Provider{draftTestProvider{}, draftEdgeProvider{}},
		OwnerBindings: []authn.OwnerBinding{{Source: identity.SourceCloudflareAccess, Subject: "edge-owner",
			CanonicalSubject: "owner", Scopes: []string{"portal:write"}}},
	}, draftCookieValidator{})
	localDraftModule(session, bearer, func(context.Context) (string, error) {
		return owner.URL, nil
	}).Mount(router)
	request := func(method string, body []byte, headers http.Header) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "https://portal.example.test"+localDraftPath, bytes.NewReader(body))
		req.Header = headers.Clone()
		req.Header.Set("Content-Type", "application/octet-stream")
		req.Header.Set("X-Audio-Provider-Tier", "byok")
		req.Header.Set("X-Audio-Model-ID", "untrusted")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		require.Equal(t, "no-store", res.Header().Get("Cache-Control"))
		return res
	}
	invoke := func(method, token, browserSite string, body []byte) *httptest.ResponseRecorder {
		headers := http.Header{"Cookie": {"portal=private"}}
		if token != "" {
			headers.Set("Authorization", "Bearer "+token)
		}
		if browserSite != "" {
			headers.Set("Sec-Fetch-Site", browserSite)
		}
		return request(method, body, headers)
	}

	require.Equal(t, http.StatusUnauthorized, invoke(http.MethodPost, "", "", pcm).Code)
	require.Equal(t, http.StatusUnauthorized, invoke(http.MethodPost, "invalid", "", pcm).Code)
	require.Equal(t, http.StatusUnauthorized, invoke(http.MethodPost, "authorized", "same-origin", pcm).Code)
	require.Equal(t, http.StatusForbidden, invoke(http.MethodPost, "unscoped", "", pcm).Code)
	require.Equal(t, http.StatusOK, invoke(http.MethodGet, "authorized", "", nil).Code)
	require.Equal(t, http.StatusBadRequest, invoke(http.MethodPost, "authorized", "", pcm[:3]).Code)
	require.Equal(t, http.StatusBadRequest, invoke(http.MethodPost, "authorized", "", make([]byte, maxDraftPCM+2)).Code)
	edge := http.Header{nativeDraftHeader: {"1"}, "Cf-Access-Jwt-Assertion": {"edge-owner"}}
	cookie := http.Header{nativeDraftHeader: {"1"}, "Cookie": {"portal_voice_session=authorized"}}
	for _, tc := range []struct {
		name    string
		headers http.Header
		status  int
	}{
		{"managed owner", edge, http.StatusOK},
		{"active voice session", cookie, http.StatusOK},
		{"forged native marker", http.Header{nativeDraftHeader: {"1"}}, http.StatusUnauthorized},
		{"missing native marker", http.Header{"Cf-Access-Jwt-Assertion": {"edge-owner"}}, http.StatusUnauthorized},
		{"duplicate native marker", http.Header{nativeDraftHeader: {"1", "1"}, "Cf-Access-Jwt-Assertion": {"edge-owner"}}, http.StatusUnauthorized},
		{"revoked native browser cookie", http.Header{nativeDraftHeader: {"1"}, "Cookie": {"portal_voice_session=revoked"}}, http.StatusUnauthorized},
		{"edge without write", http.Header{nativeDraftHeader: {"1"}, "Cf-Access-Jwt-Assertion": {"edge-viewer"}}, http.StatusForbidden},
		{"forged edge assertion", http.Header{nativeDraftHeader: {"1"}, "Cf-Access-Jwt-Assertion": {"invalid"}}, http.StatusUnauthorized},
		{"edge service", http.Header{nativeDraftHeader: {"1"}, "Cf-Access-Jwt-Assertion": {"edge-service"}}, http.StatusUnauthorized},
		{"invalid bearer cannot fall through", http.Header{nativeDraftHeader: {"1"}, "Cf-Access-Jwt-Assertion": {"edge-owner"}, "Authorization": {"Bearer invalid"}}, http.StatusUnauthorized},
		{"explicit bearer behind the edge", http.Header{"Cf-Access-Jwt-Assertion": {"edge-owner"}, "Authorization": {"Bearer authorized"}}, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.status, request(http.MethodGet, nil, tc.headers).Code)
			if tc.status != http.StatusOK {
				require.Equal(t, tc.status, request(http.MethodPost, pcm, tc.headers).Code)
			}
		})
	}
	for header, value := range map[string]string{"Origin": "null", "Referer": "https://portal.example.test/", "Sec-Fetch-Site": "same-origin", "Sec-Fetch-Mode": "cors"} {
		browser := edge.Clone()
		browser.Set(header, value)
		require.Equal(t, http.StatusUnauthorized, request(http.MethodGet, nil, browser).Code, header)
		require.Equal(t, http.StatusUnauthorized, request(http.MethodPost, pcm, browser).Code, header)
	}
	preflight := httptest.NewRequest(http.MethodOptions, "https://portal.example.test"+localDraftPath, nil)
	preflight.Header.Set("Origin", "https://personal-planner.example.test")
	preflight.Header.Set("Access-Control-Request-Method", http.MethodPost)
	preflight.Header.Set("Access-Control-Request-Headers", nativeDraftHeader)
	preflightResponse := httptest.NewRecorder()
	router.ServeHTTP(preflightResponse, preflight)
	require.Equal(t, http.StatusMethodNotAllowed, preflightResponse.Code)
	require.Empty(t, preflightResponse.Header().Get("Access-Control-Allow-Origin"))
	require.Zero(t, ownerCalls.Load())
	res := invoke(http.MethodPost, "authorized", "", pcm)
	require.Equal(t, http.StatusOK, res.Code)
	require.JSONEq(t, `{"text":"Put the recycling out"}`, res.Body.String())
	for _, session := range []http.Header{edge, cookie} {
		res = request(http.MethodPost, pcm, session)
		require.Equal(t, http.StatusOK, res.Code)
		require.JSONEq(t, `{"text":"Put the recycling out"}`, res.Body.String())
	}
	ownerTier.Store(int32(common.ProviderTier_PROVIDER_TIER_BYOK))
	res = invoke(http.MethodPost, "authorized", "", pcm)
	require.Equal(t, http.StatusServiceUnavailable, res.Code)
	require.NotContains(t, res.Body.String(), "recycling")
	require.EqualValues(t, 4, ownerCalls.Load())
}

func TestNativeLocalDraftOnlyReturnsUsableTitles(t *testing.T) {
	const title = "Private title"
	local := func(text string, details map[string]string) *stt.TranscribeResponse {
		return &stt.TranscribeResponse{
			Text: text, ProviderTier: common.ProviderTier_PROVIDER_TIER_LOCAL, ModelId: localDraftModel, PolicyDetails: details,
		}
	}
	speaker := func(policy, applied, fallback string) *stt.TranscribeResponse {
		return local(title, map[string]string{
			"speaker_policy": policy, "speaker_verification_applied": applied, "speaker_fallback_used": fallback,
		})
	}
	filtered := local(title, nil)
	filtered.Filtered = true
	wrongModel := local(title, nil)
	wrongModel.ModelId = "another-model"
	for _, tc := range []struct {
		name   string
		reply  *stt.TranscribeResponse
		status int
	}{
		{"disabled", local(title, map[string]string{"post_recognition_policy": "stt_egress"}), http.StatusOK},
		{"verified", speaker("applied", "true", "false"), http.StatusOK},
		{"rejected before recognition", &stt.TranscribeResponse{Filtered: true, FilterReason: "Private reason",
			PolicyDetails: map[string]string{"speaker_policy": "rejected"}}, http.StatusUnprocessableEntity},
		{"rejected with words", speaker("rejected", "true", "false"), http.StatusUnprocessableEntity},
		{"advisory nonmatch", speaker("degraded", "true", "false"), http.StatusUnprocessableEntity},
		{"fallback", speaker("degraded", "false", "true"), http.StatusUnprocessableEntity},
		{"unrecognized", speaker("new-policy", "true", "false"), http.StatusUnprocessableEntity},
		{"missing decision", local(title, map[string]string{"speaker_verification_applied": "false"}), http.StatusUnprocessableEntity},
		{"missing evidence", local(title, map[string]string{"speaker_policy": "applied"}), http.StatusUnprocessableEntity},
		{"unverified", speaker("applied", "false", "false"), http.StatusUnprocessableEntity},
		{"contradictory fallback", speaker("applied", "true", "true"), http.StatusUnprocessableEntity},
		{"filtered with words", filtered, http.StatusUnprocessableEntity},
		{"blank", local("  \t", nil), http.StatusUnprocessableEntity},
		{"control character", local(title+"\x00", nil), http.StatusUnprocessableEntity},
		{"too long", local(strings.Repeat("字", 241), nil), http.StatusUnprocessableEntity},
		{"at Android limit", local(strings.Repeat("𐐀", 120), nil), http.StatusOK},
		{"above Android limit", local(strings.Repeat("𐐀", 121), nil), http.StatusUnprocessableEntity},
		{"wrong model", wrongModel, http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner := httptest.NewServer(connect.NewUnaryHandler(audioConnect.STTServiceTranscribeProcedure,
				func(context.Context, *connect.Request[stt.TranscribeRequest]) (*connect.Response[stt.TranscribeResponse], error) {
					return connect.NewResponse(tc.reply), nil
				}))
			defer owner.Close()
			router := mux.NewRouter()
			auth := authn.Config{Providers: []authn.Provider{draftTestProvider{}}}
			localDraftModule(auth, auth, func(context.Context) (string, error) { return owner.URL, nil }).Mount(router)
			req := httptest.NewRequest(http.MethodPost, localDraftPath, bytes.NewReader(make([]byte, 8000)))
			req.Header.Set("Authorization", "Bearer authorized")
			req.Header.Set("Content-Type", "application/octet-stream")
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			require.Equal(t, tc.status, res.Code)
			if tc.status == http.StatusOK {
				require.JSONEq(t, `{"text":"`+tc.reply.Text+`"}`, res.Body.String())
			} else {
				require.NotContains(t, res.Body.String(), "Private")
			}
		})
	}
}

func TestNativeDraftOwnerRestrictsAudioToLoopback(t *testing.T) {
	for _, base := range []string{
		"http://192.168.0.2:80", "https://voice.example.test:443",
		"http://127.0.0.1", "http://127.0.0.1:80/redirect", "http://127.0.0.1:80?redirect",
	} {
		require.Empty(t, localDraftOwner(base), base)
	}
	require.Equal(t, "http://127.0.0.1:4545", localDraftOwner("http://localhost:4545"))
	require.Equal(t, "http://127.0.0.1:4545", localDraftOwner("http://127.0.0.1:4545"))
	require.Equal(t, "http://[::1]:4545", localDraftOwner("http://[::1]:4545"))
}

type draftTestProvider struct{}

func (draftTestProvider) Source() identity.AuthSource { return identity.SourceScenarioAuthenticator }
func (p draftTestProvider) VerifyRequest(_ context.Context, req *http.Request) (identity.Principal, error) {
	token := strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")
	if token == "" {
		return identity.Principal{}, identity.NewFailure(identity.FailureMissing, p.Source())
	}
	if token != "authorized" && token != "unscoped" && token != "revoked" {
		return identity.Principal{}, identity.NewFailure(identity.FailureInvalid, p.Source())
	}
	var scopes []string
	if token == "authorized" {
		scopes = []string{"portal:write"}
	}
	return identity.Principal{
		Kind: identity.ActorHuman, Source: p.Source(), Subject: "native-fixture",
		Verified: true, ExpiresAt: time.Now().Add(time.Hour), Scopes: scopes,
	}, nil
}

type draftEdgeProvider struct{}

func (draftEdgeProvider) Source() identity.AuthSource { return identity.SourceCloudflareAccess }
func (p draftEdgeProvider) VerifyRequest(_ context.Context, req *http.Request) (identity.Principal, error) {
	subject := req.Header.Get("Cf-Access-Jwt-Assertion")
	switch subject {
	case "edge-owner", "edge-viewer":
		return identity.Principal{Kind: identity.ActorHuman, Source: p.Source(), Subject: subject, Verified: true,
			ExpiresAt: time.Now().Add(time.Hour)}, nil
	case "edge-service":
		return identity.Principal{}, identity.NewFailure(identity.FailureService, p.Source())
	case "":
		return identity.Principal{}, identity.NewFailure(identity.FailureMissing, p.Source())
	default:
		return identity.Principal{}, identity.NewFailure(identity.FailureInvalid, p.Source())
	}
}

type draftCookieValidator struct{}

func (draftCookieValidator) Validate(_ context.Context, req *connect.Request[accounts.ValidateRequest]) (*connect.Response[accounts.ValidateResponse], error) {
	return connect.NewResponse(&accounts.ValidateResponse{
		Valid: req.Msg.AccessToken == "authorized", Audience: voicesession.Audience, UserId: "native-fixture",
	}), nil
}
