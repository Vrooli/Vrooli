// @vrooli/agent-launch — the shared, data-driven launch form.
//
// One component renders any agent-launch surface from a schema: what the agent
// does, its model/runner, limits and budget, tools and target, and — plainly —
// what it is permitted to do. It owns the states every launch surface needs
// (empty, loading, error, disabled, busyless-ready), keyboard and screen-reader
// behaviour, and the design tokens. Hosts supply data, not markup.
//
// Authored in plain ESM with createElement so the package needs no build step
// to be consumable (see packages/goal-brief for the same build-free model).
import { createElement as h, useMemo, useRef, useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Textarea } from "@vrooli/react-component-library/Textarea/1";
import { Checkbox } from "@vrooli/react-component-library/Checkbox/1";
import { Badge } from "@vrooli/react-component-library/Badge/1";
import { isEnabled, isVisible, validateValues } from "./schema.js";
import { summarizeLaunch } from "./resolve.js";
import "./styles.css";

const cx = (...values) => values.filter(Boolean).join(" ");

function fieldDomId(schema, fieldId) {
  return `ala-${schema.id}-${fieldId}`.replace(/[^A-Za-z0-9_-]/g, "-");
}

function FieldLabel({ field, htmlFor }) {
  return h(
    "label",
    { className: "ala-label", htmlFor },
    field.label,
    field.required ? h("span", { className: "ala-required", "aria-hidden": "true" }, " *") : null,
  );
}

function FieldHelp({ id, field, error }) {
  if (!field.help && !error) return null;
  return h(
    "p",
    { id, className: cx("ala-help", error && "ala-help--error"), role: error ? "alert" : undefined },
    error ?? field.help,
  );
}

function TextField({ field, value, disabled, describedBy, invalid, onChange, id }) {
  return h(Input, {
    id,
    type: field.kind === "number" ? "number" : "text",
    value: value ?? "",
    placeholder: field.placeholder,
    disabled,
    required: field.required,
    min: field.min,
    max: field.max,
    step: field.step,
    "aria-describedby": describedBy,
    "aria-invalid": invalid ? true : undefined,
    "data-testid": field.testId ?? undefined,
    onChange: (event) => onChange(event.target.value),
  });
}

function NumberField({ field, value, disabled, describedBy, invalid, onChange, onBlur, id }) {
  return h("input", {
    id,
    className: "ala-input ala-input--number",
    type: "number",
    value: value ?? "",
    placeholder: field.placeholder,
    disabled,
    required: field.required,
    min: field.min,
    max: field.max,
    step: field.step,
    inputMode: "numeric",
    "aria-describedby": describedBy,
    "aria-invalid": invalid ? true : undefined,
    "data-testid": field.testId ?? undefined,
    onChange: (event) => onChange(event.target.value === "" ? "" : Number(event.target.value)),
    onBlur: () => onBlur?.(),
  });
}

function SelectField({ field, value, disabled, describedBy, invalid, onChange, id, options }) {
  const resolved = options ?? field.options ?? [];
  const hasEmpty = resolved.some((option) => option.value === "");
  return h(
    "select",
    {
      id,
      className: "ala-select",
      value: value ?? "",
      disabled,
      required: field.required,
      "aria-describedby": describedBy,
      "aria-invalid": invalid ? true : undefined,
      "data-testid": field.testId ?? undefined,
      onChange: (event) => onChange(event.target.value),
    },
    field.emptyOptionLabel && !hasEmpty ? h("option", { value: "" }, field.emptyOptionLabel) : null,
    resolved.map((option) => h("option", { key: option.value, value: option.value, disabled: option.disabled }, option.label)),
  );
}

