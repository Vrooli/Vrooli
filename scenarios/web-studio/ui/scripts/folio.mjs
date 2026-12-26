import { createHash } from "node:crypto";
import { mkdirSync, readFileSync, writeFileSync, rmSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { join } from "node:path";
import { runInNewContext } from "node:vm";

export function catalogRecords({ library, resources, design, studies }) {
  const fields = design.groups.flatMap((group) => group.fields);
  const supported = new Set(
    fields.flatMap((field) => field.options.map((option) => option.source)),
  );
  const types = {
    aesthetic: "Styles",
    surface: "Materials",
    comparison: "Comparisons",
    fusion: "Combinations",
    reference: "Reference leads",
    timeline: "History",
  };
  const styles = library.groups
    .flatMap((group) =>
      group.records.map((record) => ({
        type: types[record.kind],
        group: group.title,
        name: record.name,
        id: record.id,
        details: {
          ...Object.fromEntries(Object.entries(record.fields).slice(1)),
          pitfalls: record.failureModes,
        },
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
      id,
      name: id.replaceAll("-", " "),
      details,
    })),
    ...resources.skills.map(({ id, description, tags }) => ({
      type: "Skills",
      id,
      name: id.replaceAll("-", " "),
      details: {
        description,
        tags,
        command: "prompt-manager skill read " + id,
      },
    })),
    ...studies.map(({ name, url, ...details }) => ({
      type: "Studies",
      id: url,
      name,
      url,
      details,
    })),
  ];
  return records;
}
const digest = (value) => createHash("sha256").update(value).digest("hex");
export function stageFolio(dist) {
  const dir = join(dist, "library");
  const source = (name) => readFileSync(join(dist, name), "utf8");
  // Run the same static declarations used by the interactive guide.
  const data = runInNewContext(
    source("fieldwork/library.js") +
      "\n" +
      source("fieldwork/choices.js") +
      "\n;({library,resources,design,studies})",
  );
  const renderer = join(dir, "posters.js");
  const render = runInNewContext(readFileSync(renderer, "utf8") + "\n;poster");
  const records = catalogRecords(data);
  const ids = new Set(),
    images = new Set();
  mkdirSync(join(dir, "specimens"), { recursive: true });
  for (const r of records) {
    const key = r.type + "/" + r.id;
    if (!r.type || !r.id || ids.has(key))
      throw Error("Invalid or duplicated catalog key " + key);
    ids.add(key);
    // Metadata alone can stay identical across changes to the method or adapters.
    const origin = {
      Skills:
        "../../../prompt-manager/store/skills/packs/core/" + r.id + "/SKILL.md",
      Kits: "../../../../templates/design/" + r.id + "/kit.json",
    }[r.type];
    r.revision = digest(
      JSON.stringify(r) +
        (origin
          ? readFileSync(
              fileURLToPath(new URL(origin, import.meta.url)),
              "utf8",
            )
          : ""),
    );
    r.specimens = [];
    if (r.type !== "Styles") continue;
    for (let index = 0; index < 3; index++) {
      const art = render(r, index);
      if (!art) continue;
      const svg = art.replace(
        /^<svg\b(?![^>]*xmlns=)/,
        '<svg xmlns="http://www.w3.org/2000/svg"',
      );
      const revision = digest(svg);
      if (
        !svg.startsWith("<svg") ||
        !svg.includes("</svg>") ||
        /NaN|undefined|<script\b|<foreignObject/i.test(svg) ||
        images.has(revision)
      )
        throw Error("Invalid or duplicate specimen " + key + " " + index);
      images.add(revision);
      const path = "library/specimens/" + revision + ".svg";
      writeFileSync(join(dist, path), svg);
      r.specimens.push({ path, revision });
    }
  }
  const json = JSON.stringify(records);
  writeFileSync(join(dir, "catalog.json"), json);
  writeFileSync(join(dir, "records.js"), "const records = " + json + ";\n");
  rmSync(renderer);
  return records;
}
