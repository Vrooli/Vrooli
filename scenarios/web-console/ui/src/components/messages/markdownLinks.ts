import { useCallback, useContext, type MouseEvent } from "react";
import type { PreviewSourceContext } from "@vrooli/file-viewer";
import { looksLikeFileReference } from "@vrooli/file-viewer/file-references";
import { ConsoleLinks, resolveConsoleLink } from "../../lib/consoleLinks";

export function useMarkdownLinkClick() {
  const { destinations, choose, navigate } = useContext(ConsoleLinks);
  return useCallback(
    (
      href: string,
      event: MouseEvent<HTMLAnchorElement>,
      onOpenFilePreview?: (path: string, source: PreviewSourceContext) => void,
      onNavigate?: () => void,
    ) => {
      const link = resolveConsoleLink(
        href,
        window.location.origin,
        destinations,
      );
      if (link?.file || (!link && looksLikeFileReference(href))) {
        event.preventDefault();
        onOpenFilePreview?.(link?.file ?? href, "message_link");
      } else if (link) {
        event.preventDefault();
        if (link.workspace && navigate) {
          onNavigate?.();
          navigate(link.workspace);
        } else if (link.alternative && choose) {
          choose({
            kind: "url",
            value: href,
            text: href,
            position: { x: event.clientX, y: event.clientY },
          });
        } else {
          window.open(link.href, "_blank", "noopener,noreferrer");
        }
      }
    },
    [destinations, choose, navigate],
  );
}
