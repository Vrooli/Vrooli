import { describe, expect, it } from "vitest";

import type { ComponentStory } from "../api/components";
import { parseStories } from "./stories";

function row(stories: unknown[]): ComponentStory {
  return {
    id: "contract-1",
    version: "1.0.0",
    sourcePath: "Asset.tsx",
    argsJson: "{}",
    storiesJson: JSON.stringify(stories),
  } as unknown as ComponentStory;
}

describe("parseStories", () => {
  it("carries the read model's render key and survivor through untouched", () => {
    const [survivor, duplicate, legacy] = parseStories(
      [
        row([
          { id: "base", role: "anatomy", renderKey: "k1" },
          { id: "copy", role: "boundary", renderKey: "k1", duplicateOf: "base" },
          { id: "old", role: "boundary" },
        ]),
      ],
      "1.0.0",
    );
    expect(survivor).toMatchObject({ id: "base", renderKey: "k1", duplicateOf: undefined });
    expect(duplicate).toMatchObject({ id: "copy", renderKey: "k1", duplicateOf: "base" });
    // A row indexed before the field existed is its own survivor.
    expect(legacy).toMatchObject({ id: "old", renderKey: undefined, duplicateOf: undefined });
  });

  it("keeps only the requested version's declarations and skips unreadable rows", () => {
    const other = {
      ...row([{ id: "later", role: "anatomy" }]),
      version: "2.0.0",
    };
    const broken = { ...row([]), storiesJson: "{not json" };
    expect(
      parseStories([other, broken, row([{ id: "now", role: "anatomy" }])], "2.0.0", "1.0.0").map(
        (story) => story.id,
      ),
    ).toEqual(["now"]);
  });
});
