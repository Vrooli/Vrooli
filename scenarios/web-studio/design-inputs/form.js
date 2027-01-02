// Render the active subset. No dependency on a particular product or control ID.
function inputForm(root, registry, request, changed) {
  const current = registry.resolve(request);
  const show = new Set(current.document.fields.map((x) => x.id));
  root.replaceChildren();
  const groups = new Map();
  for (const f of registry.fields) {
    if (!show.has(f.id)) continue;
    if (!groups.has(f.group)) {
      const section = document.createElement("fieldset");
      const legend = document.createElement("legend");
      legend.textContent = f.group;
      section.append(legend);
      root.append(section);
      groups.set(f.group, section);
    }
    const row = document.createElement("label");
    row.textContent = f.label;
    const el = document.createElement(f.options ? "select" : "input");
    el.name = f.id;
    if (f.options) for (const o of f.options) el.add(new Option(o.label, o.id));
    else {
      el.type = f.type === "boolean" ? "checkbox" : f.type;
      for (const k of ["min", "max", "maxLength"])
        if (f[k] != null) el[k] = f[k];
      if (el.type !== "checkbox") el.required = true;
    }
    if (el.type === "checkbox") el.checked = current.values[f.id];
    else el.value = current.values[f.id];
    el.onchange = () => {
      if (!el.reportValidity()) return;
      const v =
        el.type === "checkbox"
          ? el.checked
          : el.type === "number"
            ? el.valueAsNumber
            : el.value;
      const pins = { ...request.pins, [f.id]: v };
      // Switching off a conditional section removes its overrides from this request.
      const known = { ...current.values, [f.id]: v };
      for (let i = 0; i < registry.fields.length; i++) {
        let deleted = false;
        for (const child of registry.fields)
          if (
            Object.hasOwn(known, child.id) &&
            Object.entries(child.when || {}).some(
              ([key, allowed]) => !allowed.includes(known[key]),
            )
          ) {
            delete pins[child.id];
            delete known[child.id];
            deleted = true;
          }
        if (!deleted) break;
      }
      const next = { ...request, pins };
      let result;
      try {
        result = registry.resolve(next);
      } catch (err) {
        el.setCustomValidity(err.message);
        el.reportValidity();
        el.setCustomValidity("");
        return;
      }
      changed(next, result);
    };
    row.append(el);
    groups.get(f.group).append(row);
  }
}
