import { act, cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "../test-utils";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { i18n, setLocale } from "../i18n";
import { PairTV } from "./PairTV";

const device = "test:TV/one";
const path = "/api/v1/devices/test%3ATV%2Fone/pair/";
const code = "A123BC";
const pin = () => screen.findByTestId(selectors.pages.pairPin);
const button = (name: string) => screen.findByRole("button", { name });
const start = () => button(i18n.t(strings.connect.pairTV));
const cancel = () => button(i18n.t(strings.common.cancel));
let close: (() => void) | undefined;

function testPairing(overrides: { start?: () => Promise<Response>; cancel?: () => Response } = {}) {
  const calls: { action: string; body: unknown; keepalive?: boolean }[] = [];
  let number = 0;
  const done = vi.fn();
  vi.stubGlobal(
    "fetch",
    vi.fn((url: string, init: RequestInit) => {
      const route = new URL(url, location.origin).pathname;
      expect(init.method).toBe("POST");
      expect(route.startsWith(path)).toBe(true);
      const action = route.slice(path.length);
      const body: unknown = typeof init.body === "string" ? JSON.parse(init.body) : undefined;
      calls.push({ action, body, keepalive: init.keepalive });
      if (action === "start")
        return (
          overrides.start?.() ??
          Promise.resolve(Response.json({ pairing_started: true, pairing_id: "one-use-" + String(++number) }))
        );
      if (action === "cancel")
        return Promise.resolve(overrides.cancel?.() ?? new Response(null, { status: 204 }));
      return Promise.resolve(Response.json({ code: "consumed" }, { status: 409 }));
    }),
  );
  const view = renderWithProviders(<PairTV device={device} done={done} />);
  close = view.unmount;
  return { ...view, calls, done, user: userEvent.setup() };
}

describe("One-use TV pairing", () => {
  beforeEach(async () => {
    await setLocale("en");
  });
  afterEach(() => {
    close?.();
    close = undefined;
    cleanup();
    vi.unstubAllGlobals();
  });
  it("cancels only the open challenge, omits the PIN and restores focus", async () => {
    const { user, calls, queryClient, done } = testPairing();
    await user.click(await start());
    expect(await pin()).toHaveFocus();
    await user.type(await pin(), code);
    expect(document.body.innerHTML).not.toContain(code);
    await user.click(await cancel());
    expect(await start()).toHaveFocus();
    expect(calls).toEqual([
      { action: "start", body: {} },
      { action: "cancel", body: { pairing_id: "one-use-1" }, keepalive: true },
    ]);
    expect(queryClient.getMutationCache().getAll()).toHaveLength(0);
    expect(done).not.toHaveBeenCalled();
  });
  it("drops a rejected code and never retries its pairing ID", async () => {
    const { user, calls, done } = testPairing();
    await user.click(await start());
    await user.type(await pin(), code);
    await user.click(await button(i18n.t(strings.connect.pair)));
    expect(await screen.findByRole("alert")).toHaveTextContent(i18n.t(strings.connect.pairingFailed));
    expect(screen.queryByTestId(selectors.pages.pairPin)).toBeNull();
    expect(await start()).toHaveFocus();
    await user.click(await start());
    expect(await pin()).toHaveValue("");
    await user.click(await cancel());
    await start();
    expect(calls.map(({ action, body }) => ({ action, body }))).toEqual([
      { action: "start", body: {} },
      { action: "complete", body: { pairing_id: "one-use-1", pin: code } },
      { action: "cancel", body: { pairing_id: "one-use-1" } },
      { action: "start", body: {} },
      { action: "cancel", body: { pairing_id: "one-use-2" } },
    ]);
    expect(done).not.toHaveBeenCalled();
  });
  it("closes a late pairing response after the sheet is dismissed", async () => {
    let resolve!: (value: Response) => void;
    const pending = new Promise<Response>((yes) => {
      resolve = yes;
    });
    const { user, unmount, calls } = testPairing({ start: () => pending });
    await user.click(await start());
    unmount();
    resolve(Response.json({ pairing_started: true, pairing_id: "late" }));
    await waitFor(() => expect(calls).toHaveLength(2));
    expect(calls[1]).toEqual({ action: "cancel", keepalive: true, body: { pairing_id: "late" } });
  });
  it("clears the challenge on pagehide and avoids a second cancellation on unmount", async () => {
    const { user, unmount, calls } = testPairing();
    await user.click(await start());
    await user.type(await pin(), code);
    act(() => {
      window.dispatchEvent(new Event("pagehide"));
    });
    expect(screen.queryByTestId(selectors.pages.pairPin)).toBeNull();
    unmount();
    expect(calls.map((call) => call.action)).toEqual(["start", "cancel"]);
    expect(JSON.stringify(calls)).not.toContain(code);
  });
  it("distinguishes an unconfirmed close from a rejected PIN", async () => {
    const { user, calls } = testPairing({
      cancel: () => Response.json({ code: "closing" }, { status: 409 }),
    });
    await user.click(await start());
    await user.click(await cancel());
    expect(await screen.findByRole("alert")).toHaveTextContent(i18n.t(strings.connect.cancelUnconfirmed));
    expect(calls).toHaveLength(2);
    expect(await start()).toHaveFocus();
  });
});
