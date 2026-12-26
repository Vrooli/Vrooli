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
  const { result } = renderHook(() => {
    const draft = useComposerDraft("a");
    usePortalComposer({
      draft, pane: "a", messages: true, available: true, showMessages: vi.fn(),
      toolbar: { current: { voiceEditor: () => field, appendText: vi.fn(), clearInput: vi.fn(), focusInput: vi.fn(), sendVoiceMessage } },
    });
    return draft;
  });
  result.current.subscribe(change => { field.value = change.value; });
  await act(async () => {});
  const session = crypto.randomUUID();
  const command = (action: string, origin = "https://portal.example", source = parent, id = crypto.randomUUID()) =>
    child.dispatchEvent(new MessageEvent("message", { source, origin, data: {
      channel: "vrooli.composer.v1", id, session, action, text: "hello", input: "speech",
    } }));
  command("focus", "https://foreign.example");
  command("focus", undefined, child);
  expect(reply).not.toHaveBeenCalled();
  command("focus");
  expect(document.activeElement).toBe(field);
  const id = crypto.randomUUID();
  command("insert", undefined, parent, id);
  command("insert", undefined, parent, id);
  expect(field.value).toBe("hello");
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
