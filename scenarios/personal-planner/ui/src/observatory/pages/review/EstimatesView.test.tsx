import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { strings } from "../../../consts/strings";
import { setLocale } from "../../../i18n";
import { emptyReplies, makeRpc, renderWithShell, tx, type Rpc } from "../../testing/rig";
import { EstimatesView } from "./EstimatesView";

type EstimatesRpc = Rpc & { listEstimateRatios: ReturnType<typeof vi.fn>; setEstimatePadding: ReturnType<typeof vi.fn> };
const rpc: EstimatesRpc = vi.hoisted(() => Object.create(null) as EstimatesRpc);
vi.mock("@connectrpc/connect", async (importOriginal) => ({
  ...await importOriginal<typeof import("@connectrpc/connect")>(),
  createClient: () => rpc,
}));

const e = strings.observatory.review.estimates;
const kind = (k: string, median: number) => ({ kind: k, count: 8, medianRatio: median, lowerQuartileRatio: median - 0.1, upperQuartileRatio: median + 0.1, enoughEvidence: true });
const RATIOS = {
  toleranceBasisPoints: 2000n, sampleCount: 16, withinBasisPoints: 5000n,
  kinds: [kind("deep", 1.3), kind("admin", 0.7)],
  ratios: [{ workItemId: "w1", title: "Write the spec", kind: "deep", ratio: 1.3 }, { workItemId: "w2", title: "File receipts", kind: "admin", ratio: 0.7 }],
  weeks: [{ weekStartLocalDate: "2026-12-14", sampleCount: 16, withinBasisPoints: 5000n }],
  offer: { kind: "deep", enabled: false, enoughEvidence: true, multiplierBasisPoints: 13000n },
};
const notNow = () => screen.findByRole("button", { name: tx(e.notNow) });

beforeEach(async () => {
  await setLocale("en");
  Object.assign(rpc, makeRpc(), { listEstimateRatios: vi.fn(), setEstimatePadding: vi.fn() });
  emptyReplies(rpc);
  rpc.listEstimateRatios.mockResolvedValue(RATIOS);
  rpc.getEstimatePadding.mockResolvedValue({ padding: { kinds: [], revision: 4n } });
  rpc.setEstimatePadding.mockResolvedValue({ padding: { kinds: [{ kind: "deep", offerDismissed: true }], revision: 5n } });
});
afterEach(cleanup);

describe("Estimates padding offer", () => {
  it("Not now is saved on the server at its current revision, and the offer leaves", async () => {
    renderWithShell(<EstimatesView />);
    fireEvent.click(await notNow());
    await waitFor(() => expect(rpc.setEstimatePadding).toHaveBeenCalledWith({ choices: [{ kind: "deep", dismissOffer: true }], expectedRevision: 4n }));
    expect(await screen.findByText(tx(e.notNowToast))).toBeTruthy();
    expect(screen.queryByRole("button", { name: tx(e.notNow) })).toBeNull();
  });

  it("brings the offer back and says why when the save is refused", async () => {
    rpc.setEstimatePadding.mockRejectedValue(new Error("padding changed elsewhere"));
    renderWithShell(<EstimatesView />);
    fireEvent.click(await notNow());
    expect(await screen.findByText((text) => text.startsWith(tx(e.failed, { message: "" }).trim()))).toBeTruthy();
    expect(await notNow()).toBeTruthy();
  });

  it("padding a kind switches it on, and Undo switches it back off", async () => {
    renderWithShell(<EstimatesView />);
    fireEvent.click(await screen.findByRole("button", { name: tx(e.pad.deep) }));
    await waitFor(() => expect(rpc.setEstimatePadding).toHaveBeenCalledWith({ choices: [{ kind: "deep", enabled: true }], expectedRevision: 4n }));
    fireEvent.click(await screen.findByRole("button", { name: tx(strings.observatory.common.undo) }));
    await waitFor(() => expect(rpc.setEstimatePadding).toHaveBeenLastCalledWith({ choices: [{ kind: "deep", enabled: false }], expectedRevision: 4n }));
  });
});
