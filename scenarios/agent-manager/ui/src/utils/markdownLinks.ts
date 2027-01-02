import type { MouseEvent } from "react";

export function openExternalMarkdownLink(href: string, event: MouseEvent<HTMLAnchorElement>) {
  if (!/^https?:\/\//i.test(href)) return;
  event.preventDefault();
  window.open(href, "_blank", "noopener,noreferrer");
}