function SegmentedField({ field, value, disabled, describedBy, onChange, id }) {
  const options = field.options ?? [];
  const active = value ?? options[0]?.value;
  const onKeyDown = (event) => {
    const index = options.findIndex((option) => option.value === active);
    let nextIndex = null;
    if (event.key === "ArrowRight" || event.key === "ArrowDown") nextIndex = (index + 1) % options.length;
    else if (event.key === "ArrowLeft" || event.key === "ArrowUp") nextIndex = (index - 1 + options.length) % options.length;
    else if (event.key === "Home") nextIndex = 0;
    else if (event.key === "End") nextIndex = options.length - 1;
    if (nextIndex === null) return;
    event.preventDefault();
    onChange(options[nextIndex].value);
    document.getElementById(`${id}-${options[nextIndex].value}`)?.focus();
  };
  return h(
    "div",
    {
      className: "ala-segmented",
      role: "tablist",
      "aria-label": field.label,
      "aria-describedby": describedBy,
      "data-testid": field.testId ?? undefined,
      onKeyDown,
    },
    options.map((option) =>
      h(
        "button",
        {
          key: option.value,
          type: "button",
          role: "tab",
          id: `${id}-${option.value}`,
          className: cx("ala-segment", option.value === active && "ala-segment--active"),
          "aria-selected": option.value === active,
          tabIndex: option.value === active ? 0 : -1,
          disabled: disabled || option.disabled,
          onClick: () => onChange(option.value),
        },
        option.label,
      ),
    ),
  );
}

function CheckboxField({ field, value, disabled, onChange, id }) {
  return h(Checkbox, {
    id,
    checked: value === true,
    disabled,
    label: field.label,
    description: field.help ?? undefined,
    "data-testid": field.testId ?? undefined,
    onCheckedChange: (checked) => onChange(checked),
  });
}

function ReadonlyField({ field, values }) {
  const rendered = field.render ? field.render(values) : null;
  if (!rendered) return null;
  return h(
    "div",
    { className: "ala-readonly", "data-testid": field.testId ?? undefined },
    h("span", { className: "ala-readonly-label" }, field.label),
    h("div", { className: "ala-readonly-value" }, rendered),
  );
}

function resolveOptions(field, sources) {
  if (Array.isArray(field.options)) return field.options;
  const key = field.optionsFrom;
  if (!key || !sources) return [];
  const source = sources[key];
  if (typeof source === "function") return source(sources);
  return Array.isArray(source) ? source : [];
}

function Field({ field, id, values, sources, disabledAll, errors, attempted, onChange }) {
  const helpId = `${id}-help`;
  const error = attempted ? errors[field.id] : null;
  const invalid = Boolean(error);
  const describedBy = field.help || error ? helpId : undefined;
  const disabled = disabledAll || !isEnabled(field, values);
  const value = values[field.id];
  const setValue = (next) => onChange(field.id, next);

  // A number field snaps to its declared range or its default on blur, so an
  // out-of-range draft never silently reaches the run request.
  function clampNumber() {
    const current = values[field.id];
    if (current === "" || current === undefined || current === null) return;
    const number = Number(current);
    if (!Number.isFinite(number) || (field.min !== undefined && number < field.min)) {
      if (field.default !== undefined) setValue(field.default);
      return;
    }
    const min = field.min ?? number;
    const max = field.max ?? number;
    const clamped = Math.min(Math.max(number, min), max);
    if (clamped !== number) setValue(clamped);
  }

  let control = null;
  switch (field.kind) {
    case "textarea":
      control = h(Textarea, {
        id,
        value: value ?? "",
        placeholder: field.placeholder,
        rows: field.rows ?? 4,
        disabled,
        "aria-describedby": describedBy,
        "aria-invalid": invalid ? true : undefined,
        "data-testid": field.testId ?? undefined,
        onChange: (event) => setValue(event.target.value),
      });
      break;
    case "select":
      control = h(SelectField, { field, id, value, disabled, describedBy, invalid, options: resolveOptions(field, sources), onChange: setValue });
      break;
    case "segmented":
      control = h(SegmentedField, { field, id, value, disabled, describedBy, onChange: setValue });
      break;
    case "checkbox":
      return h("div", { className: "ala-field ala-field--checkbox", "data-col": field.colSpan }, h(CheckboxField, { field, id, value, disabled, onChange: setValue }));
    case "number":
      control = h(NumberField, { field, id, value, disabled, describedBy, invalid, onChange: setValue, onBlur: clampNumber });
      break;
    case "readonly":
      return h("div", { className: "ala-field", "data-col": field.colSpan }, h(ReadonlyField, { field, values }));
    default:
      control = h(TextField, { field, id, value, disabled, describedBy, invalid, onChange: setValue });
  }

  return h(
    "div",
    { className: cx("ala-field", invalid && "ala-field--invalid"), "data-col": field.colSpan },
    h(FieldLabel, { field, htmlFor: id }),
    control,
    h(FieldHelp, { id: helpId, field, error }),
  );
}

