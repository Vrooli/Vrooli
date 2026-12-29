/** Deterministic ZIP/EPUB fixtures for import tests only. */
const encoder = new TextEncoder();

export type ZipPart = { name: string; text: string; deflate?: boolean };

type Central = {
  name: Uint8Array;
  method: number;
  compressed: number;
  size: number;
  offset: number;
};

async function deflate(bytes: Uint8Array): Promise<Uint8Array> {
  const body = new Uint8Array(bytes.byteLength);
  body.set(bytes);
  const stream = new Response(body.buffer).body?.pipeThrough(
    new CompressionStream("deflate-raw"),
  );
  if (!stream) throw new Error("Compression stream unavailable");
  const chunks: Uint8Array[] = [];
  const reader = stream.getReader();
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    chunks.push(value);
  }
  const total = chunks.reduce((sum, chunk) => sum + chunk.byteLength, 0);
  const out = new Uint8Array(total);
  let at = 0;
  for (const chunk of chunks) {
    out.set(chunk, at);
    at += chunk.byteLength;
  }
  return out;
}

function header(size: number, write: (view: DataView) => void) {
  const bytes = new Uint8Array(size);
  write(new DataView(bytes.buffer));
  return bytes;
}

function localHeader(name: Uint8Array, method: number, compressed: number, size: number) {
  return header(30 + name.length, (view) => {
    view.setUint32(0, 0x04034b50, true);
    view.setUint16(4, 20, true);
    view.setUint16(6, 0x800, true);
    view.setUint16(8, method, true);
    view.setUint32(18, compressed, true);
    view.setUint32(22, size, true);
    view.setUint16(26, name.length, true);
  });
}

function centralHeader(entry: Central) {
  return header(46 + entry.name.length, (view) => {
    view.setUint32(0, 0x02014b50, true);
    view.setUint16(4, 20, true);
    view.setUint16(6, 20, true);
    view.setUint16(8, 0x800, true);
    view.setUint16(10, entry.method, true);
    view.setUint32(20, entry.compressed, true);
    view.setUint32(24, entry.size, true);
    view.setUint16(28, entry.name.length, true);
    view.setUint32(42, entry.offset, true);
  });
}

export async function zipBytes(parts: ZipPart[]): Promise<ArrayBuffer> {
  const chunks: Uint8Array[] = [];
  const central: Central[] = [];
  let offset = 0;
  for (const part of parts) {
    const raw = encoder.encode(part.text);
    const method = part.deflate ? 8 : 0;
    const data = part.deflate ? await deflate(raw) : raw;
    const name = encoder.encode(part.name);
    const local = localHeader(name, method, data.length, raw.length);
    local.set(name, 30);
    chunks.push(local, data);
    central.push({
      name,
      method,
      compressed: data.length,
      size: raw.length,
      offset,
    });
    offset += local.length + data.length;
  }
  const cdStart = offset;
  const directories: Uint8Array[] = [];
  let cdSize = 0;
  for (const entry of central) {
    const bytes = centralHeader(entry);
    bytes.set(entry.name, 46);
    directories.push(bytes);
    cdSize += bytes.length;
  }
  const eocd = header(22, (view) => {
    view.setUint32(0, 0x06054b50, true);
    view.setUint16(8, central.length, true);
    view.setUint16(10, central.length, true);
    view.setUint32(12, cdSize, true);
    view.setUint32(16, cdStart, true);
  });
  const all = [...chunks, ...directories, eocd];
  const total = all.reduce((sum, chunk) => sum + chunk.length, 0);
  const out = new Uint8Array(total);
  let at = 0;
  for (const chunk of all) {
    out.set(chunk, at);
    at += chunk.length;
  }
  return out.buffer;
}

export async function makeEpub(
  paragraphs: string[] = ["First paragraph.", "Second paragraph."],
  options: { deflate?: boolean } = {},
): Promise<ArrayBuffer> {
  const chapters = paragraphs
    .map((text) => `<p>${text}</p>`)
    .join("");
  return zipBytes([
    {
      name: "mimetype",
      text: "application/epub+zip",
    },
    {
      name: "META-INF/container.xml",
      text: `<?xml version="1.0"?><container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0"><rootfiles><rootfile full-path="EPUB/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`,
      deflate: options.deflate,
    },
    {
      name: "EPUB/book.opf",
      text: `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0"><metadata/><manifest><item id="c1" href="text/ch1.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="c1"/></spine></package>`,
      deflate: options.deflate,
    },
    {
      name: "EPUB/text/ch1.xhtml",
      text: `<?xml version="1.0"?><html xmlns="http://www.w3.org/1999/xhtml"><head><title>Chapter</title></head><body>${chapters}</body></html>`,
      deflate: options.deflate,
    },
  ]);
}
