/** Phone layout uses the mobile chrome even when rotated to a wider viewport. */
export function isMobileLayout(width: number, height: number, coarsePointer: boolean): boolean {
  return width < 768 || (coarsePointer && Math.min(width, height) < 600);
}

/** Portrait phones need a full-screen side pane; landscape phones can split. */
export function sidePaneOverlay(mobile: boolean, width: number): boolean {
  return mobile && width < 600;
}
