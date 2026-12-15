const APP_SHELL_MAIN = '#vega-main';

/** The app scrolls its own main region, never the embedding document. */
export function appShellMain(): HTMLElement | null {
  return document.querySelector<HTMLElement>(APP_SHELL_MAIN);
}

export function appShellScrollTop(): number {
  return appShellMain()?.scrollTop ?? 0;
}

export function setAppShellScrollTop(top: number): void {
  const main = appShellMain();
  if (main) main.scrollTop = top;
}

/** Keep navigation inside Vega even when the host page also scrolls. */
export function revealInMain(target: HTMLElement | null | undefined, align: 'start' | 'center' | 'report' = 'start'): void {
  const main = appShellMain();
  if (!target || !main?.contains(target)) return;
  const viewport = main.getBoundingClientRect();
  const rect = target.getBoundingClientRect();
  const top = rect.top - viewport.top;
  if (align === 'report' && top >= 0 && top <= viewport.height / 2) return;
  const inset = align === 'center' ? Math.max(0, (viewport.height - rect.height) / 2) : 0;
  main.scrollTop = Math.max(0, main.scrollTop + top - inset);
}
