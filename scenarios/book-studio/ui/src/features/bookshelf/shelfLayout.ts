/**
 * Shelf layout as pure geometry. The DOM layer, the motion stage and the
 * tests all read the same placements, so a book is in one place no matter
 * which of them draws it.
 *
 * Books stand on full-width boards. Groups run along a board like sections
 * between bookends: a group starts with its label, its books follow, and a
 * group that does not fit continues on the next board.
 */

export interface ShelfItem {
  key: string;
  /** Group id under the current arrangement. */
  group: string;
  /** Cover width divided by height. */
  aspect: number;
  /** Page-block thickness in px, already derived from the page count. */
  depth: number;
}

export interface ShelfGroup { id: string; label: string }

export interface ShelfMetrics {
  /** Inner width of the shelf container in px. */
  width: number;
  /** Height every book stands at. */
  bookHeight: number;
  /** Space between neighbouring books. */
  bookGap: number;
  /** Space between the end of one group and the label of the next on a shared board. */
  groupGap: number;
  /** Height reserved above the books for the group label. */
  labelHeight: number;
  /** Thickness of the board the books stand on. */
  boardHeight: number;
  /** Space below a board before the next row's labels. */
  rowGap: number;
  /** Horizontal inset of books from the board ends. */
  inset: number;
}

export interface Placement { key: string; group: string; x: number; y: number; w: number; h: number; depth: number; row: number }
export interface Board { row: number; x: number; y: number; width: number }
export interface GroupLabel { id: string; label: string; count: number; x: number; y: number; row: number }

export interface ShelfLayout {
  placements: Placement[];
  boards: Board[];
  labels: GroupLabel[];
  height: number;
}

const MIN_ASPECT = 0.45;
const MAX_ASPECT = 1.35;
const SHADOW_ROOM = 18;

export function metricsForWidth(width: number): ShelfMetrics {
  const compact = width < 560;
  return {
    width,
    bookHeight: compact ? 148 : width < 980 ? 188 : 224,
    bookGap: compact ? 14 : 22,
    groupGap: compact ? 28 : 56,
    labelHeight: 30,
    boardHeight: 10,
    rowGap: compact ? 26 : 38,
    inset: compact ? 10 : 20,
  };
}

/** Page count to page-block thickness: thin for a 24-page board book, capped for a long novel. */
export function depthForPages(pages: number | null | undefined): number {
  if (!pages || pages <= 0) return 6;
  return Math.round(Math.max(4, Math.min(16, 3 + pages / 28)));
}

export function layoutShelf(items: readonly ShelfItem[], groups: readonly ShelfGroup[], metrics: ShelfMetrics): ShelfLayout {
  const { width, bookHeight, bookGap, groupGap, labelHeight, boardHeight, rowGap, inset } = metrics;
  const rowHeight = labelHeight + bookHeight + boardHeight + rowGap;
  const placements: Placement[] = [];
  const labels: GroupLabel[] = [];
  const right = Math.max(inset, width - inset);
  const cursor = { row: 0, x: inset, used: false };
  const newRow = () => { cursor.row += 1; cursor.x = inset; cursor.used = false; };

  for (const group of groups) {
    const members = items.filter((item) => item.group === group.id);
    if (members.length === 0) continue;
    const widths = members.map((item) => Math.round(bookHeight * Math.max(MIN_ASPECT, Math.min(MAX_ASPECT, item.aspect || 0.72))));
    const first = widths[0] ?? 0;
    if (cursor.used) {
      // A group needs room for its label and at least one book to start on a shared board.
      if (cursor.x + groupGap + first > right) newRow();
      else cursor.x += groupGap;
    }
    labels.push({ id: group.id, label: group.label, count: members.length, x: cursor.x, y: cursor.row * rowHeight, row: cursor.row });
    members.forEach((item, index) => {
      const w = widths[index] ?? first;
      if (cursor.used && cursor.x + w > right) newRow();
      placements.push({ key: item.key, group: group.id, x: cursor.x, y: cursor.row * rowHeight + labelHeight, w, h: bookHeight, depth: item.depth, row: cursor.row });
      cursor.x += w + bookGap;
      cursor.used = true;
    });
  }

  const rows = placements.length === 0 ? 0 : cursor.row + 1;
  const boards: Board[] = Array.from({ length: rows }, (_, index) => ({
    row: index,
    x: 0,
    y: index * rowHeight + labelHeight + bookHeight,
    width,
  }));
  // The last board ends one row gap early; leave room below it for its shadow.
  return { placements, boards, labels, height: rows === 0 ? 0 : rows * rowHeight - rowGap + SHADOW_ROOM };
}
