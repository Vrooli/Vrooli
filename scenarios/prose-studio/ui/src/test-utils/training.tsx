import { renderWithProviders } from "./index";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, expect, vi } from "vitest";
import { setLocale } from "../i18n";
import en from "../i18n/locales/en.json";
import { Training } from "../v5/training";
export const corpus = {
  id: "private-id",
  name: "Field letters",
  kind: "Essay",
  train: 1,
  exclude: 1,
  holdout: 1,
  revision: 4,
  total: 3,
  art: 1,
  jobs: ["alpha"],
  archived: false,
};
export const sample = {
  id: "s-1",
  sourceKind: "manual",
  title: "At the gate",
  text: "We went outside.",
  use: "exclude",
  rights: "unknown",
  localInference: false,
  archived: false,
};
export const plan = {
  job_id: "alpha",
  plan_sha256: "b".repeat(64),
  invocations: [{ engine: "local", args: ["--base", "example"] }],
};
export const run = vi.fn();
function isHandler(
  value: unknown,
): value is (query: URLSearchParams, method: string) => unknown {
  return typeof value === "function";
}
export function open(view: string, extra: Record<string, unknown> = {}) {
  const responses: Record<string, unknown> = {
    "/api/v1/settings/defaults": {
      trainingTarget: "local",
      trainingReview: "manual",
    },
    "/api/v1/studio/projects": { projects: [] },
    corpora: { items: [corpus], total: 1 },
    "corpora/private-id": corpus,
    "corpora/private-id/samples": { items: [sample], total: 1 },
    "corpora/private-id/check": { ready: true, issues: [] },
    readiness: {
      bases: [{ id: "base", model: "Example" }],
      ready: true,
      issues: [],
    },
    recipes: { items: [{ id: "lora-sft", name: "LoRA", available: true }] },
    "jobs/run": plan,
    "jobs/alpha": { state: "queued" },
    ...extra,
  };
  vi.stubGlobal(
    "fetch",
    vi.fn((input: string, init: RequestInit = {}) => {
      const key =
        new URL(input, "http://test").pathname
          .split("/models/")
          .at(-1)
          ?.split("?")[0] ?? "";
      if (init.method && init.method !== "GET")
        run(
          key,
          JSON.parse(typeof init.body === "string" ? init.body : "{}"),
          init.headers,
        );
      const reply = responses[key];
      const data: unknown = isHandler(reply)
        ? reply(
            new URL(input, "http://test").searchParams,
            init.method ?? "GET",
          )
        : reply;
      return Promise.resolve(
        data instanceof Response ? data : Response.json(data ?? {}),
      );
    }),
  );
  renderWithProviders(
    <Routes>
      <Route path="/training/*" element={<Training />} />
    </Routes>,
    { initialEntries: ["/training" + view] },
  );
}
beforeEach(async () => {
  await setLocale("en");
  run.mockClear();
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});
export const t = en.studioTraining;
export const base = "corpora/private-id";
export const samples = base + "/samples";
export const button = (name: string | RegExp) =>
  screen.findByRole("button", { name });
export async function press(name: string | RegExp) {
  const target = await button(name);
  await waitFor(() => expect(target).toBeEnabled());
  fireEvent.click(target);
}
export function enter(label: string | RegExp, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
}
