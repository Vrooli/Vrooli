// The same resolver runs in an offline proposal and in the agent's Node process.
function designRegistry(spec) {
  const byId = new Map();
  const order = [];
  const requireThat = (condition, msg) => {
    if (!condition) throw Error(msg);
  };
  const key = /^[a-z][A-Za-z0-9_-]*$/;
  const text = (x) => typeof x === "string" && x.trim().length > 0;
  const matches = (rules, values) =>
    Object.entries(rules || {}).every(([id, allowed]) =>
      allowed.includes(values[id]),
    );
  requireThat(
    spec.version === 1 && spec.groups?.length,
    "Expected version 1 and groups",
  );
  for (const group of spec.groups) {
    requireThat(
      text(group.name) && group.fields?.length,
      "Expected a named group with fields",
    );
    for (const field of group.fields) {
      const { id, label, options, type } = field;
      requireThat(
        text(id) && key.test(id) && text(label) && !byId.has(id),
        "Invalid or duplicate field " + id,
      );
      if (options) {
        requireThat(
          options.length &&
            new Set(options.map((o) => o.id)).size === options.length,
          "Empty or duplicate options: " + id,
        );
        for (const o of options)
          requireThat(
            text(o.id) &&
              key.test(o.id) &&
              text(o.label) &&
              o.value !== undefined,
            "Invalid option: " + id,
          );
      } else
        requireThat(
          ["text", "number", "boolean"].includes(type),
          "Missing control type: " + id,
        );
      byId.set(id, {
        ...field,
        group: group.name,
        source: field.source || group.source,
      });
    }
  }
  // Sort dependencies independently of the order chosen by the interface designer.
  const pending = new Set();
  function visit(f) {
    if (order.includes(f)) return;
    requireThat(!pending.has(f.id), "Circular requirement: " + f.id);
    pending.add(f.id);
    for (const rules of [f.when, ...(f.options || []).map((o) => o.requires)]) {
      for (const [parent, allowed] of Object.entries(rules || {})) {
        const p = byId.get(parent);
        requireThat(
          p?.options &&
            Array.isArray(allowed) &&
            allowed.length &&
            allowed.every((id) => p.options.some((o) => o.id === id)),
          "Invalid requirement: " + parent + " in " + f.id,
        );
        visit(p);
      }
    }
    pending.delete(f.id);
    order.push(f);
  }
  byId.forEach(visit);
  if (spec.researchField)
    requireThat(
      byId
        .get(spec.researchField)
        ?.options?.every((o) => ["online", "local", "off"].includes(o.id)),
      "Invalid research field",
    );
  function validate(f, x) {
    const valid = f.options
      ? f.options.some((o) => o.id === x)
      : f.type === "number"
        ? Number.isFinite(x) &&
          x >= (f.min ?? -Infinity) &&
          x <= (f.max ?? Infinity)
        : f.type === "text"
          ? text(x) && x.length <= (f.maxLength ?? 4096)
          : typeof x === "boolean";
    requireThat(valid, "Invalid value for " + f.id);
  }
  for (const f of order) validate(f, f.default);
  for (const preset of spec.presets || [])
    for (const [id, v] of Object.entries(preset.values)) {
      requireThat(byId.has(id), "Unknown preset field " + id);
      validate(byId.get(id), v);
    }
  function hash(s) {
    let x = 2166136261;
    for (const c of s) x = Math.imul(x ^ c.charCodeAt(0), 16777619);
    return x >>> 0;
  }
  function resolve({
    preset = 0,
    seed = 0,
    pins = {},
    sample = [],
    inherited = {},
  } = {}) {
    const constraints = { ...pins };
    for (const [id, lock] of Object.entries(inherited)) {
      requireThat(
        lock && text(lock.source),
        "Missing inherited source for " + id,
      );
      requireThat(
        !Object.hasOwn(pins, id) || pins[id] === lock.value,
        "Pin conflicts with inherited " + id,
      );
      constraints[id] = lock.value;
    }
    const defaults = spec.presets?.[preset]?.values || {};
    requireThat(Number.isSafeInteger(seed), "Expected an integer seed");
    requireThat(preset === 0 || spec.presets?.[preset], "Unknown preset");
    for (const [id, v] of Object.entries(constraints)) {
      requireThat(byId.has(id), "Unknown pin " + id);
      validate(byId.get(id), v);
    }
    for (const id of sample)
      requireThat(
        byId.get(id)?.options && byId.get(id).sample !== false,
        "Cannot sample " + id,
      );
    const values = Object.create(null),
      result = [];
    // A downstream pin may require a different compatible upstream value.
    // Try the preferred value first, then follow catalog order, retaining all explicit pins.
    let remaining = 20000;
    function choose(n) {
      if (n === order.length) return true;
      requireThat(
        --remaining >= 0,
        "Too many conflicting choices. Narrow the request.",
      );
      const f = order[n],
        id = f.id,
        pinned = Object.hasOwn(constraints, id);
      if (!matches(f.when, values)) return !pinned && choose(n + 1);
      const initial = defaults[id] ?? f.default;
      const pool = f.options
        ? f.options.filter((o) => matches(o.requires, values)).map((o) => o.id)
        : [constraints[id] ?? initial];
      const sampled = !pinned && sample.includes(id);
      const first = pinned
        ? constraints[id]
        : sampled
          ? pool[hash(seed + "/" + id) % pool.length]
          : initial;
      const tries = pinned ? [first] : [...new Set([first, ...pool])];
      for (const x of tries) {
        if (!pool.includes(x)) continue;
        values[id] = x;
        const o = f.options?.find((o) => o.id === x);
        const origin = Object.hasOwn(inherited, id)
          ? "Inherited"
          : pinned
            ? "Pinned"
            : x !== first
              ? "Adapted"
              : sampled
                ? "Seeded"
                : "Authored";
        const value = o ? { id: o.id, label: o.label, setting: o.value } : x;
        const source = inherited[id]?.source || o?.source || f.source;
        const guidance = [f.guidance, o?.guidance].filter(Boolean).join(" ");
        result.push({
          id,
          label: f.label,
          group: f.group,
          value,
          origin,
          ...(source ? { source } : {}),
          ...(guidance ? { guidance } : {}),
        });
        if (choose(n + 1)) return true;
        result.pop();
        delete values[id];
      }
      return false;
    }
    requireThat(
      choose(0),
      "Incompatible pinned choices: " + Object.keys(constraints).join(", "),
    );
    return {
      values: { ...values },
      document: {
        version: 1,
        ...(spec.researchField ? { research: values[spec.researchField] } : {}),
        fields: result,
      },
    };
  }
  return { resolve, fields: [...byId.values()] };
}
if (typeof module !== "undefined") module.exports = designRegistry;
