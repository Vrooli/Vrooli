// [REQ:PLAN-P0-006]
import { expectNoA11yViolations } from "@vrooli/api-base/testing";
import { act, cleanup } from "@testing-library/react";
import { useRoutes } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { setLocale } from "./i18n";
import { routes } from "./observatory/routes";
import { emptyReplies, makeRpc, renderWithShell, type Rpc } from "./observatory/testing/rig";

/**
 * Axe sweep of the Observatory frame and every destination, empty workspace,
 * in both skies. Colour contrast is judged on painted pixels by the visual
 * gate, not here (the shared helper turns it off).
 */

const rpc: Rpc = vi.hoisted(() => Object.create(null) as Rpc);
vi.mock("@connectrpc/connect", async (importOriginal) => ({
  ...await importOriginal<typeof import("@connectrpc/connect")>(),
  // Reads outside the rig's list (goals, review, settings) answer with an empty message.
  createClient: () => new Proxy(rpc, { get: (target, key) => (key in target ? Reflect.get(target, key) : () => Promise.resolve({})) }),
}));

function App() {
  return useRoutes(routes);
}

/** Lets the lazy page load and every query answer inside act, before axe reads the tree. */
async function settle() {
  await act(async () => {
    for (let i = 0; i < 50 && !document.querySelector(".page > *"); i++) await new Promise((resolve) => setTimeout(resolve, 10));
    for (let i = 0; i < 10; i++) await new Promise((resolve) => setTimeout(resolve, 0));
  });
}

beforeEach(async () => {
  document.title = "Personal Planner"; // index.html's <title>; jsdom starts without one
  await setLocale("en");
  Object.assign(rpc, makeRpc());
  emptyReplies(rpc);
  vi.stubGlobal("fetch", vi.fn(() => Promise.resolve(new Response("{}", { status: 200, headers: { "Content-Type": "application/json" } }))));
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const PAGES = ["/", "/inbox", "/calendar", "/goals", "/review", "/settings"];

describe.each(["day", "night"] as const)("Observatory, %s sky", (sky) => {
  it.each(PAGES)("%s has no axe violations", async (address) => {
    await act(async () => {
      renderWithShell(<App />, { sky }, [address]);
      await Promise.resolve();
    });
    await settle();
    expect(document.querySelector(".page > *")).toBeTruthy();
    // The whole document, so page-level rules (one main landmark, unique ids) apply.
    // Inside act: queries and timers that finish while axe walks the tree still commit in order.
    await act(() => expectNoA11yViolations(document.documentElement));
  });
});
