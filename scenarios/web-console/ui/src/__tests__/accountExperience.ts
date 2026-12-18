import { readFileSync } from "node:fs";
import { screen } from "@testing-library/react";
import { expect } from "vitest";

// Exercise the draft's actual machine bindings against rendered states.
interface Contract {
  claims: Array<{ type: string; tier: string; states: string[]; elements: string[] }>;
  bindings: { elements: Record<string, { testid: string }> };
}
const contract: Contract = JSON.parse(readFileSync("../experience/pages/account.json", "utf8"));

export function checkAccountState(state: string) {
  const claims = contract.claims.filter(claim => claim.tier === "machine" && claim.states.includes(state));
  expect(claims.length, state).toBeGreaterThan(0);
  for (const claim of claims) {
    expect(claim.type).toBe("element-present");
    for (const id of claim.elements) {
      const binding = contract.bindings.elements[id];
      if (!binding?.testid) throw new Error("Missing account binding for " + id);
      const element = screen.getByTestId(binding.testid);
      expect(element).toBeVisible();
      expect(element.textContent?.trim()).toBeTruthy();
    }
  }
}

// Guard BAS selectors against drift without provisioning a running terminal.
export function checkSignedOutBindings() {
  const { selectors }: { selectors: Record<string, { testId: string }> } =
    JSON.parse(readFileSync("src/consts/selectors.manifest.json", "utf8"));
  type Assertion = { selector: string; mode: string; expected?: { string_value: string } };
  for (const name of ["subscription-summary-signed-out", "account-and-byo-key-surface"]) {
    const { flow_definition }: { flow_definition: { nodes: Array<{ action: { assert?: Assertion } }> } } =
      JSON.parse(readFileSync("../bas/cases/04-commercial/" + name + ".json", "utf8"));
    const checks = flow_definition.nodes.flatMap(node => node.action.assert ?? []);
    expect(checks.length, name).toBeGreaterThan(0);
    for (const check of checks) {
      const binding = selectors[check.selector.replace(/^@selector\//, "")];
      if (!binding) throw new Error("Unresolved selector " + check.selector);
      const element = screen.getByTestId(binding.testId);
      expect(element).toBeVisible();
      if (check.mode === "ASSERTION_MODE_TEXT_CONTAINS") {
        const expected = check.expected?.string_value;
        if (!expected) throw new Error("Missing expected text for " + check.selector);
        expect(element).toHaveTextContent(expected);
      } else expect(check.mode).toBe("ASSERTION_MODE_VISIBLE");
    }
  }
}
