/** The most painted elements the reading will look at; a page past this is read from what it has. */
const MAX_ELEMENTS = 2000;

/** How far painted content sits from the two edges the frame must keep clear, in page pixels. */
export interface ContentInsets {
  /** From the top edge to the highest painted content (the status bar is above it). */
  top: number;
  /** From the lowest painted content to the bottom edge (the home indicator is below it). */
  bottom: number;
}

/**
 * Where the page's painted content actually sits, or null when nothing painted.
 *
 * It is measured from the content, not read back from the padding the frame
 * applies, which could never disagree with itself. Content in the page's flow
 * is measured against the ends of the scrollable page, where a person scrolls
 * to, so a block pulled past the padding by a negative margin shows. Content
 * pinned to the viewport (fixed or sticky: a tab bar, a floating button) is
 * measured against the visible edges, where the status bar and the indicator
 * actually are.
 *
 * Every rect passes through `toLocal` so a scaled preview reads in page pixels.
 */
export function contentInsets(
  host: HTMLElement,
  root: HTMLElement,
  toLocal: (screenPixels: number) => number,
  viewportHeight: number,
): ContentInsets | null {
  const hostTop = host.getBoundingClientRect().top;
  const scroll = host.scrollTop || 0;
  let insets: ContentInsets | null = null;
  const elements = root.querySelectorAll<HTMLElement>("*");
  for (let index = 0; index < elements.length && index < MAX_ELEMENTS; index += 1) {
    const element = elements.item(index);
    const rect = element.getBoundingClientRect();
    if (rect.width === 0 || rect.height === 0) continue;
    const top = toLocal(rect.top - hostTop);
    const bottom = toLocal(rect.bottom - hostTop);
    const position = getComputedStyle(element).position;
    const pinned = position === "fixed" || position === "sticky";
    const reading: ContentInsets = pinned
      ? { top, bottom: viewportHeight - bottom }
      : { top: top + scroll, bottom: host.scrollHeight - (bottom + scroll) };
    insets = insets
      ? { top: Math.min(insets.top, reading.top), bottom: Math.min(insets.bottom, reading.bottom) }
      : reading;
  }
  return insets;
}
