import { transferableAbortController } from "node:util";
/**
 * Routing smoke — for each canonical path the matching page selector is in the
 * document. Page-internal behaviour is exercised in per-page tests; this
 * file's job is to assert the router config. Add one case per route you add.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen } from "@testing-library/react";

import { renderWithProviders } from "../test-utils";
import { selectors } from "../consts/selectors";
import { AppRouter, TestAppRouter } from "./routes";

describe("AppRouter", () => {
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it("opens Library with the three V5 destinations", () => {
    renderWithProviders(<TestAppRouter initialEntries={["/"]} />, {
      withoutRouter: true,
    });
    const banner = screen.getByRole("banner");
    expect(banner.querySelector('[aria-current="page"]')).toHaveTextContent(
      "studioNav.library",
    );
    expect(banner.querySelectorAll(".nav")).toHaveLength(3);
  });

  it("renders the settings page at /settings", () => {
    renderWithProviders(<TestAppRouter initialEntries={["/settings"]} />, {
      withoutRouter: true,
    });
    expect(
      screen.getByRole("banner").querySelector('[aria-current="page"]'),
    ).toHaveTextContent("studioNav.settings");
  });

  it("renders the job readiness workbench at /jobs", async () => {
    vi.stubGlobal("AbortController", transferableAbortController().constructor);
    vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
      const path = input instanceof Request ? input.url : input.toString();
      const data = path.includes("/openings")
        ? { openings: [] }
        : path.includes("/facts")
          ? { facts: [] }
          : path.includes("/resumes")
            ? { resumes: [] }
            : { cover_letters: [] };
      return Promise.resolve(Response.json(data));
    });
    renderWithProviders(<TestAppRouter initialEntries={["/jobs"]} />, {
      withoutRouter: true,
    });
    expect(await screen.findByTestId(selectors.pages.jobs)).toBeInTheDocument();
  });

  it.each(["/styles/style-1", "/sessions/session-1"])(
    "renders dynamic operator surfaces at %s",
    (path) => {
      renderWithProviders(<TestAppRouter initialEntries={[path]} />, {
        withoutRouter: true,
      });
      expect(
        screen.getByTestId(
          path.startsWith("/styles")
            ? selectors.pages.styles
            : selectors.pages.variation,
        ),
      ).toBeInTheDocument();
    },
  );

  it("mounts the production browser router", () => {
    renderWithProviders(<AppRouter />, { withoutRouter: true });
    const banner = screen.getByRole("banner");
    expect(banner.querySelector('[aria-current="page"]')).toHaveTextContent(
      "studioNav.library",
    );
    expect(banner.querySelectorAll(".nav")).toHaveLength(3);
  });
});
