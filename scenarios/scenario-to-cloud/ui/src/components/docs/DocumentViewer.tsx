import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { useState } from "react";
import { Copy, Check, ArrowLeft } from "lucide-react";
import { MarkdownRenderer } from "@vrooli/react-component-library/markdown-renderer/0";
import { Button } from "../ui/button-adapter";
import { selectors } from "../../consts/selectors";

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
      await navigator.clipboard.writeText(`scenarios/scenario-to-cloud/docs/${path}`);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch (err) {
      console.error("Failed to copy path:", err);
    }
  };

  if (isLoading) {
    return (
      <div className="flex-1 rounded-lg border border-[color:var(--color-contrast-light)]/10 bg-[color:var(--color-neutral-slate-900)]/50 p-6" data-testid={selectors.docs.viewer}>
        <p className="text-[color:var(--color-neutral-slate-400)]">Loading document...</p>
      </div>
    );
  }

  if (error) {
    return (
      <div className="flex-1 rounded-lg border border-[color:var(--color-contrast-light)]/10 bg-[color:var(--color-neutral-slate-900)]/50 p-6" data-testid={selectors.docs.viewer}>
        <p className="text-[color:var(--color-danger-red-400)]">Failed to load document: {error.message}</p>
        <Button variant="outline" size="sm" className="mt-4" onClick={onBack}>
          <ArrowLeft className="mr-2 h-4 w-4" />
          Go back
        </Button>
      </div>
    );
  }

  if (!content && !path) {
    return (
      <div className="flex-1 rounded-lg border border-[color:var(--color-contrast-light)]/10 bg-[color:var(--color-neutral-slate-900)]/50 p-6" data-testid={selectors.docs.viewer}>
        <div className="py-12 text-center">
          <p className="text-[color:var(--color-neutral-slate-400)]">Select a document from the sidebar to view it here.</p>
        </div>
      </div>
    );
  }

  return (
    <div className="flex-1 overflow-hidden rounded-lg border border-[color:var(--color-contrast-light)]/10 bg-[color:var(--color-neutral-slate-900)]/50 p-6" data-testid={selectors.docs.viewer}>
      <div className="mb-6 flex items-center justify-between">
        <div className="flex items-center gap-2">
          <RclButton onClick={onBack} className="text-[color:var(--color-neutral-slate-400)] transition-colors hover:text-[color:var(--color-contrast-light)]" aria-label="Back to documents">
            <ArrowLeft className="h-4 w-4" />
          </RclButton>
          <span className="text-sm text-[color:var(--color-neutral-slate-400)]">{path}</span>
        </div>
        <Button variant="outline" size="sm" onClick={handleCopyPath} data-testid={selectors.docs.copyPath}>
          {copied ? <><Check className="mr-2 h-4 w-4" />Copied!</> : <><Copy className="mr-2 h-4 w-4" />Copy path</>}
        </Button>
      </div>
      <article className="prose prose-invert prose-sm max-w-none max-h-[calc(100%_-_300px)] overflow-y-auto">
        <MarkdownRenderer content={content} />
      </article>
    </div>
  );
}
