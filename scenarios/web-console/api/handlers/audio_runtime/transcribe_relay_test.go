package audio_runtime

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"web-console/integrations/audiotools"
	"web-console/internal/audioports"

	ownercommon "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	ownerstt "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	ownerconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt/stt_v1connect"
	relaycommon "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/audio_common"
	relay "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/audio_runtime"
	relayconnect "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/audio_runtime/audio_runtime_v1connect"
)

type sttTestURL string

func (u sttTestURL) Resolve() (string, error) { return string(u), nil }

type sttReceiptOwner struct {
	ownerconnect.UnimplementedSTTServiceHandler
	requests chan *connect.Request[ownerstt.TranscribeRequest]
}

func (o *sttReceiptOwner) Transcribe(_ context.Context, req *connect.Request[ownerstt.TranscribeRequest]) (*connect.Response[ownerstt.TranscribeResponse], error) {
	if req.Msg.InitialPrompt == "repeat fixture" {
		return connect.NewResponse(&ownerstt.TranscribeResponse{
			Filtered: true, FilterReason: "hallucination",
			PolicyDetails: map[string]string{"suppression_rule": "dominant_repetition", "private": "internal"},
		}), nil
	}
	o.requests <- req
	return connect.NewResponse(&ownerstt.TranscribeResponse{
		Text: "recognized local speech", ProviderTier: ownercommon.ProviderTier_PROVIDER_TIER_LOCAL,
		PolicyDetails: map[string]string{"speaker_policy": "degraded", "private": "internal"},
		ProviderId:    "whisper-stt", ModelId: "whisper-small",
	}), nil
}

func TestTranscribeRelayPreservesDeclaredInputAndObservedRoute(t *testing.T) {
	owner := &sttReceiptOwner{requests: make(chan *connect.Request[ownerstt.TranscribeRequest], 1)}
	_, ownerHandler := ownerconnect.NewSTTServiceHandler(owner)
	peer := httptest.NewServer(ownerHandler)
	defer peer.Close()

	remote, err := audiotools.New(sttTestURL(peer.URL), audiotools.Policy{Required: true})
	if err != nil {
		t.Fatal(err)
	}
	_, relayHandler := relayconnect.NewAudioRuntimeServiceHandler(NewConnectHandler(Deps{
		STT: &audioports.RemoteSpeechToText{Client: remote},
	}))
	consumer := httptest.NewServer(relayHandler)
	defer consumer.Close()
	client := relayconnect.NewAudioRuntimeServiceClient(http.DefaultClient, consumer.URL)
	audio := []byte{0x1a, 0x45, 0xdf, 0xa3, 0x01}
	for _, tc := range []struct {
		browser relaycommon.AudioFormat
		owner   ownercommon.AudioFormat
	}{
		{relaycommon.AudioFormat_AUDIO_FORMAT_WEBM, ownercommon.AudioFormat_AUDIO_FORMAT_WEBM},
		{relaycommon.AudioFormat_AUDIO_FORMAT_PCM_S16LE, ownercommon.AudioFormat_AUDIO_FORMAT_PCM_S16LE},
		{relaycommon.AudioFormat_AUDIO_FORMAT_UNSPECIFIED, ownercommon.AudioFormat_AUDIO_FORMAT_WAV},
	} {
		t.Run(tc.browser.String(), func(t *testing.T) {
			request := connect.NewRequest(&relay.TranscribeRequest{Audio: audio, Format: tc.browser, Language: "en"})
			request.Header().Set("X-Audio-Provider-Tier", "local")
			request.Header().Set("X-Audio-Provider-ID", "whisper-stt")
			request.Header().Set("X-Audio-Model-ID", "whisper-small")
			result, err := client.Transcribe(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			select {
			case observed := <-owner.requests:
				if observed.Msg.GetFormat() != tc.owner || !bytes.Equal(observed.Msg.GetAudio(), audio) {
					t.Errorf("upstream input format=%s audio=%x, want %s %x", observed.Msg.GetFormat(), observed.Msg.GetAudio(), tc.owner, audio)
				}
				if observed.Header().Get("X-Audio-Provider-Tier") != "local" || observed.Header().Get("X-Audio-Provider-ID") != "whisper-stt" || observed.Header().Get("X-Audio-Model-ID") != "whisper-small" {
					t.Error("selected route headers did not arrive at the owner")
				}
			default:
				t.Fatal("no upstream transcription request")
			}
			msg := result.Msg
			if msg.GetSpeakerPolicy() != "degraded" || msg.GetText() != "recognized local speech" || msg.GetProviderTier() != relaycommon.ProviderTier_PROVIDER_TIER_LOCAL || msg.GetProviderId() != "whisper-stt" || msg.GetModelId() != "whisper-small" {
				t.Errorf("observed transcription route disappeared across the relay: %v", msg)
			}
		})
	}
	repeated, err := client.Transcribe(context.Background(), connect.NewRequest(&relay.TranscribeRequest{
		Audio: audio, InitialPrompt: "repeat fixture",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !repeated.Msg.RepetitionSuppressed || repeated.Msg.Text != "" || repeated.Msg.SpeakerPolicy != "" || bytes.Contains([]byte(repeated.Msg.String()), []byte("internal")) {
		t.Errorf("unexpected repetition response: %v", repeated.Msg)
	}

}
