import { useState } from "react";
import { Copy, Check } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { MarkdownRenderer } from "@vrooli/react-component-library/markdown-renderer/0";
import { Breadcrumb } from "../../components/layout/Breadcrumb";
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
      await navigator.clipboard.writeText(`scenarios/test-genie/docs/${path}`);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch (err) {
      console.error("Failed to copy path:", err);
    }
  };

  const breadcrumbItems = [
    { label: "Docs", onClick: onBack },
    { label: path.replace(/\.md$/, "") },
  ];

  if (isLoading) {
    return (
      <div className="flex-1 rounded-2xl border border-white/10 bg-white/[0.02] p-6" data-testid={selectors.docs.viewer}>
        <p className="text-slate-400">Loading document...</p>
      </div>
    );
  }

  if (error) {
    return (
      <div className="flex-1 rounded-2xl border border-white/10 bg-white/[0.02] p-6" data-testid={selectors.docs.viewer}>
        <p className="text-red-400">Failed to load document: {error.message}</p>
        <Button variant="secondary" size="sm" className="mt-4" onClick={onBack}>
          Go back
        </Button>
      </div>
    );
  }

  if (!content && !path) {
    return (
      <div className="flex-1 rounded-2xl border border-white/10 bg-white/[0.02] p-6" data-testid={selectors.docs.viewer}>
        <div className="py-12 text-center">
          <p className="text-slate-400">Select a document from the sidebar to view it here.</p>
        </div>
      </div>
    );
  }

  return (
    <div className="flex-1 overflow-hidden rounded-2xl border border-white/10 bg-white/[0.02] p-6" data-testid={selectors.docs.viewer}>
      <div className="mb-6 flex items-center justify-between">
        <Breadcrumb items={breadcrumbItems} />
        <Button variant="secondary" size="sm" onClick={handleCopyPath} data-testid={selectors.docs.copyPath}>
          {copied ? <><Check className="mr-2 h-4 w-4" />Copied!</> : <><Copy className="mr-2 h-4 w-4" />Copy path</>}
        </Button>
      </div>
      <article className="prose prose-invert prose-sm max-w-none max-h-[calc(100vh-300px)] overflow-y-auto">
        <MarkdownRenderer content={content} />
      </article>
    </div>
  );
}
