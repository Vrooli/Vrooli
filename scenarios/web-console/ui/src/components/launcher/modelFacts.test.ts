import { describe, expect, it } from "vitest";
import { create } from "@bufbuild/protobuf";
import { LimitKind, RoleModelChoiceSchema, RouteKind } from "@vrooli/proto-types/web-console/v1/modelselection/model_selection_pb";
import { priceSummary } from "./modelFacts";
import { choiceBlocked } from "./useModelPolicy";

describe("model source economics", () => {
  it("leaves unreported rates unknown even when one side has a price", () => {
    const choice = create(RoleModelChoiceSchema, {economics: { inputPricePerMillionUsd: 0.018 }});
    expect(priceSummary(choice, "en-US")).toBe("$0.018 in · — out / 1M");
    expect(priceSummary(create(RoleModelChoiceSchema, {economics: {}}))).toBeUndefined();
  });

  it.each([0n, -1n, 10001n, 9007199254740993n])("rejects a selectable cap containing %s", amount => {
    const choice = create(RoleModelChoiceSchema, {
      routeKind: RouteKind.VROOLI_CREDITS, metered: true,
      applicableLimit: {kind: LimitKind.SELECTABLE_CREDITS_CAP, defaultValue: 5000n, maxValue: 10000n, options: [5000n, amount]},
    });
    expect(choiceBlocked(choice, false)).toBe(true);
  });
});
