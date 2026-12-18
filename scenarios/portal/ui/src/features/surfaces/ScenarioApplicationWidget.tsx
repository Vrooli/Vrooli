import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { useEffect, useRef, useState } from "react";
import { ExternalLink, Maximize2, Pin, RefreshCw } from "lucide-react";
import { validateApplicationTarget, type ApplicationTarget } from "../../api/applications";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

type Props = {
  target: ApplicationTarget;
  onExpand?: () => void;
  onOpen?: () => void;
  onPin?: (target: ApplicationTarget) => void;
  pinned?: boolean;
  pinDisabled?: boolean;
};

type PreviewSource = { url: string; sandbox: string };
const PREVIEW_LOAD_TIMEOUT_MS = 8_000;

function safePreviewSource(target: ApplicationTarget): PreviewSource | null {
  const validated = validateApplicationTarget(target);
  if (!validated) return null;
  // The Portal proxy shares the parent origin. Keep it sandboxed with an
  // opaque origin so owner scripts cannot remove their own sandbox.
  const sandbox = validated.mode === "gateway" ? "allow-scripts allow-forms" : "allow-scripts allow-forms allow-same-origin";
  return { url: validated.url, sandbox };
}

/** Owner UI thumbnail for chat. Pointer and keyboard input never enter the child;
 * the explicit controls above it open the real viewer or owner URL. */
export function ScenarioApplicationWidget({ target, onExpand, onOpen, onPin, pinned = false, pinDisabled = false }: Props) {
  const { t } = useTranslation();
  const [state, setState] = useState<"loading" | "ready" | "unavailable">("loading");
  const [frameAttempt, setFrameAttempt] = useState(0);
  const source = safePreviewSource(target);
  const previousSource = useRef(source?.url);
  const scenario = target.application.scenario;
  const label = target.application.label || scenario;
  useEffect(() => {
    if (previousSource.current === source?.url) return;
    previousSource.current = source?.url;
    setState("loading");
  }, [source?.url]);
  useEffect(() => {
    if (!source || state !== "loading") return;
    const timer = window.setTimeout(() => setState("unavailable"), PREVIEW_LOAD_TIMEOUT_MS);
    return () => window.clearTimeout(timer);
  }, [source?.url, frameAttempt, state]);
  return <section data-testid="scenario-application-widget" aria-label={t(strings.appLibrary.previewFor, { app: label })} className="overflow-hidden rounded-xl border border-app-border bg-app-card">
    <header className="flex min-h-12 items-center gap-2 border-b border-app-border px-3">
      <strong className="min-w-0 flex-1 truncate">{label}</strong>
      <span className="text-xs text-app-muted-foreground">{t(target.variant === "shadow" ? strings.appLibrary.shadow : strings.appLibrary.live)}</span>
      <RclButton type="button" data-testid={selectors.chat.applicationExpand} className="min-h-11 rounded-control border px-3" onClick={onExpand} disabled={!onExpand}><Maximize2 size={16} aria-hidden /> <span>{t(strings.appLibrary.widgetExpand)}</span></RclButton>
      <RclButton type="button" data-testid={selectors.chat.applicationOpen} className="min-h-11 rounded-control border px-3" onClick={onOpen} disabled={!source}><ExternalLink size={16} aria-hidden /> <span>{t(strings.appLibrary.widgetOpen)}</span></RclButton>
      {source && <RclButton type="button" data-testid={selectors.chat.applicationRetry} className="min-h-11 rounded-control border px-3" onClick={() => { setState("loading"); setFrameAttempt(value => value + 1); }}><RefreshCw size={16} aria-hidden /> <span>{t(strings.appLibrary.previewRetry)}</span></RclButton>}
      {onPin && <RclButton type="button" data-testid={selectors.chat.applicationPin} className="min-h-11 min-w-11 rounded-control border" aria-label={t(pinned ? strings.appLibrary.unpinTarget : strings.appLibrary.pinTarget, { app: label })} aria-pressed={pinned} disabled={pinDisabled} onClick={() => onPin(target)}><Pin size={16} aria-hidden /></RclButton>}
    </header>
    <div className="relative h-56 overflow-hidden bg-app-background">
      {source ? <iframe key={frameAttempt} title={t(strings.appLibrary.previewFrameTitle, { app: label })} src={source.url} loading="lazy" tabIndex={-1} aria-hidden="true" onLoad={() => setState("ready")} onError={() => setState("unavailable")} sandbox={source.sandbox} referrerPolicy="no-referrer" className="pointer-events-none h-[640px] w-[160%] origin-top-left scale-[.625]" /> : null}
      {state !== "ready" && <div role="status" className="absolute inset-0 grid place-items-center bg-app-background/90 p-4 text-sm text-app-muted-foreground">{t(state === "unavailable" || !source ? strings.appLibrary.previewUnavailable : strings.appLibrary.previewResolving)}</div>}
      <div className="absolute inset-0" aria-hidden="true" />
    </div>
  </section>;
}
