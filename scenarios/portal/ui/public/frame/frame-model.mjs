export const FRAME_EXPERIENCES = Object.freeze(["photos", "widgets"]);
export const DEFAULT_FRAME_APP = "photos";

export function restoreFrameApp(value) {
  return FRAME_EXPERIENCES.includes(value) ? value : DEFAULT_FRAME_APP;
}

export function nextPhotoIndex(index, photoCount, direction = 1) {
  if (!Number.isInteger(photoCount) || photoCount <= 0) return 0;
  const current = Number.isInteger(index) ? index : 0;
  const step = direction < 0 ? -1 : 1;
  return (current + step + photoCount) % photoCount;
}

export function validateFrameImage(file) {
  if (!file || typeof file.type !== "string") return { ok: false, reason: "invalid_file" };
  const allowed = new Set(["image/jpeg", "image/png", "image/webp", "image/gif"]);
  if (!allowed.has(file.type.toLowerCase())) return { ok: false, reason: "unsupported_type" };
  if (!Number.isFinite(file.size) || file.size <= 0) return { ok: false, reason: "empty_file" };
  if (file.size > 64 * 1024 * 1024) return { ok: false, reason: "file_too_large" };
  return { ok: true, reason: "accepted" };
}
