import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "./test-utils/renderWithProviders";
import { DEFAULT_MANIFEST } from "./types/deployment";
import App from "./App";

const domain = "staging.shop.example";
const scenario = "landing-page-business-suite";
const path =
  "/website-setup#wizard?scenario=" +
  scenario +
  "&domain=" +
  domain +
  "&environment=staging";
beforeEach(() => {
  window.history.replaceState(null, "", path);
  localStorage.clear();
  localStorage.setItem(
    "scenario-to-cloud:deployment",
    JSON.stringify({ manifestJson: "{}", currentStep: 4 }),
  );
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  window.history.replaceState(null, "", "/");
});

it("isolates the manager’s preview wizard from the dashboard draft and validates the right target before continuing", async () => {
  const requests: string[] = [];
  const fetchMock = vi.fn(
    async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      requests.push(url);
      if (url.endsWith("/manifest/init"))
        return Response.json({
          manifest: {
            ...DEFAULT_MANIFEST,
            scenario: { id: scenario },
            edge: { ...DEFAULT_MANIFEST.edge, domain },
          },
        });
      if (url.endsWith("/validate/reachability"))
        return Response.json({
          results: [{ type: "host", message: "Server reachable" }],
        });
      if (url.endsWith("/scenarios")) return Response.json({ scenarios: [] });
      if (url.endsWith("/manifest/validate"))
        return Response.json({
          valid: true,
          issues: [],
          manifest: JSON.parse(String(init?.body)) as unknown,
        });
      return Response.json({ results: [] });
    },
  );
  vi.stubGlobal("fetch", fetchMock);
  renderWithProviders(<App />);
  expect(
    await screen.findByText(
      /Landing Page Business Suite · staging.shop.example · staging/,
    ),
  ).toBeVisible();
  expect(screen.queryByTestId("wizard-dashboard-button")).toBeNull();
  expect(screen.getByDisplayValue(domain)).toHaveAttribute("readonly");
  const server = screen.getByPlaceholderText("Server IP or hostname");
  expect(server).toHaveValue("");
  expect(screen.getByTestId("wizard-next-button")).toBeDisabled();
  fireEvent.change(server, { target: { value: "test.example.org" } });
  fireEvent.click(screen.getByText("Check server and DNS"));
  expect(await screen.findByText("Server reachable")).toBeVisible();
  await waitFor(
    () =>
      expect(requests.some((url) => url.endsWith("/manifest/validate"))).toBe(
        true,
      ),
    { timeout: 2500 },
  );
  const validate = fetchMock.mock.calls.find(([url]) =>
    String(url).endsWith("/manifest/validate"),
  );
  expect(JSON.parse(String(validate?.[1]?.body))).toMatchObject({
    scenario: { id: scenario },
    edge: { domain },
    environment: "staging",
    target: { vps: { host: "test.example.org" } },
  });
  await waitFor(() =>
    expect(screen.getByTestId("wizard-next-button")).toBeEnabled(),
  );
  fireEvent.change(server, { target: { value: "another.example.org" } });
  expect(screen.getByTestId("wizard-next-button")).toBeDisabled();
  expect(screen.queryByText("Server reachable")).toBeNull();
  expect(
    requests.some(
      (url) => url.includes("/deployments") || url.includes("/bundle/build"),
    ),
  ).toBe(false);
  expect(
    JSON.parse(
      localStorage.getItem("scenario-to-cloud:deployment") || "{}",
    ) as unknown,
  ).toMatchObject({ currentStep: 4 });
});
it("refuses to open the generic deployment controls for a malformed manager link", () => {
  window.history.replaceState(null, "", path.replace(scenario, "web-console"));
  vi.stubGlobal("fetch", vi.fn());
  renderWithProviders(<App />);
  expect(screen.getByRole("alert")).toHaveTextContent(
    "Open this setup from Website",
  );
  expect(fetch).not.toHaveBeenCalled();
});

it.each([
  [401, /Sign in to Scenario to Cloud/],
  [403, /needs permission to prepare websites/],
  [503, /Check the cloud service/],
] as const)("provides a safe recovery when manifest setup returns %s", async (status, message) => {
  vi.stubGlobal("fetch", async () => new Response("private error", { status }));
  renderWithProviders(<App />);
  expect(await screen.findByText(message)).toBeVisible();
  expect(screen.queryByText(/private error/)).toBeNull();
  expect(screen.getByRole("button", { name: "Try again" })).toBeVisible();
  expect(screen.queryByTestId("wizard-next-button")).toBeNull();
});
