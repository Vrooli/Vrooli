import JSZip from "jszip";
import { extensionFiles } from "../../../../../device-control/extension-client/files";

export async function chromeBridgeArchive() {
  const zip = new JSZip();
  // Fixed timestamps make repeated downloads of one build byte-identical.
  const date = new Date("2000-01-01T00:00:00Z");
  for (const { name, content } of extensionFiles()) zip.file(name, content, { date });
  return zip.generateAsync({ type: "uint8array", compression: "DEFLATE" });
}

export async function downloadChromeBridge(version: string) {
  const bytes = await chromeBridgeArchive();
  const url = URL.createObjectURL(new Blob([Uint8Array.from(bytes)], { type: "application/zip" }));
  try {
    const anchor = document.createElement("a");
    anchor.download = `vrooli-device-control-${version}.zip`;
    anchor.href = url;
    anchor.click();
  } finally {
    // Allow the download to start before revoking its in-memory URL.
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
}
