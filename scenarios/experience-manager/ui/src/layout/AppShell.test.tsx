/**
 * AppShell tests — focus on the shell's structural contract (header + sidebar
 * + main + bottom nav) and the Settings-owned locale seam. Page content is
 * exercised in the per-page tests; this file only verifies the shell composes
 * correctly.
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
import { NAV_ITEMS } from "./navItems";

const renderShell = (initialEntries = ["/"]) =>
  renderWithProviders(<TestAppRouter initialEntries={initialEntries} />, { withoutRouter: true });

describe("AppShell structure (cimode)", () => {
  afterEach(() => {
    cleanup();
  });

  it("renders the title, sidebar, bottom nav, and main outlet", async () => {
    renderShell();
    expect(await screen.findByTestId(selectors.layout.shell)).toBeInTheDocument();
    expect(screen.getByTestId(`${selectors.layout.shell}-header`)).toBeInTheDocument();
    expect(screen.getByTestId(`${selectors.layout.shell}-sidebar`)).toBeInTheDocument();
    expect(screen.getByTestId(`${selectors.layout.shell}-tabs`)).toBeInTheDocument();
    expect(screen.getByTestId(`${selectors.layout.shell}-main`)).toBeInTheDocument();
    expect(screen.getByTestId(selectors.app.title)).toBeInTheDocument();
  });

  it("keeps locale controls on Settings instead of the top bar", async () => {
    renderShell(["/settings"]);
    await screen.findByTestId(selectors.settingsPage.localeOption({ code: "en" }));
    expect(screen.queryByTestId(selectors.locale.switcher)).not.toBeInTheDocument();
    expect(screen.getByTestId(selectors.settingsPage.localeOption({ code: "en" }))).toBeInTheDocument();
    expect(screen.getByTestId(selectors.settingsPage.localeOption({ code: "ja" }))).toBeInTheDocument();
    expect(screen.getByTestId(selectors.settingsPage.localeOption({ code: "ar" }))).toBeInTheDocument();
  });

  it("keeps every destination reachable and limits phone tabs to the primary destinations", async () => {
    renderShell();
    await screen.findByTestId(selectors.layout.sidebarLink({ key: "fleet" }));
    for (const { key } of NAV_ITEMS) {
      expect(screen.getByTestId(selectors.layout.sidebarLink({ key }))).toBeInTheDocument();
    }
    for (const key of ["fleet", "explorer", "evidence", "studio"] as const) {
      expect(screen.getByTestId(`${selectors.layout.sidebarLink({ key })}-tab`)).toBeInTheDocument();
    }
    for (const key of ["findings", "settings"] as const) {
      expect(screen.queryByTestId(`${selectors.layout.sidebarLink({ key })}-tab`)).not.toBeInTheDocument();
    }
    await userEvent.click(screen.getByTestId(`${selectors.layout.shell}-menu`));
    const menu = screen.getByTestId(`${selectors.layout.shell}-menu-panel`);
    expect(within(menu).getByTestId(selectors.layout.sidebarLink({ key: "findings" }))).toHaveAttribute("href", "/findings");
    expect(within(menu).getByTestId(selectors.layout.sidebarLink({ key: "settings" }))).toHaveAttribute("href", "/settings");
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
    expect((await screen.findAllByText(en.layout.nav.fleet)).length).toBeGreaterThan(0);
    expect(document.documentElement.lang).toBe("en");
    expect(document.documentElement.dir).toBe("ltr");
  });

  it("switches to Japanese when the 日本語 toggle is clicked", async () => {
    const user = userEvent.setup();
    renderShell(["/settings"]);
    await user.click(screen.getByTestId(selectors.settingsPage.localeOption({ code: "ja" })));

    await waitFor(() => {
      expect(screen.getAllByText(ja.layout.nav.fleet).length).toBeGreaterThan(0);
    });
    expect(document.documentElement.lang).toBe("ja");
  });

  it("flips <html dir> to rtl when an RTL locale (ar) is chosen", async () => {
    const user = userEvent.setup();
    renderShell(["/settings"]);
    await user.click(screen.getByTestId(selectors.settingsPage.localeOption({ code: "ar" })));

    await waitFor(() => {
      expect(document.documentElement.dir).toBe("rtl");
      expect(screen.getAllByText(ar.layout.nav.fleet).length).toBeGreaterThan(0);
    });
  });
});
