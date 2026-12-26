import { DESIGN_SOURCE_RULES } from "../component/fixtureCheckRules.generated";
import { walk, type TemplateNode } from "../templates/spec";

const rule = DESIGN_SOURCE_RULES["declared-states"];

export interface StateAudit {
  total: number;
  covered: number;
  missing: string[];
}

function hasDeclaredState(node: TemplateNode): boolean {
  return rule.stateProps.some((property) => {
    const value = node.props[property];
    return typeof value === "string" && (!rule.requiresNonEmptyString || value.trim().length > 0);
  });
}

function labelOf(node: TemplateNode): string {
  for (const key of ["label", "text", "name", "hint"]) {
    const value = node.props[key];
    if (typeof value === "string" && value.trim()) return value.slice(0, 32);
  }
  return node.type;
}

/** Apply the declared-state source rule to the composition tree. */
export function auditDeclaredStates(spec: TemplateNode): StateAudit {
  let total = 0;
  let covered = 0;
  const missing: string[] = [];
  for (const child of spec.children ?? []) {
    walk(child, (node) => {
      if (!rule.interactiveNodeTypes.includes(node.type)) return;
      total += 1;
      if (hasDeclaredState(node)) covered += 1;
      else missing.push(labelOf(node));
    });
  }
  return { total, covered, missing };
}
