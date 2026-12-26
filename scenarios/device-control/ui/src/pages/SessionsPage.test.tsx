import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanupTestProviders } from "@vrooli/api-base/testing";
import { cleanup, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { renderWithProviders } from "../test-utils";
import { i18n, setLocale } from "../i18n";
import { strings } from "../consts/strings";
import type { AgentSession } from "../api/agentSessions";
import SessionsPage from "./SessionsPage";

const labels = strings.pages.sessions;
const translate = i18n.t as unknown as (key: string, options?: Record<string, unknown>) => string;
const tr = (key: string, vars?: Record<string, string | number>) => translate(key, vars);

const session = {
  id: "session-1",
  owner: "operator",
  device_id: "host-desktop",
  goal: "Verify durable session",
  context: { platform: "linux" },
  modalities: ["state", "semantics"],
  state: "active",
  automation: true,
  revision: 4,
  steering: [{ instruction: "Use dark mode", at: "2026-12-23T12:00:00Z" }],
  action_history: [],
  runs: [],
  events: [],
  created_at: "2026-12-23T12:00:00Z",
  updated_at: "2026-12-23T12:00:00Z",
};

function setupFetch() {
  const calls: Array<{ url: string; method: string; body?: unknown }> = [];
  let current: AgentSession = { ...session };
  vi.stubGlobal(
    "fetch",
    vi.fn((url: unknown, init: RequestInit = {}) => {
      const path = new URL(String(url), window.location.origin).pathname;
      const method = init.method ?? "GET";
      const body = typeof init.body === "string" ? JSON.parse(init.body) : undefined;
      calls.push({ url: String(url), method, body });
      if (path === "/api/v1/agent-sessions" && method === "GET") {
        return Promise.resolve(Response.json({ sessions: [current] }));
      }
      if (path.endsWith("/observe")) {
        const observation = {
          session_id: current.id,
          observed_at: "2026-12-23T12:01:00Z",
          modalities: [
            { modality: "state", status: "available", data: { foreground_package: "com.example.app" } },
          ],
        };
        current = { ...current, revision: current.revision + 1, last_observation: observation };
        return Promise.resolve(Response.json({ observation, session: current }));
      }
      if (path.endsWith("/steer")) {
        const instruction = String((body as { instruction?: string } | undefined)?.instruction ?? "");
        current = {
          ...current,
          revision: current.revision + 1,
          steering: [...(current.steering ?? []), { instruction, at: "2026-12-23T12:02:00Z" }],
        };
        return Promise.resolve(Response.json({ session: current }));
      }
      if (path.endsWith("/act")) {
        current = { ...current, revision: current.revision + 2 };
        return Promise.resolve(
          Response.json({
            session: current,
            outcomes: [
              { index: 0, kind: "wait", status: "passed", at: "2026-12-23T12:03:00Z" },
            ],
          }),
        );
      }
      return Promise.resolve(Response.json({ code: "not_found" }, { status: 404 }));
    }),
  );
  return calls;
}

describe("Sessions page", () => {
  beforeEach(async () => {
    await setLocale("en");
  });
  afterEach(() => {
    cleanup();
    cleanupTestProviders();
    vi.unstubAllGlobals();
  });

  it("lists a session and observes, steers and acts with the current revision", async () => {
    const calls = setupFetch();
    renderWithProviders(<SessionsPage />);

    expect(await screen.findByRole("heading", { name: tr(labels.title) })).toBeVisible();
    expect(await screen.findByRole("heading", { name: session.goal })).toBeVisible();
    expect(screen.getByText(/host-desktop · active · r4/)).toBeVisible();
    expect(screen.getByText("Use dark mode")).toBeVisible();

    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: new RegExp(tr(labels.observe)) }));
    await waitFor(() => {
      expect(calls.some((call) => call.url.endsWith("/observe") && call.method === "POST")).toBe(true);
    });
    const observation = (await screen.findByRole("heading", { name: tr(labels.observation) })).closest("div");
    expect(observation).not.toBeNull();
    expect(within(observation as HTMLElement).getByText("state")).toBeVisible();
    expect(within(observation as HTMLElement).getByText(/available/)).toBeVisible();

    const steerSection = screen.getByLabelText(tr(labels.steering));
    await user.type(steerSection, "Also verify");
    await user.click(screen.getByRole("button", { name: new RegExp(tr(labels.steer)) }));
    await waitFor(() => {
      const steer = calls.find((call) => call.url.endsWith("/steer"));
      expect(steer?.body).toMatchObject({ instruction: "Also verify", replace_goal: false });
    });

    await user.click(screen.getByRole("button", { name: tr(labels.act) }));
    await waitFor(() => {
      const act = calls.find((call) => call.url.endsWith("/act"));
      expect(act?.body).toMatchObject({
        actions: [{ kind: "wait" }],
        expected_revision: expect.any(Number),
      });
    });
    expect(await screen.findByText(/0: wait — passed/)).toBeVisible();
  });

  it("renders an honest empty state", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(() => Promise.resolve(Response.json({ sessions: [] }))),
    );
    renderWithProviders(<SessionsPage />);
    expect(await screen.findByText(tr(labels.empty))).toBeVisible();
    const create = screen.getByRole("button", { name: tr(labels.create) });
    expect(create).toBeDisabled();
    expect(within(screen.getByTestId("page-sessions")).getByText(tr(labels.createTitle))).toBeVisible();
  });
});
