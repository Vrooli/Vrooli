// @vrooli/agent-launch — resolution: schema + values + catalogs -> one launch.
//
// A launch is a config, a validation result, a short summary, and a permission
// sheet. Deriving all four from one schema keeps the operator's review honest:
// what they configured, what it means, and what the agent may do always agree.

import { fieldsOf, isVisible, validateValues } from "./schema.js";
import { permissionSheet, permissionSummary } from "./catalog.js";

const isEmpty = (value) =>
  value === undefined ||
  value === null ||
  value === "" ||
  (Array.isArray(value) && value.length === 0);

function optionLabel(field, value) {
  if (!field.options) return undefined;
  const match = field.options.find((option) => option.value === String(value));
  return match ? match.label : undefined;
}

export function humanizeValue(field, value) {
  if (isEmpty(value)) return "";
  if (field.kind === "checkbox") return value === true ? field.label : "";
  if (field.kind === "segmented" || field.kind === "select") {
    return optionLabel(field, value) ?? String(value);
  }
  if (field.kind === "path-list") {
    return Array.isArray(value) && value.length > 0 ? value.join(", ") : "read-only";
  }
  if (field.kind === "number") {
    return field.unit ? `${value} ${field.unit}` : String(value);
  }
  if (typeof value === "string" && value.length > 80) return `${value.slice(0, 77)}...`;
  return String(value);
}

/** A one-line-value summary of the visible, summarizable fields. */
export function summarizeFields(schema, values) {
  const parts = [];
  for (const field of fieldsOf(schema)) {
    if (field.summary === false) continue;
    if (!isVisible(field, values)) continue;
    const value = values[field.id];
    if (field.summary !== true && typeof field.summary === "function") {
      const rendered = field.summary(value, values);
      if (rendered) parts.push({ id: field.id, label: field.label, value: String(rendered) });
      continue;
    }
    if (field.kind === "checkbox") {
      if (value === true) parts.push({ id: field.id, label: field.label, value: "" });
      continue;
    }
    const rendered = humanizeValue(field, value);
    if (rendered) parts.push({ id: field.id, label: field.label, value: rendered });
  }
  return parts;
}

export function summarizeLaunch(schema, values, { role = null, permissionCatalog = null } = {}) {
  if (!schema) {
    return { parts: [], text: "", permissionSheet: [], permissionCounts: { allow: 0, ask: 0, deny: 0, info: 0 } };
  }
  const permissionGroup = schema.groups.find((group) => group.kind === "permission") ?? null;
  const parts = summarizeFields(schema, values);
  const sheet = permissionSheet({ permissionGroup, role, permissionCatalog, values });
  return {
    parts,
    text: parts.map((part) => (part.value ? `${part.label}: ${part.value}` : part.label)).join(" · "),
    permissionSheet: sheet,
    permissionCounts: permissionSummary(sheet),
  };
}

/**
 * One call a host makes while rendering the review and at submit time: the
 * visibility-resolved validation, the short summary, and the permission sheet
 * for the same values. `role` is the selected catalog role, which usually
 * lives beside the values rather than inside them.
 */
export function resolveLaunch(schema, values, { role = null, permissionCatalog = null } = {}) {
  const { valid, errors } = validateValues(schema, values);
  return { schema, values, valid, errors, ...summarizeLaunch(schema, values, { role, permissionCatalog }) };
}
