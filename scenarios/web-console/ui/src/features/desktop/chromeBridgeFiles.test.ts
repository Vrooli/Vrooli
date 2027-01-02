import { createHash } from "node:crypto";
import { expect, it, vi } from "vitest";
import { bridgeId } from "../../../../../device-control/extension-client/bridge";
import { chromeBridgeArchive } from "./chromeBridgeFiles";
import { saveChromeBridge } from "../../../../../device-control/extension-client/files";

function folder(options: { exists?: boolean; fail?: string } = {}) {
  const files = new Map<string, string>();
  const abort = vi.fn(async () => {});
  const getFileHandle = vi.fn(async (name: string) => ({
    async createWritable() {
      let contents = "";
      return {
        async write(content: string) {
          if (name === options.fail) throw new Error("unwritable");
          contents = content;
        },
        async close() { files.set(name, contents); },
        abort,
      };
    },
  }));
  const parent = {
    async getDirectoryHandle(name: string, flags?: { create?: boolean }) {
      expect(name).toBe("Vrooli Chrome");
      if (!options.exists && !flags?.create) throw new DOMException("Missing", "NotFoundError");
      return { getFileHandle };
    },
  } as unknown as FileSystemDirectoryHandle;
  return { parent, files, abort, getFileHandle };
}

it("ships the pinned Device Control extension with its full worker graph and manifest last", async () => {
  const { parent, files } = folder();
  expect(await saveChromeBridge(parent)).toBe("saved");
  expect(Array.from(files.keys()).at(-1)).toBe("manifest.json");
  const manifest = JSON.parse(files.get("manifest.json")!);
  const extensionId = createHash("sha256").update(Buffer.from(manifest.key, "base64")).digest("hex")
    .slice(0, 32).replace(/[0-9a-f]/g, n => String.fromCharCode(97 + Number.parseInt(n, 16)));
  expect(extensionId).toBe(bridgeId);
  expect(manifest.permissions).toContain("debugger");
  expect(manifest.permissions).not.toContain("tabCapture");
  const worker = files.get(manifest.background.service_worker)!;
  const scripts = worker.match(/importScripts\(([^)]+)\)/)?.[1] ?? "";
  const imported = Array.from(scripts.matchAll(/['"]([^'"]+\.js)['"]/g), match => match[1]);
  expect(imported).toEqual(expect.arrayContaining(["companions.js", "native-input.js", "targets.js", "recorder.js", "capture.js"]));
  const popup = files.get(manifest.action.default_popup)!;
  const popupScripts = Array.from(popup.matchAll(/<script src="([^"]+)"/g), match => match[1]);
  expect(popupScripts).toContain("popup.js");
  const expected = ["manifest.json", "vrooli-extension.json", manifest.action.default_popup, manifest.background.service_worker, ...imported, ...popupScripts];
  expect(Array.from(files.keys()).sort()).toEqual(expected.sort());
  for (const content of files.values()) expect(content.trim()).not.toBe("");
});

it("never merges the extension into an existing folder", async () => {
  const { parent, getFileHandle } = folder({ exists: true });
  expect(await saveChromeBridge(parent)).toBe("exists");
  expect(getFileHandle).not.toHaveBeenCalled();
});

it("aborts a failed write and leaves the unfinished folder without a manifest", async () => {
  const { parent, files, abort } = folder({ fail: "native-input.js" });
  await expect(saveChromeBridge(parent)).rejects.toThrow("unwritable");
  expect(abort).toHaveBeenCalledOnce();
  expect(files.has("manifest.json")).toBe(false);
});

it("downloads the same complete extension without access to a local directory", async () => {
  const { default: JSZip } = await import("jszip");
  const { parent, files } = folder();
  await saveChromeBridge(parent);
  const bytes = await chromeBridgeArchive();
  const zip = await JSZip.loadAsync(bytes, { checkCRC32: true });
  expect(Object.keys(zip.files).sort()).toEqual([...files.keys()].sort());
  for (const [name, content] of files) {
    expect(await zip.file(name)?.async("string"), name).toBe(content);
  }
  expect(createHash("sha256").update(await chromeBridgeArchive()).digest("hex"))
    .toBe(createHash("sha256").update(bytes).digest("hex"));
});
