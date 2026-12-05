import { describe, it, expect, vi, beforeAll, beforeEach, afterEach } from "vitest";
import { cleanup, screen, act, fireEvent } from "@testing-library/react";
import { useEffect } from "react";
import { MemoryRouter, Route, Routes, useOutletContext } from "react-router-dom";

import { renderWithProviders } from "../test-utils";
import { strings } from "../consts/strings";
import { AppShell, type AppNavigationGuard } from "./AppShell";
import { PreferencesProvider } from "../hooks/usePreferences";

vi.mock("../api/health", () => ({
  fetchHealth: vi.fn(),
}));

vi.mock("../api/healthStatus", () => ({
  getProviderHealth: vi.fn(),
}));

import { fetchHealth } from "../api/health";
import { getProviderHealth } from "../api/healthStatus";

// jsdom doesn't implement window.matchMedia — PreferencesProvider needs it
beforeAll(() => {
  Object.defineProperty(window, "matchMedia", {
    writable: true,
    value: vi.fn().mockReturnValue({
      matches: false,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }),
  });
});

const routerFuture = { v7_startTransition: true, v7_relativeSplatPath: true } as const;

beforeEach(() => {
  vi.mocked(fetchHealth).mockImplementation(() => new Promise(() => {}));
  vi.mocked(getProviderHealth).mockImplementation(() => new Promise(() => {}));
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

function renderShell(initialPath = "/") {
  return renderWithProviders(
    <MemoryRouter initialEntries={[initialPath]} future={routerFuture}>
      <PreferencesProvider>
        <AppShell />
      </PreferencesProvider>
    </MemoryRouter>,
    { withoutRouter: true },
  );
}

describe("AppShell", () => {
  it("keeps a guarded page mounted while it saves and permits an explicit retry", async () => {
    const block = vi.fn().mockReturnValueOnce(true).mockReturnValue(false);
    const releasePreview = vi.fn(() => false);
    function RecordingPage() {
      const guard = useOutletContext<AppNavigationGuard>();
      useEffect(() => guard.registerBeforePageChange(block), [guard]);
      useEffect(() => guard.registerBeforePageChange(releasePreview), [guard]);
      return <p>Recording page</p>;
    }
    renderWithProviders(
      <MemoryRouter future={routerFuture}>
        <PreferencesProvider>
          <Routes>
            <Route element={<AppShell />}>
              <Route index element={<RecordingPage />} />
              <Route path="diagnostics" element={<p>Destination page</p>} />
            </Route>
          </Routes>
        </PreferencesProvider>
      </MemoryRouter>,
      { withoutRouter: true },
    );
    const choose = (name: string) => {
      fireEvent.click(screen.getByTestId("audio-tools-app-shell-menu"));
      fireEvent.click(screen.getByRole("link", { name }));
    };
    choose(strings.nav.overview);
    expect(block).not.toHaveBeenCalled();
    choose(strings.nav.diagnostics);
    expect(screen.getByText("Recording page")).toBeInTheDocument();
    expect(block).toHaveBeenCalledOnce();
    expect(releasePreview).toHaveBeenCalledOnce();

    choose(strings.nav.diagnostics);
    expect(await screen.findByText("Destination page")).toBeInTheDocument();
    expect(releasePreview).toHaveBeenCalledTimes(2);
  });

  it("renders the main content area", () => {
    renderShell();
    expect(screen.getByRole("main", { name: strings.shell.mainContent })).toBeInTheDocument();
  });

  it("renders the primary nav (sidebar)", () => {
    renderShell();
    expect(screen.getByTestId("audio-tools-app-shell-sidebar")).toBeInTheDocument();
  });

  it("renders the top bar header", () => {
    renderShell();
    expect(screen.getByRole("banner")).toBeInTheDocument();
  });

  it("renders the settings button in the top bar", () => {
    renderShell();
    expect(screen.getByRole("button", { name: strings.shell.openSettings })).toBeInTheDocument();
  });

  it("opens settings drawer when settings button is clicked", async () => {
    renderShell();
    act(() => {
      fireEvent.click(screen.getByRole("button", { name: strings.shell.openSettings }));
    });
    expect(await screen.findByRole("dialog")).toBeInTheDocument();
  });

  it("closes settings drawer when Escape is pressed while open", async () => {
    renderShell();
    act(() => {
      fireEvent.click(screen.getByRole("button", { name: strings.shell.openSettings }));
    });
    expect(await screen.findByRole("dialog")).toBeInTheDocument();
    act(() => {
      window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    });
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("toggles settings drawer with Ctrl+, keyboard shortcut", async () => {
    renderShell();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    act(() => {
      window.dispatchEvent(new KeyboardEvent("keydown", { key: ",", ctrlKey: true, bubbles: true }));
    });
    expect(await screen.findByRole("dialog")).toBeInTheDocument();
    act(() => {
      window.dispatchEvent(new KeyboardEvent("keydown", { key: ",", ctrlKey: true, bubbles: true }));
    });
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });
});
