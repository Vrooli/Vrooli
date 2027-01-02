import type { ImportCopy } from "./importCopy";

const MAX_ARCHIVE_BYTES = 20 * 1024 * 1024;
const MAX_ENTRIES = 512;
const MAX_TOTAL_UNCOMPRESSED = 20 * 1024 * 1024;
const EOCD_SIGNATURE = 0x06054b50;
const CENTRAL_SIGNATURE = 0x02014b50;
const LOCAL_SIGNATURE = 0x04034b50;

type ZipEntry = {
  name: string;
  method: number;
  compressed: number;
  size: number;
  offset: number;
};

type ZipArchive = {
  buffer: ArrayBuffer;
  entries: Map<string, ZipEntry>;
};

type Zone = { used: number };

function decodeUtf8(bytes: Uint8Array, copy: ImportCopy): string {
  try {
    return new TextDecoder("utf-8", { fatal: true }).decode(bytes);
  } catch {
    throw new Error(copy.epubInvalid);
  }
}

function safeArchiveName(name: string, copy: ImportCopy): string {
  const trimmed = name.endsWith("/") ? name.slice(0, -1) : name;
  if (
    !trimmed ||
    trimmed.startsWith("/") ||
    trimmed.includes("\\") ||
    trimmed.includes("\0")
  ) {
    throw new Error(copy.epubUnsafe);
  }
  const parts = trimmed.split("/");
  if (parts.some((part) => !part || part === "." || part === "..")) {
    throw new Error(copy.epubUnsafe);
  }
  return trimmed;
}

function findEndOfCentralDirectory(
  view: DataView,
  copy: ImportCopy,
): number {
  const start = Math.max(0, view.byteLength - 22 - 65535);
  for (let pos = view.byteLength - 22; pos >= start; pos -= 1) {
    if (view.getUint32(pos, true) === EOCD_SIGNATURE) return pos;
  }
  throw new Error(copy.epubInvalid);
}

function readCentralEntry(
  view: DataView,
  bytes: Uint8Array,
  pos: number,
  copy: ImportCopy,
): { entry: ZipEntry; next: number } {
  if (view.getUint32(pos, true) !== CENTRAL_SIGNATURE) {
    throw new Error(copy.epubInvalid);
  }
  const flags = view.getUint16(pos + 8, true);
  if ((flags & 1) !== 0) throw new Error(copy.epubUnsafe);
  const method = view.getUint16(pos + 10, true);
  const compressed = view.getUint32(pos + 20, true);
  const size = view.getUint32(pos + 24, true);
  const nameLength = view.getUint16(pos + 28, true);
  const extraLength = view.getUint16(pos + 30, true);
  const commentLength = view.getUint16(pos + 32, true);
  const offset = view.getUint32(pos + 42, true);
  const next = pos + 46 + nameLength + extraLength + commentLength;
  if (next > bytes.byteLength) throw new Error(copy.epubInvalid);
  if (compressed === 0xffffffff || size === 0xffffffff || offset === 0xffffffff) {
    throw new Error(copy.epubUnsafe);
  }
  const name = safeArchiveName(
    decodeUtf8(bytes.subarray(pos + 46, pos + 46 + nameLength), copy),
    copy,
  );
  return {
    entry: { name, method, compressed, size, offset },
    next,
  };
}

function directoryHeader(view: DataView, copy: ImportCopy) {
  const eocd = findEndOfCentralDirectory(view, copy);
  if (view.getUint16(eocd + 4, true) !== 0 || view.getUint16(eocd + 6, true) !== 0) {
    throw new Error(copy.epubUnsafe);
  }
  return {
    count: view.getUint16(eocd + 10, true),
    cdSize: view.getUint32(eocd + 12, true),
    cdOffset: view.getUint32(eocd + 16, true),
  };
}

function validateDirectory(
  count: number,
  cdSize: number,
  cdOffset: number,
  length: number,
  copy: ImportCopy,
) {
  if (count === 0xffff || cdSize === 0xffffffff || cdOffset === 0xffffffff) {
    throw new Error(copy.epubUnsafe);
  }
  if (count > MAX_ENTRIES) throw new Error(copy.epubUnsafe);
  if (count === 0 || cdOffset + cdSize > length) {
    throw new Error(copy.epubInvalid);
  }
}

