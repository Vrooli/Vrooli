const sources = import.meta.glob<string>("../extension/*.{html,js,json}", {
  eager: true,
  query: "?raw",
  import: "default",
});

export function extensionFiles() {
  const files = Object.entries(sources).map(([path, content]) => ({ name: path.split("/").pop()!, content }));
  if (!files.some((file) => file.name === "manifest.json")) throw new Error("Extension unavailable");
  // Chrome can only discover a folder after all its scripts are written.
  return files.sort((a, b) => Number(a.name === "manifest.json") - Number(b.name === "manifest.json"));
}

// Never overwrite an existing directory or merge scripts into another extension.
export async function saveChromeBridge(parent: FileSystemDirectoryHandle) {
  const files = extensionFiles();
  const folder = "Vrooli Chrome";
  try {
    await parent.getDirectoryHandle(folder);
    return "exists";
  } catch (error) {
    if (!(error instanceof DOMException) || error.name !== "NotFoundError") throw error;
  }
  const dir = await parent.getDirectoryHandle(folder, { create: true });
  for (const { name, content } of files) {
    const handle = await dir.getFileHandle(name, { create: true });
    const writer = await handle.createWritable();
    try {
      await writer.write(content);
      await writer.close();
    } catch (error) {
      await writer.abort().catch(() => {});
      throw error;
    }
  }
  return "saved";
}
