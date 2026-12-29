/**
 * Routing smoke — for each canonical path the matching page selector is in the
 * document. Page-internal behaviour is exercised in per-feature tests; this
 * file's job is to assert the router config wires every surface.
 */
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, screen } from "@testing-library/react";

import { renderWithProviders } from "../test-utils";
import { selectors } from "../consts/selectors";
import { TestAppRouter } from "./routes";

const renderAt = (path: string) =>
  renderWithProviders(<TestAppRouter initialEntries={[path]} />, {
    withoutRouter: true,
  });

describe("AppRouter", () => {
  afterEach(() => {
    cleanup();
  });

  it("renders the advanced overview at /admin/overview", async () => {
    renderAt("/admin/overview");
    expect(
      await screen.findByTestId(selectors.pages.overview),
    ).toBeInTheDocument();
  });

  it("renders the exposure surface at /exposure", async () => {
    renderAt("/exposure");
    expect(
      await screen.findByTestId(selectors.pages.exposure),
    ).toBeInTheDocument();
  });

  it("renders the recovery surface at /recovery", async () => {
    renderAt("/recovery");
    expect(
      await screen.findByTestId(selectors.pages.recovery),
    ).toBeInTheDocument();
  });

  it("renders the metrics surface at /metrics", async () => {
    renderAt("/metrics");
    expect(
      await screen.findByTestId(selectors.pages.metrics),
    ).toBeInTheDocument();
  });

  it("renders the audit surface at /audit", async () => {
    renderAt("/audit");
    expect(
      await screen.findByTestId(selectors.pages.audit),
    ).toBeInTheDocument();
  });

  it("renders the drift surface at /drift", async () => {
    renderAt("/drift");
    expect(
      await screen.findByTestId(selectors.pages.drift),
    ).toBeInTheDocument();
  });

  it("renders the advanced settings page at /admin/settings", async () => {
    renderAt("/admin/settings");
    expect(
      await screen.findByTestId(selectors.pages.settings),
    ).toBeInTheDocument();
  });
});
