import type { PhotoSubject } from "../api/photoLibrary";

// Position the whole thumbnail behind the round window. A region has the
// orientation of the displayed photo. Use the same scale on both axes.
export function portrait(region: PhotoSubject["cover_region"], width: number, height: number) {
  if (!region || !width || !height) return;
  const side = Math.min(width, height, Math.max(region.width * width, region.height * height) * 1.18);
  const start = (center: number, length: number) =>
    Math.max(0, Math.min(length - side, center * length - side / 2));
  const pct = (px: number) => String((100 * px) / side) + "%";
  return {
    width: pct(width),
    height: pct(height),
    left: pct(-start(region.x + region.width / 2, width)),
    top: pct(-start(region.y + region.height / 2, height)),
  };
}
