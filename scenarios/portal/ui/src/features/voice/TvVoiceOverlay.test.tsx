import { create } from "@bufbuild/protobuf";
import { act, screen, waitFor } from "@testing-library/react";
import { MessageRole, MessageSchema } from "@vrooli/proto-types/portal/v1/message/message_pb";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../test-utils";
import { strings } from "../../consts/strings";
import { PORTAL_REMOTE_VOICE_CHANNEL } from "../chat/portalRemoteVoice";

const voiceMock = vi.hoisted(() => {
  const state = {
    supported: true,
    backend: "whisper",
    voiceState: "idle",
    error: null as string | null,
    audioLevel: 0,
    partialTranscript: "",
    segments: [] as { text: string; isFinal: boolean }[],
    rejectedAudio: null as null | { kind: "explanatory"; reason: string },
    capabilityReason: undefined as string | undefined,
    isRecording: false,
    isListening: false,
    isPreparing: false,
    isTranscribing: false,
    isActive: false,
  };
  const startRecording = vi.fn(() => {
    Object.assign(state, { isRecording: true, isActive: true, voiceState: "recording", error: null });
    voiceMock.update({});
    return Promise.resolve();
  });
  const stopRecording = vi.fn(() => {
    Object.assign(state, { isRecording: false, isActive: false, isTranscribing: true, voiceState: "transcribing" });
    voiceMock.update({});
  });
  const cancelTranscription = vi.fn();
  const api = {
    state,
    startRecording,
    stopRecording,
    cancelTranscription,
    emitFinal: ((_text: string) => undefined) as (text: string) => void,
    update: (_patch: Partial<typeof state>) => undefined,
    set: (patch: Partial<typeof state>) => {
      Object.assign(state, patch);
      api.update(patch);
    },
    reset: () => {
      Object.assign(state, {
        supported: true,
        backend: "whisper",
        voiceState: "idle",
        error: null,
        audioLevel: 0,
        partialTranscript: "",
        segments: [],
        rejectedAudio: null,
        capabilityReason: undefined,
        isRecording: false,
        isListening: false,
        isPreparing: false,
        isTranscribing: false,
        isActive: false,
      });
      startRecording.mockClear();
      stopRecording.mockClear();
      cancelTranscription.mockClear();
      api.emitFinal = (_text: string) => undefined;
    },
  };
  return api;
});

const chatMock = vi.hoisted(() => ({
  chatId: "chat-1",
  messages: [] as unknown[],
  streamText: "",
  loading: false,
  sending: false,
  error: "",
  sendMessage: vi.fn(),
  newChat: vi.fn(),
}));

vi.mock("@vrooli/react-component-library/useVoiceInput/3", async () => {
  const React = await import("react");
  return {
    useVoiceInput: (options: { onTranscript: (text: string) => void }) => {
      const [, setVersion] = React.useState(0);
      voiceMock.update = () => { setVersion((value) => value + 1); };
      voiceMock.emitFinal = options.onTranscript;
      return {
        ...voiceMock.state,
        voiceActivity: { phase: "idle", audioLevel: 0, rms: 0, speechThreshold: 0, silenceThreshold: 0, silenceElapsedMs: 0, silenceTimeoutMs: 0, autoStopProgress: 0, autoStopVisible: false },
        voiceMode: "one-shot",
        fallbackNotice: null,
        wakeWordConfigured: false,
        passiveListeningActive: false,
        staleLiveMicLease: false,
        speakerVerificationEnabled: false,
        speakerProfileConfigured: false,
        turnDiagnostic: null,
        isPassive: false,
        prepareRecording: vi.fn(),
        startRecording: voiceMock.startRecording,
        stopRecording: voiceMock.stopRecording,
        cancelTranscription: voiceMock.cancelTranscription,
        dismissCommandSuggestion: vi.fn(),
        dismissFallbackNotice: vi.fn(),
        dismissRejection: vi.fn(),
        retryWithoutFilter: vi.fn(),
        enterPassiveMode: vi.fn(),
        exitPassiveMode: vi.fn(),
        releaseMicrophone: vi.fn(),
        exportTurnDiagnostic: vi.fn(),
      };
    },
  };
});

vi.mock("../chat/portalVoice", () => ({
  portalVoice: {
    enabled: true,
    services: {},
    capabilityCheck: vi.fn(() => Promise.resolve({ whisperHealthy: true, streamingAvailable: true })),
  },
  portalSpeech: {
    enabled: false,
    capabilityCheck: vi.fn(() => Promise.resolve(false)),
    synthesize: vi.fn(),
  },
}));

vi.mock("./useTvVoiceChat", () => ({
  useTvVoiceChat: () => chatMock,
}));

import { TvVoiceOverlay } from "./TvVoiceOverlay";

const REQUEST_ID = "550e8400-e29b-41d4-a716-446655440000";