export function PermissionSheet({ title = "What this agent may do", description = null, statements = [], counts = { allow: 0, ask: 0, deny: 0, info: 0 }, testId = "agent-launch-permissions" }) {
  const titleId = `ala-${testId}-title`;
  return h(
    "section",
    { className: "ala-permissions", "aria-labelledby": titleId, "data-testid": testId },
    h(
      "div",
      { className: "ala-permissions-head" },
      h("h3", { id: titleId, className: "ala-permissions-title" }, title),
      h(
        "div",
        { className: "ala-permissions-counts", "aria-label": "Permission summary" },
        counts.allow > 0 ? h(Badge, { variant: "success", size: "sm" }, `${counts.allow} allowed`) : null,
        counts.ask > 0 ? h(Badge, { variant: "warning", size: "sm" }, `${counts.ask} need approval`) : null,
        counts.deny > 0 ? h(Badge, { variant: "danger", size: "sm" }, `${counts.deny} blocked`) : null,
      ),
    ),
    description ? h("p", { className: "ala-permissions-description" }, description) : null,
    statements.length === 0
      ? h("p", { className: "ala-permissions-empty" }, "No permission statements are available for this selection yet.")
      : h(
          "ul",
          { className: "ala-statements", role: "list" },
          statements.map((entry) =>
            h(
              "li",
              { key: entry.id, className: cx("ala-statement", `ala-statement--${entry.tone}`), "data-decision": entry.decision, "data-source": entry.source },
              h("span", { className: "ala-dot", "aria-hidden": "true" }),
              h(
                "div",
                { className: "ala-statement-body" },
                h("p", { className: "ala-statement-title" }, entry.title),
                entry.detail ? h("p", { className: "ala-statement-detail" }, entry.detail) : null,
              ),
            ),
          ),
        ),
  );
}

function PermissionGroup({ group, statements, counts }) {
  return h(PermissionSheet, { title: group.title, description: group.description, statements, counts, testId: `agent-launch-permissions-${group.id}` });
}

function SkeletonRows() {
  return h(
    "div",
    { className: "ala-skeleton", "aria-hidden": "true" },
    [0, 1, 2].map((row) => h("div", { key: row, className: "ala-skeleton-row" })),
  );
}

function StateNotice({ tone, title, message, action }) {
  return h(
    "div",
    { className: cx("ala-notice", `ala-notice--${tone}`), role: tone === "error" ? "alert" : "status" },
    h("div", { className: "ala-notice-body" }, title ? h("p", { className: "ala-notice-title" }, title) : null, message ? h("p", { className: "ala-notice-message" }, message) : null),
    action ?? null,
  );
}

