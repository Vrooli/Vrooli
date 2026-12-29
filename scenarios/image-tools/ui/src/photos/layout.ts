import { taken, type Photo } from "./data";

export type Scale = "days" | "months" | "years";
export interface Group {
  day: string;
  photos: Photo[];
  aspect: number;
}
export interface Strip {
  groups: Group[];
  heading?: string;
  height: number;
  top: number;
  gap: number;
  gutter: number;
  size: number;
}

const trashRatio = 4 / 3;
const trashColumns = (width: number, phone: boolean, gap: number) =>
  Math.max(1, Math.floor((width + gap) / ((phone ? 142 : 196) + gap)));
const ratio = (p: Photo) => Math.max(0.25, Math.min(4, p.width / Math.max(p.height, 1)));

// One placement for each asset. Neighbouring short days can share a row.
// Pixel offsets make the scroll rail and keyboard return independent of
// whether the browser has decoded the thumbnails yet.
export function layout(
  photos: Photo[],
  width: number,
  scale: Scale,
  phone: boolean,
  flat = false,
  font = 1,
  trash = false,
) {
  const target = { days: phone ? 150 : 228, months: phone ? 86 : 124, years: phone ? 54 : 62 }[scale];
  const gap = trash ? (phone ? 14 : 24) : scale === "years" ? 2 : phone ? 3 : 5;
  const gutter = phone ? 10 : 18;
  const days: Group[] = [];
  const rows: Strip[] = [];
  const stamps = new Map<string, number>();
  const length = { days: 10, months: 7, years: 4 }[scale];
  let top = 0;
  for (const photo of photos) {
    const key = flat ? "" : taken(photo).slice(0, length);
    let day = days[days.length - 1];
    if (!day || day.day !== key) {
      day = { day: key, photos: [], aspect: 0 };
      days.push(day);
    }
    day.photos.push(photo);
    day.aspect += trash ? trashRatio : ratio(photo);
  }
  const showDay = !flat && scale === "days";
  let heading: string | undefined;
  let band: Group[] = [];
  let used = 0;
  function push(groups: Group[], cap: number) {
    if (!groups.length) return;
    const captions =
      (heading ? (phone ? 34 : 42) * font + (rows.length ? (phone ? 30 : 40) : phone ? 14 : 20) : 0) +
      (groups[0]?.day ? (phone ? 20 : 24) + 20 * font : 0);
    const whitespace = gutter * (groups.length - 1) + groups.reduce((n, g) => n + (g.photos.length - 1) * gap, 0);
    const aspect = groups.reduce((n, g) => n + g.aspect, 0);
    const columns = trash ? trashColumns(width, phone, gap) : 1;
    const ideal = trash
      ? Math.max(1, (width - (columns - 1) * gap) / columns / trashRatio)
      : Math.max(1, (width - whitespace) / aspect);
    const height = cap === 1 && ideal <= 1.18 * target ? ideal : Math.min(ideal, cap * target);
    const size = captions + height + gap + (trash ? 64 + 24 * font : 0);
    rows.push({ groups, heading, height, top, gap, gutter, size });
    if (heading) stamps.set(heading, top);
    heading = undefined;
    top += size;
  }
  function flush() {
    push(band, 1.32);
    band = [];
    used = 0;
  }
  let prior = "";
  for (const group of days) {
    const month = group.day.slice(0, 7);
    if (month !== prior) {
      flush();
      heading = month;
      prior = month;
    }
    const natural = target * group.aspect + gap * (group.photos.length - 1);
    if (showDay && natural < width * 0.94) {
      if (used + natural + gutter > width) flush();
      used += natural + (band.length ? gutter : 0);
      band.push(group);
      continue;
    }
    flush();
    let line: Group = { day: showDay ? group.day : "", photos: [], aspect: 0 };
    for (const photo of group.photos) {
      line.photos.push(photo);
      line.aspect += trash ? trashRatio : ratio(photo);
      if (
        trash
          ? line.photos.length >= trashColumns(width, phone, gap)
          : target * line.aspect + gap * (line.photos.length - 1) >= width
      ) {
        push([line], 1.9);
        line = { day: "", photos: [], aspect: 0 };
      }
    }
    if (line.photos.length) push([line], 1);
  }
  flush();
  return { rows, height: top, stamps };
}

export function visible(rows: Strip[], scroll: number, height: number) {
  let low = 0,
    high = rows.length;
  while (low < high) {
    const i = (low + high) >>> 1;
    const row = rows[i];
    if (row && row.top + row.size < scroll - 850) low = i + 1;
    else high = i;
  }
  let end = low;
  while (end < rows.length && (rows[end]?.top ?? Infinity) < scroll + height + 850) end++;
  return rows.slice(low, end);
}
export function tileWidth(photo: Photo, height: number, trash = false) {
  return (trash ? trashRatio : ratio(photo)) * height;
}

// Keep the previous viewport when possible. A filmstrip jump, rotation or
// density change can put the target entirely outside the mounted row window.
export function returnScroll(rows: Strip[], id: string | undefined, at: number, height: number) {
  if (!id) return at;
  const row = rows.find((r) => r.groups.some((g) => g.photos.some((p) => p.id === id)));
  if (!row || (row.top >= at && row.top + row.size <= at + height)) return at;
  return Math.max(0, row.top - Math.max(0, (height - row.size) / 2));
}
