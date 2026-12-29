import { beforeEach } from "vitest";
import { setLocale } from "../i18n";
import { cleanup, screen } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";

import index from "../../../experience/index.json";
import { TestAppRouter } from "../app/routes";
import { renderWithProviders } from "../test-utils";

beforeEach(() => setLocale("en"));
const pages = import.meta.glob("../../../experience/pages/*.json", {
  eager: true,
  import: "default",
});

const destinations = [
  "overview",
  "apps",
  "devices",
  "activity",
  "connections",
  "diagnostics",
  "settings",
];

afterEach(cleanup);

it.each(destinations)(
  "[REQ:DASH-001] opens the documented %s destination",
  (id) => {
    const entry = index.pages.find((page) => page.id === id);
    if (!entry) throw new Error("Missing experience entry for " + id);
    const route = id === "overview" ? "/" : "/" + id;
    expect(pages["../../../experience/" + entry.path]).toMatchObject({
      page: { id, routes: [route] },
      bindings: {
        elements: { page: { testid: "page-" + id } },
        regions: {
          [id + "-results"]: {
            selector: '[data-experience-surface="' + id + '-results"]',
          },
        },
      },
    });
    renderWithProviders(<TestAppRouter initialEntries={[route]} />, {
      withoutRouter: true,
    });
    const region = screen.getByRole("region", { name: entry.title });
    expect(region).toHaveAttribute("data-testid", "page-" + id);
    expect(region).toHaveAttribute("data-experience-surface", id + "-results");
  },
);

it.each(index.pages)(
  "keeps a live route distinct from a deterministic state fixture for $id",
  (entry) => {
    const spec = pages["../../../experience/" + entry.path] as {
      page: { routes: string[] };
      states: { id: string; setup?: { route?: string } }[];
    };
    for (const state of spec.states) {
      if (state.id === "default" || !state.setup) continue;
      // Reloading the same route cannot force a failed request, a pending
      // mutation or an empty inventory. Those transitions need a fixture.
      expect(state.setup, state.id).not.toEqual({ route: spec.page.routes[0] });
    }
  },
);
