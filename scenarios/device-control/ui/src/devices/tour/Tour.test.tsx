import { transferableAbortController } from "node:util";
import { act, cleanup, fireEvent, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { isRosterWatch, missingRosterWatch, requestPath } from "../../test-utils/mocks/roster";
import { AppRouter } from "../../app/routes";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { renderWithProviders } from "../../test-utils";

const empty = () => Promise.resolve(Response.json({ surfaces: [] }));

function inventoryFetch(target: unknown, init?: RequestInit) {
  if (isRosterWatch(target, init?.method)) return missingRosterWatch();
  return empty();
}
const open = (path: string) => renderWithProviders(<AppRouter initialEntries={[path]} />, { withoutRouter: true });

// Report every observed stage as on screen, which is what starts the opening tour.
function onScreen() {
  vi.stubGlobal(
    "IntersectionObserver",
    class {
      constructor(private readonly seen: (entries: { isIntersecting: boolean }[]) => void) {}
      observe() {
        this.seen([{ isIntersecting: true }]);
      }
      disconnect() {}
    },
  );
}

// [REQ:DVC-P1-015]
describe("gallery tour", () => {
  beforeEach(async () => {
    await setLocale("en");
  });
  afterEach(() => {
    cleanup();
    vi.useRealTimers();
    vi.unstubAllGlobals();
    document.documentElement.removeAttribute("data-reduce-motion");
  });

  it("lets a first-time visitor record, replay and reset on the start page", async () => {
    const fetch = vi.fn(inventoryFetch);
    vi.stubGlobal("fetch", fetch);
    const user = userEvent.setup();
    open("/");
    const tour = within(await screen.findByTestId(selectors.pages.tour));
    const replay = tour.getByTestId(selectors.pages.tourPlay);
    expect(replay).toBeDisabled();
    expect(tour.getByText(i18n.t(strings.welcome.private))).toBeInTheDocument();

    await user.click(tour.getByRole("button", { name: i18n.t(strings.example.next) }));
    await user.click(tour.getByRole("button", { name: i18n.t(strings.welcome.favorite) }));
    expect(tour.getByRole("button", { name: i18n.t(strings.welcome.saved) })).toHaveAttribute("aria-pressed", "true");
    expect(tour.getAllByRole("listitem")).toHaveLength(2);

    await user.click(replay);
    expect(tour.getByRole("button", { name: i18n.t(strings.example.next) })).toBeDisabled();
    expect(await tour.findByText(i18n.t(strings.example.done), {}, { timeout: 4000 })).toBeInTheDocument();
    expect(tour.getByRole("button", { name: i18n.t(strings.welcome.saved) })).toBeEnabled();

    await user.click(tour.getByTestId(selectors.pages.tourReset));
    expect(replay).toBeDisabled();
    expect(tour.queryAllByRole("listitem")).toHaveLength(0);
    const inventory = new Set(["/surfaces", "/surfaces/desktop/computers"]);
    expect(
      fetch.mock.calls.every((call: unknown[]) => {
        const [target, init] = call as [unknown, RequestInit | undefined];
        const method = init?.method ?? "GET";
        return isRosterWatch(target, method) || (method === "GET" && inventory.has(requestPath(target)));
      }),
    ).toBe(true);
  });

  it("links the start page to the full example", async () => {
    vi.stubGlobal("AbortController", transferableAbortController().constructor);
    vi.stubGlobal("fetch", vi.fn(inventoryFetch));
    const user = userEvent.setup();
    open("/");
    await user.click(await screen.findByTestId(selectors.pages.explore));
    expect(await screen.findByTestId(selectors.pages.example)).toBeVisible();
  });

  it("records an opening tour by itself, then hands the controls over", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    vi.stubGlobal("fetch", vi.fn());
    onScreen();
    open("/example");
    const page = within(await screen.findByTestId(selectors.pages.example));
    expect(page.getByTestId(selectors.pages.examplePlay)).toBeDisabled();
    await act(() => vi.advanceTimersByTimeAsync(9000));
    expect(page.getAllByRole("listitem")).toHaveLength(3);
    expect(page.getByText(i18n.t(strings.example.handoff))).toBeInTheDocument();
    expect(page.getByRole("button", { name: i18n.t(strings.example.remove) })).toBeEnabled();
    expect(page.getByTestId(selectors.pages.examplePlay)).toBeEnabled();
  });

  it("stops the opening tour as soon as the visitor touches the page", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    vi.stubGlobal("fetch", vi.fn());
    onScreen();
    open("/example");
    const page = within(await screen.findByTestId(selectors.pages.example));
    await act(() => vi.advanceTimersByTimeAsync(2700));
    expect(page.getAllByRole("listitem")).toHaveLength(1);
    fireEvent.pointerDown(document.body);
    await act(() => vi.advanceTimersByTimeAsync(9000));
    expect(page.getAllByRole("listitem")).toHaveLength(1);
    expect(page.queryByText(i18n.t(strings.example.handoff))).not.toBeInTheDocument();
  });

  it("never starts the opening tour when motion is reduced", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    vi.stubGlobal("fetch", vi.fn());
    onScreen();
    document.documentElement.setAttribute("data-reduce-motion", "");
    open("/example");
    const page = within(await screen.findByTestId(selectors.pages.example));
    await act(() => vi.advanceTimersByTimeAsync(9000));
    expect(page.getByTestId(selectors.pages.examplePlay)).toBeDisabled();
    expect(page.getByText(i18n.t(strings.example.start))).toBeInTheDocument();
  });
});
