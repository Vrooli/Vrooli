package voice

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	common "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	stt "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	sttconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt/stt_v1connect"
	"google.golang.org/protobuf/proto"

	"portal/internal/server"
)

func TestVoiceRelayUsesFixedOwnerOperations(t *testing.T) {
	ownerHeaders := make(chan http.Header, 2)
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ownerHeaders <- r.Header.Clone()
		if r.URL.RawQuery != "" {
			t.Errorf("owner received query: %q", r.URL.RawQuery)
		}
		switch r.URL.Path {
		case ownerStreamPath:
			upgrader := websocket.Upgrader{}
			conn, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			kind, data, err := conn.ReadMessage()
			if err != nil || kind != websocket.BinaryMessage {
				t.Errorf("owner received invalid frame: %d %v", kind, err)
				return
			}
			start := new(stt.TranscribeStreamRequest)
			if err := proto.Unmarshal(data, start); err != nil || start.GetStart().GetSessionId() != "portal-test" {
				t.Errorf("owner received invalid start: %v %v", start, err)
				return
			}
			event, err := proto.Marshal(&stt.TranscribeStreamEvent{Event: &stt.TranscribeStreamEvent_Partial{Partial: &stt.StreamPartial{Text: "test words"}}})
			if err != nil {
				t.Error(err)
				return
			}
			if err := conn.WriteMessage(websocket.BinaryMessage, event); err != nil {
				t.Error(err)
			}
		case sttconnect.STTServiceTranscribeProcedure:
			data, err := io.ReadAll(r.Body)
			if err != nil || string(data) != `{"audio":"YQ=="}` {
				t.Errorf("owner received invalid unary body: %q %v", data, err)
			}
			w.Header().Set("Set-Cookie", "upstream=private")
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected owner route %q", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer owner.Close()
	portal := httptest.NewServer(server.New(server.Deps{Clock: schedule.System()},
		voiceModule("", authn.Config{}, func(context.Context) (string, error) { return owner.URL, nil }),
	).Handler())
	defer portal.Close()

	headers := http.Header{
		"Origin": {portal.URL}, "Cookie": {"portal=private"}, "Authorization": {"Bearer private"},
		"X-Audio-Model-Id": {"sherpa"}, "X-Audio-Provider-Tier": {"local"},
	}
	address := strings.Replace(portal.URL, "http", "ws", 1) + StreamPath + "?private=1"
	conn, _, err := websocket.DefaultDialer.Dial(address, headers)
	require.NoError(t, err)
	defer conn.Close()
	start, err := proto.Marshal(&stt.TranscribeStreamRequest{
		Payload: &stt.TranscribeStreamRequest_Start{Start: &stt.StreamStart{SessionId: "portal-test"}},
	})
	require.NoError(t, err)
	require.NoError(t, conn.WriteMessage(websocket.BinaryMessage, start))
	kind, payload, err := conn.ReadMessage()
	require.NoError(t, err)
	require.Equal(t, websocket.BinaryMessage, kind)
	event := new(stt.TranscribeStreamEvent)
	require.NoError(t, proto.Unmarshal(payload, event))
	require.Equal(t, "test words", event.GetPartial().GetText())
	streamHeaders := <-ownerHeaders
	for _, name := range []string{"Origin", "Cookie", "Authorization", "X-Audio-Model-ID"} {
		require.Empty(t, streamHeaders.Get(name), name)
	}

	request, err := http.NewRequest(http.MethodPost, portal.URL+transcribePath+"?private=1", strings.NewReader(`{"audio":"YQ=="}`))
	require.NoError(t, err)
	request.Header = headers.Clone()
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Connect-Protocol-Version", "1")
	response, err := portal.Client().Do(request)
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, http.StatusNoContent, response.StatusCode)
	require.Empty(t, response.Header.Get("Set-Cookie"))
	unaryHeaders := <-ownerHeaders
	require.Equal(t, "sherpa", unaryHeaders.Get("X-Audio-Model-ID"))
	require.Equal(t, "1", unaryHeaders.Get("Connect-Protocol-Version"))
	for _, name := range []string{"Origin", "Cookie", "Authorization", "X-Audio-Provider-Tier"} {
		require.Empty(t, unaryHeaders.Get(name), name)
	}

	headers.Set("Origin", "https://foreign.example")
	_, rejected, err := websocket.DefaultDialer.Dial(address, headers)
	require.Error(t, err)
	require.NotNil(t, rejected)
	defer rejected.Body.Close()
	require.Equal(t, http.StatusForbidden, rejected.StatusCode)
	require.Empty(t, ownerHeaders)
}

type fixtureVoiceIdentity struct{}

func (fixtureVoiceIdentity) Source() identity.AuthSource { return identity.SourceScenarioAuthenticator }

func (fixtureVoiceIdentity) VerifyRequest(_ context.Context, r *http.Request) (identity.Principal, error) {
	cookie, err := r.Cookie("vrooli_access_token")
	if err != nil {
		return identity.Principal{}, identity.NewFailure(identity.FailureMissing, identity.SourceScenarioAuthenticator)
	}
	switch cookie.Value {
	case "writer":
		return identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "test", Scopes: []string{"portal:write"}}, nil
	case "reader":
		return identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "test", Scopes: []string{"portal:read"}}, nil
	default:
		return identity.Principal{}, identity.NewFailure(identity.FailureInvalid, identity.SourceScenarioAuthenticator)
	}
}

