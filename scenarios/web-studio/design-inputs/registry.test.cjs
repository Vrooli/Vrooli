const test = require("node:test");
const assert = require("node:assert/strict");
const make = require("./registry.js");
const brief = require("./inputs.json");
const opt = (id, requires) => ({ id, label: id, value: id, requires });
const language = {
  id: "language",
  label: "Language",
  default: "en",
  options: [opt("en"), opt("fr")],
};
const title = {
  id: "title",
  label: "Title",
  default: "lake",
  options: [
    opt("lake", { language: ["en"] }),
    opt("lac", { language: ["fr"] }),
  ],
};
const spec = (fields) => ({
  version: 1,
  groups: [{ name: "Editorial", fields }],
});

test("named fields resolve regardless of presentation order, without violating pins", () => {
  const a = make(spec([language, title])),
    b = make(spec([title, language]));
  const request = {
    sample: ["language", "title"],
    seed: 92,
    pins: { title: "lac" },
  };
  assert.deepEqual(a.resolve(request), b.resolve(request));
  assert.deepEqual(a.resolve(request).values, { language: "fr", title: "lac" });
  assert.throws(
    () => a.resolve({ pins: { language: "en", title: "lac" } }),
    /Incompatible/,
  );
});
test("unknown keys, invalid defaults and cyclic constraints fail before generation", () => {
  assert.throws(() => make(spec([title])), /Invalid requirement/);
  assert.throws(() => make(spec([language, language])), /duplicate/);
  assert.throws(
    () => make(spec([{ ...language, default: "es" }])),
    /Invalid value/,
  );
  assert.throws(
    () => make(spec([{ ...language, when: { title: ["lac"] } }, title])),
    /Circular/,
  );
  assert.throws(
    () => make(brief).resolve({ pins: { unknown: 1 } }),
    /Unknown pin/,
  );
});
test("seeded draws are stable when unrelated axes are added", () => {
  const a = make(spec([language])),
    b = make(spec([{ ...language, id: "other" }, language]));
  const outcomes = new Set();
  for (let seed = 0; seed < 64; seed++) {
    const request = { sample: ["language"], seed };
    const expected = a.resolve(request).values.language;
    outcomes.add(expected);
    assert.equal(expected, b.resolve(request).values.language);
  }
  assert.equal(outcomes.size, 2);
});
test("research policy is explicit, respects offline modes and excludes hidden controls", () => {
  const r = make(brief);
  assert.equal(r.resolve().document.research, "online");
  assert.equal(
    r.resolve({ pins: { research: "local" } }).document.research,
    "local",
  );
  const x = r.resolve({ pins: { research: "off" } });
  assert.equal(x.document.research, "off");
  assert.equal(x.values.referenceCount, undefined);
  assert.throws(() =>
    r.resolve({ pins: { research: "off", investigate: "hidden" } }),
  );
  assert.throws(() => r.resolve({ pins: { referenceCount: 0 } }));
  assert.throws(() => r.resolve({ sample: ["research"] }));
});
test("new fields and structured option values require no renderer changes", () => {
  const spec = structuredClone(brief);
  spec.groups.push({
    name: "Locale",
    fields: [
      { id: "rtl", label: "RTL", type: "boolean", default: false },
      {
        id: "format",
        label: "Format",
        default: "metric",
        options: [{ id: "metric", label: "Metric", value: { distance: "km" } }],
      },
    ],
  });
  const r = make(spec).resolve({ pins: { rtl: true } });
  assert.equal(r.values.rtl, true);
  assert.deepEqual(r.document.fields.at(-1).value.setting, { distance: "km" });
});

test("the form and the installed prompt policies offer identical choices", () => {
  for (const definition of [
    require("../cli/motion.json"),
    require("../cli/ambition.json"),
  ]) {
    assert.deepEqual(
      brief.groups.flatMap((g) => g.fields).find((f) => f.id === definition.id),
      definition,
    );
  }
});

test("motion policy defaults to the agent and stays out of random draws", () => {
  const definition = require("../cli/motion.json");
  const registry = make(brief);
  assert.equal(registry.resolve().values.motionPolicy, "auto");
  assert.throws(
    () => registry.resolve({ sample: ["motionPolicy"] }),
    /Cannot sample/,
  );
  for (const { id } of definition.options) {
    assert.equal(
      registry.resolve({ pins: { motionPolicy: id } }).values.motionPolicy,
      id,
    );
  }
});

test("inherited decisions retain their source, cannot be shuffled or silently replaced", () => {
  const r = make(spec([language, title]));
  const inherited = {
    language: { value: "fr", source: "capture/baseline-v3" },
  };
  for (let seed = 0; seed < 40; seed++) {
    const x = r.resolve({ inherited, sample: ["language", "title"], seed });
    assert.equal(x.values.title, "lac");
    assert.equal(x.document.fields[0].origin, "Inherited");
    assert.equal(x.document.fields[0].source, "capture/baseline-v3");
  }
  assert.throws(
    () => r.resolve({ inherited, pins: { language: "en" } }),
    /conflicts/,
  );
  assert.throws(
    () => r.resolve({ inherited, pins: { title: "lake" } }),
    /Incompatible/,
  );
  assert.throws(
    () => r.resolve({ inherited: { language: { value: "fr" } } }),
    /source/,
  );
});
