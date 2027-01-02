import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { Website } from "./Website";
import { cloudFrameOrigin } from "./websiteWizardOrigin";
import { landingApp } from "./websiteStatus";
import { listCloudDeployments } from "../lib/api";
import { request } from "./shops";
vi.mock("./shops", () => ({ request: vi.fn() }));
vi.mock("../lib/api", () => ({ listCloudDeployments: vi.fn() }));
vi.mock("./CloudPrepare", () => ({ CloudPrepare: () => null }));
vi.mock("./Agent", () => ({ Agent: () => null }));
const cloud = "http://localhost:28763";

beforeEach(() => {
  vi.resetAllMocks();
  localStorage.clear();
  vi.mocked(request).mockResolvedValue({
    domain: "vrooli.com",
    live: false,
    homepage: 0,
    ui: { http: 0 },
    api: { http: 0 },
  });
  vi.mocked(listCloudDeployments).mockResolvedValue({
    scenario_id: landingApp,
    deployments: [],
  });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string) => {
      const scenario = input.includes("scenario-to-cloud")
        ? "scenario-to-cloud"
        : "compute-manager";
      return new Response(
        JSON.stringify({
          scenario,
          url:
            scenario === "scenario-to-cloud" ? cloud : "http://localhost:28764",
        }),
      );
    }),
  );
  Object.defineProperty(HTMLDialogElement.prototype, "showModal", {
    configurable: true,
    value: function (this: HTMLDialogElement) {
      this.setAttribute("open", "");
    },
  });
  Object.defineProperty(HTMLDialogElement.prototype, "close", {
    configurable: true,
    value: function (this: HTMLDialogElement) {
      this.removeAttribute("open");
      this.dispatchEvent(new Event("close"));
    },
  });
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  Reflect.deleteProperty(HTMLDialogElement.prototype, "showModal");
  Reflect.deleteProperty(HTMLDialogElement.prototype, "close");
});

it.each([
  ["staging", "staging.vrooli.com", "staging"],
  ["access", "vrooli.com", "production"],
])(
  "opens the %s wizard with only the selected site identity, then rechecks inventory on close",
  async (view, host, env) => {
    renderWithProviders(<Website back={vi.fn()} />, {
      route: "/?page=website&view=" + view,
    });
    const button = await screen.findByText("Prepare here");
    expect(document.querySelector("iframe")).toBeNull();
    fireEvent.click(button);
    const frame = (await screen.findByTitle(
      "Cloud setup for " + host,
    )) as HTMLIFrameElement;
    expect(frame).toHaveAttribute(
      "src",
      cloud +
        "/website-setup#wizard?scenario=" +
        landingApp +
        "&domain=" +
        host +
        "&environment=" +
        env,
    );
    expect(frame).toHaveAttribute(
      "sandbox",
      "allow-scripts allow-forms allow-same-origin",
    );
    const step = { type: "website-setup-step", step: "preflight" };
    const send = (
      origin: string,
      source: MessageEventSource | null,
      data: unknown,
    ) =>
      fireEvent(window, new MessageEvent("message", { origin, source, data }));
    send("https://elsewhere.example", frame.contentWindow, step);
    send(cloud, window, step);
    send(cloud, frame.contentWindow, { ...step, step: "deployed" });
    expect(screen.queryByText(/Server checks/)).toBeNull();
    send(cloud, frame.contentWindow, step);
    expect(
      await screen.findByText("Scenario to Cloud · Server checks"),
    ).toBeVisible();
    expect(listCloudDeployments).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByText("Close and refresh"));
    await waitFor(() => expect(listCloudDeployments).toHaveBeenCalledTimes(2));
    expect(screen.queryByRole("dialog")).toBeNull();
  },
);

it("rejects alternate origins, proxy mounts, credentials and downgrades for the frame", () => {
  const here = new URL("https://deployment-manager.example.org");
  const origin = "https://scenario-to-cloud.example.org";
  expect(cloudFrameOrigin(origin, here)).toBe(origin);
  for (const target of [
    here.href,
    origin + "/proxy",
    origin + "?token=abc",
    origin + "#page",
    "https://user@scenario-to-cloud.example.org",
    "http://scenario-to-cloud.example.org",
    "https://scenario-to-cloud.example.org.evil.example",
    cloud,
  ]) {
    expect(() => cloudFrameOrigin(target, here)).toThrow();
  }
});

it("offers the original deep link on unsupported networks without embedding a credential form", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(
      async () =>
        new Response(
          JSON.stringify({
            scenario: "scenario-to-cloud",
            url: "http://192.168.0.2:28100",
          }),
        ),
    ),
  );
  renderWithProviders(<Website back={vi.fn()} />, {
    route: "/?page=website&view=staging",
  });
  fireEvent.click(await screen.findByText("Prepare here"));
  expect(await screen.findByRole("alert")).toHaveTextContent("Open separately");
  expect(document.querySelector("iframe")).toBeNull();
  const fallback = screen.getByRole("dialog").querySelector("a");
  expect(fallback).toHaveAttribute(
    "href",
    "http://192.168.0.2:28100/#wizard?scenario=landing-page-business-suite&domain=staging.vrooli.com&environment=staging",
  );
});
