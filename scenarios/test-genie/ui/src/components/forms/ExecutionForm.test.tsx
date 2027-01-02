import { beforeEach, describe, expect, it, vi } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders as render } from "../../test-utils";
import { ExecutionForm } from "./ExecutionForm";
import { initialExecutionForm, useUIStore } from "../../stores/uiStore";

const fetchMock = vi.fn();

vi.stubGlobal("fetch", fetchMock);

function renderExecutionForm(props?: { scenarioName?: string }) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <ExecutionForm
      scenarioOptions={[]}
      datalistId="execution-scenarios"
      scenarioName={props?.scenarioName}
    />,
    {
      withoutQueryClient: true,
      extraProviders: (children) => <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>,
    },
  );
}

describe("ExecutionForm", () => {
  beforeEach(() => {
    fetchMock.mockReset();
    useUIStore.setState({
      executionForm: { ...initialExecutionForm },
      executionFeedback: null
    });
  });

  it("announces the Run tests idle status through the form's accessible status region", () => {
    renderExecutionForm();

    const form = screen.getByRole("form", { name: "Run Test Genie execution" });
    expect(within(form).getByRole("status")).toHaveTextContent(/^Ready to run$/);
    expect(within(form).getByRole("button", { name: "Run tests" }).closest("[data-rcl-form-footer]")).toContainElement(within(form).getByRole("status"));
  });

  it("shows required overflow up front and keeps phase evidence one disclosure away", async () => {
    const user = userEvent.setup();
    fetchMock.mockResolvedValue(
      new Response(
        JSON.stringify({
          scenarioName: "demo",
          presetUsed: "quick",
          phases: [
            {
              name: "unit",
              description: "Runs unit tests",
              optional: false,
              estimatedDurationSeconds: 42,
              timeoutSeconds: 900,
              estimateSource: "scenario_history",
              estimateConfidence: "medium",
              estimateSampleSize: 6,
              policy: { resultGating: "gating" }
            },
            {
              name: "workflow",
              description: "Validates browser workflows via Workflow Health",
              optional: true,
              estimatedDurationSeconds: 900,
              timeoutSeconds: 900,
              estimateSource: "timeout_fallback",
              estimateConfidence: "low",
              estimateSampleSize: 0,
              selectionReasons: ["selected_after_required_overflow"]
            }
          ],
          omittedPhases: [{ name: "architecture", omissionReasons: ["omitted_budget_exceeded"] }],
          summary: {
            phaseCount: 2,
            budgetSeconds: 30,
            requiredEstimatedDurationSeconds: 42,
            budgetExceededByRequired: true,
            estimatedDurationSeconds: 942,
            timeoutSeconds: 1800
          },
          warnings: [
            "Phase 'browser' is globally disabled and was skipped by default."
          ]
        }),
        {
          status: 200,
          headers: { "Content-Type": "application/json" }
        }
      )
    );

    renderExecutionForm({ scenarioName: "demo" });

    await waitFor(() => {
      expect(screen.getByText("Execution preview")).toBeInTheDocument();
      expect(screen.getByText("15m 42s")).toBeInTheDocument();
    });

    expect(screen.getAllByText("Estimate:").length).toBeGreaterThan(0);
    expect(screen.getByText("Timeout budget:")).toBeInTheDocument();
    expect(screen.getByText("30m 0s")).toBeInTheDocument();
    expect(screen.getByText("Required phases alone are estimated at 42s against the 30s profile target.")).toBeVisible();
    expect(screen.getByText("Runs unit tests")).not.toBeVisible();
    await user.click(screen.getByText("2 selected · 1 omitted · 0 not applicable"));
    expect(screen.getByText("Runs unit tests")).toBeVisible();
    expect(screen.getByText(/Can block the run/)).toBeVisible();
    expect(screen.getByText("Would exceed the profile budget")).toBeVisible();
    expect(screen.getByText("Kept because this phase fits the target on its own")).toBeVisible();
    expect(screen.getByText("Timeout fallback")).toBeInTheDocument();
    expect(screen.getByText(/medium confidence from 6 runs/)).toBeInTheDocument();
    expect(screen.getByText("Phase 'browser' is globally disabled and was skipped by default.")).toBeInTheDocument();
  });

  it("submits the selected scenario, preset, and fail-fast option to the execution stream", async () => {
    const user = userEvent.setup();
    fetchMock.mockImplementation(async (url: RequestInfo | URL, init?: RequestInit) => {
      const requestUrl = String(url);
      if (requestUrl.includes("/executions/plan")) {
        return new Response(JSON.stringify({
          scenarioName: "demo",
          presetUsed: "smoke",
          phases: [],
          summary: { phaseCount: 0, estimatedDurationSeconds: 0, timeoutSeconds: 0 },
          warnings: [],
        }), { status: 200, headers: { "Content-Type": "application/json" } });
      }
      if (requestUrl.includes("/executions/stream")) {
        return new Response(
          `event: complete\ndata: ${JSON.stringify({
            success: true,
            verdict: "PARTIAL",
            presetUsed: "smoke",
            phases: [],
            phaseSummary: { total: 0, passed: 0, failed: 0, durationSeconds: 60, observationCount: 0 },
            startedAt: "2026-10-20T10:00:00Z",
            completedAt: "2026-10-20T10:01:00Z",
          })}\n\n`,
          { status: 200, headers: { "Content-Type": "text/event-stream" } },
        );
      }
      throw new Error(`Unexpected Test Genie UI request: ${init?.method ?? "GET"} ${requestUrl}`);
    });

    renderExecutionForm({ scenarioName: "demo" });
    await user.click(screen.getByRole("button", { name: /Smoke/ }));
    await user.click(screen.getByRole("checkbox", { name: "Stop on first failed phase" }));
    await user.click(screen.getByRole("button", { name: "Run tests" }));

    await waitFor(() => expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining("/executions/stream"),
      expect.objectContaining({
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ scenarioName: "demo", preset: "smoke", failFast: false }),
      }),
    ));
    const feedback = await screen.findByText("Tests partially completed in 1.0 min");
    expect(feedback).toHaveClass("text-emerald-300");
  });

  it("refreshes the descriptor-backed preview for the selected target and passes it to the run", async () => {
    const user = userEvent.setup();
    const planInputs: Array<Record<string, unknown>> = [];
    fetchMock.mockImplementation(async (url: RequestInfo | URL, init?: RequestInit) => {
      const requestUrl = String(url);
      if (requestUrl.includes("/executions/plan")) {
        const input = JSON.parse(String(init?.body ?? "{}")) as Record<string, unknown>;
        planInputs.push(input);
        const phaseName = input.preset === "smoke" ? "contracts" : "unit";
        return new Response(JSON.stringify({
          scenarioName: input.scenarioName,
          presetUsed: input.preset,
          phases: [{
            name: phaseName,
            description: `${String(input.preset)} phase plan`,
            optional: false,
            estimatedDurationSeconds: 61,
            timeoutSeconds: 120,
            estimateSource: "scenario_history",
            estimateConfidence: "high",
            estimateSampleSize: 2,
          }],
          summary: { phaseCount: 1, estimatedDurationSeconds: 61, timeoutSeconds: 120 },
          warnings: [],
        }), { status: 200, headers: { "Content-Type": "application/json" } });
      }
      if (requestUrl.includes("/executions/stream")) {
        return new Response(
          `event: complete\ndata: ${JSON.stringify({
            success: true,
            presetUsed: "smoke",
            phases: [],
            phaseSummary: { total: 0, passed: 0, failed: 0, durationSeconds: 5, observationCount: 0 },
            startedAt: "2026-10-20T10:00:00Z",
            completedAt: "2026-10-20T10:00:05Z",
          })}\n\n`,
          { status: 200, headers: { "Content-Type": "text/event-stream" } },
        );
      }
      throw new Error(`Unexpected Test Genie UI request: ${init?.method ?? "GET"} ${requestUrl}`);
    });

    renderExecutionForm();
    await user.type(screen.getByPlaceholderText("scenario-under-test or package:api-core"), " package:api-core ");

    await waitFor(() => expect(screen.getByText("quick phase plan")).toBeInTheDocument());
    expect(planInputs[planInputs.length - 1]).toMatchObject({
      scenarioName: "package:api-core",
      target: "package:api-core",
      preset: "quick",
      failFast: true,
    });

    await user.click(screen.getByRole("button", { name: /Smoke/ }));
    await waitFor(() => expect(screen.getByText("smoke phase plan")).toBeInTheDocument());
    expect(planInputs[planInputs.length - 1]).toMatchObject({
      scenarioName: "package:api-core",
      target: "package:api-core",
      preset: "smoke",
      failFast: true,
    });

    await user.click(screen.getByRole("checkbox", { name: "Stop on first failed phase" }));
    await waitFor(() => expect(planInputs[planInputs.length - 1]).toMatchObject({
      preset: "smoke",
      failFast: false,
    }));

    await user.click(screen.getByRole("button", { name: "Run tests" }));
    await waitFor(() => expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining("/executions/stream"),
      expect.objectContaining({
        method: "POST",
        body: JSON.stringify({
          scenarioName: "package:api-core",
          target: "package:api-core",
          preset: "smoke",
          failFast: false,
        }),
      }),
    ));
    await waitFor(() => expect(screen.getByText("Tests completed in 0.1 min")).toBeInTheDocument());
  });

  it("shows a planner error without blocking a test run", async () => {
    const user = userEvent.setup();
    fetchMock.mockImplementation(async (url: RequestInfo | URL) => {
      const requestUrl = String(url);
      if (requestUrl.includes("/executions/plan")) {
        return new Response(JSON.stringify({ error: "planner unavailable" }), {
          status: 503,
          headers: { "Content-Type": "application/json" },
        });
      }
      if (requestUrl.includes("/executions/stream")) {
        return new Response(
          `event: complete\ndata: ${JSON.stringify({
            success: true,
            phases: [],
            phaseSummary: { total: 0, passed: 0, failed: 0, durationSeconds: 0, observationCount: 0 },
          })}\n\n`,
          { status: 200, headers: { "Content-Type": "text/event-stream" } },
        );
      }
      throw new Error(`Unexpected Test Genie UI request: ${requestUrl}`);
    });

    renderExecutionForm({ scenarioName: "demo" });
    expect(await screen.findByText("Unable to load execution timing right now: planner unavailable")).toBeInTheDocument();

    const runButton = screen.getByRole("button", { name: "Run tests" });
    expect(runButton).toBeEnabled();
    await user.click(runButton);

    await waitFor(() => expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining("/executions/stream"),
      expect.objectContaining({ method: "POST" }),
    ));
    await waitFor(() => expect(screen.getByText("Tests completed in 0.0 min")).toBeInTheDocument());
  });
});
