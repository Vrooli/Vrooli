/**
 * Routing smoke — for each canonical path the matching page selector is in the
 * document. Page-internal behaviour is exercised in per-page tests; this
 * file's job is to assert the router config. Add one case per route you add.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen } from "@testing-library/react";

import { renderWithProviders } from "../test-utils";
import { selectors } from "../consts/selectors";
import { TestAppRouter } from "./routes";

// The settings route mounts the library notification card, which loads its
// catalogue after render; shell and routing assertions do not depend on it.
vi.mock("@vrooli/react-component-library/AppNotificationSettings/1", () => ({ AppNotificationSettings: () => null }));


vi.mock("../features/review/ReviewWorkspace", () => ({ ReviewWorkspace: () => null, SignIn: () => null }));
vi.mock("../features/proofs/ProofLibrary", () => ({ ProofLibrary: () => null }));
vi.mock("../features/quality/QualityReview", () => ({ QualityReview: () => null }));

describe("AppRouter", () => {
  afterEach(() => {
    cleanup();
  });

  it("renders the dashboard at /", () => {
    renderWithProviders(<TestAppRouter initialEntries={["/"]} />, { withoutRouter: true });
    expect(screen.getByTestId(selectors.pages.dashboard)).toBeInTheDocument();
  });

  it("renders the proof library at /proofs", () => {
    renderWithProviders(<TestAppRouter initialEntries={["/proofs"]} />, { withoutRouter: true });
    expect(screen.getByTestId(selectors.pages.proofs)).toBeInTheDocument();
  });

  it("renders the quality review workspace at /review", () => {
    renderWithProviders(<TestAppRouter initialEntries={["/review"]} />, { withoutRouter: true });
    expect(screen.getByTestId(selectors.pages.review)).toBeInTheDocument();
  });

  // EXAMPLE-DOMAIN:notes START
  it("renders the notes page at /notes", () => {
    renderWithProviders(<TestAppRouter initialEntries={["/notes"]} />, { withoutRouter: true });
    expect(screen.getByTestId(selectors.pages.notes)).toBeInTheDocument();
  });
  // EXAMPLE-DOMAIN:notes END

  it("renders the settings page at /settings", () => {
    renderWithProviders(<TestAppRouter initialEntries={["/settings"]} />, { withoutRouter: true });
    expect(screen.getByTestId(selectors.pages.settings)).toBeInTheDocument();
  });
});
