import { useTranscriptDelivery } from "@vrooli/audio-capture-browser";
import { act, renderHook } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { usePortalComposer } from "./usePortalComposer";
import { useComposerDraft } from "./useComposerDraft";
import { useWorkspaceStore } from "../stores/useWorkspaceStore";
import { useMessagesViewStore } from "../stores/useMessagesViewStore";

vi.mock("../api/client", () => ({
  authenticatedRestFetch: () => Promise.resolve({ ok: true, json: () => Promise.resolve(["https://portal.example"]) }),
}));

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  document.body.replaceChildren();
});

it("binds only the authorized direct parent to the focused draft and waits for settlement", async () => {
  const frame = document.body.appendChild(document.createElement("iframe"));
  const field = document.body.appendChild(document.createElement("textarea"));
  const child = frame.contentWindow;
  if (!child) throw new Error("missing frame");
  const parent = child.parent;
  const reply = vi.spyOn(parent, "postMessage").mockImplementation(() => {});
  vi.stubGlobal("window", child);
  useWorkspaceStore.setState({ activePane: "a" });
  useMessagesViewStore.setState({ viewModes: { a: "messages" } });
  const sendVoiceMessage = vi.fn<(settled?: (ok: boolean) => void) => void>();
  let loseWrite = false;
  const { result } = renderHook(() => {
    const draft = useComposerDraft("a");
    const speech = useTranscriptDelivery({
      field: () => field,
      read: () => draft.getValue(),
      write: (text, caret) => { draft.setValue(text, caret); },
    });
    usePortalComposer({
      dictate: text => { if (loseWrite) return true; speech.start(); return speech.finish(text); },
      undoDictation: speech.undo,
      draft, pane: "a", messages: true, available: true, showMessages: vi.fn(),
      toolbar: { current: { voiceEditor: () => field, appendText: vi.fn(), clearInput: vi.fn(), focusInput: vi.fn(), sendVoiceMessage } },
    });
    return draft;
  });
  result.current.subscribe(change => { field.value = change.value; });
  await act(async () => {});
  const session = crypto.randomUUID();
  const command = (action: string, origin = "https://portal.example", source = parent, id = crypto.randomUUID(), text = "hello") => {
    act(() => { child.dispatchEvent(new MessageEvent("message", { source, origin, data: {
      channel: "vrooli.composer.v1", id, session, action, text, input: "speech",
    } })); });
  };
  command("focus", "https://foreign.example");
  command("focus", undefined, child);
  expect(reply).not.toHaveBeenCalled();
  command("focus");
  expect(document.activeElement).toBe(field);
  const id = crypto.randomUUID();
  command("insert", undefined, parent, id);
  command("insert", undefined, parent, id);
  expect(field.value).toBe("hello");
  command("receipt", undefined, parent, id);
  expect(reply).toHaveBeenLastCalledWith(expect.objectContaining({ ok: true, session, id }), "https://portal.example");
  command("insert", undefined, parent, undefined, ", world.");
  command("receipt", undefined, parent, id);
  expect(reply).toHaveBeenLastCalledWith(expect.objectContaining({ ok: false, session, id }), "https://portal.example");
  expect(field.value).toBe("hello, world.");
  command("undo");
  expect(field.value).toBe("hello");
  command("insert", undefined, parent, undefined, ", world.");
  expect(field.value).toBe("hello, world.");
  reply.mockClear();
  command("send");
  expect(reply).not.toHaveBeenCalled();
  command("send");
  expect(sendVoiceMessage).toHaveBeenCalledTimes(1);
  await act(async () => { sendVoiceMessage.mock.calls[0]?.[0]?.(true); await Promise.resolve(); });
  expect(reply).toHaveBeenLastCalledWith(expect.objectContaining({ ok: true, session }), "https://portal.example");
  result.current.reset();
  field.blur();
  field.focus();
  command("insert");
  expect(field.value).toBe("");

  // A rejected edit must not leave the prior text armed for a later send.
  field.blur();
  command("focus");
  command("insert", undefined, parent, undefined, "🌱");
  field.setSelectionRange(1, 1);
  command("insert");
  expect(field.value).toBe("🌱");
  expect(reply).toHaveBeenLastCalledWith(expect.objectContaining({ ok: false, session }), "https://portal.example");
  command("send");
  expect(sendVoiceMessage).toHaveBeenCalledTimes(1);
  result.current.reset();

  // Attempted is not confirmed. A no-op owner cannot arm an old draft.
  field.blur();
  command("focus");
  loseWrite = true;
  command("insert");
  expect(reply).toHaveBeenLastCalledWith(expect.objectContaining({ ok: false, session }), "https://portal.example");
  expect(field.value).toBe("");
  loseWrite = false;

  // Simulate WebKit denying focus once the original gesture has expired.
  field.blur();
  vi.spyOn(field, "focus").mockImplementation(() => {});
  vi.spyOn(field, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 120, 40));
  const hit = vi.fn().mockReturnValue(document.body);
  Object.defineProperty(document, "elementFromPoint", { configurable: true, value: hit });
  try {
    command("focus");
    expect(field.dataset.portalVoice).toBeUndefined();
    hit.mockReturnValue(field);
    command("focus");
    expect(field.dataset.portalVoice).toBe("selected");
    document.body.dispatchEvent(new Event("pointerdown"));
    expect(field.dataset.portalVoice).toBeUndefined();
    command("insert");
    expect(field.value).toBe("");
    command("focus");
    command("insert");
    expect(field.value).toBe("hello");
    hit.mockReturnValue(document.body);
    command("send");
    expect(sendVoiceMessage).toHaveBeenCalledTimes(1);
    expect(field.dataset.portalVoice).toBeUndefined();
  } finally {
    Reflect.deleteProperty(document, "elementFromPoint");
  }
});
