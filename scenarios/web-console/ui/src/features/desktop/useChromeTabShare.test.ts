import { act, renderHook, waitFor } from "@testing-library/react";
import { authenticatedRestFetch } from "../../api/client";
import { browserAccessChanged } from "../../api/browserAccess";
import { bridgeId } from "../../../../../device-control/extension-client/bridge";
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
    onMessage: { addListener: vi.fn<(listener: (message: { type: string; id: string }) => void) => void>() },
    onDisconnect: { addListener: vi.fn<(listener: () => void) => void>() },
    postMessage: vi.fn(), disconnect: vi.fn(),
  };
  const connect = vi.fn(() => port);
  const sendMessage = vi.fn().mockResolvedValue({ ok: true });
  vi.stubGlobal("chrome", { runtime: { connect, sendMessage } });
  const open = vi.fn();
  const hook = renderHook((id: string) => { useChromeTabShare(id, "First", open); }, { initialProps: "one" });
  const receive = port.onMessage.addListener.mock.calls.at(0)?.[0];
  if (typeof receive !== "function") throw new Error("No Chrome receiver was connected");
  return { ...hook, port, connect, sendMessage, open, receive };
}

it("advertises without pairing, then prepares and opens only the matching conversation", async () => {
  const { connect, port, receive, open, sendMessage } = setup();
  expect(connect).toHaveBeenCalledWith(bridgeId, { name: "vrooli-tab-share" });
  expect(port.postMessage).toHaveBeenCalledWith({ type: "READY", id: "one", label: "First" });
  receive({ type: "PREPARE", id: "other" });
  receive({ type: "SHARED", id: "other" });
  expect(request).not.toHaveBeenCalled();
  expect(open).not.toHaveBeenCalled();
  request.mockResolvedValueOnce(Response.json({
    pairing_code: "secret", bridge_origin: "http://localhost:1234", expires_at: new Date(Date.now() + 60000).toISOString(),
    return_route: { api: "http://127.0.0.1:1234", token: "a".repeat(64), unwanted: "private" },
  }));
  receive({ type: "PREPARE", id: "one" });
  await waitFor(() => { expect(port.postMessage).toHaveBeenLastCalledWith(expect.objectContaining({ type: "PREPARED" })); });
  expect(sendMessage).toHaveBeenCalledWith(bridgeId, expect.objectContaining({
    pairing_code: "secret", return_route: { api: "http://127.0.0.1:1234", token: "a".repeat(64) },
  }));
  expect(JSON.stringify(sendMessage.mock.calls)).not.toContain("private");
  expect(port.postMessage).toHaveBeenLastCalledWith({ type: "PREPARED", id: "one", result: "ready" });
  receive({ type: "SHARED", id: "one" });
  expect(open).toHaveBeenCalledWith("one");
});

it("aborts stale preparation on session change and forwards failures", async () => {
  const { rerender, receive, port, open } = setup();
  request.mockResolvedValue(new Response(null, { status: 403 }));
  receive({ type: "PREPARE", id: "one" });
  rerender("two");
  expect(request.mock.calls[0]?.[1]?.signal?.aborted).toBe(true);
  receive({ type: "SHARED", id: "one" });
  expect(open).not.toHaveBeenCalled();
  expect(port.postMessage).toHaveBeenCalledTimes(2);
  port.onMessage.addListener.mock.calls[1]?.[0]({ type: "PREPARE", id: "two" });
  await waitFor(() => { expect(port.postMessage).toHaveBeenLastCalledWith(expect.objectContaining({ type: "PREPARED" })); });
  expect(port.postMessage).toHaveBeenLastCalledWith({ type: "PREPARED", id: "two", result: "denied" });
});

it("reconnects after extension reload and cancels retries at unmount", () => {
  vi.useFakeTimers();
  const { port, unmount, connect } = setup();
  port.onDisconnect.addListener.mock.calls[0]?.[0]();
  act(() => { vi.advanceTimersByTime(1000); });
  expect(connect).toHaveBeenCalledTimes(2);
  port.onDisconnect.addListener.mock.calls[1]?.[0]();
  unmount();
  vi.advanceTimersByTime(30000);
  expect(connect).toHaveBeenCalledTimes(2);
});

it("offers registration for the selected workspace without requesting a tab grant", async () => {
  const { receive, port, open, sendMessage } = setup();
  receive({ type: "REGISTER", id: "other" });
  expect(request).not.toHaveBeenCalled();
  const offer = {
    registration_code: "a".repeat(64), registration_origin: "http://localhost:1234",
    expires_at: new Date(Date.now() + 60000).toISOString(),
  };
  request.mockResolvedValueOnce(Response.json(offer));
  receive({ type: "REGISTER", id: "one" });
  await waitFor(() => { expect(port.postMessage).toHaveBeenLastCalledWith(expect.objectContaining({ type: "REGISTERED" })); });
  expect(request).toHaveBeenCalledTimes(1);
  expect(request.mock.calls[0]?.[0]).toBe("/api/v1/browser/hosts/offer");
  expect(sendMessage).toHaveBeenCalledWith(bridgeId, { type: "VROOLI_BRIDGE_REGISTER", ...offer });
  expect(port.postMessage).toHaveBeenLastCalledWith({ type: "REGISTERED", id: "one", result: "register" });
  expect(open).not.toHaveBeenCalled();
});

it("registers the current conversation once after installation without minting a pairing", () => {
  vi.stubGlobal("chrome", undefined);
  const { unmount } = renderHook(() => { useChromeTabShare("fresh", "Account setup", vi.fn()); });
  const port = {
    onMessage: { addListener: vi.fn() }, onDisconnect: { addListener: vi.fn() },
    postMessage: vi.fn(), disconnect: vi.fn(),
  };
  const connect = vi.fn(() => port);
  vi.stubGlobal("chrome", { runtime: { connect } });
  act(() => {
    document.dispatchEvent(new Event("visibilitychange"));
    window.dispatchEvent(new Event("focus"));
  });
  expect(connect).toHaveBeenCalledTimes(1);
  expect(port.postMessage).toHaveBeenCalledWith({ type: "READY", id: "fresh", label: "Account setup" });
  expect(request).not.toHaveBeenCalled();
  unmount();
  window.dispatchEvent(new Event("focus"));
  expect(port.disconnect).toHaveBeenCalledOnce();
  expect(connect).toHaveBeenCalledTimes(1);
});

it("wakes only the matching extension conversation without exposing or making a decision", () => {
  const { port, sendMessage, open, unmount } = setup();
  port.postMessage.mockClear();
  act(() => { browserAccessChanged("other"); });
  expect(port.postMessage).not.toHaveBeenCalled();
  act(() => { browserAccessChanged("one"); });
  act(() => { browserAccessChanged(); }); // SSE reconnected after a missed event.
  expect(port.postMessage.mock.calls).toEqual([
    [{ type: "CHECK_RETURN", id: "one" }], [{ type: "CHECK_RETURN", id: "one" }],
  ]);
  unmount();
  act(() => { browserAccessChanged("one"); });
  expect(port.postMessage).toHaveBeenCalledTimes(2);
  expect(request).not.toHaveBeenCalled();
  expect(sendMessage).not.toHaveBeenCalled();
  expect(open).not.toHaveBeenCalled();
});
