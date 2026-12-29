import { initSpatialNav } from "@vrooli/iframe-bridge/spatial";
/**
 * App tests — smoke only.
 *
 * `App` is a tiny composition of `<Providers>` + `<AppRouter>`. Per-route
 * behaviour lives in `app/routes.test.tsx`, shell wiring in
 * `layout/StudioFrame.test.tsx`, theme persistence in
 * `theme/ThemeProvider.test.tsx`. This file uses `TestAppRouter` directly
 * because `<App>` mounts `createBrowserRouter`, which doesn't play with the
 * memory-router wrapper inside `renderWithProviders`.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen, waitFor } from "@testing-library/react";

import { renderWithProviders } from "./test-utils";
import { Providers } from "./app/providers";
import { TestAppRouter } from "./app/routes";
import { selectors } from "./consts/selectors";
import { makeConcept, stubStudioApi } from "./test-utils/studioFixtures";

vi.mock("./features/review/ReviewWorkspace", () => ({ ReviewWorkspace: () => null }));

describe("App composition", () => {
  afterEach(() => {
    cleanup();
  });

  it("renders the shell title (smoke: providers + routes wire up)", async () => {
    stubStudioApi({ concepts: [makeConcept("fixture-book")] });
    renderWithProviders(
      <Providers>
        <TestAppRouter initialEntries={["/"]} />
      </Providers>,
      { withoutRouter: true },
    );
    expect(await screen.findByTestId(selectors.app.title)).toBeInTheDocument();
    vi.unstubAllGlobals();
  });
});

// The application shell must remain navigable with the built-in controller.
it("changes the theme when the focused setting receives gamepad Select", async () => {
  let pressed = false;
  const controller = initSpatialNav({
    isVisible: () => true,
    getGamepads: () => [{ id: 'test-controller', index: 0, connected: true,
      timestamp: 0, mapping: 'standard', axes: [0, 0], vibrationActuator: { type: "dual-rumble", effects: [],
        playEffect: async () => "complete", reset: async () => "complete" },
      buttons: [{ pressed, touched: pressed, value: Number(pressed) }],
    } as Gamepad],
  });
  stubStudioApi({ concepts: [] });
  const view = renderWithProviders(
    <Providers><TestAppRouter initialEntries={["/settings"]} /></Providers>,
    { withoutRouter: true },
  );
  try {
    // The theme control is a library Select: gamepad Select opens it on the
    // focused trigger, then chooses the focused option.
    const trigger = screen.getByTestId(selectors.settingsPage.themeSelect);
    trigger.focus();
    pressed = true;
    const dark = await screen.findByRole("option", { name: /dark/i });
    // Let the bridge poll a release between the two Select presses.
    pressed = false;
    await new Promise<void>(resolve => requestAnimationFrame(() => resolve()));
    dark.focus();
    pressed = true;
    await waitFor(() => expect(document.documentElement).toHaveAttribute("data-theme", "dark"));
  } finally {
    view.unmount();
    controller.dispose();
    vi.unstubAllGlobals();
  }
});
