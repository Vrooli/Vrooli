import { useState } from "react";
import { Copy, Check, ArrowLeft } from "lucide-react";
import { MarkdownRenderer } from "@vrooli/react-component-library/markdown-renderer/0";


import { Button } from "@vrooli/react-component-library/Button/2";
interface DocumentViewerProps {
  content: string;
  path: string;
  isLoading: boolean;
  error?: Error | null;
  onBack: () => void;
}

export function DocumentViewer({ content, path, isLoading, error, onBack }: DocumentViewerProps) {
  const [copied, setCopied] = useState(false);

  const handleCopyPath = async () => {
    try {
      await navigator.clipboard.writeText(`scenarios/vrooli-autoheal/docs/${path}`);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch (err) {
      console.error("Failed to copy path:", err);
    }
  };

  if (isLoading) {
    return (
      <div className="flex-1 rounded-xl border border-border-default/70 bg-surface-elevated/40 p-3 sm:p-6" data-testid="docs-viewer">
        <p className="text-text-muted">Loading document...</p>
      </div>
    );
  }

  if (error) {
    return (
      <div className="flex-1 rounded-xl border border-border-default/70 bg-surface-elevated/40 p-3 sm:p-6" data-testid="docs-viewer">
        <p className="text-accent-danger">Failed to load document: {error.message}</p>
        <Button variant="outline" size="sm" className="mt-4" onClick={onBack}>
          <ArrowLeft className="mr-2 h-4 w-4" />
          Go back
        </Button>
      </div>
    );
  }

  if (!content && !path) {
    return (
      <div className="flex-1 rounded-xl border border-border-default/70 bg-surface-elevated/40 p-3 sm:p-6" data-testid="docs-viewer">
        <div className="py-12 text-center">
          <p className="text-text-muted">Select a document from the sidebar to view it here.</p>
        </div>
      </div>
    );
  }

  return (
    <div className="flex-1 overflow-hidden rounded-xl border border-border-default/70 bg-surface-elevated/40 p-3 pb-[max(env(safe-area-inset-bottom),0.75rem)] sm:p-6" data-testid="docs-viewer">
      <div className="mb-4 flex flex-wrap items-center justify-between gap-2 sm:mb-6">
        <div className="flex min-w-0 items-center gap-2 text-sm text-text-muted">
          <Button onClick={onBack} className="transition hover:text-text-primary">Docs</Button>
          <span>/</span>
          <span className="truncate break-all text-text-primary">{path.replace(/\.md$/, "")}</span>
        </div>
        <Button variant="outline" size="sm" onClick={handleCopyPath} data-testid="docs-copy-path">
          {copied ? <><Check className="mr-2 h-4 w-4" />Copied!</> : <><Copy className="mr-2 h-4 w-4" />Copy path</>}
        </Button>
      </div>
      <article className="prose prose-invert prose-sm max-h-[60dvh] max-w-none overflow-y-auto pb-2 sm:max-h-[calc(100dvh-20rem)] lg:max-h-[calc(100dvh-16rem)]">
        <MarkdownRenderer content={content} />
      </article>
    </div>
  );
}
