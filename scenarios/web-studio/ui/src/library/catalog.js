/* global library, resources, design, studies */
const find = (selector) => document.querySelector(selector);
const search = find("input"),
  collection = find("select"),
  results = find("#results"),
  detail = find("article");
const mobile = matchMedia("(max-width: 680px)");
const element = (tag, text) => {
  const node = document.createElement(tag);
  node.textContent = String(text).replaceAll("**", "");
  return node;
};
const fields = design.groups.flatMap((group) => group.fields);
const supported = new Set(
  fields.flatMap((field) => field.options.map((option) => option.source)),
);
const styles = library.groups
  .flatMap((group) =>
    group.records.map((record) => ({
      type: "Styles",
      group: group.title,
      name: record.name,
      id: record.id,
      details: { ...record.fields, pitfalls: record.failureModes },
      apply: supported.has(record.id),
    })),
  )
  .sort((a, b) => Number(b.apply) - Number(a.apply));
const records = [
  ...styles,
  ...resources.kits.map(({ id, name, ...details }) => ({
    type: "Kits",
    name: name || id,
    id,
    details,
  })),
  ...design.groups.flatMap((group) =>
    group.fields.map((field) => ({
      type: "Capabilities",
      group: group.name,
      name: field.label,
      id: field.id,
      details: {
        guidance: field.guidance,
        ...Object.fromEntries(
          field.options.map((option) => [option.label, option.value]),
        ),
      },
    })),
  ),
  ...library.archetypes.map(({ id, ...details }) => ({
    type: "Archetypes",
    name: id,
    details,
  })),
  ...resources.skills.map(({ id, description, tags }) => ({
    type: "Skills",
    name: id,
    details: { description, tags, command: "prompt-manager skill read " + id },
  })),
  ...studies.map(({ name, url, ...details }) => ({
    type: "Studies",
    name,
    url,
    details,
  })),
];
let category = "All";
const categories = ["All", ...new Set(records.map((record) => record.type))];
for (const type of categories) {
  const button = element("button", type);
  button.onclick = () => {
    category = type;
    collection.value = "";
    filter();
    button.scrollIntoView({ block: "nearest", inline: "nearest" });
  };
  find("nav").append(button);
}
function inspect(record, button, focus = false) {
  results.querySelector("[aria-current]")?.removeAttribute("aria-current");
  button.setAttribute("aria-current", "true");
  const back = element("button", "← Results");
  back.onclick = () => {
    document.body.classList.remove("reading");
    button.focus();
  };
  detail.replaceChildren(
    back,
    element("small", record.group || record.type),
    element("h2", record.name),
  );
  if (record.apply || record.url?.startsWith("https://")) {
    const link = element(
      "a",
      record.apply ? "Open in Fieldwork →" : "Read original ↗",
    );
    link.href = record.apply
      ? "../#/system/studio/" + encodeURIComponent(record.id)
      : record.url;
    link.target = record.apply ? "_parent" : "_blank";
    link.rel = "noopener";
    detail.append(link);
  }
  const list = element("dl", "");
  for (const [key, value] of Object.entries(record.details)) {
    if (value == null || String(value).trim() === "") continue;
    list.append(
      element(
        "dt",
        key.replaceAll("_", " ").replace(/([a-z])([A-Z])/g, "$1 $2"),
      ),
      element("dd", Array.isArray(value) ? value.join(" · ") : value),
    );
  }
  detail.append(list);
  if (record.id) detail.append(element("code", record.id));
  const copy = element("button", "Copy for brief");
  copy.onclick = async () => {
    try {
      await navigator.clipboard.writeText(
        [record.name, record.id, record.url, list.innerText]
          .filter(Boolean)
          .join("\n"),
      );
      copy.textContent = "Copied";
    } catch {
      copy.textContent = "Select the text to copy manually";
    }
  };
  detail.append(copy);
  if (focus) {
    document.body.classList.add("reading");
    detail.focus();
  }
  detail.scrollTop = 0;
}
function filter() {
  const query = search.value.trim().toLowerCase();
  const matches = records.filter((record) =>
    [
      record.name,
      record.type,
      record.group,
      record.id,
      ...Object.values(record.details),
    ]
      .join(" ")
      .toLowerCase()
      .includes(query),
  );
  [...find("nav").children].forEach((button, index) => {
    const type = categories[index];
    button.setAttribute("aria-pressed", type === category);
    button.textContent =
      type +
      " " +
      matches.filter((record) => type === "All" || record.type === type).length;
  });
  const subset = matches.filter(
    (record) => category === "All" || record.type === category,
  );
  const groups = new Set(subset.map((record) => record.group).filter(Boolean));
  const previous = collection.value;
  collection.replaceChildren(new Option("All collections", ""));
  if (subset.some((record) => record.apply))
    collection.add(new Option("Available in Fieldwork", "apply"));
  for (const name of groups) collection.add(new Option(name, name));
  if (
    groups.has(previous) ||
    (previous === "apply" && subset.some((record) => record.apply))
  )
    collection.value = previous;
  collection.hidden = !groups.size;
  const items = subset.filter(
    (record) =>
      !collection.value ||
      (collection.value === "apply"
        ? record.apply
        : record.group === collection.value),
  );
  find("output").textContent = items.length + " found";
  results.replaceChildren();
  detail.replaceChildren();
  for (const record of items) {
    const button = element("button", record.name);
    button.append(element("small", record.group || record.type));
    button.onclick = () => inspect(record, button, true);
    results.append(button);
  }
  results.scrollTop = 0;
  if (items.length) inspect(items[0], results.firstChild);
  else {
    const reset = element("button", "Clear search and filters");
    reset.onclick = () => {
      search.value = "";
      category = "All";
      collection.value = "";
      filter();
      search.focus();
    };
    results.append(element("p", "No matching resources."), reset);
  }
}
search.oninput = () => {
  collection.value = "";
  filter();
};
collection.onchange = filter;
mobile.onchange = () => document.body.classList.remove("reading");
document.addEventListener("keydown", (event) => {
  if (event.key === "Escape" && mobile.matches)
    detail.querySelector("button")?.click();
});
filter();
