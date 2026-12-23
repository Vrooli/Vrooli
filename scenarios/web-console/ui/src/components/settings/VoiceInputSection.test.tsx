import { fireEvent, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import VoiceInputSection from "./VoiceInputSection";
import { useWorkspaceStore } from "../../stores/useWorkspaceStore";
import { renderWithProviders } from "../../test-utils";

const audioMocks = vi.hoisted(() => ({
  bytesToFeatures: vi.fn(),
  updateWakeWordConfig: vi.fn(),
  compareBest: vi.fn(),
  liveTest: {
    state: { status: "idle", history: [] as { score: number; timestamp: number; isMatch: boolean }[] },
    startRecording: vi.fn(),
    stopRecording: vi.fn(),
    clearHistory: vi.fn(),
  },
  getWakeWordConfig: vi.fn(),
  getVoiceStreamConfig: vi.fn(),
  getSpeakerVerificationStatus: vi.fn(),
  updateVoiceStreamConfig: vi.fn(),
  updateSpeakerVerificationConfig: vi.fn(),
  clearSpeakerVerificationProfile: vi.fn(),
  deleteSpeakerVerificationProfile: vi.fn(),
  removeSpeakerVerificationProfile: vi.fn(),
  deleteWakeWordConfig: vi.fn(),
  fetchCapabilities: vi.fn(),
  probeWhisperHealth: vi.fn(),
}));

vi.mock("../../audio-integration", async (importActual) => ({
  ...(await importActual<typeof import("../../audio-integration")>()),
  bytesToFeatures: audioMocks.bytesToFeatures,
  createWakeWordEngine: () => ({ compareBest: audioMocks.compareBest }),
  useWakeWordTest: () => audioMocks.liveTest,
  updateWakeWordConfig: audioMocks.updateWakeWordConfig,
  getWakeWordConfig: audioMocks.getWakeWordConfig,
  getVoiceStreamConfig: audioMocks.getVoiceStreamConfig,
  getSpeakerVerificationStatus: audioMocks.getSpeakerVerificationStatus,
  updateVoiceStreamConfig: audioMocks.updateVoiceStreamConfig,
  updateSpeakerVerificationConfig: audioMocks.updateSpeakerVerificationConfig,
  clearSpeakerVerificationProfile: audioMocks.clearSpeakerVerificationProfile,
  deleteSpeakerVerificationProfile: audioMocks.deleteSpeakerVerificationProfile,
  removeSpeakerVerificationProfile: audioMocks.removeSpeakerVerificationProfile,
  deleteWakeWordConfig: audioMocks.deleteWakeWordConfig,
  probeWhisperHealth: audioMocks.probeWhisperHealth,
}));
vi.mock("../../api/capabilities", () => ({ fetchCapabilities: audioMocks.fetchCapabilities }));

describe("VoiceInputSection", () => {
  beforeEach(() => {
    vi.useRealTimers();
    vi.clearAllMocks();
    audioMocks.liveTest.state = { status: "idle", history: [] };
    useWorkspaceStore.setState({ agentVoiceMode: "auto", agentVoiceTransport: "webrtc", voiceEnabled: false, vadAutoStop: true, voiceLanguage: "auto", voiceShortcut: "Control+Space" });
    audioMocks.getWakeWordConfig.mockResolvedValue({ configured: false, template: null });
    audioMocks.getVoiceStreamConfig.mockResolvedValue({
      flushIntervalMs: 500,
      minDeltaBytes: 4096,
      overlapBytes: 2048,
      persistentMode: false,
      wakeWordEnabled: false,
      wakeWordThreshold: 0.65,
      segmentSilenceMs: 1500,
      vadSilenceMs: 1500,
      overlapWindowMs: 0,
      overlapCommitRuns: 0,
    });
    audioMocks.getSpeakerVerificationStatus.mockResolvedValue({
      capability: "available",
      resourceReady: true,
      profileConfigured: false,
      profileExists: false,
      profileCount: 0,
      config: { enabled: false, profileIds: ["profile-1"], threshold: 0.35, mode: "filter", rejectBehavior: "drop", fallbackWithoutVerification: true },
      profiles: [],
    });
    audioMocks.updateVoiceStreamConfig.mockImplementation(async (patch) => ({
      flushIntervalMs: 500,
      minDeltaBytes: 4096,
      overlapBytes: 2048,
      persistentMode: false,
      wakeWordEnabled: false,
      wakeWordThreshold: 0.65,
      segmentSilenceMs: 1500,
      vadSilenceMs: 1500,
      overlapWindowMs: 0,
      overlapCommitRuns: 0,
      ...patch,
    }));
    audioMocks.updateSpeakerVerificationConfig.mockResolvedValue({ enabled: false, profileIds: ["profile-1"], threshold: 0.35, mode: "filter", rejectBehavior: "drop", fallbackWithoutVerification: true });
    audioMocks.clearSpeakerVerificationProfile.mockResolvedValue({ enabled: false, profileIds: [], threshold: 0.35, mode: "filter", rejectBehavior: "drop", fallbackWithoutVerification: true });
    audioMocks.deleteWakeWordConfig.mockResolvedValue({ configured: false, template: null });
    audioMocks.fetchCapabilities.mockResolvedValue({ capabilities: [] });
    audioMocks.probeWhisperHealth.mockResolvedValue({ whisperHealthy: false, streamingAvailable: false });
  });

  it("renders the disabled voice settings and keeps browser-only work dormant", () => {
    renderWithProviders(<VoiceInputSection />);
    const toggle = screen.getByTestId("voice-enabled-toggle");
    const row = toggle.closest("[data-rcl-settings-row]");
    const list = toggle.closest("[data-rcl-settings-list]");

    expect(list).toHaveAttribute("data-variant", "flush");
    expect(list).toHaveAttribute("data-layout", "aligned");
    expect(list).toHaveAttribute("data-density", "comfortable");
    expect(row).toHaveAttribute("data-control", "compact");
    expect(toggle).toHaveAttribute("aria-labelledby", row?.querySelector("[data-rcl-settings-row-label]")?.id);
    expect(toggle).toHaveAttribute("aria-checked", "false");

    fireEvent.click(toggle);
    expect(useWorkspaceStore.getState().voiceEnabled).toBe(true);
  });

  it("hydrates enabled voice settings and exercises the durable controls", async () => {
    useWorkspaceStore.setState({ voiceEnabled: true });
    renderWithProviders(<VoiceInputSection />);

    await waitFor(() => expect(audioMocks.getVoiceStreamConfig).toHaveBeenCalled());
    expect(screen.getByTestId("persistent-mode-toggle")).toHaveAttribute("aria-checked", "false");
    fireEvent.click(screen.getByTestId("persistent-mode-toggle"));
    fireEvent.change(screen.getByTestId("voice-language-select"), { target: { value: "en-US" } });
    expect(useWorkspaceStore.getState().voiceLanguage).toBe("en-US");

    fireEvent.click(screen.getByTestId("wake-word-toggle"));
    expect(screen.getByText("settings.voiceInputSection.wakeWordRequireSaveFirst")).toBeInTheDocument();

    fireEvent.click(screen.getByTestId("advanced-streaming-toggle"));
    expect(screen.getByTestId("vs-flush-interval")).toBeInTheDocument();
    fireEvent.change(screen.getByTestId("vs-flush-interval"), { target: { value: "1000" } });
    fireEvent.change(screen.getByTestId("vs-min-delta"), { target: { value: "8192" } });
    fireEvent.change(screen.getByTestId("vs-overlap"), { target: { value: "4096" } });
    await waitFor(() => expect(audioMocks.updateVoiceStreamConfig).toHaveBeenCalled());
  });

  it("records a new voice shortcut and reports unavailable microphone backends", async () => {
    useWorkspaceStore.setState({ voiceEnabled: true });
    renderWithProviders(<VoiceInputSection />);
    await waitFor(() => expect(audioMocks.probeWhisperHealth).toHaveBeenCalled());
    fireEvent.click(screen.getByTestId("voice-shortcut-change"));
    const recorder = screen.getByTestId("voice-shortcut-recording");
    fireEvent.keyDown(recorder, { key: "k", ctrlKey: true, code: "KeyK" });
    expect(useWorkspaceStore.getState().voiceShortcut).toBe("Ctrl+K");
    await waitFor(() => expect(screen.getByTestId("mic-test-detected-backend")).toHaveTextContent("settings.voiceInputSection.testMicBackendNone"));
  });

  it("exercises the durable voice, wake-word, speaker, capability, and reset controls", async () => {
    useWorkspaceStore.setState({ voiceEnabled: true });
    audioMocks.getWakeWordConfig.mockResolvedValue({ configured: true, template: null });
    renderWithProviders(<VoiceInputSection />);

    await waitFor(() => expect(screen.getByTestId("advanced-streaming-toggle")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("vad-auto-stop-toggle"));
    fireEvent.click(screen.getByTestId("vad-auto-stop-toggle"));
    fireEvent.change(screen.getByTestId("vad-silence-timeout-slider"), { target: { value: "900" } });
    fireEvent.click(screen.getByTestId("persistent-mode-toggle"));
    fireEvent.change(await screen.findByTestId("segment-silence-slider"), { target: { value: "1100" } });
    fireEvent.change(screen.getByTestId("wake-word-threshold-slider"), { target: { value: "0.75" } });
    fireEvent.change(screen.getByTestId("wake-word-label"), { target: { value: "Hey Console" } });
    fireEvent.click(screen.getByTestId("wake-word-delete"));
    fireEvent.click(screen.getByTestId("speaker-refresh"));
    fireEvent.change(screen.getByTestId("speaker-mode-select"), { target: { value: "advisory" } });
    fireEvent.change(screen.getByTestId("speaker-threshold-slider"), { target: { value: "0.6" } });
    fireEvent.click(screen.getByTestId("speaker-clear-profile"));
    fireEvent.click(screen.getByTestId("speaker-verification-toggle"));
    fireEvent.click(screen.getByTestId("advanced-streaming-toggle"));
    fireEvent.click(screen.getByTestId("vs-reset-defaults"));
    fireEvent.click(screen.getByTestId("voice-caps-refresh"));
    fireEvent.click(screen.getByTestId("mic-test-refresh-detection"));
    fireEvent.click(screen.getByTestId("mic-request-permission"));

    await waitFor(() => {
      expect(audioMocks.updateVoiceStreamConfig).toHaveBeenCalled();
      expect(audioMocks.updateSpeakerVerificationConfig).toHaveBeenCalled();
      expect(audioMocks.clearSpeakerVerificationProfile).toHaveBeenCalled();
      expect(audioMocks.deleteWakeWordConfig).toHaveBeenCalled();
      expect(audioMocks.fetchCapabilities).toHaveBeenCalled();
    });
  });

  it("unbinds the active speaker profile without deleting it", async () => {
    audioMocks.removeSpeakerVerificationProfile.mockResolvedValue({ profileIds: [] });
    useWorkspaceStore.setState({ voiceEnabled: true });
    renderWithProviders(<VoiceInputSection />);
    await waitFor(() => expect(screen.getByTestId("speaker-active-profiles")).toBeInTheDocument());
    fireEvent.click(screen.getByTitle(/removeProfileTitle/));
    await waitFor(() => expect(audioMocks.removeSpeakerVerificationProfile).toHaveBeenCalledWith("profile-1"));
    expect(audioMocks.deleteSpeakerVerificationProfile).not.toHaveBeenCalled();
  });

  it("shows failed voice and speaker checks and clears them after a successful refresh", async () => {
    useWorkspaceStore.setState({ voiceEnabled: true });
    audioMocks.fetchCapabilities.mockRejectedValueOnce(new Error("voice check unavailable"));
    audioMocks.getSpeakerVerificationStatus.mockRejectedValueOnce(new Error("speaker check unavailable"));
    renderWithProviders(<VoiceInputSection />);

    expect(await screen.findByText("voice check unavailable")).toBeInTheDocument();
    expect(await screen.findByText("speaker check unavailable")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("voice-caps-refresh"));
    fireEvent.click(screen.getByTestId("speaker-refresh"));
    await waitFor(() => {
      expect(screen.queryByText("voice check unavailable")).not.toBeInTheDocument();
      expect(screen.queryByText("speaker check unavailable")).not.toBeInTheDocument();
    });
  });

  it("hides transport during dictation and restores the selected transport for agent voice", () => {
    renderWithProviders(<VoiceInputSection />);
    const route = screen.getByLabelText("agentVoice.route");
    fireEvent.change(screen.getByLabelText("agentVoice.transport"), { target: { value: "websocket" } });
    fireEvent.change(route, { target: { value: "dictation" } });
    expect(screen.queryByLabelText("agentVoice.transport")).toBeNull();
    expect(useWorkspaceStore.getState().agentVoiceMode).toBe("dictation");
    fireEvent.change(route, { target: { value: "agent" } });
    expect(screen.getByLabelText("agentVoice.transport")).toHaveValue("websocket");
  });

  it("abandons shortcut capture on blur without overwriting the shortcut", async () => {
    useWorkspaceStore.setState({ voiceEnabled: true });
    renderWithProviders(<VoiceInputSection />);
    fireEvent.click(await screen.findByTestId("voice-shortcut-change"));
    fireEvent.blur(screen.getByTestId("voice-shortcut-recording"));
    expect(screen.queryByTestId("voice-shortcut-recording")).toBeNull();
    expect(useWorkspaceStore.getState().voiceShortcut).toBe("Control+Space");
  });

  function commitSlider(id: string, value: number) {
    const slider = screen.getByTestId(id);
    fireEvent.change(slider, { target: { value: String(value) } });
    fireEvent.blur(slider);
  }

  it("shares the silence timeout between auto-stop and persistent recording", async () => {
    useWorkspaceStore.setState({ voiceEnabled: true });
    renderWithProviders(<VoiceInputSection />);
    await screen.findByTestId("advanced-streaming-toggle");
    commitSlider("vad-silence-timeout-slider", 900);
    expect(useWorkspaceStore.getState().segmentSilenceMs).toBe(900);
    fireEvent.click(screen.getByTestId("persistent-mode-toggle"));
    expect(await screen.findByTestId("segment-silence-slider")).toHaveValue("900");
    commitSlider("segment-silence-slider", 1100);
    expect(useWorkspaceStore.getState().vadSilenceTimeoutMs).toBe(1100);
    await waitFor(() => expect(audioMocks.updateVoiceStreamConfig).toHaveBeenCalledWith({ vadSilenceMs: 1100 }));
  });

  it.each([
    ["vs-flush-interval", "flushIntervalMs", 750],
    ["vs-min-delta", "minDeltaBytes", 8192],
    ["vs-overlap", "overlapBytes", 1024],
    ["wake-word-threshold-slider", "wakeWordThreshold", 0.75],
  ] as const)("persists the committed %s value", async (id, key, value) => {
    useWorkspaceStore.setState({ voiceEnabled: true });
    renderWithProviders(<VoiceInputSection />);
    fireEvent.click(await screen.findByTestId("advanced-streaming-toggle"));
    await screen.findByTestId(id);
    commitSlider(id, value);
    await waitFor(() => expect(audioMocks.updateVoiceStreamConfig).toHaveBeenCalledWith({ [key]: value }));
  });

  it("commits speaker sensitivity independently of stream configuration", async () => {
    useWorkspaceStore.setState({ voiceEnabled: true });
    renderWithProviders(<VoiceInputSection />);
    await screen.findByTestId("speaker-active-profiles");
    commitSlider("speaker-threshold-slider", 0.6);
    await waitFor(() => expect(audioMocks.updateSpeakerVerificationConfig).toHaveBeenCalledWith(expect.objectContaining({ threshold: 0.6 })));
    expect(audioMocks.updateVoiceStreamConfig).not.toHaveBeenCalled();
  });

  it.each(["getWakeWordConfig", "getSpeakerVerificationStatus", "fetchCapabilities", "getVoiceStreamConfig"] as const)(
    "retries a failed %s from the error banner",
    async (operation) => {
      useWorkspaceStore.setState({ voiceEnabled: true });
      audioMocks[operation].mockRejectedValueOnce(new Error("temporarily unavailable"));
      renderWithProviders(<VoiceInputSection />);
      if (operation === "getVoiceStreamConfig") fireEvent.click(await screen.findByTestId("advanced-streaming-toggle"));
      fireEvent.click(await screen.findByTestId("error-retry-button"));
      await waitFor(() => expect(screen.queryByText("temporarily unavailable")).toBeNull());
      expect(audioMocks[operation]).toHaveBeenCalledTimes(2);
    },
  );

  function loadSamples() {
    useWorkspaceStore.setState({ voiceEnabled: true });
    audioMocks.bytesToFeatures.mockResolvedValue({ durationSec: 1 });
    audioMocks.getWakeWordConfig.mockResolvedValue({
      configured: true,
      template: {
        label: "Hello",
        samples: Array.from({ length: 3 }, () => ({ audio: new Uint8Array([1, 2]), mime: "audio/webm" })),
      },
    });
  }

  it("compares restored clips and saves their audio with the renamed wake word", async () => {
    loadSamples();
    audioMocks.compareBest.mockReturnValue({ isMatch: true });
    audioMocks.updateWakeWordConfig.mockResolvedValue({ configured: true });
    renderWithProviders(<VoiceInputSection />);
    await screen.findByTestId("wake-word-live-test");
    fireEvent.click(screen.getByTestId("wake-word-test"));
    expect(audioMocks.compareBest).toHaveBeenCalledTimes(3);
    fireEvent.change(screen.getByTestId("wake-word-label"), { target: { value: " Console " } });
    fireEvent.click(screen.getByTestId("wake-word-save"));
    await waitFor(() => expect(audioMocks.updateWakeWordConfig).toHaveBeenCalledWith(expect.objectContaining({
      label: "Console",
      samples: Array.from({ length: 3 }, () => ({ audio: expect.any(Blob), sampleRateHz: 16000 })),
    })));
    fireEvent.click(screen.getAllByTitle(/\.remove$/)[0]!);
    expect(screen.getByTestId("wake-word-save")).toBeDisabled();
  });

  it("ends a wake word test on mouse release, pointer exit or touch release and clears attempts", async () => {
    loadSamples();
    const live = audioMocks.liveTest;
    live.state = { status: "recording", history: [{ score: 0.8, timestamp: 1, isMatch: true }] };
    renderWithProviders(<VoiceInputSection />);
    const button = await screen.findByTestId("wake-word-live-test");
    fireEvent.mouseDown(button);
    fireEvent.mouseUp(button);
    fireEvent.mouseDown(button);
    fireEvent.mouseLeave(button);
    fireEvent.touchStart(button);
    fireEvent.touchEnd(button);
    expect(live.startRecording).toHaveBeenCalledTimes(3);
    expect(live.stopRecording).toHaveBeenCalledTimes(3);
    fireEvent.click(screen.getByTestId("wake-word-clear-history"));
    expect(live.clearHistory).toHaveBeenCalledOnce();
  });
});
