import { sha256 } from "@noble/hashes/sha2.js";

export type PhotoDataPackageManifest = {
  format: "image-tools-photo-data-export";
  format_version: 2;
  run_id: string;
  asset_count: number;
  assets_file: "assets.jsonl";
  catalog_record_count: number;
  catalog_records_file: "catalog-records.jsonl";
  configuration_file: "collection-configuration.json";
  package_complete: true;
};

export type PhotoDataPackageAsset = {
  asset_key: string;
  sha256: string;
  size_bytes: number;
  format: string;
  media_kind?: string;
  media_type?: string;
  width?: number;
  height?: number;
  orientation?: number;
  metadata?: Record<string, unknown>;
  capture_time_utc?: string;
  imported_at?: string;
  lifecycle_state?: "active" | "trash";
};

export type PhotoDataPackageRecord = {
  asset_key: string;
  kind: string;
  payload: Record<string, unknown>;
};

export type PhotoDataPackage = {
  directory: FileSystemDirectoryHandle;
  manifest: PhotoDataPackageManifest;
  configuration: unknown;
  fingerprint: string;
};

const MAX_MANIFEST_BYTES = 1 << 20;
const MAX_CONFIGURATION_BYTES = 8 << 20;
const MAX_JSONL_LINE_BYTES = 16 << 20;
const MAX_ASSET_BYTES = 64 << 20;
const digestPattern = /^[a-f0-9]{64}$/;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isSafeInteger(value: unknown): value is number {
  return typeof value === "number" && Number.isSafeInteger(value);
}

function isPhotoDataPackageManifest(value: unknown): value is PhotoDataPackageManifest {
  return isRecord(value)
    && value.format === "image-tools-photo-data-export"
    && value.format_version === 2
    && value.package_complete === true
    && typeof value.run_id === "string"
    && value.run_id.length > 0
    && isSafeInteger(value.asset_count)
    && value.asset_count >= 0
    && isSafeInteger(value.catalog_record_count)
    && value.catalog_record_count >= 0
    && value.assets_file === "assets.jsonl"
    && value.catalog_records_file === "catalog-records.jsonl"
    && value.configuration_file === "collection-configuration.json";
}

function hex(bytes: Uint8Array): string {
  return Array.from(bytes, (byte) => byte.toString(16).padStart(2, "0")).join("");
}

async function readText(directory: FileSystemDirectoryHandle, name: string, maxBytes: number): Promise<{ file: File; text: string }> {
  const handle = await directory.getFileHandle(name);
  const file = await handle.getFile();
  if (file.size > maxBytes) throw new Error(`${name} exceeds its ${maxBytes} byte limit.`);
  return { file, text: await file.text() };
}

async function digestFile(file: File): Promise<string> {
  const hash = sha256.create();
  const reader = file.stream().getReader();
  try {
    let reading = true;
    while (reading) {
      const result = await reader.read();
      reading = !result.done;
      if (result.done) continue;
      const { value } = result;
      const chunk = value instanceof Uint8Array ? value : new Uint8Array(value);
      hash.update(chunk);
    }
  } finally {
    reader.releaseLock();
  }
  return hex(hash.digest());
}

async function updateFingerprint(hash: ReturnType<typeof sha256.create>, name: string, file: File): Promise<void> {
  hash.update(new TextEncoder().encode(`${name}\0`));
  const reader = file.stream().getReader();
  try {
    let reading = true;
    while (reading) {
      const result = await reader.read();
      reading = !result.done;
      if (result.done) continue;
      hash.update(result.value instanceof Uint8Array ? result.value : new Uint8Array(result.value));
    }
  } finally {
    reader.releaseLock();
  }
  hash.update(new Uint8Array([0]));
}

export async function readPhotoDataPackage(directory: FileSystemDirectoryHandle): Promise<PhotoDataPackage> {
  const manifestFile = await readText(directory, "manifest.json", MAX_MANIFEST_BYTES);
  let parsedManifest: unknown;
  try {
    parsedManifest = JSON.parse(manifestFile.text);
  } catch {
    throw new Error("manifest.json is not valid JSON.");
  }
  if (!isPhotoDataPackageManifest(parsedManifest)) {
    throw new Error("This is not a complete, supported format 2 photo package.");
  }
  const manifest = parsedManifest;
  const assets = await directory.getFileHandle(manifest.assets_file).then((handle) => handle.getFile());
  const records = await directory.getFileHandle(manifest.catalog_records_file).then((handle) => handle.getFile());
  const configuration = await readText(directory, manifest.configuration_file, MAX_CONFIGURATION_BYTES);
  let parsedConfiguration: unknown;
  try {
    parsedConfiguration = JSON.parse(configuration.text);
  } catch {
    throw new Error("collection-configuration.json is not valid JSON.");
  }
  if (!isRecord(parsedConfiguration)) throw new Error("collection-configuration.json must contain an object.");

  const fingerprint = sha256.create();
  await updateFingerprint(fingerprint, "manifest.json", manifestFile.file);
  await updateFingerprint(fingerprint, manifest.assets_file, assets);
  await updateFingerprint(fingerprint, manifest.catalog_records_file, records);
  await updateFingerprint(fingerprint, manifest.configuration_file, configuration.file);
  return { directory, manifest, configuration: parsedConfiguration, fingerprint: hex(fingerprint.digest()) };
}

