import { act, renderHook } from "@testing-library/react";
import { authenticatedRestFetch } from "../../api/client";
import { bridgeId } from "./chromeBridge";
import { useChromeTabShare } from "./useChromeTabShare";

vi.mock("../../api/client", () => ({ authenticatedRestFetch: vi.fn() }));
const request = vi.mocked(authenticatedRestFetch);
afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
  vi.resetAllMocks();
});

function setup() {
  const port = {
    onMessage: { addListener: vi.fn() },
    onDisconnect: { addListener: vi.fn() },
    postMessage: vi.fn(), disconnect: vi.fn(),
  };
  const connect = vi.fn(() => port);
  const sendMessage = vi.fn().mockResolvedValue({ ok: true });
  vi.stubGlobal("chrome", { runtime: { connect, sendMessage } });
  const open = vi.fn();
  const hook = renderHook((id: string) => useChromeTabShare(id, "First", open), { initialProps: "one" });
  return { ...hook, port, connect, sendMessage, open, receive: port.onMessage.addListener.mock.calls[0]![0] };
}

it("advertises without pairing, then prepares and opens only the matching conversation", async () => {
  const { connect, port, receive, open, sendMessage } = setup();
  expect(connect).toHaveBeenCalledWith(bridgeId, { name: "vrooli-tab-share" });
  expect(port.postMessage).toHaveBeenCalledWith({ type: "READY", id: "one", label: "First" });
  await receive({ type: "PREPARE", id: "other" });
  await receive({ type: "SHARED", id: "other" });
  expect(request).not.toHaveBeenCalled();
  expect(open).not.toHaveBeenCalled();
  request.mockResolvedValueOnce(Response.json({
    pairing_code: "secret", bridge_origin: "http://localhost:1234", expires_at: new Date(Date.now() + 60000).toISOString(),
  }));
  await receive({ type: "PREPARE", id: "one" });
  expect(sendMessage).toHaveBeenCalledWith(bridgeId, expect.objectContaining({ pairing_code: "secret" }));
  expect(port.postMessage).toHaveBeenLastCalledWith({ type: "PREPARED", id: "one", result: "ready" });
  await receive({ type: "SHARED", id: "one" });
  expect(open).toHaveBeenCalledWith("one");
});

it("aborts stale preparation on session change and forwards failures", async () => {
  const { rerender, receive, port, open } = setup();
  request.mockResolvedValue(new Response(null, { status: 403 }));
  const pending = receive({ type: "PREPARE", id: "one" });
  rerender("two");
  await pending;
  expect(request.mock.calls[0]![1]?.signal?.aborted).toBe(true);
  await receive({ type: "SHARED", id: "one" });
  expect(open).not.toHaveBeenCalled();
  expect(port.postMessage).toHaveBeenCalledTimes(2);
  await port.onMessage.addListener.mock.calls[1]![0]({ type: "PREPARE", id: "two" });
  expect(port.postMessage).toHaveBeenLastCalledWith({ type: "PREPARED", id: "two", result: "denied" });
});

it("reconnects after extension reload and cancels retries at unmount", () => {
  vi.useFakeTimers();
  const { port, unmount, connect } = setup();
  port.onDisconnect.addListener.mock.calls[0]![0]();
  act(() => vi.advanceTimersByTime(1000));
  expect(connect).toHaveBeenCalledTimes(2);
  port.onDisconnect.addListener.mock.calls[1]![0]();
  unmount();
  vi.advanceTimersByTime(30000);
  expect(connect).toHaveBeenCalledTimes(2);
});

it("offers registration for the selected workspace without requesting a tab grant", async () => {
  const { receive, port, open, sendMessage } = setup();
  await receive({ type: "REGISTER", id: "other" });
  expect(request).not.toHaveBeenCalled();
  const offer = {
    registration_code: "a".repeat(64), registration_origin: "http://localhost:1234",
    expires_at: new Date(Date.now() + 60000).toISOString(),
  };
  request.mockResolvedValueOnce(Response.json(offer));
  await receive({ type: "REGISTER", id: "one" });
  expect(request).toHaveBeenCalledTimes(1);
  expect(request.mock.calls[0]![0]).toBe("/api/v1/browser/hosts/offer");
  expect(sendMessage).toHaveBeenCalledWith(bridgeId, { type: "VROOLI_BRIDGE_REGISTER", ...offer });
  expect(port.postMessage).toHaveBeenLastCalledWith({ type: "REGISTERED", id: "one", result: "register" });
  expect(open).not.toHaveBeenCalled();
});
