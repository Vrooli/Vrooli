// [REQ:PLAN-P1-012]
import { initSpatialNav } from "@vrooli/iframe-bridge/spatial";
/**
 * App tests — smoke only.
 *
 * `App` is a tiny composition of `<Providers>` + `<AppRouter>`. Per-route
 * behaviour lives in `app/routes.test.tsx`, shell wiring in
 * `layout/AppShell.test.tsx`, theme persistence in
 * `theme/ThemeProvider.test.tsx`. This file uses `TestAppRouter` directly
 * because `<App>` mounts `createBrowserRouter`, which doesn't play with the
 * memory-router wrapper inside `renderWithProviders`.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, screen } from "@testing-library/react";

import { renderWithProviders } from "./test-utils";
import { Providers } from "./app/providers";
import { TestAppRouter } from "./app/routes";
import { selectors } from "./consts/selectors";
import App from "./App";

describe("App composition", () => {
  afterEach(() => {
    cleanup();
  });

  it("renders the shell title (smoke: providers + routes wire up)", () => {
    renderWithProviders(
      <Providers>
        <TestAppRouter initialEntries={["/"]} />
      </Providers>,
      { withoutRouter: true },
    );
    expect(screen.getByTestId(selectors.app.title)).toBeInTheDocument();
  });

  it("keeps the production entrypoint composed from the shared providers", () => {
    const element = App();
    expect(element.type).toBe(Providers);
  });
});

// The application shell must remain navigable with the built-in controller.
it("changes the theme when the focused setting receives gamepad Select", async () => {
  vi.useFakeTimers({ toFake: ["requestAnimationFrame", "cancelAnimationFrame"] });
  let pressed = false;
  const controller = initSpatialNav({
    isVisible: () => true,
    getGamepads: () => [{ id: 'test-controller', index: 0, connected: true,
      timestamp: 0, mapping: 'standard', axes: [0, 0], vibrationActuator: {
        playEffect: () => Promise.resolve("complete"), reset: () => Promise.resolve("complete") },
      buttons: [{ pressed, touched: pressed, value: pressed ? 1 : 0 }],
    } satisfies Gamepad],
  });
  const view = renderWithProviders(
    <Providers><TestAppRouter initialEntries={["/settings"]} /></Providers>,
    { withoutRouter: true },
  );
  try {
    const night = await screen.findByTestId(
      selectors.settingsPage.themeOption({ choice: "night" }),
      {},
      { timeout: 10_000 },
    );
    expect(night).not.toBeChecked();
    night.focus();
    expect(night).toHaveFocus();
    act(() => {
      window.dispatchEvent(new Event("gamepadconnected"));
      vi.advanceTimersToNextFrame();
      pressed = true;
      vi.advanceTimersToNextFrame();
    });
    expect(night).toBeChecked();
    expect(document.documentElement).toHaveAttribute("data-theme", "night");
  } finally {
    view.unmount();
    controller.dispose();
    vi.useRealTimers();
  }
});
