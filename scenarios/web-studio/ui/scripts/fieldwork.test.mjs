import { expect, test } from "vitest";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { runInNewContext } from "node:vm";
import { stageFieldwork } from "./fieldwork.mjs";

test("Fieldwork serves shared controls and templates without workspace history", () => {
  const dir = mkdtempSync(join(tmpdir(), "studio-fieldwork-"));
  try {
    stageFieldwork(dir);
    const script = ["library.js", "registry.js", "form.js"]
      .map((file) => readFileSync(join(dir, file), "utf8"))
      .join("\n");
    const { library, resources, studies, inputForm, fields } = runInNewContext(
      script +
        "\n({ library, resources, studies, inputForm, fields: designRegistry(inputs).resolve({}).document.fields })",
    );
    expect(typeof inputForm).toBe("function");
    expect(fields.some((field) => field.id === "research")).toBe(true);
    expect(studies.length).toBeGreaterThan(0);
    expect(
      library.groups.flatMap((group) => group.records).length,
    ).toBeGreaterThan(0);
    const records = library.groups.flatMap((group) => group.records);
    for (const record of records) {
      expect(record.name).toBe(Object.values(record.fields)[0].replaceAll("**", ""));
    }
    expect(records.filter((record) => record.kind === "timeline").map((record) => record.id))
      .toEqual(Array.from({ length: 10 }, (_, index) => "design-history-timeline-" + (2017 + index)));
    expect(library.kits).toContain("vrooli-default");
    expect(resources.kits.map((kit) => kit.id)).toEqual(library.kits);
    expect(resources.skills).toContainEqual(
      expect.objectContaining({
        id: "experiential-ui-design",
        description: expect.any(String),
      }),
    );
    expect(
      resources.skills.every((skill) => Object.keys(skill).length === 3),
    ).toBe(true);
    expect(library.archetypes.length).toBeGreaterThan(0);
    expect(Object.keys(library).sort()).toEqual([
      "archetypes",
      "groups",
      "kits",
    ]);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});