function parseDirectory(
  bytes: Uint8Array,
  view: DataView,
  count: number,
  cdOffset: number,
  copy: ImportCopy,
) {
  const entries = new Map<string, ZipEntry>();
  let pos = cdOffset;
  let declared = 0;
  for (let i = 0; i < count; i += 1) {
    const parsed = readCentralEntry(view, bytes, pos, copy);
    if (entries.has(parsed.entry.name)) throw new Error(copy.epubUnsafe);
    entries.set(parsed.entry.name, parsed.entry);
    declared += parsed.entry.size;
    if (declared > MAX_TOTAL_UNCOMPRESSED) throw new Error(copy.epubUnsafe);
    pos = parsed.next;
  }
  return entries;
}

export function readZip(buffer: ArrayBuffer, copy: ImportCopy): ZipArchive {
  if (buffer.byteLength > MAX_ARCHIVE_BYTES) throw new Error(copy.fileTooLarge);
  if (buffer.byteLength < 22) throw new Error(copy.epubInvalid);
  const view = new DataView(buffer);
  const { count, cdSize, cdOffset } = directoryHeader(view, copy);
  validateDirectory(count, cdSize, cdOffset, view.byteLength, copy);
  const entries = parseDirectory(
    new Uint8Array(buffer),
    view,
    count,
    cdOffset,
    copy,
  );
  return { buffer, entries };
}

async function inflateEntry(
  slice: Uint8Array,
  expected: number,
  remaining: number,
  copy: ImportCopy,
): Promise<Uint8Array> {
  const body = new Uint8Array(slice.byteLength);
  body.set(slice);
  const source = new Response(body.buffer).body;
  if (!source) throw new Error(copy.epubInvalid);
  const stream = source.pipeThrough(new DecompressionStream("deflate-raw"));
  const reader = stream.getReader();
  const chunks: Uint8Array[] = [];
  let total = 0;
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    total += value.byteLength;
    if (total > expected || total > remaining) {
      await reader.cancel();
      throw new Error(copy.epubUnsafe);
    }
    chunks.push(value);
  }
  if (total !== expected) throw new Error(copy.epubInvalid);
  const out = new Uint8Array(total);
  let at = 0;
  for (const chunk of chunks) {
    out.set(chunk, at);
    at += chunk.byteLength;
  }
  return out;
}

function entrySlice(
  archive: ZipArchive,
  entry: ZipEntry,
  copy: ImportCopy,
): Uint8Array {
  const view = new DataView(archive.buffer);
  const badOffset =
    entry.offset + 30 > view.byteLength ||
    view.getUint32(entry.offset, true) !== LOCAL_SIGNATURE;
  if (badOffset) throw new Error(copy.epubInvalid);
  const nameLength = view.getUint16(entry.offset + 26, true);
  const extraLength = view.getUint16(entry.offset + 28, true);
  const start = entry.offset + 30 + nameLength + extraLength;
  const end = start + entry.compressed;
  if (start > view.byteLength || end > view.byteLength || end < start) {
    throw new Error(copy.epubInvalid);
  }
  return new Uint8Array(archive.buffer, start, entry.compressed);
}

function storedEntry(
  slice: Uint8Array,
  entry: ZipEntry,
  copy: ImportCopy,
): Uint8Array {
  if (entry.compressed !== entry.size) throw new Error(copy.epubInvalid);
  return slice.slice();
}

async function readEntry(
  archive: ZipArchive,
  name: string,
  zone: Zone,
  copy: ImportCopy,
): Promise<Uint8Array> {
  const entry = archive.entries.get(name);
  if (!entry) throw new Error(copy.epubInvalid);
  if (entry.method !== 0 && entry.method !== 8) {
    throw new Error(copy.epubUnsupported);
  }
  const remaining = MAX_TOTAL_UNCOMPRESSED - zone.used;
  if (entry.size > remaining) throw new Error(copy.epubUnsafe);
  const slice = entrySlice(archive, entry, copy);
  const out =
    entry.method === 0
      ? storedEntry(slice, entry, copy)
      : await inflateEntry(slice, entry.size, remaining, copy);
  zone.used += out.byteLength;
  return out;
}

export async function textEntry(
  archive: ZipArchive,
  name: string,
  zone: Zone,
  copy: ImportCopy,
): Promise<string> {
  const bytes = await readEntry(archive, name, zone, copy);
  const text = decodeUtf8(bytes, copy).replace(/^\uFEFF/, "");
  if (text.includes("\0")) throw new Error(copy.epubInvalid);
  return text;
}