func TestVoiceAuthenticationFollowsPortalDeploymentMode(t *testing.T) {
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Empty(t, r.Header.Get("Cookie"))
		w.WriteHeader(http.StatusNoContent)
	}))
	defer owner.Close()
	for _, tc := range []struct {
		name   string
		mode   string
		cookie string
		want   int
	}{
		{name: "personal guest", want: http.StatusNoContent},
		{name: "local multi-user guest", mode: "local_multi_user", want: http.StatusUnauthorized},
		{name: "remote guest", mode: "remote_vrooli", want: http.StatusUnauthorized},
		{name: "shared provider guest", mode: "shared_provider", want: http.StatusUnauthorized},
		{name: "invalid cookie", mode: "local_multi_user", cookie: "spoofed", want: http.StatusUnauthorized},
		{name: "read scoped human", mode: "local_multi_user", cookie: "reader", want: http.StatusForbidden},
		{name: "write scoped human", mode: "local_multi_user", cookie: "writer", want: http.StatusNoContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := authn.Config{Providers: []authn.Provider{fixtureVoiceIdentity{}}}
			portal := server.New(server.Deps{Clock: schedule.System()}, voiceModule(tc.mode, cfg,
				func(context.Context) (string, error) { return owner.URL, nil },
			)).Handler()
			request := httptest.NewRequest(http.MethodGet, healthPath, nil)
			if tc.cookie != "" {
				request.AddCookie(&http.Cookie{Name: "vrooli_access_token", Value: tc.cookie})
			}
			response := httptest.NewRecorder()
			portal.ServeHTTP(response, request)
			require.Equal(t, tc.want, response.Code)
		})
	}
}

type unaryMediaFixture struct {
	sttconnect.UnimplementedSTTServiceHandler
	transcribe func(*connect.Request[stt.TranscribeRequest]) (*connect.Response[stt.TranscribeResponse], error)
}

func (f unaryMediaFixture) Transcribe(_ context.Context, req *connect.Request[stt.TranscribeRequest]) (*connect.Response[stt.TranscribeResponse], error) {
	return f.transcribe(req)
}

func TestVoiceRelayPreservesBinaryConnectAdmissionAndExactMedia(t *testing.T) {
	audio := []byte{0x1a, 0x45, 0xdf, 0xa3, 0x00, 0x80, 0xff}
	calls := make(chan *connect.Request[stt.TranscribeRequest], 2)
	_, handler := sttconnect.NewSTTServiceHandler(unaryMediaFixture{
		transcribe: func(req *connect.Request[stt.TranscribeRequest]) (*connect.Response[stt.TranscribeResponse], error) {
			calls <- req
			if req.Msg.Language == "refuse" {
				return nil, connect.NewError(connect.CodeFailedPrecondition, io.ErrUnexpectedEOF)
			}
			return connect.NewResponse(&stt.TranscribeResponse{
				Text: "Fixture speech.", ProviderId: "fixture", ModelId: "small", ProviderTier: common.ProviderTier_PROVIDER_TIER_LOCAL,
				PolicyDetails: map[string]string{"speaker_policy": "degraded"},
			}), nil
		},
	})
	owner := httptest.NewServer(handler)
	defer owner.Close()
	cfg := authn.Config{Providers: []authn.Provider{fixtureVoiceIdentity{}}}
	portal := httptest.NewServer(server.New(server.Deps{Clock: schedule.System()}, voiceModule("local_multi_user", cfg,
		func(context.Context) (string, error) { return owner.URL, nil },
	)).Handler())
	defer portal.Close()

	guestBody, err := proto.Marshal(&stt.TranscribeRequest{Audio: audio})
	require.NoError(t, err)
	guest, err := portal.Client().Post(portal.URL+transcribePath, "application/proto", bytes.NewReader(guestBody))
	require.NoError(t, err)
	defer guest.Body.Close()
	require.Equal(t, http.StatusUnauthorized, guest.StatusCode)
	require.Empty(t, calls)

	client := sttconnect.NewSTTServiceClient(portal.Client(), portal.URL+prefix)
	for _, language := range []string{"en", "refuse"} {
		req := connect.NewRequest(&stt.TranscribeRequest{Audio: audio, Language: language, Format: common.AudioFormat_AUDIO_FORMAT_WEBM})
		req.Header().Set("Cookie", "vrooli_access_token=writer")
		req.Header().Set("Authorization", "Bearer browser-only")
		req.Header().Set("Origin", portal.URL)
		req.Header().Set("X-Audio-Model-ID", "small")
		req.Header().Set("X-Audio-Provider-ID", "fixture")
		req.Header().Set("X-Audio-Provider-Tier", "local")
		if language == "refuse" {
			req.Header().Set("X-Audio-Provider-Tier", "byok")
		}
		resp, err := client.Transcribe(context.Background(), req)
		if language == "refuse" {
			require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
		} else {
			require.NoError(t, err)
			require.Equal(t, "application/proto", resp.Header().Get("Content-Type"))
			require.Equal(t, "Fixture speech.", resp.Msg.Text)
			require.Equal(t, "small", resp.Msg.ModelId)
			require.Equal(t, "fixture", resp.Msg.ProviderId)
			require.Equal(t, common.ProviderTier_PROVIDER_TIER_LOCAL, resp.Msg.ProviderTier)
			require.Equal(t, "degraded", resp.Msg.PolicyDetails["speaker_policy"])
		}
		select {
		case received := <-calls:
			require.Equal(t, "application/proto", received.Header().Get("Content-Type"))
			require.Equal(t, "small", received.Header().Get("X-Audio-Model-ID"))
			for _, header := range []string{"Cookie", "Authorization", "Origin", "X-Audio-Provider-Tier", "X-Audio-Provider-ID"} {
				require.Empty(t, received.Header().Get(header), header)
			}
			require.True(t, proto.Equal(req.Msg, received.Msg))
		default:
			t.Fatal("request never reached the configured Audio Tools handler")
		}
	}
}
