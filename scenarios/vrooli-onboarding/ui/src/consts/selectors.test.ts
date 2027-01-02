import { describe, expect, it } from "vitest";
import committed from "./selectors.manifest.json";
import { selectorsManifest } from "./selectors";

describe("selectors", () => {
  it("keeps the committed manifest in step with the source", () => {
    const { schemaVersion, selectors, dynamicSelectors } = committed;
    expect({ schemaVersion, selectors, dynamicSelectors }).toEqual(selectorsManifest);
  });
});
