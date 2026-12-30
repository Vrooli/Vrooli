/** A place to show a shared workspace: a tab in a browser, the system browser from the desktop shell. */
export interface WorkspacePage {
  /** Shows an already validated HTTPS address. False when the browser blocked the page. */
  show(address: string): boolean;
  close(): void;
}

/**
 * Prepares the right surface before the API call. A browser needs the blank
 * tab opened during the click so it is not blocked; the desktop shell routes a
 * real address to the system browser and denies blank windows.
 */
export function prepareWorkspacePage(): WorkspacePage {
  if (window.desktop) {
    return {
      show: (address) => {
        window.open(address, "_blank", "noopener,noreferrer");
        return true;
      },
      close: () => undefined,
    };
  }
  const page = window.open("", "_blank");
  return {
    show: (address) => {
      if (!page) return false;
      page.opener = null;
      page.location.replace(address);
      return true;
    },
    close: () => { page?.close(); },
  };
}
