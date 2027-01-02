// @vrooli/agent-launch — the data-driven launch schema.
//
// One launch surface should not hard-code its own fields, options and states.
// It declares a schema (groups of fields) and a host renders it. The same
// schema drives validation, the plain-language summary, and the permission
// sheet, so the config, the review and the permission story cannot drift apart.

/** Controls a schema field may render as. Kept small on purpose. */
export const FIELD_KINDS = Object.freeze([
  "text",
  "textarea",
  "number",
  "select",
  "segmented",
  "checkbox",
  "path-list",
  "readonly",
]);

const isFunction = (value) => typeof value === "function";

function normalizeOption(option) {
  if (typeof option === "string") return { value: option, label: option };
  if (!option || typeof option.value !== "string") {
    throw new Error("select option requires a string value");
  }
  return {
    value: option.value,
    label: option.label ?? option.value,
    description: option.description ?? null,
    disabled: option.disabled === true,
  };
}

/** Validate and normalize one field descriptor. Throws on authoring mistakes. */
export function defineField(input) {
  if (!input || typeof input.id !== "string" || input.id.length === 0) {
    throw new Error("field.id is required");
  }
  if (!FIELD_KINDS.includes(input.kind)) {
    throw new Error(`field ${input.id}: unknown kind ${String(input.kind)}`);
  }
  return {
    id: input.id,
    kind: input.kind,
    label: input.label ?? input.id,
    help: input.help ?? null,
    placeholder: input.placeholder,
    required: input.required === true,
    options: Array.isArray(input.options) ? input.options.map(normalizeOption) : undefined,
    optionsFrom: input.optionsFrom ?? null,
    emptyOptionLabel: input.emptyOptionLabel ?? null,
    default: input.default,
    min: input.min,
    max: input.max,
    step: input.step,
    rows: input.rows,
    unit: input.unit ?? null,
    visibleWhen: isFunction(input.visibleWhen) ? input.visibleWhen : null,
    enabledWhen: isFunction(input.enabledWhen) ? input.enabledWhen : null,
    validate: isFunction(input.validate) ? input.validate : null,
    testId: input.testId ?? null,
    ariaLabel: input.ariaLabel ?? null,
    colSpan: input.colSpan === 2 ? 2 : 1,
    // Summary control: `false` omits the field, a function formats it, and
    // the default is "label: value" for the kinds a reviewer reads.
    summary: input.summary === false ? false : isFunction(input.summary) ? input.summary : true,
  };
}

/** A permission group is declarative: the host declares statements, the catalog adds rules. */
export function definePermissionGroup(input) {
  const statements = (input.statements ?? []).map((statement) => {
    if (!statement || typeof statement.id !== "string") {
      throw new Error("permission statement.id is required");
    }
    return {
      id: statement.id,
      title: statement.title ?? statement.id,
      detail: statement.detail ?? null,
      decision: statement.decision ?? "info",
      source: statement.source ?? "config",
      when: isFunction(statement.when) ? statement.when : null,
    };
  });
  return {
    id: input.id ?? "permissions",
    title: input.title ?? "What this agent may do",
    description: input.description ?? null,
    kind: "permission",
    fields: [],
    statements,
    showCatalogRules: input.showCatalogRules !== false,
    showRoleAccess: input.showRoleAccess !== false,
  };
}

export function defineGroup(input) {
  if (!input || typeof input.id !== "string" || input.id.length === 0) {
    throw new Error("group.id is required");
  }
  if (input.kind === "permission") return definePermissionGroup(input);
  return {
    id: input.id,
    title: input.title ?? "",
    description: input.description ?? null,
    kind: "fields",
    fields: (input.fields ?? []).map(defineField),
    collapsible: input.collapsible === true,
    initiallyOpen: input.initiallyOpen !== false,
  };
}

/** Build a schema. Field ids are unique across all groups; duplicates throw. */
export function createLaunchSchema(input) {
  if (!input || !Array.isArray(input.groups)) {
    throw new Error("createLaunchSchema requires groups");
  }
  const groups = input.groups.map(defineGroup);
  const seen = new Map();
  for (const group of groups) {
    for (const field of group.fields) {
      if (seen.has(field.id)) {
        throw new Error(`duplicate field id "${field.id}" in groups "${seen.get(field.id)}" and "${group.id}"`);
      }
      seen.set(field.id, group.id);
    }
  }
  return {
    version: input.version ?? 1,
    id: input.id ?? "agent-launch",
    title: input.title ?? "",
    description: input.description ?? null,
    groups,
  };
}

export function fieldsOf(schema) {
  return schema.groups.flatMap((group) => group.fields);
}

export function isVisible(field, values) {
  return field.visibleWhen ? field.visibleWhen(values) === true : true;
}

export function isEnabled(field, values) {
  return field.enabledWhen ? field.enabledWhen(values) === true : true;
}

export function visibleFields(schema, values) {
  return fieldsOf(schema).filter((field) => isVisible(field, values));
}

function cloneDefault(value) {
  return Array.isArray(value) ? [...value] : value;
}

/** Fill in declared defaults without overwriting a supplied value. */
export function applyDefaults(schema, values = {}) {
  const next = { ...values };
  for (const field of fieldsOf(schema)) {
    if (next[field.id] === undefined && field.default !== undefined) {
      next[field.id] = cloneDefault(field.default);
    }
  }
  return next;
}

const isEmpty = (value) =>
  value === undefined ||
  value === null ||
  value === "" ||
  (Array.isArray(value) && value.length === 0);

/** Validate one field; returns a message or null. */
export function validateValue(field, value, values = {}) {
  if (field.validate) {
    const message = field.validate(value, values);
    if (message) return String(message);
  }
  if (field.required && isEmpty(value)) return `${field.label} is required.`;
  if (field.kind === "number" && !isEmpty(value)) {
    const number = Number(value);
    if (!Number.isFinite(number)) return `${field.label} must be a number.`;
    if (field.min !== undefined && number < field.min) return `${field.label} must be at least ${field.min}.`;
    if (field.max !== undefined && number > field.max) return `${field.label} must be at most ${field.max}.`;
  }
  return null;
}

/** Validate every visible field; returns errors keyed by field id. */
export function validateValues(schema, values = {}) {
  const errors = {};
  for (const field of fieldsOf(schema)) {
    if (!isVisible(field, values)) continue;
    const message = validateValue(field, values[field.id], values);
    if (message) errors[field.id] = message;
  }
  return { valid: Object.keys(errors).length === 0, errors };
}
