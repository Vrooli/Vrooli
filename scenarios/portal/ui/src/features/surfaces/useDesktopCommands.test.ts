// provider-free-exception: Isolate command routing against controlled owner responses.
import { act, renderHook } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";
import { isDesktopCommand, useDesktopCommands } from "./useDesktopCommands";

const client = vi.hoisted(() => ({ applications: vi.fn(), observe: vi.fn(), resolve: vi.fn(), act: vi.fn() }));
vi.mock("../../api/desktop", () => ({ desktopClient: client, operatorHeaders: vi.fn() }));
const expires = Date.now() + 60000;
const expiresAt = { seconds: BigInt(Math.floor(expires / 1000)) };
const active = { ref: {}, expires, control: true };
const state = { active, account: { expires, token: "private" } };
const store = { getSnapshot: () => state, canObserve: vi.fn(), setUncertain: vi.fn() };
vi.mock("./useDesktopSession", () => ({ useDesktopSession: () => ({ ...state, store }) }));
const field = { editable: true, name: "Message", elementId: "id", windowId: "win", fingerprint: "original" };
const frame = (elements: Array<typeof field & { endOffset?: number }> = [field]) => ({ geometryRevision: "g", semantic: { processId: 12, revision: "r", elements, expiresAt } });
beforeEach(() => {
  vi.clearAllMocks();
  active.control = true;
  store.canObserve.mockReturnValue(true);
  client.applications.mockResolvedValue({ expiresAt, revision: "catalog", applications: [{ name: "Editor", applicationId: "editor", processId: 12 }] });
  client.observe.mockResolvedValue(frame());
  client.resolve.mockResolvedValue({ disposition: 2, elementIds: ["id"], observationRevision: "r", geometryRevision: "g", expiresAt });
  client.act.mockImplementation(({ commandId }: { commandId: string }) => Promise.resolve({ receipt: { commandId, outcome: "applied" } }));
});
function setup() {
  const { result } = renderHook(useDesktopCommands);
  return async (input: string, expected = "applied") => {
    await act(async () => { expect(await result.current.route(input)).toBe(expected); });
  };
}
const focus = "focus message in Editor";
it("selects a semantic target and inserts once with an explicit Unicode offset", async () => {
  const route = setup();
  await route(focus + " at position 2");
  expect(client.act).not.toHaveBeenCalled();
  await route("dictate Hi 👋");
  expect(client.act.mock.calls[0]?.[0]).toMatchObject({ action: { action: { case: "text", value: { position: 2, text: "Hi 👋" } } } });
  expect(client.observe).toHaveBeenCalledTimes(2);
  expect(isDesktopCommand("dictate Hi", false)).toBe(false);
  await route("dictate Hi", "unhandled");
});
it("rejects ambiguity, changed objects, and unknown positions", async () => {
  const route = setup();
  client.observe.mockResolvedValueOnce(frame([field, field]));
  await route(focus, "failed");
  await route(focus);
  await route("dictate hello", "failed");
  await route(focus);
  client.observe.mockResolvedValueOnce(frame([{ ...field, fingerprint: "other" }]));
  await route("dictate at start hello", "failed");
  expect(client.act).not.toHaveBeenCalled();
});
it("requires control, checks authority after resolution and releases on request", async () => {
  const route = setup();
  active.control = false;
  await route(focus, "failed");
  expect(client.applications).not.toHaveBeenCalled();
  active.control = true;
  await route(focus);
  await route("return to portal");
  await route("dictate at start hello", "unhandled");
  await route(focus);
  client.resolve.mockImplementationOnce(() => { store.canObserve.mockReturnValue(false); return Promise.resolve({}); });
  await route("dictate at start hello", "failed");
  expect(client.act).not.toHaveBeenCalled();
});
it("marks an unrelated receipt uncertain", async () => {
  const route = setup();
  await route(focus);
  client.act.mockResolvedValueOnce({ receipt: { commandId: "other", outcome: "applied" } });
  await route("dictate at start Hello", "failed");
  expect(store.setUncertain).toHaveBeenCalledWith(true, active.ref);
});

