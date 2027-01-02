// @vitest-environment node
import { createHash } from "node:crypto";
import { describe, expect, it } from "vitest";
import { digestAudioBlob } from "./streamIdentity";

describe("bounded recording SHA-256", () => {
  it.each([0, 55, 56, 64, 4 * 1024 * 1024, 4 * 1024 * 1024 + 56])("matches SHA-256 for %i bytes", async (size) => {
    const bytes = new Uint8Array(size).map((_, index) => index & 255);
    const blob = new Blob([bytes]);
    const read = blob.slice.bind(blob);
    let largestSlice = 0;
    blob.slice = (start, end) => {
      const slice = read(start, end);
      largestSlice = Math.max(largestSlice, slice.size);
      return slice;
    };
    expect(Buffer.from(await digestAudioBlob(blob)).toString("hex")).toBe(createHash("sha256").update(bytes).digest("hex"));
    expect(largestSlice).toBeLessThanOrEqual(4 * 1024 * 1024);
  });

  it("stops reading slices when the caller aborts", async () => {
    const controller = new AbortController();
    const file = new Blob([new Uint8Array(5 * 1024 * 1024)]);
    const slice = file.slice.bind(file);
    let reads = 0;
    file.slice = (start, end) => {
      reads += 1;
      controller.abort();
      return slice(start, end);
    };
    await expect(digestAudioBlob(file, controller.signal)).rejects.toMatchObject({ name: "AbortError" });
    expect(reads).toBe(1);
  });
});
