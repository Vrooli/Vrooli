import { AlertTriangle, Download, ExternalLink } from "lucide-react";
import { useFileViewerText } from "../../i18n/context.js";

import { strings } from "../../i18n/strings.js";
import { cn } from "../../lib/classnames.js";
import { Link } from "@vrooli/react-component-library/Link";
import { formatBytes } from "../format.js";
import type { PreviewTextContent } from "../../source/types.js";
import type { PreviewModel } from "../types.js";
import { ViewerCopyButton } from "./ViewerControls.js";
import { previewTextButtonClass } from "./ArtifactChrome.js";

/**
 * The single source-gated original-file download target. Directories never
 * expose it, and a source that withholds the bytes (canDownload false or no
 * blobHref) gets no link rather than a constructed URL.
 */
export function downloadTarget(model: PreviewModel): { href: string; filename: string } | null {
  if (!model.canDownload || !model.blobHref || model.kind === "directory") return null;
  return { href: model.blobHref, filename: model.basename };
}

/** The viewer chrome's one visible original-file download action. */
export function DownloadOriginalAction({ model, className }: { model: PreviewModel; className?: string }) {
  const { t } = useFileViewerText();
  const target = downloadTarget(model);
  if (!target) return null;
  const label = t(strings.viewer.downloadOriginalNamed, { name: model.basename });
  return (
    <a
      href={target.href}
      download={target.filename}
      data-testid="file-preview-download-original"
      aria-label={label}
      title={label}
      className={cn(previewTextButtonClass, "shrink-0 border-transparent px-2", className)}
    >
      <Download className="h-4 w-4 shrink-0" aria-hidden="true" />
    </a>
  );
}

export function PreviewActions({ model, text, className, copyPath = true, menu = false }: { model: PreviewModel; text?: PreviewTextContent | null; className?: string; copyPath?: boolean; menu?: boolean }) {
  const { t } = useFileViewerText();
  const linkClass = menu ? "fv-menu-link" : previewTextButtonClass;
  const download = downloadTarget(model);
  return (
    <div className={cn(menu ? "grid gap-0.5" : "flex flex-wrap items-center gap-2", className)}>
      {download && (
        <Link
          href={download.href}
          download={download.filename}
          data-testid="file-preview-download"
          className={linkClass}
        >
          <Download className="h-3.5 w-3.5" aria-hidden="true" />
          {t(strings.viewer.downloadOriginal)}
        </Link>
      )}
      {model.blobHref && (
        <Link
          href={model.blobHref}
          target="_blank"
          rel="noreferrer"
          data-testid="file-preview-open-new-tab"
          className={linkClass}
        >
          <ExternalLink className="h-3.5 w-3.5" />
          {t(strings.viewer.openInNewTab)}
        </Link>
      )}
      {copyPath && <ViewerCopyButton label={t(strings.viewer.copyPath)} value={model.resolvedPath} data-testid="file-preview-copy-path" row={menu} />}
      {text && !text.truncated && <ViewerCopyButton label={t(strings.inspectionPreview.copySource)} value={text.content} data-testid="file-preview-copy-source" row={menu} />}
    </div>
  );
}

// PreviewMetaLine renders the kind/mime/size summary shared across renderers.
export function PreviewMetaLine({ model }: { model: PreviewModel }) {
  const size = formatBytes(model.sizeBytes);
  return (
    <p className="text-xs text-fv-text-muted">
      <span className="uppercase tracking-wide">{model.kind}</span>
      {model.mimeType && <span> · {model.mimeType}</span>}
      {size && <span> · {size}</span>}
    </p>
  );
}

// CenteredPreview is the standard full-height centered shell for media/image
// renderers, with a checkerboard backdrop so transparency is visible.
export function CenteredPreview({
  children,
  checkerboard = false,
  testId,
}: {
  children: React.ReactNode;
  checkerboard?: boolean;
  testId?: string;
}) {
  return (
    <div
      data-testid={testId}
      className={cn(
        "flex h-full w-full flex-col items-center justify-center gap-4 overflow-auto p-6",
        checkerboard &&
          "bg-[linear-gradient(45deg,var(--fv-surface-base)_25%,transparent_25%,transparent_75%,var(--fv-surface-base)_75%),linear-gradient(45deg,var(--fv-surface-base)_25%,transparent_25%,transparent_75%,var(--fv-surface-base)_75%)] bg-[length:24px_24px] bg-[position:0_0,12px_12px]",
      )}
    >
      {children}
    </div>
  );
}

// PreviewNotice renders an inline warning/hint block (e.g. media-load failures,
// truncation notices).
export function PreviewNotice({ message, tone = "warn" }: { message: string; tone?: "warn" | "info" }) {
  return (
    <div
      data-testid="file-preview-notice"
      className={cn(
        "flex items-start gap-2 rounded-xl border px-3 py-2 text-sm",
        tone === "warn"
          ? "border-amber-500/30 bg-amber-500/10 text-amber-300"
          : "border-fv-default bg-fv-surface-input text-fv-text-muted",
      )}
    >
      <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
      <span>{message}</span>
    </div>
  );
}
