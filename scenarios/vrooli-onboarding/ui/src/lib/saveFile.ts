/** Hands something to the person as a file. It is made at the press, so that a page never carries it in an address. */
export function saveFile(name: string, content: BlobPart, type = "application/json"): void {
  const address = URL.createObjectURL(new Blob([content], { type }));
  const link = document.createElement("a");
  link.href = address;
  link.download = name;
  link.click();
  // The browser reads the file after the press is over.
  setTimeout(() => { URL.revokeObjectURL(address); }, 60_000);
}
