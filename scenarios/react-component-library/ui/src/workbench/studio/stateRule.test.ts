import { describe, expect, it } from "vitest";
import { DESIGN_SOURCE_RULES } from "../component/fixtureCheckRules.generated";
import { node } from "../templates/spec";
import { auditDeclaredStates } from "./stateRule";

describe("declared-states rule", () => {
  it("uses the generated node and state-property thresholds", () => {
    const spec = node("page", "page", {}, [
      node("metric", "stat", { label: "Revenue", state: "empty" }),
      node("action", "button", { text: "Continue" }),
    ]);
    const rule = DESIGN_SOURCE_RULES["declared-states"];
    const nodeTypes = Object.getOwnPropertyDescriptor(rule, "interactiveNodeTypes");
    const stateProps = Object.getOwnPropertyDescriptor(rule, "stateProps");
    Object.defineProperty(rule, "interactiveNodeTypes", { configurable: true, value: ["stat"] });
    Object.defineProperty(rule, "stateProps", { configurable: true, value: ["state"] });
    try {
      expect(auditDeclaredStates(spec)).toEqual({ total: 1, covered: 1, missing: [] });
    } finally {
      if (nodeTypes) Object.defineProperty(rule, "interactiveNodeTypes", nodeTypes);
      if (stateProps) Object.defineProperty(rule, "stateProps", stateProps);
    }
  });
});
