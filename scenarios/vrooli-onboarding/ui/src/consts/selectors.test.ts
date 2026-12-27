import { describe, expect, it } from "vitest";
import committed from "./selectors.manifest.json";
import { selectorsManifest } from "./selectors";

describe("selectors", () => {
  it("keeps the committed manifest in step with the source", () => {
    expect(committed).toMatchObject(JSON.parse(JSON.stringify(selectorsManifest)) as object);
  });
});
