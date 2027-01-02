import { act, fireEvent, render, screen } from "@testing-library/react";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  THEME_ATTRIBUTE,
  THEME_STORAGE_KEY,
  ThemeProvider,
  useTheme,
} from "../../../../foundations/ThemeProvider/versions/1.0.0-draft.1/ThemeProvider";

const baseStyles = readFileSync(
  resolve(
    process.cwd(),
    "../library/foundations/BaseStyles/versions/1.3.5/BaseStyles.ts",
  ),
  "utf8",
);
const originalMatchMedia = window.matchMedia;
let prefersDark = false;
let mediaListeners = new Set<(event: MediaQueryListEvent) => void>();

function installMatchMedia() {
  mediaListeners = new Set();
  window.matchMedia = vi.fn((query: string) => ({
    get matches() {
      return query === "(prefers-color-scheme: dark)" && prefersDark;
    },
    media: query,
    onchange: null,
    addEventListener: (
      _type: string,
      listener: EventListenerOrEventListenerObject,
    ) => {
      if (typeof listener === "function")
        mediaListeners.add(listener as (event: MediaQueryListEvent) => void);
    },
    removeEventListener: (
      _type: string,
      listener: EventListenerOrEventListenerObject,
    ) => {
      if (typeof listener === "function")
        mediaListeners.delete(listener as (event: MediaQueryListEvent) => void);
    },
    dispatchEvent: vi.fn(),
  })) as unknown as typeof window.matchMedia;
}

function changeSystemPreference(dark: boolean) {
  prefersDark = dark;
  act(() => {
    mediaListeners.forEach((listener) =>
      listener({ matches: dark } as MediaQueryListEvent),
    );
  });
}

function ThemeControls() {
  const { mode, resolvedTheme, setMode } = useTheme();
  return (
    <div>
      <output data-testid="theme-state">
        {mode}:{resolvedTheme}
      </output>
      <button onClick={() => setMode("light")}>Light</button>
      <button onClick={() => setMode("dark")}>Dark</button>
      <button onClick={() => setMode("system")}>System</button>
    </div>
  );
}

function renderTheme(defaultMode: "light" | "dark" | "system" = "system") {
  return render(
    <ThemeProvider defaultMode={defaultMode}>
      <ThemeControls />
    </ThemeProvider>,
  );
}

function expectResolvedTheme(theme: "light" | "dark") {
  expect(screen.getByTestId("theme-state")).toHaveTextContent(
    new RegExp(`:${theme}$`),
  );
  expect(document.documentElement.getAttribute(THEME_ATTRIBUTE)).toBe(theme);
}

describe("ThemeProvider", () => {
  beforeEach(() => {
    localStorage.clear();
    document.documentElement.removeAttribute(THEME_ATTRIBUTE);
    prefersDark = false;
    installMatchMedia();
  });

  afterEach(() => {
    window.matchMedia = originalMatchMedia;
    localStorage.clear();
    document.documentElement.removeAttribute(THEME_ATTRIBUTE);
  });

  it("writes light and dark modes through the token source's one theme attribute", () => {
    expect(baseStyles).toContain(`:root[${THEME_ATTRIBUTE}="dark"]`);
    renderTheme("light");
    expectResolvedTheme("light");
    fireEvent.click(screen.getByRole("button", { name: "Dark" }));
    expectResolvedTheme("dark");
    expect(
      Array.from(document.documentElement.attributes).filter((attribute) =>
        attribute.name.startsWith("data-"),
      ),
    ).toEqual([
      expect.objectContaining({ name: THEME_ATTRIBUTE, value: "dark" }),
    ]);
  });

  it("resolves system mode from the current preference and follows preference changes", () => {
    prefersDark = true;
    renderTheme();
    expectResolvedTheme("dark");
    changeSystemPreference(false);
    expectResolvedTheme("light");
    changeSystemPreference(true);
    expectResolvedTheme("dark");
  });

  it("reloads the persisted selection", () => {
    const firstMount = renderTheme();
    fireEvent.click(screen.getByRole("button", { name: "Dark" }));
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe("dark");
    firstMount.unmount();

    renderTheme();
    expect(screen.getByTestId("theme-state")).toHaveTextContent("dark:dark");
    expect(document.documentElement.getAttribute(THEME_ATTRIBUTE)).toBe("dark");
  });
});
