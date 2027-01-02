import { fireEvent, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { renderWithProviders } from "../test-utils";
import { ScenarioTestEvidencePanel } from "./ScenarioTestEvidencePanel";
import { ScenarioPhaseEvidencePanel } from "./ScenarioPhaseEvidencePanel";
import { TestSetupAnatomyPanel } from "./TestSetupAnatomyPanel";

const { connectFetch } = vi.hoisted(() => ({ connectFetch: vi.fn() }));
vi.mock("../api/client", async () => {
  const { createScenarioConnectTransport } = await vi.importActual<typeof import("@vrooli/api-base")>("@vrooli/api-base");
  return { transport: createScenarioConnectTransport({ baseUrl: "http://example.test", fetch: connectFetch }) };
});

const setup = {
  scenario: "sample", query: "fixture", scope: "sample catalog",
  results: [{ id: "case", title: "Calendar case", testHealth: "UNKNOWN", runtimeObserved: "NOT_OBSERVED",
    fixtureRefs: ["dates"], setupDependencies: ["clock"], evidence: [{ path: "bas/a", sha256: "abc" }] }],
  degradations: [{ code: "static_gap", message: "Incomplete inventory" }],
};
const phase = {
  scenario: "sample", source: "ledger", scope: "sample history", currentTestHealth: "UNKNOWN",
  results: [{ id: "run", title: "Calendar history", runState: "completed", freshness: { state: "STALE", scopes: [{ scope: "fixture", state: "UNKNOWN" }] },
    findings: [{ code: "clock", title: "Check clock", severity: "WARN", red: false }] }],
  degradations: [{ code: "phase_gap", reason: "Partial history" }],
};
afterEach(() => { vi.unstubAllGlobals(); connectFetch.mockReset(); });

function submit(label: string, button: string, scenario: string) {
  fireEvent.change(screen.getByLabelText("Scenario slug"), { target: { value: scenario } });
  fireEvent.change(screen.getByLabelText(label), { target: { value: "fixture" } });
  fireEvent.click(screen.getByRole("button", { name: button }));
}

it("joins only the selected scenario and retains the healthy side during independent failures", async () => {
  const rest = vi.fn().mockResolvedValueOnce(Response.json(phase)).mockResolvedValueOnce(new Response(null, { status: 503 }))
    .mockResolvedValueOnce(Response.json({ ...phase, results: [] }));
  vi.stubGlobal("fetch", rest);
  connectFetch.mockResolvedValueOnce(Response.json(setup)).mockResolvedValueOnce(Response.json({ ...setup, results: [] }))
    .mockRejectedValueOnce(new Error("offline"));
  renderWithProviders(<ScenarioTestEvidencePanel />);
  submit("Test evidence query", "Search test evidence", " sample ");
  expect(await screen.findByText("Calendar case")).toBeInTheDocument();
  expect(JSON.parse(rest.mock.calls[0]?.[1].body)).toEqual({ scenario: "sample", query: "fixture", limit: 5 });
  expect(JSON.parse(new TextDecoder().decode(connectFetch.mock.calls[0]?.[1].body))).toEqual({ scenario: "sample", query: "fixture", limit: 10 });
  for (const pattern of [/sha256:abc/, /Fixtures: dates/, /static_gap/, /phase_gap/, /Current test health: UNKNOWN/, /Calendar history/, /WARN: Check clock/, /completed UNKNOWN/]) {
    expect(screen.getByText(pattern)).toBeInTheDocument();
  }
  submit("Test evidence query", "Search test evidence", "other");
  expect(screen.queryByText("Calendar history")).not.toBeInTheDocument();
  expect(await screen.findByText(/Unavailable: Phase evidence request failed/)).toBeInTheDocument();
  expect(screen.getByText(/No matching setup declaration/)).toBeInTheDocument();
  submit("Test evidence query", "Search test evidence", "third");
  expect(await screen.findByText(/No matching latest-run evidence/)).toBeInTheDocument();
  expect(screen.getByText(/Unavailable: .*offline/)).toBeInTheDocument();
});

it("removes prior historical results when a different scenario fails", async () => {
  vi.stubGlobal("fetch", vi.fn().mockResolvedValueOnce(Response.json(phase)).mockResolvedValueOnce(new Response(null,{status:503})));
  renderWithProviders(<ScenarioPhaseEvidencePanel />);
  submit("Phase or finding query","Search latest evidence","sample");
  expect(await screen.findByText("Calendar history")).toBeInTheDocument();
  expect(screen.getByText(/captured UNKNOWN/)).toBeInTheDocument();
  submit("Phase or finding query","Search latest evidence","other");
  expect(await screen.findByRole("alert")).toHaveTextContent("503");
  expect(screen.queryByText("Calendar history")).not.toBeInTheDocument();
});

it("removes prior setup results when a different scenario fails", async () => {
  connectFetch.mockResolvedValueOnce(Response.json(setup)).mockRejectedValueOnce(new Error("offline"));
  renderWithProviders(<TestSetupAnatomyPanel />);
  submit("Fixture or setup query","Search setup","sample");
  expect(await screen.findByText("Calendar case")).toBeInTheDocument();
  submit("Fixture or setup query","Search setup","other");
  expect(await screen.findByRole("alert")).toHaveTextContent("offline");
  expect(screen.queryByText("Calendar case")).not.toBeInTheDocument();
});
