/**
 * Routing smoke — for each canonical path (`/`, `/settings`) the
 * matching page selector is in the document. Page-internal behaviour is
 * exercised in per-page tests; this file's job is to assert the router config.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, screen } from "@testing-library/react";

import { renderWithProviders } from "../test-utils";
import { selectors } from "../consts/selectors";
import { TestAppRouter } from "./routes";

vi.mock("../features/chat/ChatWorkspace", () => ({
  ChatWorkspace: () => <div data-testid="chat-workspace" />,
}));

vi.mock("../features/integrations/ModeIndicator", () => ({
  ModeIndicator: () => <div data-testid="integrations-mode-indicator" />,
}));

describe("AppRouter", () => {
  afterEach(() => {
    cleanup();
  });

  it("renders the dashboard at /", async () => {
    renderWithProviders(<TestAppRouter initialEntries={["/"]} />, { withoutRouter: true });
    expect(screen.getByTestId(selectors.pages.dashboard)).toBeInTheDocument();
    await act(() => new Promise(resolve => setTimeout(resolve, 0)));
  });

  it("renders the settings page at /settings", async () => {
    renderWithProviders(<TestAppRouter initialEntries={["/settings"]} />, { withoutRouter: true });
    expect(screen.getByTestId(selectors.pages.settings)).toBeInTheDocument();
    await act(() => new Promise(resolve => setTimeout(resolve, 0)));
  });
});
