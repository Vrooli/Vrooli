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
import { act, cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { renderWithProviders } from "./test-utils";
import { Providers } from "./app/providers";
import { TestAppRouter } from "./app/routes";
import { selectors } from "./consts/selectors";
import { strings } from "./consts/strings";

vi.mock("./api/recipes", () => ({ listRecipes: () => new Promise(() => undefined), createRecipe: vi.fn() }));
vi.mock("./api/workspace", () => ({ ensureWorkspace: () => new Promise(() => undefined) }));

describe("App composition", () => {
  afterEach(() => {
    cleanup();
  });

  it("renders the Nooch shell (smoke: providers + routes wire up)", () => {
    renderWithProviders(
      <Providers>
        <TestAppRouter initialEntries={["/"]} />
      </Providers>,
      { withoutRouter: true },
    );
    expect(screen.getByTestId(selectors.layout.shell)).toBeInTheDocument();
    expect(screen.getByTestId(selectors.layout.brand)).toHaveTextContent(strings.layout.brand);
  });
});

it("changes the Settings theme with spatial navigation active", async () => {
  const originalScroll = Object.getOwnPropertyDescriptor(HTMLElement.prototype, "scrollIntoView");
  // JSDOM has no layout or scrolling. The real application uses the browser method.
  Object.defineProperty(HTMLElement.prototype, "scrollIntoView", { configurable: true, value: vi.fn() });
  const controller = initSpatialNav({
    autoActivate: false,
    isVisible: () => true,
  });
  const view = renderWithProviders(
    <Providers><TestAppRouter initialEntries={["/settings#appearance"]} /></Providers>,
    { withoutRouter: true },
  );
  try {
    // Entering spatial mode moves focus and updates the shell's clock.
    act(() => { controller.enterSpatialMode(); });
    expect(controller.isActive()).toBe(true);
    const dark = await screen.findByTestId(selectors.settingsPage.themeSelect);
    const user = userEvent.setup();
    await user.selectOptions(dark, screen.getByRole("option", { name: "theme.choice.dark" }));
    await waitFor(() => expect(document.documentElement).toHaveAttribute("data-resolved-theme", "dark"));
    expect(document.documentElement).toHaveAttribute("data-theme", "dark");
  } finally {
    view.unmount();
    controller.dispose();
    if (originalScroll) Object.defineProperty(HTMLElement.prototype, "scrollIntoView", originalScroll);
    else Reflect.deleteProperty(HTMLElement.prototype, "scrollIntoView");
  }
});
