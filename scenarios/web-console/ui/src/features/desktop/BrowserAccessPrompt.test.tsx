import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders as render } from "../../test-utils";
import { authenticatedRestFetch } from "../../api/client";
import { browserAccessChanged } from "../../api/browserAccess";
import { bridgeId } from "../../../../../device-control/extension-client/bridge";
import { BrowserAccessPrompt } from "./BrowserAccessPrompt";

vi.mock("../../api/client", async (original) => ({ ...await original<object>(), authenticatedRestFetch: vi.fn() }));

const post = vi.mocked(authenticatedRestFetch);

function postedDecision(index = -1): Record<string, unknown> {
  const body = post.mock.calls.at(index)?.[1]?.body;
  if (typeof body !== "string") throw new Error("Expected a JSON browser decision");
  return JSON.parse(body) as Record<string, unknown>;
}

const ask = () => Response.json({ request_id: "opaque", expires_at: new Date(Date.now() + 60000).toISOString() });
const empty = () => new Response(null, { status: 204 });
const paired = (expires = new Date(Date.now() + 60000).toISOString()) => Response.json({
  pairing_code: "one-use-private", bridge_origin: "http://localhost:18122", expires_at: expires,
});

function localChrome() {
  const sendMessage = vi.fn().mockResolvedValueOnce({ installed: true, version: 1 }).mockResolvedValue({ ok: true });
  vi.stubGlobal("chrome", { runtime: { sendMessage } });
  return sendMessage;
}

afterEach(() => {
  post.mockReset();
  vi.unstubAllGlobals();
});

it("offers a scoped decision only for this conversation, then sends one code to the pinned extension", async () => {
  const send = localChrome();
  const expiry = new Date(Date.now() + 60000).toISOString();
  post.mockResolvedValueOnce(empty()).mockResolvedValueOnce(ask()).mockResolvedValueOnce(paired(expiry));
  render(<BrowserAccessPrompt sessionId="active" />);
  await waitFor(() => { expect(post).toHaveBeenCalledTimes(1); });
  act(() => { browserAccessChanged("other"); });
  expect(post).toHaveBeenCalledTimes(1);
  expect(screen.queryByRole("button")).toBeNull();
  act(() => { browserAccessChanged("active"); });
  const approve = await screen.findByRole("button", { name: "browserAccess.approve" });
  expect(send).toHaveBeenCalledTimes(1);
  expect(send).toHaveBeenCalledWith(bridgeId, { type: "VROOLI_BRIDGE_STATUS" });
  fireEvent.click(approve);
  expect(await screen.findByText("browserAccess.instructions")).toBeInTheDocument();
  expect(post).toHaveBeenCalledTimes(3);
  expect(post).toHaveBeenLastCalledWith("/api/v1/browser/hosts/access", expect.objectContaining({
    method: "POST", mode: "same-origin", cache: "no-store", redirect: "error",
  }));
  expect(postedDecision()).toEqual({
    web_console_session_id: "active", action: "approve", request_id: "opaque",
  });
  expect(send).toHaveBeenLastCalledWith(bridgeId, {
    type: "VROOLI_BRIDGE_PREPARE", pairing_code: "one-use-private", bridge_origin: "http://localhost:18122",
    expires_at: expiry, request_id: "active",
  });
  expect(document.body.textContent).not.toContain("one-use-private");
  expect(location.href).not.toContain("one-use-private");
});

it("declines without preparing a pairing", async () => {
  const send = localChrome();
  post.mockResolvedValueOnce(ask()).mockResolvedValueOnce(empty());
  render(<BrowserAccessPrompt sessionId="active" />);
  fireEvent.click(await screen.findByRole("button", { name: "browserAccess.decline" }));
  await waitFor(() => { expect(screen.queryByRole("button")).toBeNull(); });
  expect(send).toHaveBeenCalledTimes(1);
  expect(postedDecision()).toEqual({
    web_console_session_id: "active", action: "decline", request_id: "opaque",
  });
});

