import { createContext, useContext, useId, type ReactNode, type Ref } from "react";
import { createPortal } from "react-dom";
import { Popover, PopoverParts, usePopover } from "@vrooli/react-component-library/Popover/1";
import { ArrowRight, ChevronDown, ChevronLeft, ChevronRight, Download, ExternalLink, Loader2, Settings2, X } from "lucide-react";
import { useFileViewerHost, useFileViewerText } from "../../i18n/context.js";
import { strings } from "../../i18n/strings.js";
import { cn } from "../../lib/classnames.js";
import type { PreviewModel } from "../types.js";
import { ViewerButton, ViewerIconButton, ViewerSearch } from "./ViewerControls.js";

export const previewSelectClass = "h-11 min-w-0 rounded-lg border border-fv-default bg-fv-surface-input px-2 pe-7 text-xs text-fv-text-secondary outline-none focus-visible:ring-2 focus-visible:ring-fv-accent disabled:opacity-40 fv-select";
export const previewTextButtonClass = "inline-flex min-h-9 items-center justify-center gap-2 rounded-md border border-fv-default px-3 text-xs font-medium text-fv-text-secondary outline-none transition hover:bg-fv-surface-input focus-visible:ring-2 focus-visible:ring-fv-accent disabled:opacity-40";

export function ArtifactFrame({ children, testId, frameRef }: { children: ReactNode; testId: string; frameRef?: Ref<HTMLDivElement> }) {
  return <div ref={frameRef} data-testid={testId} className="fv-artifact-preview flex h-full min-h-0 min-w-0 flex-col overflow-hidden bg-fv-surface-base text-fv-text-primary">{children}</div>;
}

export function PreviewToolbar({ children, label }: { children: ReactNode; label: string }) {
  return <div role="group" aria-label={label} data-fv-chrome-row="tool" className="flex min-h-11 shrink-0 items-center justify-between gap-1 border-b border-fv-default bg-fv-surface-raised px-2 py-1 sm:px-3">{children}</div>;
}

export function PreviewButton({ label, children, onClick, disabled, pressed, primary, testId }: {
  label: string; children: ReactNode; onClick: () => void; disabled?: boolean; pressed?: boolean; primary?: boolean; testId?: string;
}) {
  return <ViewerIconButton type="button" surface={primary ? "solid" : "ghost"}
    aria-label={label} title={label} aria-pressed={pressed} disabled={disabled}
    onClick={onClick} data-testid={testId}>
    {children}
  </ViewerIconButton>;
}

export function PreviewLoading({ label }: { label: string }) {
  return <div role="status" className="flex h-full min-h-32 items-center justify-center gap-2 p-5 text-sm text-fv-text-muted"><Loader2 className="h-4 w-4 motion-safe:animate-spin" aria-hidden="true" />{label}</div>;
}

export const FileDetailsTarget = createContext<HTMLElement | null | undefined>(undefined);

export function ArtifactFooter({ model, metadata, children }: { model: PreviewModel; metadata: string; children?: ReactNode }) {
  const { t } = useFileViewerText();
  const target = useContext(FileDetailsTarget);
  if (useFileViewerHost().fileInfo === "host") return null;
  if (target !== undefined) return target && createPortal(<>
    <p className="border-t border-fv-default px-2 pt-2 pb-1 text-xs text-fv-text-muted">{metadata}</p>
    {children}
  </>, target);
  return <div className="shrink-0 border-t border-fv-default bg-fv-surface-raised px-3 py-1">
    <div className="flex min-w-0 flex-wrap items-center justify-between gap-x-2">
      <p className="min-w-0 flex-1 truncate text-[11px] text-fv-text-muted" title={metadata}>{metadata}</p>
      <div className="flex shrink-0 items-start gap-1">
        {model.blobHref && model.canDownload && <a href={model.blobHref} download={model.basename} className={cn(previewTextButtonClass, "border-transparent px-2")} data-testid="file-preview-download" aria-label={t(strings.viewer.downloadOriginalNamed, { name: model.basename })} title={t(strings.viewer.downloadOriginal)}><Download className="h-4 w-4" aria-hidden="true" /><span className="sr-only">{t(strings.viewer.downloadOriginal)}</span></a>}
        <details className="group">
          <summary className={cn(previewTextButtonClass, "cursor-pointer list-none border-transparent px-2 [&::-webkit-details-marker]:hidden")}>
            {t(strings.artifactPreview.actions)}<ChevronDown className="h-3.5 w-3.5 transition group-open:rotate-180" aria-hidden="true" />
          </summary>
          <div className="flex max-w-48 flex-col items-start gap-1 pb-2">
            {model.blobHref && <a href={model.blobHref} target="_blank" rel="noreferrer" className={previewTextButtonClass} data-testid="file-preview-open-new-tab"><ExternalLink className="h-4 w-4 shrink-0" aria-hidden="true" />{t(strings.viewer.openInNewTab)}</a>}
            {children}
          </div>
        </details>
      </div>
    </div>
  </div>;
}

