import { lazy, Suspense } from "react";
import { X } from "lucide-react";
import { Popover, PopoverContent, PopoverTrigger } from "@vrooli/react-component-library/Popover/1";
import { buildCaptureScreenshotUrl } from "../lib/api";
import type { AgentContextItem } from "../lib/api";

const LazyMarkdownPreview = lazy(() =>
  import("./MarkdownPreview").then(({ MarkdownPreview }) => ({ default: MarkdownPreview })),
);

interface ContextPreviewPopoverProps {
  item: AgentContextItem;
  scenarioSlug: string;
  onRemove: (id: string) => void;
}

/** Parse captureId and filename from a screenshot context item id. */
function parseScreenshotId(id: string): { captureId: string; filename: string } | null {
  const match = id.match(/^screenshot-(.+?)-([^-]+\.\w+)$/);
  if (!match?.[1] || !match[2]) return null;
  return { captureId: match[1], filename: match[2] };
}

export function ContextPreviewPopover({ item, scenarioSlug, onRemove }: ContextPreviewPopoverProps) {
  const screenshotInfo = item.kind === "screenshot" ? parseScreenshotId(item.id) : null;

  return (
    <div className="inline-flex items-center gap-1">
      <Popover>
        <PopoverTrigger asChild>
          <button type="button" className="inline-flex items-center gap-1 px-2 py-0.5 rounded bg-app-surface-muted border border-app-border text-[11px] text-slate-300 cursor-pointer hover:border-slate-600 hover:bg-slate-750 transition-colors">
            {item.label}
          </button>
        </PopoverTrigger>
        <PopoverContent placement="top-start" className="w-96 max-h-80 overflow-y-auto text-sm" initialFocus="none">
        {screenshotInfo && (
          <div className="p-2 border-b border-app-border">
            <img
              src={buildCaptureScreenshotUrl(screenshotInfo.captureId, scenarioSlug, screenshotInfo.filename)}
              alt={item.label}
              className="w-full rounded object-contain bg-app-background"
              loading="lazy"
            />
          </div>
        )}
        <Suspense fallback={<div className="p-3 text-xs text-slate-500">Loading preview…</div>}>
          <LazyMarkdownPreview content={item.markdown} />
        </Suspense>
        </PopoverContent>
      </Popover>
      <button type="button" aria-label={`Remove ${item.label}`} className="text-slate-500 hover:text-slate-300" onClick={() => onRemove(item.id)}>
        <X className="h-3 w-3" aria-hidden />
      </button>
    </div>
  );
}
