import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { renderWithProviders } from "../../test-utils";
import { selectors } from "../../consts/selectors";
import { setLocale } from "../../i18n";
import { SubstrateAnatomyPanel } from "./SubstrateAnatomyPanel";

const { fetchMock } = vi.hoisted(() => ({ fetchMock: vi.fn() }));

// Keep the real API module, generated UISubstrateService client, proto-to-TS
// mapper and panel in the path. Only the network transport is replaced with a
// deterministic Connect JSON response.
vi.mock("../../api/client", async () => {
  const { createConnectTransport } = await import("@connectrpc/connect-web");
  return {
    transport: createConnectTransport({
      baseUrl: "https://ui-health.test",
      fetch: fetchMock as unknown as typeof fetch,
    }),
  };
});

function respondWithProtoJSON(message: Record<string, unknown>) {
  fetchMock.mockResolvedValueOnce(new Response(JSON.stringify(message), {
    status: 200,
    headers: { "Content-Type": "application/json" },
  }));
}

async function submitSearch(query: string, scenario: string) {
  const user = userEvent.setup();
  renderWithProviders(<SubstrateAnatomyPanel />);
  await user.type(screen.getByTestId(selectors.search.substrate.query), query);
  await user.clear(screen.getByTestId(selectors.search.substrate.scenario));
  await user.type(screen.getByTestId(selectors.search.substrate.scenario), scenario);
  await user.click(screen.getByTestId(selectors.search.substrate.submit));
}

async function lastConnectRequest() {
  const [input, init] = fetchMock.mock.calls[0] as [RequestInfo | URL, RequestInit | undefined];
  const request = typeof Request !== "undefined" && input instanceof Request ? input : undefined;
  const body = init?.body ?? (request ? await request.clone().text() : "");
  return {
    url: request?.url ?? String(input),
    body: JSON.parse(String(body)) as Record<string, unknown>,
  };
}

describe("SubstrateAnatomyPanel typed Connect integration", () => {
  afterEach(() => {
    cleanup();
    fetchMock.mockReset();
  });

  it("preserves bounded source evidence and the static-import limit", async () => {
    await setLocale("en");
    respondWithProtoJSON({
      scope: "scenario:ui-health ui/src; static imports only; bounded snapshot",
      results: [{
        id: "ui-health:substrate:ui/src/hooks/useEscapeKey.ts",
        title: "useEscapeKey · hook",
        text: "Static imports do not prove runtime reachability or UI behavior.",
        path: "ui/src/hooks/useEscapeKey.ts",
        category: "hook",
        score: 0.9,
        attestation: "DERIVED",
        evidence: [
          { path: "ui/src/hooks/useEscapeKey.ts", line: 4, sha256: "abc123", role: "source" },
          { path: "ui/src/features/search/KeyboardMenu.tsx", line: 8, sha256: "def456", role: "static_import_reference" },
        ],
      }],
      degradations: [],
    });

    await submitSearch("Escape hook keyboard dismissal", "ui-health");

    expect(await screen.findByTestId(selectors.search.substrate.result)).toBeInTheDocument();
    expect(screen.getByText(/scenario:ui-health ui\/src; static imports only/)).toBeInTheDocument();
    expect(screen.getByText(/Submitted query “Escape hook keyboard dismissal” for scenario ui-health\./)).toBeInTheDocument();
    expect(screen.getByText(/source · ui\/src\/hooks\/useEscapeKey\.ts:4 · sha256:abc123/)).toBeInTheDocument();
    expect(screen.getByText(/static_import_reference · ui\/src\/features\/search\/KeyboardMenu\.tsx:8 · sha256:def456/)).toBeInTheDocument();
    expect(screen.getByText(/Static imports do not prove runtime reachability or UI behavior/)).toBeInTheDocument();
    expect(screen.getByText("Source evidence: DERIVED")).toBeInTheDocument();

    expect(fetchMock).toHaveBeenCalledTimes(1);
    const { url, body } = await lastConnectRequest();
    expect(url).toContain("/vrooli.ui_health.v1.search.UISubstrateService/SearchUISubstrate");
    expect(body).toMatchObject({
      query: "Escape hook keyboard dismissal",
      scenario: "ui-health",
      limit: 10,
    });
  });

  it("shows an empty bounded snapshot and explicit degradation instead of implying absence", async () => {
    await setLocale("en");
    respondWithProtoJSON({
      scope: "scenario:another-scenario ui/src; bounded source snapshot unavailable",
      results: [],
      degradations: [{
        code: "source_snapshot_unavailable",
        message: "No readable source snapshot was available for this scenario.",
      }],
    });

    await submitSearch("shared UI hooks", "another-scenario");

    expect(await screen.findByTestId(selectors.search.substrate.empty)).toBeInTheDocument();
    expect(screen.getByText(/Submitted query “shared UI hooks” for scenario another-scenario\./)).toBeInTheDocument();
    expect(screen.getByText("No matching source anatomy.")).toBeInTheDocument();
    expect(screen.getByText("Limited source_snapshot_unavailable: No readable source snapshot was available for this scenario.")).toBeInTheDocument();
    expect(screen.getByText(/scenario:another-scenario ui\/src; bounded source snapshot unavailable/)).toBeInTheDocument();

    expect(fetchMock).toHaveBeenCalledTimes(1);
    const { url, body } = await lastConnectRequest();
    expect(url).toContain("/vrooli.ui_health.v1.search.UISubstrateService/SearchUISubstrate");
    expect(body).toMatchObject({
      query: "shared UI hooks",
      scenario: "another-scenario",
      limit: 10,
    });
  });
});
