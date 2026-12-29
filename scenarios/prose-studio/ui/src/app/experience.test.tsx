import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import type { RouteObject, RouterProviderProps } from "react-router-dom";
import { expect, it } from "vitest";
import { TestAppRouter } from "./routes";
import manifest from "../consts/selectors.manifest.json";

function read(path: string): unknown {
  return JSON.parse(readFileSync(resolve(process.cwd(), "..", path), "utf8"));
}

type Page = {
  page: { id: string; routes: string[] };
  states: { id: string; setup?: { route?: string } }[];
  claims: { tier: string; elements: string[]; states: string[] }[];
  bindings: { elements: Record<string, { testid?: string }> };
};
const root = read("experience/index.json") as {
  pages: { path: string }[];
  journeys: { path: string }[];
};
const pages = root.pages.map((ref) => read("experience/" + ref.path) as Page);

it("maps each browser entry point to a page and keeps stable bindings in the selector registry", () => {
  const paths = pages.flatMap((p) => p.page.routes);
  const ids = new Set(Object.values(manifest.selectors).map((s) => s.testId));
  function check(route: RouteObject) {
    if (route.path || route.index)
      expect(paths).toContain("/" + (route.path ?? "").replace(/^\//, ""));
    route.children?.forEach(check);
  }
  const { router } = TestAppRouter({ initialEntries: ["/"] })
    .props as RouterProviderProps;
  try {
    router.routes.forEach(check);
  } finally {
    router.dispose();
  }
  for (const { bindings } of pages) {
    for (const binding of Object.values(bindings.elements)) {
      if (binding.testid) expect(ids.has(binding.testid)).toBe(true);
    }
  }
});

it("keeps every journey on the declared page and state", () => {
  for (const ref of root.journeys) {
    const { steps } = read("experience/" + ref.path) as {
      steps: { page: string; state: string }[];
    };
    for (const step of steps) {
      const page = pages.find((p) => p.page.id === step.page);
      expect(
        page?.states.map((s) => s.id),
        ref.path,
      ).toContain(step.state);
    }
  }
});

it("gives default and routed machine claims stable accessibility bindings", () => {
  for (const page of pages) {
    for (const state of page.states) {
      if (state.id !== "default" && !state.setup) continue;
      const path = state.setup?.route ?? page.page.routes[0];
      expect(path, page.page.id).not.toMatch(/[:*]/);
      for (const claim of page.claims) {
        if (claim.tier !== "machine" || !claim.states.includes(state.id))
          continue;
        for (const id of claim.elements) {
          expect(
            page.bindings.elements[id]?.testid,
            [page.page.id, state.id, id].join("/"),
          ).toBeTruthy();
        }
      }
    }
  }
});
