import {
  copyFileSync,
  existsSync,
  readdirSync,
  readFileSync,
  writeFileSync,
} from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const design = fileURLToPath(
  new URL("../../../../templates/design/", import.meta.url),
);
const controls = fileURLToPath(
  new URL("../../design-inputs/", import.meta.url),
);
const readJSON = (file) => JSON.parse(readFileSync(file, "utf8"));

function designSkills() {
  const root = fileURLToPath(
    new URL(
      "../../../prompt-manager/store/skills/packs/core/",
      import.meta.url,
    ),
  );
  const topics = new Set([
    "ui",
    "ux",
    "design",
    "typography",
    "motion",
    "web-design",
    "accessibility",
  ]);
  return readdirSync(root)
    .sort()
    .map((name) => join(root, name, "skill.json"))
    .filter((file) => existsSync(file))
    .map(readJSON)
    .filter(
      (skill) =>
        skill.status === "active" && skill.tags?.some((tag) => topics.has(tag)),
    )
    .map(({ id, description, tags }) => ({ id, description, tags }));
}

export function stageFieldwork(destination) {
  const aesthetics = join(design, "aesthetics");
  const fonts = join(design, "../../packages/design-fonts/fonts");
  for (const face of ["Archivo", "Literata"]) {
    for (const suffix of ["variable.ttf", "OFL.txt"]) {
      const file = `${face}-${suffix}`;
      copyFileSync(join(fonts, file), join(destination, file));
    }
  }
  const groups = readdirSync(aesthetics)
    .filter((file) => file.endsWith(".json"))
    .sort()
    .map((file) => {
      const { id, section, records } = readJSON(join(aesthetics, file));
      return {
        id,
        title: section,
        records: records.map(({ id, name, fields, failureModes }) => ({
          id,
          name,
          fields,
          failureModes,
        })),
      };
    });

  const kits = readdirSync(design)
    .filter((dir) => existsSync(join(design, dir, "kit.json")))
    .sort();
  const { archetypes } = readJSON(join(design, "archetypes.json"));
  const data = {
    designStandard: readFileSync(
      join(controls, "../cli/design-standard.txt"),
      "utf8",
    ).trim(),
    policies: readJSON(join(controls, "../cli/research.json")),
    library: { groups, kits, archetypes },
    resources: {
      skills: designSkills(),
      kits: kits.map((dir) => {
        const {
          id,
          name,
          feel,
          density,
          modes,
          type,
          motion,
          imagery,
          avoid,
          adapters,
        } = readJSON(join(design, dir, "kit.json"));
        return {
          id,
          name,
          feel,
          density,
          modes,
          type,
          motion,
          imagery,
          avoid,
          adapters: Object.keys(adapters || {}),
        };
      }),
    },
    inputs: readJSON(join(controls, "inputs.json")),
    studies: readJSON(join(controls, "references.json")),
  };

  writeFileSync(
    join(destination, "library.js"),
    Object.entries(data)
      .map(([key, value]) => `const ${key} = ${JSON.stringify(value)};\n`)
      .join(""),
  );
  for (const file of ["registry.js", "form.js"]) {
    copyFileSync(join(controls, file), join(destination, file));
  }
}
