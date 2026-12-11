package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	summv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/summarize"
	summconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/summarize/summarize_v1connect"
	ttsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/tts"
	ttsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/tts/tts_v1connect"
	wcaudiocommon "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/audio_common"
	wcaudioruntime "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/audio_runtime"
	wcruntimeconnect "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/audio_runtime/audio_runtime_v1connect"

	audioRuntimeH "web-console/handlers/audio_runtime"
	"web-console/integrations/audiotools"
	"web-console/internal/audioports"
)

type summarizePreparationTestURL string

func (u summarizePreparationTestURL) Resolve() (string, error) { return string(u), nil }

type preparedSummaryRequest struct {
	level summv1.SummarizeLevel
	paid  bool
	text  string
}

type summarizePreparationOwner struct {
	summconnect.UnimplementedSummarizeServiceHandler
	config atomic.Int32
	calls  chan preparedSummaryRequest
}

func (p *summarizePreparationOwner) GetSummarizeConfig(context.Context, *connect.Request[summv1.GetSummarizeConfigRequest]) (*connect.Response[summv1.GetSummarizeConfigResponse], error) {
	return connect.NewResponse(&summv1.GetSummarizeConfigResponse{Config: &summv1.SummarizeConfig{
		Enabled: true, CharThreshold: 15, Level: summv1.SummarizeLevel(p.config.Load()), Model: "summarize.audio_tools",
	}}), nil
}

func (p *summarizePreparationOwner) Summarize(ctx context.Context, req *connect.Request[summv1.SummarizeRequest]) (*connect.Response[summv1.SummarizeResponse], error) {
	paid := req.Header().Get("X-Audio-BYOK-Key") != "" || req.Header().Get("X-Audio-LPBS-Token") != ""
	p.calls <- preparedSummaryRequest{level: req.Msg.Level, paid: paid, text: req.Msg.Text}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(100 * time.Millisecond):
	}
	tier, text := commonv1.ProviderTier_PROVIDER_TIER_LOCAL, "Local speech summary."
	if paid {
		tier, text = commonv1.ProviderTier_PROVIDER_TIER_BYOK, "Requested hosted speech summary."
	}
	return connect.NewResponse(&summv1.SummarizeResponse{Text: text, ProviderTier: tier}), nil
}

type prepareTTSAudioCall struct {
	destination, eventID, input, voice string
	paid                               bool
}

type prepareTTSAudioOwner struct {
	ttsconnect.UnimplementedTTSServiceHandler
	calls       chan prepareTTSAudioCall
	changeModel atomic.Bool
}

func (p *prepareTTSAudioOwner) Synthesize(ctx context.Context, req *connect.Request[ttsv1.SynthesizeRequest]) (*connect.Response[ttsv1.SynthesizeResponse], error) {
	destination := req.Header().Get("X-Audio-Processing-Destination")
	p.calls <- prepareTTSAudioCall{
		destination: destination, eventID: req.Msg.EventId, input: req.Msg.Text, voice: req.Msg.Voice,
		paid: req.Header().Get("X-Audio-BYOK-Key") != "" || req.Header().Get("X-Audio-LPBS-Token") != "",
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(70 * time.Millisecond):
	}
	model := "model-a"
	if destination == "local" && p.changeModel.Load() {
		model = "replacement-model"
	}
	return connect.NewResponse(&ttsv1.SynthesizeResponse{
		Audio: []byte("fixture audio"), ContentType: "audio/mpeg", ProviderTier: commonv1.ProviderTier_PROVIDER_TIER_LOCAL,
		ProviderId: "fixture-kokoro", ModelId: model, VoiceUsed: "ff_siwis",
	}), nil
}

func (p *prepareTTSAudioOwner) GetCache(context.Context, *connect.Request[ttsv1.GetCacheRequest]) (*connect.Response[ttsv1.GetCacheResponse], error) {
	return connect.NewResponse(&ttsv1.GetCacheResponse{Hit: false}), nil
}

