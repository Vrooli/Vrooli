import { expect, it } from "vitest";
import { canImportRetirement } from "./retirement";

const deployment = "first";
const op = {
  operation_id: "release-op-order",
  release_id: "order",
  profile_id: "web-console/staging",
  status: "ambiguous",
  active_stage: "reconcile",
  created_at: "2026-12-27T01:02:03Z",
  updated_at: "2026-12-27T02:03:04Z",
  cloud_acquire_compute: true,
  cloud_compute_manager_instance_id: "cm-1",
  cloud_acquire_receipt: {
    instance_id: "cm-1",
    persisted_at: "2026-12-27T01:02:03Z",
  },
};
const step = {
  operation_id: op.operation_id,
  request_key: "dm-cloud:" + op.operation_id,
  deployment_id: deployment,
  owner_operation_id: "deployment-operation",
  state: "verification_passed",
  verification_state: "passed",
};
const check = (result: string, receipt?: string, changes: object = {}) =>
  canImportRetirement({
    ...op,
    cloud_step: {
      ...step,
      target_verification_state: result,
      target_verification_receipt: {
        binding: { deployment_id: deployment },
        receipt: receipt
          ? { receipt_id: "journey", state: "RECEIPT_STATE_" + receipt }
          : undefined,
      },
      ...changes,
    },
  });

it("offers the decision for reviewed terminal journeys", () => {
  expect(check("passed", "SUCCEEDED")).toBe(true);
  expect(check("not_started")).toBe(true);
  expect(check("inconclusive", "CANCELLED")).toBe(true);
});

it("requires a matching terminal receipt or proof the journey never started", () => {
  expect(
    check("not_started", undefined, {
      target_verification_attempted_at: op.updated_at,
    }),
  ).toBe(false);
  expect(check("inconclusive", "RUNNING")).toBe(false);
  expect(check("passed", "CANCELLED")).toBe(false);
  expect(check("passed")).toBe(false);
  expect(check("pending", "SUCCEEDED")).toBe(false);
  expect(check("ambiguous", "RUNNING")).toBe(false);
  expect(check("inconclusive", "FAILED", { deployment_id: "other" })).toBe(
    false,
  );
  expect(check("passed", "SUCCEEDED", { recovery_state: "running" })).toBe(
    false,
  );
});
