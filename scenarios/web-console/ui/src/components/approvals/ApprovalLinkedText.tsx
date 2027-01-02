import { MarkdownRenderer } from "@vrooli/file-viewer";
import type { PreviewSourceContext } from "@vrooli/file-viewer";
import { useMarkdownLinkClick } from "../messages/markdownLinks";

type OpenFilePreview = (path: string, source: PreviewSourceContext) => void;

/** Render hub supplied prose with the same safe, device-friendly links as chat. */
export default function ApprovalLinkedText({
  content,
  className,
  onOpenFilePreview,
}: {
  content: string;
  className?: string;
  onOpenFilePreview?: OpenFilePreview;
}) {
  const openMarkdownLink = useMarkdownLinkClick();
  if (!content) return null;
  return (
    <div className={className} data-testid="approval-linked-text">
      <MarkdownRenderer
        content={content}
        onLinkClick={(href, event) => openMarkdownLink(href, event, onOpenFilePreview)}
        onFileReferenceClick={(path) => onOpenFilePreview?.(path, "inline_code")}
      />
    </div>
  );
}