// Composed identity and tools for document inspectors. Media playback keeps its
// transport chrome; readers need a quieter header above their working surface.
export function InspectionHeader({ icon, title, description, children, titleClassName = "truncate" }: { icon: ReactNode; title: ReactNode; description: ReactNode; children: ReactNode; titleClassName?: string }) {
  return <div data-fv-chrome-row="tool" className="flex min-h-11 shrink-0 items-center gap-2 border-b border-fv-default bg-fv-surface-raised px-2 py-1 sm:px-3">
    <span aria-hidden="true" className="flex h-7 w-7 shrink-0 items-center justify-center rounded-md border border-fv-accent/15 bg-fv-accent/10 text-fv-accent [&>svg]:h-3.5 [&>svg]:w-3.5">{icon}</span>
    <div className="flex min-w-0 flex-1 items-center gap-1.5">
      <div className={`min-w-0 max-w-[65%] shrink text-xs font-semibold tracking-tight text-fv-text-primary ${titleClassName}`}>{title}</div>
      <span aria-hidden="true" className="shrink-0 text-fv-text-faint">·</span>
      <div className="min-w-0 flex-1 truncate text-[11px] text-fv-text-muted">{description}</div>
    </div>
    <div className="flex shrink-0 items-center gap-1">{children}</div>
  </div>;
}

// Settings open from their control, anchored below it: a reading-options
// panel belongs to the toolbar that opened it. The library presents the same
// surface as a bottom sheet on a phone, so nothing leaves the viewport.
export function InspectionOptions({ label, children }: { label: string; children: (close: () => void) => ReactNode }) {
  return (
    <Popover placement="bottom-end">
      <PopoverParts.Trigger asChild>
        <ViewerIconButton type="button" aria-label={label} title={label} aria-haspopup="dialog">
          <Settings2 aria-hidden="true" className="h-4 w-4" />
        </ViewerIconButton>
      </PopoverParts.Trigger>
      <PopoverParts.Content role="dialog" aria-label={label} className="fv-viewer w-[min(20rem,calc(100vw-2rem))] p-3" data-testid="inspection-options">
        <InspectionOptionsBody label={label}>{children}</InspectionOptionsBody>
      </PopoverParts.Content>
    </Popover>
  );
}

function InspectionOptionsBody({ label, children }: { label: string; children: (close: () => void) => ReactNode }) {
  const { t } = useFileViewerText();
  const { setOpen } = usePopover();
  const close = () => { setOpen(false); };
  return <>
    <div className="mb-3 flex items-center justify-between gap-2 border-b border-fv-default pb-2">
      <p className="m-0 text-sm font-semibold tracking-tight text-fv-text-primary">{label}</p>
      <ViewerIconButton type="button" onClick={close} data-testid="inspection-options.close" aria-label={t(strings.inspectionPreview.closeOptions)}>
        <X />
      </ViewerIconButton>
    </div>
    <div className="fv-inspection-settings space-y-5">{children(close)}</div>
  </>;
}

export function InspectionSetting({ label, children }: { label: string; children: ReactNode }) {
  return <div className="space-y-2.5"><p className="text-xs font-medium text-fv-text-muted">{label}</p>{children}</div>;
}