it("routes a remote approval only to a selected online owner host", async () => {
  post.mockResolvedValueOnce(ask()).mockResolvedValueOnce(Response.json({ hosts: [
    { id: "foreign", label: "unavailable", online: false },
    { id: "owner", label: "Home", online: true },
  ] })).mockResolvedValueOnce(Response.json({ expires_at: new Date(Date.now() + 60000).toISOString() }));
  render(<BrowserAccessPrompt sessionId="active" />);
  fireEvent.click(await screen.findByRole("button", { name: "browserAccess.remote" }));
  expect(await screen.findByText("browserAccess.instructions")).toBeInTheDocument();
  expect(postedDecision()).toEqual({
    web_console_session_id: "active", action: "approve", request_id: "opaque", host_id: "owner",
  });
});

it("never prepares a pairing for a replaced run or a foreign bridge", async () => {
  const send = localChrome();
  post.mockResolvedValueOnce(ask()).mockResolvedValueOnce(new Response(null, { status: 409 }));
  render(<BrowserAccessPrompt sessionId="active" />);
  fireEvent.click(await screen.findByRole("button", { name: "browserAccess.approve" }));
  expect(await screen.findByText("browserAccess.failed")).toBeInTheDocument();
  expect(send).toHaveBeenCalledTimes(1);
  send.mockResolvedValueOnce({ installed: true, version: 1 });
  post.mockResolvedValueOnce(ask()).mockResolvedValueOnce(Response.json({
    pairing_code: "private", bridge_origin: "https://outside.invalid", expires_at: new Date(Date.now() + 60000).toISOString(),
  }));
  fireEvent.click(screen.getByRole("button", { name: "browserAccess.check" }));
  fireEvent.click(await screen.findByRole("button", { name: "browserAccess.approve" }));
  expect(await screen.findByText("browserAccess.failed")).toBeInTheDocument();
  expect(send).toHaveBeenCalledTimes(2);
});

it("does not dispatch an old approval after the person switches conversations", async () => {
  const send = localChrome();
  let finish!: (response: Response) => void;
  const pending = new Promise<Response>(resolve => { finish = resolve; });
  post.mockResolvedValueOnce(ask()).mockReturnValueOnce(pending);
  const { unmount } = render(<BrowserAccessPrompt sessionId="active" />);
  fireEvent.click(await screen.findByRole("button", { name: "browserAccess.approve" }));
  unmount();
  await act(async () => { finish(paired()); await pending; });
  expect(send).toHaveBeenCalledTimes(1);
});

it("offers setup without opening a personal tab when Chrome is missing", async () => {
  post.mockResolvedValueOnce(ask()).mockResolvedValueOnce(Response.json({ hosts: [] }));
  render(<BrowserAccessPrompt sessionId="active" />);
  const setup = await screen.findByRole("link", { name: "browserAccess.setup" });
  expect(setup).toHaveAttribute("href", "/sessions/active/messages?pane=devices&paneSession=active&chromeStart=install");
  expect(screen.queryByRole("button", { name: "browserAccess.approve" })).toBeNull();
  expect(post).toHaveBeenCalledTimes(2);
});

it("retries one approved pairing after a busy extension and clears the prompt when the agent connects", async () => {
  const send = localChrome();
  send.mockResolvedValueOnce({ ok: false });
  const waiting = () => Response.json({ request_id: "opaque", waiting_for_tab: true, expires_at: new Date(Date.now() + 60000).toISOString() });
  post.mockResolvedValueOnce(ask()).mockResolvedValueOnce(paired()).mockResolvedValueOnce(waiting()).mockResolvedValueOnce(empty());
  render(<BrowserAccessPrompt sessionId="active" />);
  fireEvent.click(await screen.findByRole("button", { name: "browserAccess.approve" }));
  expect(await screen.findByText("browserAccess.failed")).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "browserAccess.check" }));
  expect(await screen.findByText("browserAccess.instructions")).toBeInTheDocument();
  expect(send.mock.calls[1]).toEqual(send.mock.calls[2]);
  expect(post.mock.calls.map((_, index) => postedDecision(index).action)).toEqual(["check", "approve", "check"]);
  act(() => { browserAccessChanged("active"); });
  await waitFor(() => { expect(screen.queryByText("browserAccess.instructions")).toBeNull(); });
});