function gesture(action: "down" | "up" | "press", requestId = REQUEST_ID) {
  act(() => {
    window.dispatchEvent(new MessageEvent("message", {
      data: { channel: PORTAL_REMOTE_VOICE_CHANNEL, action, key: "Microphone", requestId },
      origin: window.location.origin,
      source: window,
    }));
  });
}

describe("TvVoiceOverlay", () => {
  beforeEach(() => {
    voiceMock.reset();
    Object.defineProperty(window, "PortalVoiceHost", {
      configurable: true,
      value: { ready: vi.fn(), close: vi.fn(), mode: vi.fn() },
    });
    chatMock.messages = [
      create(MessageSchema, { id: "msg-1", chatId: "chat-1", role: MessageRole.USER, content: "What's worth watching tonight?" }),
      create(MessageSchema, { id: "msg-2", chatId: "chat-1", role: MessageRole.ASSISTANT, content: "You have five unwatched picks in your library." }),
    ];
    chatMock.streamText = "";
    chatMock.loading = false;
    chatMock.sending = false;
    chatMock.error = "";
    chatMock.sendMessage.mockReset().mockResolvedValue(undefined);
    chatMock.newChat.mockReset();
  });

  afterEach(() => {
    delete window.PortalVoiceHost;
    document.documentElement.classList.remove("tv-voice-document");
    document.body.classList.remove("tv-voice-document");
  });

  it("holds for audio + transcript only, then submits the final transcript", async () => {
    renderWithProviders(<TvVoiceOverlay />);
    expect(window.PortalVoiceHost?.ready).toHaveBeenCalled();
    gesture("down");
    expect(await screen.findByTestId("tv-voice-hold")).toBeInTheDocument();
    expect(screen.queryByTestId("tv-voice-sidebar")).not.toBeInTheDocument();
    expect(window.PortalVoiceHost?.mode).toHaveBeenCalledWith("hold");
    expect(voiceMock.startRecording).toHaveBeenCalledWith({ vadEnabled: true });

    act(() => { voiceMock.set({ audioLevel: 0.42, partialTranscript: "Show me something cozy" }); });
    await waitFor(() => expect(screen.getByTestId("tv-voice-transcript")).toHaveTextContent("Show me something cozy"));

    gesture("up");
    expect(voiceMock.stopRecording).toHaveBeenCalledOnce();
    act(() => { voiceMock.emitFinal("Show me something cozy tonight"); });

    await waitFor(() => expect(chatMock.sendMessage).toHaveBeenCalledWith("Show me something cozy tonight"));
    expect(await screen.findByTestId("tv-voice-sidebar")).toBeInTheDocument();
    expect(window.PortalVoiceHost?.mode).toHaveBeenCalledWith("sidebar");
  });

  it("keeps the hold surface during a soft microphone warning and reports it after release", async () => {
    renderWithProviders(<TvVoiceOverlay />);
    gesture("down");
    expect(await screen.findByTestId("tv-voice-hold")).toBeInTheDocument();

    act(() => { voiceMock.set({ error: "No audio detected — check your microphone" }); });
    await waitFor(() => expect(screen.getByTestId("tv-voice-hold")).toBeInTheDocument());
    expect(screen.getByTestId("tv-voice-transcript")).toHaveTextContent("No audio detected — check your microphone");
    expect(screen.queryByTestId("tv-voice-sidebar")).not.toBeInTheDocument();

    gesture("up");
    expect(await screen.findByTestId("tv-voice-sidebar")).toBeInTheDocument();
    expect(screen.getByTestId("tv-voice-voice-error")).toHaveTextContent("No audio detected — check your microphone");
  });

  it("opens the sidebar on a short press without starting capture", async () => {
    renderWithProviders(<TvVoiceOverlay />);
    gesture("down");
    gesture("up");

    expect(await screen.findByTestId("tv-voice-sidebar")).toBeInTheDocument();
    expect(voiceMock.startRecording).not.toHaveBeenCalled();
    expect(screen.getByTestId("tv-voice-message-msg-1")).toHaveTextContent("What's worth watching tonight?");
    expect(screen.getByTestId("tv-voice-message-msg-2")).toHaveTextContent("You have five unwatched picks in your library.");
    expect(screen.getByRole("button", { name: strings.tvVoice.promptTonight })).toBeInTheDocument();

    act(() => { screen.getByTestId("tv-voice-close").click(); });
    await waitFor(() => expect(window.PortalVoiceHost?.close).toHaveBeenCalledOnce());
    expect(screen.queryByTestId("tv-voice-sidebar-root")).not.toBeInTheDocument();
  });

  it("shows an honest error instead of faking capture when voice is unavailable", async () => {
    act(() => { voiceMock.set({ supported: false, capabilityReason: "No usable microphone was found." }); });
    renderWithProviders(<TvVoiceOverlay />);
    gesture("down");

    expect(await screen.findByTestId("tv-voice-sidebar")).toBeInTheDocument();
    expect(screen.getByTestId("tv-voice-voice-error")).toHaveTextContent("No usable microphone was found.");
    expect(voiceMock.startRecording).not.toHaveBeenCalled();
  });
});