export function AgentLaunchForm(props) {
  const {
    schema,
    values = {},
    onValuesChange,
    onFieldChange,
    sources = {},
    state = "ready",
    error = null,
    loadingLabel = "Loading launch options…",
    emptyTitle = "Nothing to launch yet",
    emptyMessage = "No options are available. Set up a profile or role, then try again.",
    disabledReason = null,
    busy = false,
    submitLabel = "Launch",
    busyLabel = "Launching…",
    secondaryLabel = null,
    onSecondary,
    onSubmit,
    showPermissions = true,
    testId = "agent-launch-form",
    className,
    slots = {},
    header = null,
  } = props;

  const [attempted, setAttempted] = useState(false);
  const firstInvalidRef = useRef(null);

  const validation = useMemo(() => validateValues(schema, values), [schema, values]);
  const roleFieldId = sources.roleFieldId ?? "roleRef";
  const role = useMemo(() => {
    const ref = values?.[roleFieldId];
    if (!sources.roleCatalog || !ref) return null;
    return (sources.roleCatalog.roles ?? []).find((entry) => entry.roleRef === ref) ?? null;
  }, [sources.roleCatalog, values, roleFieldId]);

  const { text, permissionSheet, permissionCounts } = useMemo(
    () => summarizeLaunch(schema, values, { role: sources.resolveRole ? sources.resolveRole(values) : role, permissionCatalog: sources.permissionCatalog }),
    [schema, values, sources, role],
  );

  function setField(id, value) {
    const next = { ...values, [id]: value };
    onFieldChange?.(id, value, next);
    onValuesChange?.(next);
  }

  function submit() {
    setAttempted(true);
    if (!validation.valid) {
      const firstId = Object.keys(validation.errors)[0];
      firstInvalidRef.current = firstId;
      document.getElementById(fieldDomId(schema, firstId))?.focus();
      return;
    }
    onSubmit?.(values);
  }

  const headerNode = header ?? (schema.title || schema.description
    ? h(
        "header",
        { className: "ala-head" },
        schema.title ? h("h2", { className: "ala-title" }, schema.title) : null,
        schema.description ? h("p", { className: "ala-description" }, schema.description) : null,
      )
    : null);

  const groups = schema.groups.filter((group) => (group.kind === "permission" ? showPermissions : true));

  const activeState = state;
  const interactive = activeState !== "loading" && activeState !== "error" && activeState !== "empty";
  const disabledAll = !interactive || busy || activeState === "disabled" || disabledReason !== null;
  const submitDisabled = disabledAll;

  return h(
    "form",
    {
      className: cx("ala-form", className),
      "data-testid": testId,
      "data-state": activeState,
      noValidate: true,
      onSubmit: (event) => {
        event.preventDefault();
        submit();
      },
    },
    headerNode,

    error ? h("div", { className: "ala-form-error" }, h(StateNotice, { tone: "error", title: "The launch could not be started", message: error })) : null,

    activeState === "loading" ? h("div", { className: "ala-body" }, h("p", { className: "ala-sr-only", role: "status" }, loadingLabel), h(SkeletonRows)) : null,

    activeState === "error"
      ? h("div", { className: "ala-body" }, h(StateNotice, { tone: "error", title: "Could not load launch options", message: sources.errorMessage ?? "The launch service is unavailable.", action: props.onRetry ? h(Button, { variant: "secondary", size: "sm", type: "button", onClick: props.onRetry }, "Retry") : null }))
      : null,

    activeState === "empty"
      ? h("div", { className: "ala-body" }, h(StateNotice, { tone: "info", title: emptyTitle, message: emptyMessage }))
      : null,

    interactive
      ? h(
          "div",
          { className: "ala-body" },
          activeState === "disabled" && disabledReason
            ? h(StateNotice, { tone: "warning", title: "Launch is unavailable", message: disabledReason })
            : null,
          groups.map((group) =>
            group.kind === "permission"
              ? h(PermissionGroup, { key: group.id, group, statements: permissionSheet, counts: permissionCounts })
              : h(
                  "fieldset",
                  {
                    key: group.id,
                    className: "ala-group",
                    "data-testid": `agent-launch-group-${group.id}`,
                    hidden: !group.fields.some((field) => isVisible(field, values)) && !slots[group.id],
                  },
                  group.title ? h("legend", { className: "ala-legend" }, group.title) : null,
                  group.description ? h("p", { className: "ala-group-description" }, group.description) : null,
                  h(
                    "div",
                    { className: "ala-grid" },
                    group.fields.filter((field) => isVisible(field, values)).map((field) =>
                      h(Field, { key: field.id, field, id: fieldDomId(schema, field.id), values, sources, disabledAll, errors: validation.errors, attempted, onChange: setField }),
                    ),
                  ),
                  slots[group.id] ? h("div", { className: "ala-slot", "data-slot": group.id }, slots[group.id]) : null,
                ),
          ),
        )
      : null,

    interactive && (onSubmit || onSecondary)
      ? h(
          "footer",
          { className: "ala-footer" },
          h("p", { className: "ala-summary", "data-testid": "agent-launch-summary", title: text }, text || disabledReason || ""),
          h(
            "div",
            { className: "ala-actions", role: "group", "aria-label": "Launch actions" },
            onSecondary && secondaryLabel ? h(Button, { type: "button", variant: "secondary", onClick: onSecondary, disabled: busy }, secondaryLabel) : null,
            onSubmit
              ? h(
                  Button,
                  {
                    type: "submit",
                    variant: "primary",
                    disabled: submitDisabled,
                    "data-testid": "agent-launch-submit",
                    "aria-busy": busy ? true : undefined,
                  },
                  busy ? busyLabel : submitLabel,
                )
              : null,
          ),
        )
      : null,
  );
}

export default AgentLaunchForm;
