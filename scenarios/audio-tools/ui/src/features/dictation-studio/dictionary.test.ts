import { describe, expect, it, vi } from "vitest";
import { dictionaryTerms, mergeDictionary } from "./dictionary";

function file(bytes: Uint8Array | string): File {
  const data = typeof bytes === "string" ? new TextEncoder().encode(bytes) : bytes;
  return { size: data.byteLength, arrayBuffer: vi.fn(async () => data.buffer) } as unknown as File;
}

describe("dictionary exchange", () => {
  it("merges canonically equivalent words while preserving case and order", async () => {
    const merged = await mergeDictionary("Café\nREST", file("\ufeffCafe\u0301\r\nrest\r Pan  Home  \n東京"));
    expect(merged).toBe("Café\nREST\nrest\nPan Home\n東京");
    expect(dictionaryTerms(merged).join("\n")).toBe(merged);
  });
  it.each(["\n  ", "prefix\0suffix", new Uint8Array([0xc3]), "x".repeat(512)])("rejects invalid imports atomically", async data => {
    await expect(mergeDictionary("keep", file(data))).rejects.toThrow();
  });
  it("rejects large files before allocating their contents", async () => {
    const oversized = file("x".repeat(2049));
    await expect(mergeDictionary("", oversized)).rejects.toThrow();
    expect(oversized.arrayBuffer).not.toHaveBeenCalled();
  });
});