export function InspectionChoices({ label, value, options, onChange }: { label: string; value: string; options: { value: string; label: string }[]; onChange: (value: string) => void }) {
  const name = useId();
  return <fieldset className="fv-inspection-choices"><legend className="sr-only">{label}</legend>
    {options.map((option) => <label key={option.value} className="min-w-0 flex-1">
      <input type="radio" name={name} value={option.value} checked={value === option.value} onChange={() => { onChange(option.value); }} className="peer sr-only" />
      <span className="flex min-h-11 items-center justify-center rounded-lg px-2 py-2 text-center text-xs font-medium text-fv-text-muted transition peer-checked:bg-fv-surface-raised peer-checked:text-fv-text-primary peer-checked:shadow-sm peer-focus-visible:ring-2 peer-focus-visible:ring-fv-accent">{option.label}</span>
    </label>)}
  </fieldset>;
}

export function InspectionJump({ label, value, invalid, placeholder, numeric, onChange, onGo }: { label: string; value: string; invalid: boolean; placeholder: string; numeric?: boolean; onChange: (value: string) => void; onGo: () => void }) {
  const { t } = useFileViewerText(), id = useId();
  return <form onSubmit={(event) => { event.preventDefault(); onGo(); }} className="space-y-2.5">
    <label htmlFor={id} className="block text-xs font-medium text-fv-text-muted">{label}</label>
    <div className="fv-inspection-jump flex min-w-0 items-center rounded-xl border border-fv-default bg-fv-surface-base p-1 focus-within:border-fv-accent focus-within:ring-1 focus-within:ring-fv-accent">
      <input id={id} type="text" inputMode={numeric ? "numeric" : "text"} autoCapitalize="characters" autoComplete="off" spellCheck={false} aria-invalid={invalid} value={value} onChange={(event) => { onChange(event.target.value); }} placeholder={placeholder} dir="ltr" className="h-11 min-w-0 flex-1 border-0 bg-transparent px-3 font-mono text-base text-fv-text-primary outline-none" />
      <ViewerButton type="submit" variant="primary">{t(strings.inspectionPreview.go)}<ArrowRight aria-hidden="true" className="h-4 w-4 rtl:rotate-180" /></ViewerButton>
    </div>
  </form>;
}

export function ReaderSearch({ inputRef, label, query, onQuery, onNavigate, onClose, hasMatches, status, testId }: {
  inputRef: Ref<HTMLInputElement>;
  label: string;
  query: string;
  onQuery: (query: string) => void;
  onNavigate: (direction: -1 | 1) => void;
  onClose: () => void;
  hasMatches: boolean;
  status: string;
  testId?: string;
}) {
  const { t } = useFileViewerText();
  const copy = strings.artifactPreview;
  return <div role="search" aria-label={label} className="absolute inset-x-2 top-2 z-20 rounded-lg border border-fv-default bg-fv-surface-raised px-2 py-1 shadow-lg">
    <div className="flex min-w-0 items-center gap-1">
      <ViewerSearch ref={inputRef} aria-label={label} placeholder={label} value={query} onValueChange={onQuery}
        testId={testId} clearLabel={t(strings.viewer.directoryFilterClear)}
        onKeyDown={(event) => {
          if (event.key === "Enter") { event.preventDefault(); onNavigate(event.shiftKey ? -1 : 1); }
          if (event.key === "Escape") { event.preventDefault(); event.stopPropagation(); onClose(); }
        }} />
      <PreviewButton label={t(copy.previousMatch)} disabled={!hasMatches} onClick={() => { onNavigate(-1); }}><ChevronLeft /></PreviewButton>
      <PreviewButton label={t(copy.nextMatch)} disabled={!hasMatches} onClick={() => { onNavigate(1); }}><ChevronRight /></PreviewButton>
      <PreviewButton label={t(copy.closeSearch)} onClick={onClose}><X /></PreviewButton>
    </div>
    <p role="status" className="px-1 pb-1 text-xs text-fv-text-muted">{status}</p>
  </div>;
}