it("keeps decline available when the host list is unavailable", async () => {
  post.mockResolvedValueOnce(ask()).mockRejectedValueOnce(new Error("offline")).mockResolvedValueOnce(empty());
  render(<BrowserAccessPrompt sessionId="active" />);
  fireEvent.click(await screen.findByRole("button", { name: "browserAccess.decline" }));
  await waitFor(() => { expect(screen.queryByRole("button")).toBeNull(); });
  expect(postedDecision().action).toBe("decline");
});

it("offers the original decision on return from extension setup without auto-approving it", async () => {
  vi.stubGlobal("chrome", undefined);
  post.mockResolvedValueOnce(ask()).mockResolvedValueOnce(Response.json({ hosts: [] })).mockResolvedValueOnce(ask());
  render(<BrowserAccessPrompt sessionId="active" />);
  expect(await screen.findByRole("link", { name: "browserAccess.setup" })).toBeVisible();
  const send = localChrome();
  fireEvent(document, new Event("visibilitychange"));
  expect(await screen.findByRole("button", { name: "browserAccess.approve" })).toBeEnabled();
  expect(send).toHaveBeenCalledTimes(1);
  expect(send).toHaveBeenCalledWith(bridgeId, { type: "VROOLI_BRIDGE_STATUS" });
  expect(postedDecision()).toEqual({ web_console_session_id: "active", action: "check" });
});

const retained = (status: string, id = "return-id") => Response.json({
  request_id: id, retained_tab: status, expires_at: new Date(Date.now() + 60000).toISOString(),
});

it("recovers an expired share after phone sleep and asks for fresh approval without handing a code to the page", async () => {
  const send = localChrome();
  post.mockResolvedValueOnce(empty()).mockResolvedValueOnce(retained("available"))
    .mockResolvedValueOnce(empty()).mockResolvedValueOnce(retained("waiting", "decision"));
  render(<BrowserAccessPrompt sessionId="active" />);
  await waitFor(() => { expect(post).toHaveBeenCalledTimes(1); });
  fireEvent(document, new Event("visibilitychange"));
  const again = await screen.findByRole("button", { name: "browserAccess.resume" });
  expect(screen.getByText("browserAccess.again")).toBeVisible();
  expect(send).not.toHaveBeenCalled();
  expect(post).toHaveBeenCalledTimes(2);
  fireEvent.click(again);
  expect(await screen.findByText("browserAccess.checkingTab")).toBeVisible();
  expect(screen.queryByText("browserAccess.approve")).toBeNull();
  expect(screen.queryByText("browserAccess.resume")).toBeNull();
  expect(postedDecision(2)).toEqual({
    web_console_session_id: "active", action: "resume", request_id: "return-id",
  });
  post.mockResolvedValueOnce(empty()).mockResolvedValueOnce(empty());
  fireEvent.click(screen.getByRole("button", { name: "browserAccess.forget" }));
  await waitFor(() => { expect(screen.queryByRole("button")).toBeNull(); });
  expect(postedDecision(4)).toEqual({
    web_console_session_id: "active", action: "forget", request_id: "decision",
  });
  expect(send).not.toHaveBeenCalled();
});

it("keeps private steps with the person and discards expired or unrecognized return notices", async () => {
  const send = localChrome();
  post.mockResolvedValueOnce(retained("private")).mockResolvedValueOnce(retained("unknown"));
  render(<BrowserAccessPrompt sessionId="active" />);
  expect(await screen.findByText("browserAccess.finish")).toBeVisible();
  act(() => { browserAccessChanged("active"); });
  await waitFor(() => { expect(screen.queryByRole("button")).toBeNull(); });
  expect(send).not.toHaveBeenCalled();
  expect(post).toHaveBeenCalledTimes(2);
});
