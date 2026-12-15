const APP_SHELL_MAIN = '[data-rcl-app-shell-main]';

/** The app scrolls its own RCL main region, never the embedding document. */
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
