import { test } from "node:test";
import assert from "node:assert/strict";
import {
  applyDefaults,
  createLaunchSchema,
  defineField,
  fieldsOf,
  isEnabled,
  isVisible,
  validateValue,
  validateValues,
  visibleFields,
} from "../src/schema.js";

const schema = createLaunchSchema({
  id: "test",
  groups: [
    { id: "mode", fields: [{ id: "mode", kind: "segmented", label: "Mode", options: ["a", "b"], default: "a" }] },
    {
      id: "custom",
      title: "Custom",
      fields: [
        { id: "roleRef", kind: "select", label: "Role", required: true, visibleWhen: (v) => v.mode === "b" },
        { id: "maxTurns", kind: "number", label: "Max Turns", default: 100, min: 1, max: 1000, unit: "turns" },
        { id: "network", kind: "select", label: "Network", default: "none", options: [
          { value: "none", label: "None" },
          { value: "full", label: "Full" },
        ] },
      ],
    },
  ],
});

test("rejects an unknown field kind", () => {
  assert.throws(() => defineField({ id: "x", kind: "color" }), /unknown kind/);
});

test("rejects duplicate field ids across groups", () => {
  assert.throws(
    () => createLaunchSchema({ groups: [{ id: "a", fields: [{ id: "dup", kind: "text" }] }, { id: "b", fields: [{ id: "dup", kind: "text" }] }] }),
    /duplicate field id "dup"/,
  );
});

test("applyDefaults fills declared defaults without overwriting a value", () => {
  const values = applyDefaults(schema, { mode: "b" });
  assert.equal(values.mode, "b");
  assert.equal(values.maxTurns, 100);
  assert.equal(values.network, "none");
});

test("visibility follows visibleWhen", () => {
  assert.equal(isVisible(fieldsOf(schema).find((f) => f.id === "roleRef"), { mode: "a" }), false);
  assert.equal(isVisible(fieldsOf(schema).find((f) => f.id === "roleRef"), { mode: "b" }), true);
  assert.deepEqual(visibleFields(schema, { mode: "a" }).map((f) => f.id), ["mode", "maxTurns", "network"]);
});

test("enabled follows enabledWhen (default enabled)", () => {
  const field = defineField({ id: "f", kind: "text", enabledWhen: () => false });
  assert.equal(isEnabled(field, {}), false);
});

test("required, range and custom validation messages", () => {
  const role = fieldsOf(schema).find((f) => f.id === "roleRef");
  assert.equal(validateValue(role, "", {}), "Role is required.");
  const turns = fieldsOf(schema).find((f) => f.id === "maxTurns");
  assert.equal(validateValue(turns, 0, {}), "Max Turns must be at least 1.");
  assert.equal(validateValue(turns, 5000, {}), "Max Turns must be at most 1000.");
  assert.equal(validateValue(turns, "abc", {}), "Max Turns must be a number.");
  assert.equal(validateValue(turns, 250, {}), null);

  const custom = defineField({ id: "c", kind: "text", label: "C", validate: (v) => (v === "bad" ? "No good." : null) });
  assert.equal(validateValue(custom, "bad", {}), "No good.");
});

test("validateValues skips hidden fields and reports only visible errors", () => {
  const hidden = validateValues(schema, { mode: "a" });
  assert.equal(hidden.valid, true);
  const shown = validateValues(schema, { mode: "b" });
  assert.equal(shown.valid, false);
  assert.deepEqual(Object.keys(shown.errors), ["roleRef"]);
});
