import { beforeEach, describe, expect, it, vi } from "vitest";
import { create } from "@bufbuild/protobuf";
import {
  ShoppingAcquisitionSchema,
  ShoppingPurchaseReviewSchema,
} from "@vrooli/proto-types/nutrition-planner/v1/planning/planning_pb";

const listShoppingAcquisitions = vi.hoisted(() => vi.fn());
vi.mock("@connectrpc/connect", () => ({
  createClient: () => ({ listShoppingAcquisitions }),
}));
vi.mock("./client", () => ({ transport: {} }));

import { listShoppingAcquisitions as listAcquisitions } from "./acquisitions";

describe("shopping acquisitions API", () => {
  beforeEach(() => vi.clearAllMocks());

  it("returns only recorded acquisitions and preserves the next page cursor", async () => {
    const recorded = create(ShoppingAcquisitionSchema, {
      receipt: create(ShoppingPurchaseReviewSchema, { reviewId: "review-1" }),
    });
    const pending = create(ShoppingAcquisitionSchema);
    listShoppingAcquisitions.mockResolvedValue({
      acquisitions: [recorded, pending],
      nextBeforeReviewId: "review-0",
    });

    await expect(listAcquisitions("workspace-1")).resolves.toEqual({
      acquisitions: [recorded],
      nextBeforeReviewId: "review-0",
    });
    expect(listShoppingAcquisitions).toHaveBeenCalledWith(
      { workspaceId: "workspace-1", beforeReviewId: "" },
      { signal: undefined },
    );
  });

  it("forwards the review cursor and abort signal when loading another page", async () => {
    const recorded = create(ShoppingAcquisitionSchema, {
      receipt: create(ShoppingPurchaseReviewSchema, { reviewId: "review-2" }),
    });
    const controller = new AbortController();
    listShoppingAcquisitions.mockResolvedValue({ acquisitions: [recorded], nextBeforeReviewId: "" });

    await expect(listAcquisitions("workspace-1", "review-1", controller.signal)).resolves.toEqual({
      acquisitions: [recorded],
      nextBeforeReviewId: "",
    });
    expect(listShoppingAcquisitions).toHaveBeenCalledWith(
      { workspaceId: "workspace-1", beforeReviewId: "review-1" },
      { signal: controller.signal },
    );
  });

  it("returns an empty acquisition list when the page has no records", async () => {
    listShoppingAcquisitions.mockResolvedValue({ acquisitions: [], nextBeforeReviewId: "" });

    await expect(listAcquisitions("workspace-1")).resolves.toEqual({
      acquisitions: [],
      nextBeforeReviewId: "",
    });
  });

  it("preserves transport failures for callers to handle", async () => {
    const failure = new Error("request aborted");
    listShoppingAcquisitions.mockRejectedValue(failure);

    await expect(listAcquisitions("workspace-1")).rejects.toBe(failure);
  });
});
