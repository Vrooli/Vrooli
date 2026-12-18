import { MarkdownRenderer } from "@vrooli/react-component-library/markdown-renderer/0";

interface MarkdownPreviewProps {
  content: string;
}

export function MarkdownPreview({ content }: MarkdownPreviewProps) {
  return (
    <div className="p-6 max-w-none text-slate-200 markdown-preview" data-testid="markdown-preview">
      <MarkdownRenderer
        content={content}
        timeMentions={false}
        onLinkClick={(href, event) => {
          event.preventDefault();
          window.open(href, "_blank", "noopener,noreferrer");
        }}
      />
    </div>
  );
}
