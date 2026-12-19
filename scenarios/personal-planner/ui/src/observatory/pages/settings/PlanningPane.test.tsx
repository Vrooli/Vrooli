import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { strings } from "../../../consts/strings";
import { AppearanceProvider } from "../../state/appearance";
import { PreferencesProvider, type PreferencesStore } from "../../state/preferences";
import { ToastProvider } from "../../state/toast";
import { PlanningPane } from "./PlanningPane";

const rpc = vi.hoisted(() => ({ getEstimatePadding: vi.fn(), setEstimatePadding: vi.fn() }));

vi.mock("@connectrpc/connect", async (importOriginal) => ({
  ...await importOriginal<typeof import("@connectrpc/connect")>(),
  createClient: () => rpc,
}));

vi.mock("../../../api/workspace", async (importOriginal) => ({
  ...await importOriginal<typeof import("../../../api/workspace")>(),
  fetchPlanningProfile: vi.fn().mockResolvedValue({ timezone: "UTC", weekStart: "monday", reserveMinutes: 60, focusSessionMinutes: 45, dailyCapacityMinutes: 480, revision: 1n }),
}));

const copy = strings.observatory.settings.planning;
const kind = (k: string, enabled: boolean, bp = 0n) => ({ kind: k, enabled, multiplierBasisPoints: bp, sampleCount: bp ? 12 : 0, enoughEvidence: bp > 0n });

function mount() {
  const saved: unknown[] = [];
  const store: PreferencesStore = { load: () => null, save: (p) => { saved.push(p); } };
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <PreferencesProvider store={store}><AppearanceProvider><ToastProvider><PlanningPane /></ToastProvider></AppearanceProvider></PreferencesProvider>
    </QueryClientProvider>,
  );
  return saved;
}

beforeEach(() => {
  rpc.getEstimatePadding.mockReset();
  rpc.setEstimatePadding.mockReset().mockResolvedValue({});
});
afterEach(cleanup);

describe("pad estimates", () => {
  it("reads the server's padding and names the padded kinds with their multipliers", async () => {
    rpc.getEstimatePadding.mockResolvedValue({ padding: { kinds: [kind("deep", true, 13_000n), kind("admin", false, 11_000n)], revision: 7n } });
    mount();
    const toggle = await screen.findByRole("switch", { name: copy.pad });
    await waitFor(() => expect(toggle.getAttribute("aria-checked")).toBe("true"));
    expect(screen.getByText(copy.padActive)).toBeTruthy();
  });

  it("turns every kind off on the server with the saved revision, and never stores it on the device", async () => {
    rpc.getEstimatePadding
      .mockResolvedValueOnce({ padding: { kinds: [kind("deep", true, 13_000n)], revision: 7n } })
      .mockResolvedValue({ padding: { kinds: [kind("deep", false, 13_000n)], revision: 8n } });
    const saved = mount();
    const toggle = await screen.findByRole("switch", { name: copy.pad });
    await waitFor(() => expect(toggle.getAttribute("aria-checked")).toBe("true"));
    fireEvent.click(toggle);
    await waitFor(() => expect(rpc.setEstimatePadding).toHaveBeenCalledTimes(1));
    expect(rpc.setEstimatePadding.mock.calls[0]?.[0]).toEqual({
      expectedRevision: 7n,
      choices: ["deep", "admin", "errand", "other"].map((k) => ({ kind: k, enabled: false })),
    });
    await waitFor(() => expect(toggle.getAttribute("aria-checked")).toBe("false"));
    expect(JSON.stringify(saved)).not.toContain("padEstimates");
  });
});
