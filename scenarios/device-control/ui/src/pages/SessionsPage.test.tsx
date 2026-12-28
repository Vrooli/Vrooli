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
  runtime: {
    variant: "primary",
    observation_preference: "semantic-first",
    planning_mode: "automatic",
    inference_profile: "local-only",
  },
  steering: [{ instruction: "Use dark mode", at: "2026-12-23T12:00:00Z" }],
  action_history: [],
  runs: [],
  events: [
    { sequence: 1, at: "2026-12-23T12:00:00Z", type: "created", detail: { goal: "Verify durable session" } },
  ],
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
      if (path.endsWith("/runtime") && method === "POST") {
        const request = body as {
          variant: string;
          observation_preference?: string;
          planning_mode?: string;
          inference_profile?: string;
          expected_revision: number;
        };
        const previous = current.runtime;
        current = {
          ...current,
          revision: current.revision + 1,
          runtime: {
            variant: request.variant,
            observation_preference: request.observation_preference,
            planning_mode: request.planning_mode,
            inference_profile: request.inference_profile,
          },
          events: [
            ...(current.events ?? []),
            {
              sequence: (current.events?.length ?? 0) + 1,
              at: "2026-12-23T12:04:00Z",
              type: "runtime_switched",
              detail: { from: previous, to: request },
            },
          ],
        };
        return Promise.resolve(Response.json({ session: current }));
      }
      if (path.endsWith("/steer")) {
        const instruction = (body as { instruction?: string } | undefined)?.instruction ?? "";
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
      if (path.endsWith("/skills") && method === "GET") {
        return Promise.resolve(
          Response.json({
            session_id: current.id,
            revision: current.revision,
            device_id: current.device_id,
            transport: "local",
            catalog_version: 1,
            skills: [
              {
                id: "settle",
                name: "Settle",
                description: "Wait a bounded interval.",
                category: "timing",
                tags: ["wait"],
                parameters: [
                  { name: "settle_ms", type: "integer", default: 250, minimum: 0, maximum: 120000 },
                  { name: "count", type: "integer", default: 1, minimum: 1, maximum: 32 },
                ],
                steps: [{ kind: "wait", arguments: { settle_ms: "${settle_ms}" }, repeat: "${count}" }],
                applicable: true,
              },
              {
                id: "open-settings",
                name: "Open Android settings",
                description: "Open one bounded settings destination.",
                parameters: [
                  {
                    name: "section",
                    type: "string",
                    required: true,
                    enum: ["wifi", "display"],
                  },
                ],
                steps: [{ kind: "settings-open", target: "${section}" }],
                applicable: true,
              },
              {
                id: "toggle-flag",
                name: "Toggle flag",
                description: "Exercise a declared boolean parameter.",
                parameters: [{ name: "flag", type: "boolean", default: false }],
                steps: [{ kind: "wait" }],
                applicable: true,
              },
              {
                id: "launch-app",
                name: "Launch application",
                description: "Launch one exact package.",
                parameters: [{ name: "package", type: "string", required: true }],
                steps: [{ kind: "launch", target: "${package}" }],
                applicable: false,
                gaps: ["launch: foreground readback unavailable"],
              },
            ],
          }),
        );
      }
      if (path.endsWith("/follow") && method === "GET") {
        const events = [
          {
            modality: "selection",
            kind: "selection",
            device_id: current.device_id,
            observed_at: "2026-12-23T12:05:00Z",
            data: { modalities: ["state", "semantics"] },
          },
          {
            modality: "state",
            kind: "snapshot",
            device_id: current.device_id,
            transport: "local",
            observed_at: "2026-12-23T12:05:01Z",
            data: { foreground_package: "com.example.app" },
          },
          {
            modality: "selection",
            kind: "selection",
            device_id: current.device_id,
            observed_at: "2026-12-23T12:05:02Z",
            data: { modalities: ["state", "logs"] },
          },
          {
            modality: "logs",
            kind: "snapshot",
            device_id: current.device_id,
            transport: "local",
            observed_at: "2026-12-23T12:05:03Z",
            data: { lines: ["boot done"] },
          },
        ];
        const encoder = new TextEncoder();
        const body = new ReadableStream({
          start(controller) {
            for (const event of events) {
              controller.enqueue(encoder.encode(`data: ${JSON.stringify(event)}\n\n`));
            }
            controller.close();
          },
        });
        return Promise.resolve(
          new Response(body, {
            status: 200,
            headers: { "Content-Type": "text/event-stream" },
          }),
        );
      }
      if (path.endsWith("/skill") && method === "POST") {
        const request = body as { skill: string; arguments: Record<string, unknown>; expected_revision: number };
        current = { ...current, revision: current.revision + 1 };
        return Promise.resolve(
          Response.json({
            session: current,
            outcomes: [
              {
                index: 0,
                kind: "skill:" + request.skill,
                status: "passed",
                at: "2026-12-23T12:04:00Z",
              },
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
    expect(screen.getByText(/Use dark mode/)).toBeVisible();

    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: new RegExp(tr(labels.observe)) }));
    await waitFor(() => {
      expect(calls.some((call) => call.url.endsWith("/observe") && call.method === "POST")).toBe(true);
    });
    const observation = (await screen.findByRole("heading", { name: tr(labels.observation) })).closest("div");
    expect(observation).not.toBeNull();
    expect(within(observation as HTMLElement).getByText(/state/)).toBeVisible();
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

  it("renders the declared skill catalog and executes typed schema-generated arguments", async () => {
    const calls = setupFetch();
    renderWithProviders(<SessionsPage />);

    expect(await screen.findByRole("heading", { name: tr(labels.skillsTitle) })).toBeVisible();
    expect(
      await screen.findByText(tr(labels.skillsSummary, { applicable: 3, total: 4, version: 1 })),
    ).toBeVisible();

    const settleCard = (await screen.findByText(/^Settle$/)).closest("article");
    expect(settleCard).not.toBeNull();
    const settleMs = within(settleCard as HTMLElement).getByRole("spinbutton", { name: /settle_ms/ });
    const count = within(settleCard as HTMLElement).getByRole("spinbutton", { name: /count/ });
    const user = userEvent.setup();
    await user.clear(settleMs);
    await user.type(settleMs, "5");
    await user.clear(count);
    await user.type(count, "2");
    await user.click(within(settleCard as HTMLElement).getByRole("button", { name: new RegExp(tr(labels.skillRun)) }));
    await waitFor(() => {
      const run = calls.find((call) => call.url.endsWith("/skill"));
      expect(run?.body).toEqual({
        skill: "settle",
        arguments: { settle_ms: 5, count: 2 },
        expected_revision: 4,
      });
    });
    expect(await screen.findByText(/0: skill:settle — passed/)).toBeVisible();

    const settingsCard = (await screen.findByText(/Open Android settings/)).closest("article");
    expect(settingsCard).not.toBeNull();
    const settingsRun = within(settingsCard as HTMLElement).getByRole("button", {
      name: new RegExp(tr(labels.skillRun)),
    });
    expect(settingsRun).toBeDisabled();
    await user.selectOptions(
      within(settingsCard as HTMLElement).getByRole("combobox", { name: /section/ }),
      "wifi",
    );
    expect(settingsRun).toBeEnabled();
    await user.click(settingsRun);
    await waitFor(() => {
      const runs = calls.filter((call) => call.url.endsWith("/skill"));
      expect(runs[1]?.body).toEqual({
        skill: "open-settings",
        arguments: { section: "wifi" },
        expected_revision: 5,
      });
    });

    const toggleCard = (await screen.findByText(/Toggle flag/)).closest("article");
    expect(toggleCard).not.toBeNull();
    await user.click(within(toggleCard as HTMLElement).getByRole("checkbox", { name: /flag/ }));
    await user.click(
      within(toggleCard as HTMLElement).getByRole("button", { name: new RegExp(tr(labels.skillRun)) }),
    );
    await waitFor(() => {
      const runs = calls.filter((call) => call.url.endsWith("/skill"));
      expect(runs[2]?.body).toEqual({
        skill: "toggle-flag",
        arguments: { flag: true },
        expected_revision: 6,
      });
    });

    const unavailable = (await screen.findByText(/Launch application/)).closest("article");
    expect(unavailable).not.toBeNull();
    expect(
      within(unavailable as HTMLElement).getByText(/launch: foreground readback unavailable/),
    ).toBeVisible();
    expect(within(unavailable as HTMLElement).queryByRole("button")).toBeNull();
  });

  it("streams selected live observation modalities on one follow connection", async () => {
    const calls = setupFetch();
    renderWithProviders(<SessionsPage />);

    expect(await screen.findByRole("heading", { name: session.goal })).toBeVisible();
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: new RegExp(tr(labels.follow)) }));

    await waitFor(() => {
      const follow = calls.find((call) => new URL(call.url, window.location.origin).pathname.endsWith("/follow"));
      expect(follow).toBeDefined();
      const url = new URL(follow!.url, window.location.origin);
      expect(url.searchParams.getAll("modality")).toEqual(["state", "semantics"]);
    });

    const section = screen.getByRole("heading", { name: tr(labels.followTitle) }).closest("section");
    expect(section).not.toBeNull();
    await waitFor(() => {
      expect(within(section as HTMLElement).getByText(/boot done/)).not.toBeNull();
      expect(within(section as HTMLElement).getByText(/com.example.app/)).not.toBeNull();
    });
    expect(within(section as HTMLElement).getAllByText(/selection/).length).toBeGreaterThan(0);
  });

  it("switches the session runtime at the current revision and shows the event", async () => {
    const calls = setupFetch();
    renderWithProviders(<SessionsPage />);

    expect(await screen.findByRole("heading", { name: session.goal })).toBeVisible();
    const user = userEvent.setup();
    const variant = screen.getByLabelText(tr(labels.runtimeVariant));
    await user.clear(variant);
    await user.type(variant, "alternate");
    await user.selectOptions(screen.getByLabelText(tr(labels.runtimeObservation)), "image-first");
    await user.selectOptions(screen.getByLabelText(tr(labels.runtimePlanning)), "direct");
    await user.selectOptions(screen.getByLabelText(tr(labels.runtimeProfile)), "local-first");
    await user.click(screen.getByRole("button", { name: tr(labels.runtimeSwitch) }));

    await waitFor(() => {
      const request = calls.find((call) => call.url.endsWith("/runtime"));
      expect(request?.body).toEqual({
        variant: "alternate",
        observation_preference: "image-first",
        planning_mode: "direct",
        inference_profile: "local-first",
        expected_revision: 4,
      });
    });
    expect(
      await screen.findByText(
        tr(labels.runtimeCurrent, {
          variant: "alternate",
          preference: "image-first",
          mode: "direct",
          profile: "local-first",
        }),
      ),
    ).toBeVisible();
    const events = screen.getByText(tr(labels.eventsTitle, { count: 2 })).closest("details");
    expect(events).not.toBeNull();
    expect(within(events as HTMLElement).getByText(/runtime_switched/)).not.toBeNull();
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
