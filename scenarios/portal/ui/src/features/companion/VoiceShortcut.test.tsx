import { act, fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter, Routes, Route, Outlet } from "react-router-dom";
import { afterEach, expect, it, vi } from "vitest";
import { VoiceComposerButton } from "../chat/VoiceComposerButton";
import { saveVoicePreference } from "../voice/preferences";
import { VoiceShortcut, VoiceShortcutProvider } from "./VoiceShortcut";

const voice = vi.hoisted(() => ({ supported: true, isActive: false, final: (_text: string) => {}, startRecording: vi.fn(async () => {}), stopRecording: vi.fn() }));
vi.mock("@vrooli/react-component-library/useVoiceInput/3", () => ({ useVoiceInput: (options: { onTranscript: (text: string) => void }) => { voice.final = options.onTranscript; return { ...voice }; } }));

afterEach(() => {
  voice.isActive = false;
  vi.clearAllMocks();
  vi.useRealTimers();
  localStorage.clear();
});

it("opens chat from settings and consumes each native shortcut once", () => {
  let press!: () => void;
  const unsubscribe = vi.fn();
  window.desktopPresentation = {
    get: () => Promise.resolve({ version: 1, mode: "palette" }),
    set: mode => Promise.resolve({ version: 1, mode }),
    onShortcut(listener) { press = listener; return unsubscribe; },
  };
  const tree = <MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }} initialEntries={["/settings"]}>
    <Routes><Route element={<VoiceShortcutProvider><Outlet /></VoiceShortcutProvider>}>
      <Route path="/settings" element={<h2>Settings</h2>} />
      <Route path="/" element={<VoiceComposerButton onTranscript={vi.fn()} />} />
    </Route></Routes>
  </MemoryRouter>;
  try {
    const view = render(tree);
    expect(screen.getByRole("heading")).toBeVisible();
    expect(voice.startRecording).not.toHaveBeenCalled();
    act(() => press());
    expect(voice.startRecording).toHaveBeenCalledTimes(1);
    expect(voice.startRecording).toHaveBeenCalledWith({ vadEnabled: true });
    voice.isActive = true;
    act(() => press());
    expect(voice.stopRecording).toHaveBeenCalledTimes(1);
    expect(voice.startRecording).toHaveBeenCalledTimes(1);
    view.unmount();
    expect(unsubscribe).toHaveBeenCalled();
  } finally {
    delete window.desktopPresentation;
  }
});

it("keeps the keyboard shortcut silent in text mode", () => {
  saveVoicePreference("text");
  const claim = vi.fn(() => true);
  const view = render(<VoiceShortcut.Provider value={{ claim }}>
    <form><textarea /><VoiceComposerButton onTranscript={vi.fn()} /></form>
  </VoiceShortcut.Provider>);
  expect(screen.getByRole("textbox")).toHaveFocus();
  expect(voice.startRecording).not.toHaveBeenCalled();
  view.unmount();
});

it("starts another capture only once the viewer is ready and respects stop listening", async () => {
  const onTranscript = vi.fn(() => Promise.resolve(true));
  const view = render(<VoiceComposerButton onTranscript={onTranscript} />);
  await act(() => Promise.resolve(voice.final("Open Web Console")));
  expect(voice.startRecording).not.toHaveBeenCalled();
  view.rerender(<VoiceComposerButton viewerReady onTranscript={onTranscript} />);
  expect(voice.startRecording).toHaveBeenCalledTimes(1);
  await act(() => Promise.resolve(voice.final("Stop listening.")));
  expect(onTranscript).toHaveBeenCalledTimes(1);
  expect(voice.startRecording).toHaveBeenCalledTimes(1);
  view.unmount();
});

it("drops late speech after the follow-up window expires", async () => {
  vi.useFakeTimers();
  const onTranscript = vi.fn(() => Promise.resolve(true));
  const view = render(<VoiceComposerButton viewerReady onTranscript={onTranscript} />);
  await act(() => Promise.resolve(voice.final("Focus message input")));
  voice.isActive = true;
  view.rerender(<VoiceComposerButton viewerReady onTranscript={onTranscript} />);
  await act(() => vi.advanceTimersByTimeAsync(15001));
  expect(voice.stopRecording).toHaveBeenCalledTimes(1);
  await act(() => Promise.resolve(voice.final("Send message")));
  expect(onTranscript).toHaveBeenCalledTimes(1);
  view.unmount();
});

it("keeps literal dictation separate from commands and accepts identical words on a new turn", () => {
  const command = vi.fn(() => Promise.resolve(false));
  const write = vi.fn();
  render(<VoiceComposerButton onTranscript={command} onDictation={write} />);
  const start = screen.getByRole("button", { name: "chat.composer.voiceStart" });
  fireEvent.click(start);
  act(() => { voice.final("Send message."); voice.final("Send message."); });
  expect(write).toHaveBeenCalledTimes(1);
  expect(write).toHaveBeenCalledWith("Send message.");
  fireEvent.click(start);
  act(() => voice.final("Send message."));
  expect(write).toHaveBeenCalledTimes(2);
  expect(command).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "chat.composer.voiceCommands" }));
  act(() => voice.final("Focus message input"));
  expect(command).toHaveBeenCalledWith("Focus message input", false);
});
