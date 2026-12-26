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
import { afterEach, describe, expect, it } from "vitest";
import { act, cleanup, screen, waitFor } from "@testing-library/react";

import { renderWithProviders } from "./test-utils";
import { Providers } from "./app/providers";
import { TestAppRouter } from "./app/routes";
import { selectors } from "./consts/selectors";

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
});

// The application shell must remain navigable with the built-in controller.
it("changes the theme when the focused setting receives gamepad Select", async () => {
  let pressed = false;
  const controller = initSpatialNav({
    isVisible: () => true,
    getGamepads: () => [{ id: 'test-controller', index: 0, connected: true,
      timestamp: 0, mapping: 'standard', axes: [0, 0], vibrationActuator: { type: "dual-rumble", effects: [],
        playEffect: () => Promise.resolve("complete"), reset: () => Promise.resolve("complete") },
      buttons: [{ pressed, touched: pressed, value: pressed ? 1 : 0 }],
    } as Gamepad],
  });
  const view = renderWithProviders(
    <Providers><TestAppRouter initialEntries={["/settings"]} /></Providers>,
    { withoutRouter: true },
  );
  try {
    // The theme control is a library Select: gamepad Select opens it on the
    // focused trigger, then chooses the focused option.
    const trigger = screen.getByTestId(selectors.settingsPage.themeSelect);
    trigger.focus();
    window.dispatchEvent(new Event("gamepadconnected"));
    pressed = true;
    const dark = await screen.findByRole("option", { name: /dark/i });
    dark.focus();
    pressed = false;
    await act(async () => { await new Promise<void>((resolve) => requestAnimationFrame(() => resolve())); });
    pressed = true;
    await waitFor(() => expect(document.documentElement).toHaveAttribute("data-theme", "dark"));
  } finally {
    view.unmount();
    controller.dispose();
  }
});
