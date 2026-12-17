// Vite includes the extension owner's files in a separate, on-demand chunk.
// Never overwrite an existing directory or merge scripts into another extension.
const sources = import.meta.glob<string>(
  "../../../../../scenario-to-extension/templates/selected-tab-bridge/*.{html,js,json}",
  { eager: true, query: "?raw", import: "default" },
);

export async function saveChromeBridge(parent: FileSystemDirectoryHandle) {
  const files = Object.entries(sources).map(([path, content]) => ({ name: path.split("/").pop()!, content }));
  if (!files.some(file => file.name === "manifest.json")) throw new Error("Extension unavailable");
  const folder = "Vrooli Chrome";
  try {
    await parent.getDirectoryHandle(folder);
    return "exists";
  } catch (error) {
    if (!(error instanceof DOMException) || error.name !== "NotFoundError") throw error;
  }
  const dir = await parent.getDirectoryHandle(folder, { create: true });
  for (const file of files.sort((a, b) => Number(a.name === "manifest.json") - Number(b.name === "manifest.json"))) {
    const handle = await dir.getFileHandle(file.name, { create: true });
    const writer = await handle.createWritable();
    await writer.write(file.content);
    await writer.close();
  }
  return "saved";
}
