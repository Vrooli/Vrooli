/**
 * AppShell tests — focus on the shell's structural contract (header + sidebar
 * + main + bottom nav) and the locale switcher seam. Page content is exercised
 * in the per-page tests; this file only verifies the shell composes correctly.
 */
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { cleanup, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { renderWithProviders } from "../test-utils";
import { selectors } from "../consts/selectors";
import { setLocale } from "../i18n";
import en from "../i18n/locales/en.json";
import ja from "../i18n/locales/ja.json";
import ar from "../i18n/locales/ar.json";
import { TestAppRouter } from "../app/routes";

const renderShell = () =>
  renderWithProviders(<TestAppRouter initialEntries={["/"]} />, { withoutRouter: true });

describe("AppShell structure (cimode)", () => {
  afterEach(() => {
    cleanup();
  });

  it("renders the title, sidebar, bottom nav, and main outlet", () => {
    renderShell();
    expect(screen.getByTestId(selectors.layout.shell)).toBeInTheDocument();
    expect(screen.getByRole("main")).toBeInTheDocument();
    expect(screen.getByTestId(selectors.app.title)).toBeInTheDocument();
  });

  it("renders the locale switcher with toggles for every supported locale", () => {
    renderShell();
    expect(screen.getByTestId(selectors.locale.switcher)).toBeInTheDocument();
    expect(screen.getByTestId(selectors.locale.toggle({ code: "en" }))).toBeInTheDocument();
    expect(screen.getByTestId(selectors.locale.toggle({ code: "ja" }))).toBeInTheDocument();
    expect(screen.getByTestId(selectors.locale.toggle({ code: "ar" }))).toBeInTheDocument();
  });

  it("keeps the dashboard in mobile tabs and exposes settings through the menu", async () => {
    const user = userEvent.setup();
    renderShell();
    const dashboard = selectors.layout.navLink({ key: "dashboard" });
    const settings = selectors.layout.navLink({ key: "settings" });
    expect(await screen.findByTestId(dashboard)).toHaveAttribute("href", "/");
    expect(screen.getByTestId(settings)).toHaveAttribute("href", "/settings");
    expect(screen.getByTestId(`${dashboard}-tab`)).toBeInTheDocument();
    expect(screen.queryByTestId(`${settings}-tab`)).not.toBeInTheDocument();

    await user.click(screen.getByTestId(`${selectors.layout.shell}-menu`));
    const menu = screen.getByTestId(`${selectors.layout.shell}-menu-panel`);
    expect(within(menu).getByTestId(settings)).toHaveAttribute("href", "/settings");
  });
});

describe("Locale switching through the shell (real locales)", () => {
  beforeEach(async () => {
    await setLocale("en");
  });

  afterEach(() => {
    cleanup();
  });

  it("renders English copy by default and reflects it on <html>", async () => {
    renderShell();
    // Sidebar + bottom-nav both render the label, so there will be ≥1 match.
    expect((await screen.findAllByText(en.layout.nav.dashboard)).length).toBeGreaterThan(0);
    expect(document.documentElement.lang).toBe("en");
    expect(document.documentElement.dir).toBe("ltr");
  });

  it("switches to Japanese when the 日本語 toggle is clicked", async () => {
    const user = userEvent.setup();
    renderShell();
    await user.click(screen.getByTestId(selectors.locale.toggle({ code: "ja" })));

    await waitFor(() => {
      expect(screen.getAllByText(ja.layout.nav.dashboard).length).toBeGreaterThan(0);
    });
    expect(document.documentElement.lang).toBe("ja");
  });

  it("flips <html dir> to rtl when an RTL locale (ar) is chosen", async () => {
    const user = userEvent.setup();
    renderShell();
    await user.click(screen.getByTestId(selectors.locale.toggle({ code: "ar" })));

    await waitFor(() => {
      expect(document.documentElement.dir).toBe("rtl");
      expect(screen.getAllByText(ar.layout.nav.dashboard).length).toBeGreaterThan(0);
    });
  });
});