it("binds a single spoken follow-up to the named editor and keeps numbers in the text literal", async () => {
  const { result } = renderHook(useDesktopCommands);
  await act(async () => {
    expect(await result.current.route(focus + " at position two.", "speech")).toBe("applied");
  });
  expect(result.current.spokenTarget).toEqual({ app: "Editor", field: "message", position: "2" });
  await act(async () => {
    expect(await result.current.route("One at position three.", "followup")).toBe("applied");
  });
  expect(client.act.mock.calls[0]?.[0]).toMatchObject({
    action: { action: { value: { text: "One at position three.", position: 2 } } },
  });
  expect(result.current.focused).toBe(false);
  expect(await result.current.route("again", "followup")).toBe("unhandled");
  expect(client.act).toHaveBeenCalledTimes(1);
});

it("requires a spoken selection and an explicit position for direct speech", async () => {
  const { result } = renderHook(useDesktopCommands);
  await act(async () => { await result.current.route(focus + " at start"); });
  expect(await result.current.route("hello", "followup")).toBe("unhandled");
  await act(async () => { await result.current.route(focus, "speech"); });
  expect(await result.current.route("hello", "followup")).toBe("unhandled");
  await act(async () => { await result.current.route(focus + " at start", "speech"); });
  for (const input of ["Send message.", "Open Editor", "Focus message input", "Cancel"]) {
    expect(await result.current.route(input, "followup")).toBe("unhandled");
  }
  expect(await result.current.route("hello", "typed")).toBe("unhandled");
  act(() => result.current.cancelSpoken());
  expect(result.current.focused).toBe(false);
  expect(client.act).not.toHaveBeenCalled();
});

it("does not insert an invalid override at the previous position", async () => {
  const route = setup();
  await route(focus + " at start");
  await route("dictate at position twenty hello", "failed");
  expect(client.act).not.toHaveBeenCalled();
  await route(focus);
  await route("dictate at position five hello");
  expect(client.act.mock.calls[0]?.[0]).toMatchObject({
    action: { action: { value: { text: "hello", position: 5 } } },
  });
});

it("cancels a follow-up during owner revalidation before dispatch", async () => {
  const { result } = renderHook(useDesktopCommands);
  await act(async () => { await result.current.route(focus + " at start", "speech"); });
  client.observe.mockImplementationOnce(() => {
    result.current.cancelSpoken();
    return Promise.resolve(frame());
  });
  await act(async () => {
    expect(await result.current.route("Hello", "followup")).toBe("failed");
  });
  expect(client.act).not.toHaveBeenCalled();
  expect(result.current.focused).toBe(false);
});

it("infers zero only for an observed empty editor and cancels on intervening input", async () => {
  const { result } = renderHook(useDesktopCommands);
  const empty = { ...field, endOffset: 0 };
  client.observe.mockResolvedValue(frame([empty]));
  await act(async () => { await result.current.route(focus, "speech"); });
  expect(result.current.spokenTarget?.position).toBe("0");
  client.observe.mockResolvedValue(frame([{ ...field, endOffset: 3 }]));
  await act(async () => { expect(await result.current.route("Hello", "followup")).toBe("failed"); });
  expect(client.act).not.toHaveBeenCalled();
});

it("uses the owner's Unicode end position for the next spoken draft", async () => {
  const { result } = renderHook(useDesktopCommands);
  client.observe.mockResolvedValue(frame([{ ...field, endOffset: 3 }]));
  await act(async () => { await result.current.route(focus + " at end.", "speech"); });
  expect(result.current.spokenTarget?.position).toBe("3");
  await act(async () => { expect(await result.current.route("Hello", "followup")).toBe("applied"); });
  expect(client.act.mock.calls[0]?.[0].action.action.value).toMatchObject({ text: "Hello", position: 3 });
});
