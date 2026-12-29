/**
 * Display helpers for edition facts. Identifiers in the store are machine
 * slugs and exact versions; these turn them into the short forms the slug
 * line and list rows show, without inventing anything that is not there.
 */
import { apiUrl, proofAssetUrl, type CoverRef } from "../api/studio";

/** "early-reader" → "Early reader". */
export function humanizeId(value: string | null | undefined): string {
  if (!value) return "";
  const words = value.replace(/[-_]+/g, " ").trim();
  return words.charAt(0).toUpperCase() + words.slice(1);
}

/** "0.9.0-open-proof" → "0.9.0". The qualifier stays available through `versionQualifier`. */
export function versionNumber(version: string | null | undefined): string {
  if (!version) return "";
  return /^\d+(?:\.\d+)*/.exec(version)?.[0] ?? version;
}

/** "0.9.0-open-proof" → "open proof"; empty when the version has no qualifier. */
export function versionQualifier(version: string | null | undefined): string {
  if (!version) return "";
  const number = versionNumber(version);
  return version.slice(number.length).replace(/^[-.]+/, "").replace(/-/g, " ");
}

export function shortId(id: string | null | undefined, length = 8): string {
  return id ? id.slice(0, length) : "";
}

export function coverSrc(cover: CoverRef | null | undefined): string | null {
  return cover ? proofAssetUrl(cover.proof_id, cover.asset) : null;
}

export function pagePreviewSrc(editionId: string): string {
  return apiUrl(`/editions/${editionId}/preview.jpg`);
}

const BYTE_UNITS = ["B", "KB", "MB", "GB"] as const;

/** 1536 → "1.5 KB". */
export function formatBytes(bytes: number): string {
  let value = Math.max(0, bytes);
  let unit = 0;
  while (value >= 1024 && unit < BYTE_UNITS.length - 1) { value /= 1024; unit += 1; }
  const shown = unit === 0 || value >= 10 ? Math.round(value) : Math.round(value * 10) / 10;
  return `${String(shown)} ${BYTE_UNITS[unit] ?? "B"}`;
}