export async function scanPhotoDataPackageLines(file: File, visit: (value: unknown, sequence: number) => void | Promise<void>): Promise<number> {
  const reader = file.stream().pipeThrough(new TextDecoderStream()).getReader();
  let pending = "";
  let sequence = 0;
  const parseLine = async (line: string) => {
    if (!line) return;
    sequence += 1;
    if (new TextEncoder().encode(line).byteLength > MAX_JSONL_LINE_BYTES) throw new Error(`Package line ${sequence} exceeds its size limit.`);
    let value: unknown;
    try {
      value = JSON.parse(line);
    } catch {
      throw new Error(`Package line ${sequence} is not valid JSON.`);
    }
    await visit(value, sequence);
  };
  try {
    let reading = true;
    while (reading) {
      const { done, value } = await reader.read();
      if (done) {
        reading = false;
        continue;
      }
      const parts = (pending + value).split("\n");
      pending = parts.pop() ?? "";
      if (pending.length > MAX_JSONL_LINE_BYTES) throw new Error(`Package line ${sequence + 1} exceeds its size limit.`);
      for (const line of parts) await parseLine(line.endsWith("\r") ? line.slice(0, -1) : line);
    }
    if (pending) await parseLine(pending.endsWith("\r") ? pending.slice(0, -1) : pending);
  } finally {
    reader.releaseLock();
  }
  return sequence;
}

export async function verifyPhotoDataPackageAsset(directory: FileSystemDirectoryHandle, asset: PhotoDataPackageAsset): Promise<boolean> {
  if (!digestPattern.test(asset.sha256)
    || asset.asset_key !== `sha256:${asset.sha256}`
    || !Number.isSafeInteger(asset.size_bytes)
    || asset.size_bytes <= 0
    || asset.size_bytes > MAX_ASSET_BYTES
    || !/^[a-z0-9]{1,12}$/i.test(asset.format)) return false;
  const safeFormat = asset.format.toLowerCase();
  const photos = await directory.getDirectoryHandle("photos");
  let file: File;
  try {
    file = await photos.getFileHandle(`${asset.sha256}.${safeFormat}`).then((handle) => handle.getFile());
  } catch {
    return false;
  }
  return file.size === asset.size_bytes && await digestFile(file) === asset.sha256;
}

export function packageAssetIsValid(value: unknown): value is PhotoDataPackageAsset {
  if (!isRecord(value)) return false;
  const size = value.size_bytes;
  const identityValid = typeof value.asset_key === "string"
    && typeof value.sha256 === "string"
    && digestPattern.test(value.sha256)
    && value.asset_key === `sha256:${value.sha256}`
    && isSafeInteger(size)
    && size > 0
    && size <= MAX_ASSET_BYTES
    && typeof value.format === "string"
    && /^[a-z0-9]{1,12}$/i.test(value.format);
  if (!identityValid) return false;
  const sourceFields = ["media_kind", "media_type", "width", "height", "orientation", "metadata", "capture_time_utc", "imported_at", "lifecycle_state"];
  const hasState = sourceFields.some((field) => Object.prototype.hasOwnProperty.call(value, field));
  if (!hasState) return true;
  const width = value.width;
  const height = value.height;
  const orientation = value.orientation;
  return typeof value.media_kind === "string" && value.media_kind.trim() !== "" && value.media_kind.length <= 64
    && typeof value.media_type === "string" && value.media_type.length <= 128
    && isSafeInteger(width) && width >= 0 && width <= 100000
    && isSafeInteger(height) && height >= 0 && height <= 100000
    && isSafeInteger(orientation) && orientation >= 0 && orientation <= 8
    && isRecord(value.metadata)
    && typeof value.capture_time_utc === "string"
    && (value.capture_time_utc === "" || !Number.isNaN(Date.parse(value.capture_time_utc)))
    && typeof value.imported_at === "string" && !Number.isNaN(Date.parse(value.imported_at))
    && (value.lifecycle_state === "active" || value.lifecycle_state === "trash");
}

export function packageRecordIsValid(value: unknown): value is PhotoDataPackageRecord {
  return isRecord(value)
    && typeof value.asset_key === "string"
    && /^sha256:[a-f0-9]{64}$/.test(value.asset_key)
    && typeof value.kind === "string"
    && value.kind.length > 0
    && value.kind.length <= 64
    && isRecord(value.payload);
}

export function photoPackageAssetFile(directory: FileSystemDirectoryHandle, asset: PhotoDataPackageAsset): Promise<File> {
  return directory.getDirectoryHandle("photos")
    .then((photos) => photos.getFileHandle(`${asset.sha256}.${asset.format.toLowerCase()}`))
    .then((handle) => handle.getFile());
}
