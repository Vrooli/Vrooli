import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { restrictPreviews, savePreview, usePreview } from "./previews";
import { setOperatorScope } from "./operator";

const created = vi.fn(() => "blob:local-preview");
const revoked = vi.fn();
let source: HTMLCanvasElement;
let encode: BlobCallback[];
let restoreCanvas: () => void;
describe("private device covers", () => {
  beforeEach(() => {
    class PreviewURL extends URL {
      static createObjectURL = created;
      static revokeObjectURL = revoked;
    }
    vi.stubGlobal("URL", PreviewURL);
    const context = vi
      .spyOn(HTMLCanvasElement.prototype, "getContext")
      .mockReturnValue({ drawImage: vi.fn() } as unknown as CanvasRenderingContext2D);
    encode = [];
    const encoder = vi.spyOn(HTMLCanvasElement.prototype, "toBlob").mockImplementation((callback) => {
      encode.push(callback);
    });
    restoreCanvas = () => {
      encoder.mockRestore();
      context.mockReturnValue(null);
    };
    source = document.createElement("canvas");
    source.width = 1920;
    source.height = 1080;
    setOperatorScope("operator");
  });

  afterEach(() => {
    cleanup();
    setOperatorScope(null);
    vi.unstubAllGlobals();
    restoreCanvas();
    vi.clearAllMocks();
  });

  it("revokes a dated cover on authority change and never stores image data", async () => {
    const preview = renderHook(() => usePreview("browser"));
    await act(async () => {
      const shot = savePreview("browser", source);
      encode[0]?.(new Blob(["test"]));
      expect(await shot).toBe(true);
    });
    expect(preview.result.current?.at).toBeInstanceOf(Date);
    expect(preview.result.current?.src).toBe("blob:local-preview");
    expect(JSON.stringify([localStorage, sessionStorage])).not.toContain("blob:local-preview");
    act(() => setOperatorScope("other"));
    expect(preview.result.current).toBeUndefined();
    expect(revoked).toHaveBeenCalledWith("blob:local-preview");
  });

  it.each(["authority", "hidden", "removed"])("drops an unfinished image when %s changes", async (reason) => {
    const shot = savePreview("browser", source);
    if (reason === "authority") setOperatorScope(null);
    if (reason === "hidden") window.dispatchEvent(new Event("pagehide"));
    if (reason === "removed") restrictPreviews([]);
    encode[0]?.(new Blob(["test"]));
    expect(await shot).toBe(false);
    expect(created).not.toHaveBeenCalled();
  });

  it("keeps only the most recent intent for each target", async () => {
    const first = savePreview("browser", source);
    const latest = savePreview("browser", source);
    const second = savePreview("tv", source);
    encode
      .slice()
      .reverse()
      .forEach((callback) => callback(new Blob(["test"])));
    expect(await Promise.all([first, latest, second])).toEqual([false, true, true]);
    expect(created).toHaveBeenCalledTimes(2);
  });
});