func TestSpeechSummaryPreparationIsDemandBoundAndLocal(t *testing.T) {
	owner := &summarizePreparationOwner{calls: make(chan preparedSummaryRequest, 16)}
	owner.config.Store(int32(summv1.SummarizeLevel_SUMMARIZE_LEVEL_HEAVY))
	summaryPath, summaryHandler := summconnect.NewSummarizeServiceHandler(owner)
	audioOwner := &prepareTTSAudioOwner{calls: make(chan prepareTTSAudioCall, 16)}
	audioPath, audioHandler := ttsconnect.NewTTSServiceHandler(audioOwner)
	router := http.NewServeMux()
	router.Handle(summaryPath, summaryHandler)
	router.Handle(audioPath, audioHandler)
	api := httptest.NewServer(router)
	defer api.Close()
	client, err := audiotools.New(summarizePreparationTestURL(api.URL), audiotools.Policy{Required: true})
	if err != nil {
		t.Fatal(err)
	}
	var paid atomic.Bool
	var credentialLookups atomic.Int32
	srv := newFakeTestServer()
	srv.summarizer = &audioports.RemoteSummarizer{Client: client, Credentials: func(context.Context) audiotools.Credentials {
		credentialLookups.Add(1)
		if paid.Load() {
			return audiotools.Credentials{BYOKProvider: "fixture", BYOKKey: "synthetic"}
		}
		return audiotools.Credentials{}
	}}
	srv.summarizeConfigAdmin = &audioports.RemoteSummarizeConfigAdmin{Client: client}
	srv.ttsPort = &audioports.RemoteTextToSpeech{
		Client: client, ObserveSynthesis: srv.observeDemandSpeechSynthesis, GetPreparedAudio: srv.getPreparedSpeechAudio,
		Credentials: func(context.Context) audiotools.Credentials {
			return audiotools.Credentials{BYOKProvider: "fixture", BYOKKey: "synthetic-audio-credential"}
		},
	}
	_, runtimeHandler := wcruntimeconnect.NewAudioRuntimeServiceHandler(audioRuntimeH.NewConnectHandler(audioRuntimeH.Deps{TTS: srv.ttsPort}))
	runtime := httptest.NewServer(runtimeHandler)
	defer runtime.Close()
	runtimeClient := wcruntimeconnect.NewAudioRuntimeServiceClient(runtime.Client(), runtime.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	session, err := srv.sessions.Create(ctx, "", 80, 24, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	otherSession, err := srv.sessions.Create(ctx, "", 80, 24, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.sessions.Delete(context.Background(), session.ID) })
	t.Cleanup(func() { _ = srv.sessions.Delete(context.Background(), otherSession.ID) })
	appendReply := func(sessionID, text string) string {
		t.Helper()
		result := srv.AppendAssistant(ctx, text, sessionID, "test")
		if !result.Appended || result.EventID == "" {
			t.Fatalf("append result = %+v", result)
		}
		return result.EventID
	}
	waitForCall := func(text string, paid bool, level summv1.SummarizeLevel) {
		t.Helper()
		select {
		case got := <-owner.calls:
			if got != (preparedSummaryRequest{level: level, paid: paid, text: text}) {
				t.Fatalf("wrong call: %+v", got)
			}
		case <-ctx.Done():
			t.Fatalf("missing call for %q", text)
		}
	}
	requireIdle := func() {
		t.Helper()
		srv.summaryPreparation.mu.Lock()
		defer srv.summaryPreparation.mu.Unlock()
		if srv.summaryPreparation.pending != nil || srv.summaryPreparation.running {
			t.Fatal("an ineligible append allocated preparation")
		}
		select {
		case got := <-owner.calls:
			t.Fatalf("unexpected inference call: %+v", got)
		default:
		}
	}
	waitForPreparation := func() {
		t.Helper()
		srv.summaryPreparation.mu.Lock()
		pending := srv.summaryPreparation.pending
		srv.summaryPreparation.mu.Unlock()
		if pending == nil {
			t.Fatal("expected one admitted preparation")
		}
		select {
		case <-pending.done:
		case <-ctx.Done():
			t.Fatal("preparation did not complete")
		}
		srv.summaryPreparation.mu.Lock()
		audio := srv.summaryPreparation.audio
		srv.summaryPreparation.mu.Unlock()
		if audio != nil {
			select {
			case <-audio.done:
			case <-ctx.Done():
				t.Fatal("audio preparation did not complete")
			}
		}
	}
	read := func(id, want string) time.Duration {
		t.Helper()
		begin := time.Now()
		result, err := newConversationAdapter(srv).SummarizeEvent(ctx, session.ID, id)
		if err != nil || !result.Summarized || strings.Join(result.SpeechParagraphs, " ") != want {
			t.Fatalf("summary = %+v, %v", result, err)
		}
		return time.Since(begin)
	}

	const localPreset = "local:kokoro:ff_siwis"
	const paragraph = "Local speech summary."
	speak := func(id string) {
		t.Helper()
		key := speechSnapshotID(id, []string{paragraph})
		_, err := runtimeClient.Synthesize(ctx, connect.NewRequest(&wcaudioruntime.SynthesizeRequest{
			Text: paragraph, EventId: key, Voice: localPreset, Version: "active", Speed: 1.1,
			ResponseFormat: wcaudiocommon.ResponseFormat_RESPONSE_FORMAT_MP3,
		}))
		if err != nil {
			t.Fatal(err)
		}
		if call := <-audioOwner.calls; call != (prepareTTSAudioCall{eventID: key, input: paragraph, voice: localPreset, paid: true}) {
			t.Fatalf("unexpected foreground speech call: %+v", call)
		}
	}
	requirePreparedAudio := func() {
		t.Helper()
		select {
		case call := <-audioOwner.calls:
			if call != (prepareTTSAudioCall{destination: "local", input: paragraph, voice: localPreset}) {
				t.Fatalf("unexpected speculative speech call: %+v", call)
			}
		case <-ctx.Done():
			t.Fatal("missing local-only audio call")
		}
	}

	heavy := summv1.SummarizeLevel_SUMMARIZE_LEVEL_HEAVY
	dormant := "Dormant long assistant reply."
	first := appendReply(session.ID, dormant)
	requireIdle()
	cold := read(first, "Local speech summary.")
	waitForCall(dormant, false, heavy)
	appendReply(otherSession.ID, "Another session has a long reply.")
	appendReply(session.ID, "Editing a summary alone must not start preparation.")
	requireIdle()
	speak(first)
	appendReply(session.ID, "Short.")
	requireIdle()

	nextText := "The active session has another long reply."
	preparationStarted := time.Now()
	next := appendReply(session.ID, nextText)
	waitForCall(nextText, false, heavy)
	waitForPreparation()
	requirePreparedAudio()
	t.Logf("append to prepared summary and first audio %.1f ms with fixture delays", float64(time.Since(preparationStarted).Microseconds())/1e3)
	key := audioports.CacheLookup{
		EventID: speechSnapshotID(next, []string{paragraph}), Voice: localPreset, Speed: 1.1, Version: "active",
	}
	if _, ok := srv.ttsPort.GetCached(ctx, key); ok {
		t.Fatal("prepared audio escaped before the corresponding summary was demanded")
	}
	appendReply(session.ID, "The following reply cannot create a second speculative request.")
	if credentialLookups.Load() != 1 {
		t.Fatal("speculation must not resolve paid credentials")
	}
	if event, ok := srv.conversations.GetEvent(ctx, session.ID, next); !ok || event.Summarized {
		t.Fatalf("preparation published without demand: %+v", event)
	}
	warm := read(next, "Local speech summary.")
	beforeAudio := time.Now()
	cacheResponse, err := runtimeClient.GetTTSCache(ctx, connect.NewRequest(&wcaudioruntime.GetTTSCacheRequest{
		EventId: key.EventID, Voice: key.Voice, Speed: key.Speed, Version: key.Version,
	}))
	if err != nil || !cacheResponse.Msg.GetHit() || string(cacheResponse.Msg.GetAudio()) != "fixture audio" {
		t.Fatalf("first paragraph missed the prepared snapshot: %+v, %v", cacheResponse, err)
	}
	t.Logf("prepared first paragraph lookup %.1f ms for a 70ms loopback fixture owner", float64(time.Since(beforeAudio).Microseconds())/1e3)
	for _, diff := range []audioports.CacheLookup{
		{EventID: key.EventID, Voice: key.Voice, Speed: 1, Version: "active"},
		{EventID: key.EventID, Voice: "voice.neutral.default", Speed: key.Speed, Version: "active"},
		{EventID: speechSnapshotID(next, []string{"Another summary."}), Voice: key.Voice, Speed: key.Speed, Version: "active"},
		{EventID: key.EventID, Voice: key.Voice, Speed: key.Speed, Version: "original"},
		{EventID: key.EventID, Voice: key.Voice, Speed: key.Speed, Version: "active", ChunkIndex: 1},
	} {
		if _, ok := srv.ttsPort.GetCached(ctx, diff); ok {
			t.Fatalf("changed playback key hit: %+v", diff)
		}
	}
	requireIdle()
	t.Logf("local loopback fixture with 100ms owner delay: cold %.1f ms, prepared demand %.1f ms",
		float64(cold.Microseconds())/1e3, float64(warm.Microseconds())/1e3)

	thirdText := "The next message is eligible for a local preview."
	third := appendReply(session.ID, thirdText)
	waitForCall(thirdText, false, heavy)
	waitForPreparation()
	requirePreparedAudio()
	paid.Store(true)
	read(third, "Requested hosted speech summary.")
	waitForCall(thirdText, true, heavy)

	paid.Store(false)
	changedText := "The current summary level may change while there is a prepared reply."
	changed := appendReply(session.ID, changedText)
	read(changed, "Local speech summary.")
	waitForCall(changedText, false, heavy)
	speak(changed)
	staleText := "A heavy preview must not override the newly chosen light level."
	stale := appendReply(session.ID, staleText)
	waitForCall(staleText, false, heavy)
	waitForPreparation()
	requirePreparedAudio()
	light := summv1.SummarizeLevel_SUMMARIZE_LEVEL_LIGHT
	owner.config.Store(int32(light))
	read(stale, "Local speech summary.")
	waitForCall(staleText, false, light)

	speak(stale)
	audioOwner.changeModel.Store(true)
	modelText := "A replacement synthesis model must not qualify the previous observed route."
	model := appendReply(session.ID, modelText)
	waitForCall(modelText, false, light)
	waitForPreparation()
	requirePreparedAudio()
	read(model, "Local speech summary.")
	if _, ok := srv.ttsPort.GetCached(ctx, audioports.CacheLookup{
		EventID: speechSnapshotID(model, []string{paragraph}), Voice: localPreset, Speed: 1.1, Version: "active",
	}); ok {
		t.Fatal("a different model cannot satisfy the prepared cache lookup")
	}

	srv.summaryPreparation.mu.Lock()
	srv.summaryPreparation.expires = time.Now().Add(-time.Second)
	srv.summaryPreparation.mu.Unlock()
	appendReply(session.ID, "Old local speech use does not justify anticipating this reply.")
	requireIdle()
}

func TestSpeechSnapshotIDMatchesBrowserUTF8Framing(t *testing.T) {
	const want = "event~speech-65f1e054170fda69dd337670a1c4b487023b529344f6cca803a2f59301d7f463"
	if got := speechSnapshotID("event", []string{"Résumé prêt.", "Ordre suivant."}); got != want {
		t.Fatalf("snapshot ID = %s", got)
	}
}
