import { describe, expect, it } from "vitest";
import { buildDocMetaViewModel } from "./viewerController";

describe("buildDocMetaViewModel", () => {
  it("returns no view model until document content is available", () => {
    expect(buildDocMetaViewModel()).toBeNull();
    expect(buildDocMetaViewModel(null)).toBeNull();
  });

  it("formats document metadata and falls back for missing classification or date", () => {
    expect(buildDocMetaViewModel({
      path: "docs/guide.md",
      format: "markdown",
      doc_type: "",
      size: 1536,
      modified_at: "invalid date",
      content: "guide",
    })).toEqual({
      path: "docs/guide.md",
      docTypeLabel: "unclassified",
      sizeLabel: "1.5 KB",
      modifiedLabel: "Unknown",
    });
  });

  it("formats byte boundaries and valid timestamps", () => {
    expect(buildDocMetaViewModel({
      path: "README.md",
      format: "markdown",
      doc_type: "markdown",
      size: 1024 * 1024,
      modified_at: "2024-01-01T00:00:00.000Z",
      content: "readme",
    })).toMatchObject({
      docTypeLabel: "markdown",
      sizeLabel: "1.0 MB",
      modifiedLabel: new Date("2024-01-01T00:00:00.000Z").toLocaleString(),
    });
    expect(buildDocMetaViewModel({
      path: "empty.md",
      format: "markdown",
      size: Number.NaN,
      modified_at: "",
      content: "",
    })).toMatchObject({ sizeLabel: "0 B", modifiedLabel: "Unknown" });
  });
});
