// [REQ:SEO-MEASUREMENT]
import { describe, expect, it, vi } from "vitest";
import { views, total } from "./app/results.js";
import { esc } from "./app/workspace.js";

const days = [
  {
    date: "2026-12-23",
    source: "CSV",
    sha256: "test",
    rows: [
      {
        page: "/example",
        query: "<img onerror=alert(1)>",
        clicks: 4,
        impressions: 10,
        visits: 0,
      },
    ],
  },
];
const project = {
  name: "Account",
  id: "local",
  url: "https://example.org/",
  revision: 3,
  properties: [{ id: "address" }],
};

describe("Results", () => {
  it("keeps missing actions distinct from measured zero", () => {
    expect(total(days, "visits")).toBe(0);
    expect(total(days, "goals")).toBeNull();
  });
  it("shows a genuine empty state", () => {
    const html = views.Results({
      project,
      esc,
      action: () => 1,
      get: () => undefined,
    });
    expect(html).toContain("Are people finding");
    expect(html).not.toContain("daily-chart");
  });
  it("previews the active property before committing and refreshing", async () => {
    const callbacks = [];
    const api = vi.fn().mockResolvedValue({
      days: 1,
      replaced: 1,
      first: "2026-12-23",
      last: "2026-12-23",
    });
    const reload = vi.fn();
    const ctx = {
      project,
      esc,
      api,
      reload,
      close: vi.fn(),
      toast: vi.fn(),
      get: () => undefined,
      list: () => [
        { key: "daily-prior", revision: 9 },
        { key: "daily-address", revision: 4 },
      ],
      action: (fn) => callbacks.push(fn) - 1,
      modal: (_, html) => (document.body.innerHTML = html),
    };
    document.body.innerHTML = views.Results(ctx);
    const click = (name) =>
      callbacks[
        [...document.querySelectorAll("button")].find(
          (b) => b.textContent.trim() === name,
        ).dataset.action
      ]();
    await click("Import");
    const csv = "Date,Clicks,Impressions\n2026-12-23,3,10";
    document.querySelector("#dailyText").value = csv;
    await click("Review import");
    expect(api).toHaveBeenCalledWith("/api/measurement/import?project=local", {
      method: "POST",
      body: { csv, revision: 4, projectRevision: 3, preview: true },
    });
    expect(reload).not.toHaveBeenCalled();
    await click("Save these results");
    expect(api.mock.lastCall[1].body).toEqual({
      csv,
      revision: 4,
      projectRevision: 3,
    });
    expect(reload).toHaveBeenCalledOnce();
  });
  it("escapes search terms in the drilldown", () => {
    const callbacks = [];
    const modal = vi.fn();
    const html = views.Results({
      project,
      esc,
      action: (fn) => callbacks.push(fn) - 1,
      get: () => ({ url: project.url, days }),
      modal,
    });
    document.body.innerHTML = html;
    const dayButton = document.querySelector(".result-ledger button");
    callbacks[dayButton.dataset.action]();
    expect(modal.mock.calls[0][1]).toContain("&lt;img");
    expect(modal.mock.calls[0][1]).not.toContain("<img");
  });
});

describe("Search Console setup", () => {
  async function open(desktop) {
    const callbacks = [];
    const api = vi
      .fn()
      .mockResolvedValue({
        allowed: true,
        configured: false,
        desktop,
        properties: ["https://example.org/", "sc-domain:example.org"],
      });
    document.body.innerHTML = views.Results({
      project,
      esc,
      api,
      action: (fn) => callbacks.push(fn) - 1,
      list: () => [],
      get: () => undefined,
      modal: (_, html) => (document.body.innerHTML = html),
    });
    const click = (name) =>
      callbacks[
        [...document.querySelectorAll("button")].find(
          (b) => b.textContent.trim() === name,
        ).dataset.action
      ]();
    await click("Search Console");
    return { api, click };
  }
  it("offers guided import and a private setup route without requesting Google data", async () => {
    const { api, click } = await open("credential_missing");
    expect(document.body.textContent).toContain("integration-hub connect gsc");
    expect(document.body.textContent).toContain("Set up direct access");
    await click("Import daily results");
    expect(document.querySelector("#dailyCSV")).toBeTruthy();
    expect(api).toHaveBeenCalledExactlyOnceWith(
      "/api/measurement/provider?project=local",
    );
  });
  it("sends only the explicitly selected desktop property and surfaces a denied read", async () => {
    const { api, click } = await open("credential_present_unverified");
    expect(api).toHaveBeenCalledTimes(1);
    document.querySelector("#results-property").selectedIndex = 1;
    api.mockRejectedValueOnce(new Error("Access denied"));
    await click("Read search results");
    expect(api.mock.lastCall[1].body).toEqual({
      desktopProperty: "sc-domain:example.org",
      revision: 0,
      projectRevision: 3,
    });
    expect(document.getElementById("results-reading").textContent).toContain(
      "Access denied",
    );
  });
});
