import { ComposerTarget } from "../voice/composerTarget";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { Textarea as RclTextarea } from "@vrooli/react-component-library/Textarea/1";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/1";
import { Form as RclForm } from "@vrooli/react-component-library/Form/1";
import { createFormStore, useFormStore } from "@vrooli/react-component-library/FormStore/1";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Maximize2, Minimize2, ExternalLink, RefreshCw, ScanSearch, X } from "lucide-react";
import { resolveApplication, type ApplicationInstanceVariant, type ApplicationTarget } from "../../api/applications";
import { prepareSwarmFix, reconcileApplicationReport, submitApplicationReport, submitSwarmFix, type SwarmFixReceipt, type SwarmFixInput } from "../../api/applicationReports";
import { useChatAccess } from "../chat/ChatAccount";
import { strings } from "../../consts/strings";
import { selectors } from "../../consts/selectors";
import { useTranslation } from "../../i18n";
import type { BridgeInspectResultPayload } from "@vrooli/iframe-bridge";
import { currentDisplayMode } from "../../lib/displayMode";

const MAX_BRIDGE_MESSAGE_BYTES = 700 * 1024;
const MAX_LOG_EVENTS = 100;
const MAX_LOG_TEXT = 1200;
const FRAME_LOAD_TIMEOUT_MS = 8_000;
const REPORT_ID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const activeReportRecoveries = new Map<string, ReturnType<typeof reconcileApplicationReport>>();

type BridgeLog = { level: string; message: string; timestamp?: string };
type InspectSummary = { selector: string; tag: string; text: string; width: number; height: number; fontFamily: string; fontSize: string; fontWeight: string; color: string; backgroundColor: string };
type ReportReceiptState = { id: string; status: string; notificationId: string };
type FixReceiptState = SwarmFixReceipt;
type FixRecoveryState = { id: string; digest: string; invalid?: boolean };
const reportRecoveryPrefix = "portal.application-report-recovery.v1";
const fixRecoveryPrefix = "portal.application-fix-recovery.v1";

function reportRecoveryKey(actor: string, scenario: string): string {
  return `${reportRecoveryPrefix}:${encodeURIComponent(actor)}:${encodeURIComponent(scenario)}`;
}

function fixRecoveryKey(actor: string, scenario: string): string {
  return `${fixRecoveryPrefix}:${encodeURIComponent(actor)}:${encodeURIComponent(scenario)}`;
}

function readPendingReport(actor: string, scenario: string): { id?: string; failed: boolean } {
  try {
    const value = window.localStorage.getItem(reportRecoveryKey(actor, scenario));
    if (!value) return { failed: false };
    const pending = JSON.parse(value) as { id?: unknown };
    if (typeof pending.id !== "string" || !REPORT_ID_PATTERN.test(pending.id)) {
      window.localStorage.removeItem(reportRecoveryKey(actor, scenario));
      return { failed: false };
    }
    return { id: pending.id, failed: false };
  } catch {
    return { failed: true };
  }
}

function storePendingReport(actor: string, scenario: string, id: string): boolean {
  try {
    // Keep only a recovery locator. Report text, logs, screenshots and tokens
    // remain out of browser storage; the authenticated report API is authority.
    window.localStorage.setItem(reportRecoveryKey(actor, scenario), JSON.stringify({ id }));
    return true;
  } catch {
    return false;
  }
}

function clearPendingReport(actor: string, scenario: string, id: string): boolean {
  try {
    const key = reportRecoveryKey(actor, scenario);
    const stored = JSON.parse(window.localStorage.getItem(key) || "null") as { id?: unknown } | null;
    if (stored?.id === id) window.localStorage.removeItem(key);
    return true;
  } catch {
    return false;
  }
}

function reconcilePendingReport(actor: string, scenario: string, id: string, access: NonNullable<ReturnType<typeof useChatAccess>>) {
  const key = `${reportRecoveryKey(actor, scenario)}:${id}`;
  const existing = activeReportRecoveries.get(key);
  if (existing) return existing;
  const request = reconcileApplicationReport(id, access).finally(() => {
    if (activeReportRecoveries.get(key) === request) activeReportRecoveries.delete(key);
  });
  activeReportRecoveries.set(key, request);
  return request;
}
type Props = {
  scenario?: string;
  src: string;
  title: string;
  variant?: ApplicationInstanceVariant;
  shadowAvailable?: boolean;
  className?: string;
  onClose?: () => void;
  onComposerTarget?: (target: ComposerTarget | null) => void;
  compact?: boolean;
  onTargetChange?: (target: ApplicationTarget) => void;
  pinned?: boolean;
  pinDisabled?: boolean;
  onTogglePin?: () => void;
};

function resolveFrameUrl(src: string): URL | null {
  try {
    const url = new URL(src, window.location.href);
    if ((url.protocol !== "https:" && url.protocol !== "http:") || url.username || url.password) return null;
    // A same-origin document with scripts and same-origin enabled can remove
    // its own sandbox. Owner UIs must arrive on their own browser origin.
    if (url.origin === window.location.origin) return null;
    return url;
  } catch {
    return null;
  }
}

function newBridgeNonce(): string {
  const bytes = new Uint8Array(32);
  crypto.getRandomValues(bytes);
  return Array.from(bytes, value => value.toString(16).padStart(2, "0")).join("");
}

function byteLength(value: unknown): number {
  try {
    return new TextEncoder().encode(JSON.stringify(value)).byteLength;
  } catch {
    return MAX_BRIDGE_MESSAGE_BYTES + 1;
  }
}

function text(value: unknown, max = MAX_LOG_TEXT): string {
  return typeof value === "string" ? value.slice(0, max) : "";
}

function ownerLog(value: Record<string, unknown>): BridgeLog {
  let message = text(value.message);
  if (!message && Array.isArray(value.args)) {
    try { message = JSON.stringify(value.args).slice(0, MAX_LOG_TEXT); } catch { message = "[Owner log payload unavailable]"; }
  }
  const timestamp = text(value.timestamp,64) || (typeof value.ts === "number" && Number.isFinite(value.ts) ? new Date(value.ts).toISOString() : "");
  return { level:text(value.level,24) || "info", message, timestamp };
}

function inspectSummary(value: unknown): InspectSummary | null {
  if (!value || typeof value !== "object") return null;
  const payload = value as Partial<BridgeInspectResultPayload>;
  const meta = payload.meta;
  const rect = payload.rect;
  if (!meta || typeof meta !== "object" || !rect || typeof rect !== "object") return null;
  const width = Number(rect.width);
  const height = Number(rect.height);
  return {
    selector: text(meta.selector, 500) || text(meta.id, 128) || text(meta.tag, 32),
    tag: text(meta.tag, 32) || "element",
    text: text(meta.text || meta.ariaLabel || meta.label, 240),
    width: Number.isFinite(width) ? Math.max(0, Math.min(Math.round(width), 100_000)) : 0,
    height: Number.isFinite(height) ? Math.max(0, Math.min(Math.round(height), 100_000)) : 0,
    fontFamily: text(meta.fontFamily, 120), fontSize: text(meta.fontSize, 32), fontWeight: text(meta.fontWeight, 16),
    color: text(meta.color, 64), backgroundColor: text(meta.backgroundColor, 64),
  };
}

/** Real owner UI on a distinct origin. Its bridge accepts only owner-origin
 * messages from the current frame and has no native or top-level privileges. */
export function ScenarioViewerFrame({ scenario, src, title, variant = "live", shadowAvailable = false, className = "", onClose, onComposerTarget, compact = false, onTargetChange, pinned = false, pinDisabled = false, onTogglePin }: Props) {
  const { t } = useTranslation();
  const displayMode = useMemo(() => currentDisplayMode(), []);
  const access = useChatAccess();
  const frame = useRef<HTMLIFrameElement | null>(null);
  const [currentSrc, setCurrentSrc] = useState(src);
  const [frameEpoch, setFrameEpoch] = useState(0);
  const bridgeNonce = useMemo(newBridgeNonce, [currentSrc, frameEpoch]);
  const [currentVariant, setCurrentVariant] = useState(variant);
  const [canUseShadow, setCanUseShadow] = useState(shadowAvailable);
  const [variantBusy, setVariantBusy] = useState(false);
  const [variantError, setVariantError] = useState("");
  const [reportLoading, setReportLoading] = useState(false);
  const [reportOpen, setReportOpen] = useState(false);
  const reportStore = useMemo(() => createFormStore({ initialValues: { severity: "normal", title: "", description: "" } }), []);
  const reportSeverity = useFormStore(reportStore, "severity");
  const reportTitle = useFormStore(reportStore, "title");
  const reportDescription = useFormStore(reportStore, "description");
  const [reportScreenshot, setReportScreenshot] = useState<Uint8Array | null>(null);
  const [reportBusy, setReportBusy] = useState(false);
  const [reportReceipt, setReportReceipt] = useState<ReportReceiptState | null>(null);
  const [fixReceipt, setFixReceipt] = useState<FixReceiptState | null>(null);
  const [fixBusy, setFixBusy] = useState(false);
  const [fixError, setFixError] = useState("");
  const fixIntent = useRef<FixRecoveryState>({ id: "", digest: "" });
  const reportReceiptRef = useRef<ReportReceiptState | null>(reportReceipt);
  reportReceiptRef.current = reportReceipt;
  const [reportError, setReportError] = useState("");
  const reportRecoveryAttempt = useRef("");
  const reportRecoveryScope = useRef("");
  const screenshotRequest = useRef("");
  const screenshotTimeout = useRef<ReturnType<typeof setTimeout> | null>(null);
  const expected = useMemo(() => {
    const url = resolveFrameUrl(currentSrc);
    url?.searchParams.set("__vrooli_bridge_nonce", bridgeNonce);
    url?.searchParams.set("__vrooli_bridge_require_nonce", "1");
    // Carry the host display mode into the owner so its shared 10-foot layer
    // turns on for TV viewers without per-scenario wiring.
    if (url && displayMode === "tv") url.searchParams.set("display", "tv");
    return url;
  }, [currentSrc, bridgeNonce, displayMode]);
  const [failed, setFailed] = useState(false);
  const [fullscreen, setFullscreen] = useState(false);
  const [inspect, setInspect] = useState(false);
  const [inspectResult, setInspectResult] = useState<InspectSummary | null>(null);
  const [logsOpen, setLogsOpen] = useState(false);
  const [logs, setLogs] = useState<BridgeLog[]>([]);
  const [bridgeReady, setBridgeReady] = useState(false);
  const bridgeHandshakeTimeout = useRef<ReturnType<typeof setTimeout> | null>(null);
  const frameLoadTimeout = useRef<ReturnType<typeof setTimeout> | null>(null);
  const expectedOrigin = expected?.origin ?? "";
  useEffect(() => {
    const child = frame.current?.contentWindow;
    if (!child || !bridgeReady || !expectedOrigin || failed || !onComposerTarget) return;
    // A voice launch has no preceding scroll gesture. Bring the live owner
    // into view before asking its editor to focus or displaying a draft.
    frame.current?.scrollIntoView?.({ block: "nearest" });
    const target = new ComposerTarget(child, expectedOrigin);
    onComposerTarget(target);
    return () => {
      target.dispose();
      onComposerTarget(null);
    };
  }, [bridgeReady, expectedOrigin, failed, onComposerTarget, bridgeNonce]);

  // On a television the remote is the only pointer, and the embedded owner only
  // receives it while its document holds focus. Once the owner bridge is ready,
  // move focus into the frame so the D-pad drives the application instead of the
  // Portal chrome. Back still returns through the host's own history.
  useEffect(() => {
    if (displayMode !== "tv" || !bridgeReady || failed) return;
    frame.current?.focus();
  }, [displayMode, bridgeReady, failed, bridgeNonce]);

  const pendingLogRequest = useRef("");
  const logStreamRequest = useRef("");
  const pendingPingTs = useRef(0);
  const recentEvents = useRef<number[]>([]);
  const recentLogEvents = useRef<number[]>([]);
  const logSequence = useRef(0);

  useEffect(() => {
    setCurrentSrc(src);
    setCurrentVariant(variant);
    setCanUseShadow(shadowAvailable);
    setFailed(false);
    setBridgeReady(false);
    pendingPingTs.current = 0;
    if (bridgeHandshakeTimeout.current) clearTimeout(bridgeHandshakeTimeout.current);
    setInspect(false);
    setInspectResult(null);
    setLogsOpen(false);
    setLogs([]);
    setVariantError("");
    pendingLogRequest.current = "";
    logStreamRequest.current = "";
    screenshotRequest.current = "";
    if (screenshotTimeout.current) clearTimeout(screenshotTimeout.current);
    const unresolvedReport = reportReceiptRef.current && !["submitted", "not_found"].includes(reportReceiptRef.current.status);
    if (!unresolvedReport) { setReportOpen(false); setReportReceipt(null); }
    setReportError(""); setReportScreenshot(null);
    recentEvents.current = [];
    recentLogEvents.current = [];
    logSequence.current = 0;
  }, [src, variant, shadowAvailable]);

  useEffect(() => () => { if (screenshotTimeout.current) clearTimeout(screenshotTimeout.current); }, []);
  useEffect(() => () => { if (bridgeHandshakeTimeout.current) clearTimeout(bridgeHandshakeTimeout.current); }, []);
  useEffect(() => {
    if (!expected || failed) return;
    if (frameLoadTimeout.current) clearTimeout(frameLoadTimeout.current);
    frameLoadTimeout.current = setTimeout(() => setFailed(true), FRAME_LOAD_TIMEOUT_MS);
    return () => {
      if (frameLoadTimeout.current) clearTimeout(frameLoadTimeout.current);
      frameLoadTimeout.current = null;
    };
  }, [expected?.href, failed, frameEpoch]);

  useEffect(() => {
    const scope = scenario && access?.actor ? `${access.actor}:${scenario}` : "";
    if (reportRecoveryScope.current !== scope) {
      reportRecoveryScope.current = scope;
      reportRecoveryAttempt.current = "";
      setReportReceipt(null);
      setReportError("");
    }
    if (!scenario || !access?.account || !access.actor) {
      return;
    }
    const key = `${access.actor}:${scenario}`;
    const pending = readPendingReport(access.actor, scenario);
    if (pending.failed) {
      setReportError(t(strings.appLibrary.reportRecoveryStorageUnavailable));
      return;
    }
    if (!pending.id) return;
    const attempt = `${key}:${pending.id}`;
    if (reportRecoveryAttempt.current === attempt) return;
    reportRecoveryAttempt.current = attempt;
    let cancelled = false;
    setReportOpen(true);
    setReportReceipt({ id: pending.id, status: "recovering", notificationId: "" });
    setReportError("");
    setReportBusy(true);
    void reconcilePendingReport(access.actor, scenario, pending.id, access).then(receipt => {
      if (cancelled) return;
      if (receipt.status === "not_found") {
        clearPendingReport(access.actor, scenario, pending.id!);
        setReportReceipt({ id: receipt.reportId, status: "not_found", notificationId: "" });
        setReportError("");
        return;
      }
      const recovered = { id: receipt.reportId, status: receipt.status, notificationId: receipt.notificationId };
      setReportReceipt(recovered);
      if (receipt.status === "submitted") clearPendingReport(access.actor, scenario, pending.id!);
    }).catch(() => {
      if (!cancelled) {
        setReportReceipt({ id: pending.id!, status: "uncertain", notificationId: "" });
        setReportError(t(strings.appLibrary.reportStillUncertain));
      }
    }).finally(() => { if (!cancelled) setReportBusy(false); });
    return () => {
      cancelled = true;
      if (reportRecoveryAttempt.current === attempt) reportRecoveryAttempt.current = "";
    };
  }, [scenario, access?.actor]);

  const changeVariant = async () => {
    if (!scenario || variantBusy) return;
    const next = currentVariant === "shadow" ? "live" : "shadow";
    const controller = new AbortController();
    setVariantBusy(true);
    setVariantError("");
    try {
      const target = await resolveApplication(scenario, controller.signal, "direct", next);
      if (bridgeHandshakeTimeout.current) clearTimeout(bridgeHandshakeTimeout.current);
      pendingPingTs.current = 0;
      setBridgeReady(false);
      setCurrentSrc(target.url);
      setCurrentVariant(target.variant ?? next);
      setCanUseShadow(Boolean(target.shadowAvailable));
      setFailed(false);
      onTargetChange?.(target);
    } catch {
      setVariantError(t(strings.appLibrary.variantUnavailable, { variant: t(next === "shadow" ? strings.appLibrary.shadow : strings.appLibrary.live) }));
    } finally {
      setVariantBusy(false);
    }
  };

  const resolveReportTools = async () => {
    if (reportReceipt && !["submitted", "not_found"].includes(reportReceipt.status)) {
      setReportOpen(true);
      return;
    }
    if (!scenario || reportLoading || !bridgeReady) return;
    setReportReceipt(null); setReportError(""); setReportScreenshot(null);
    setFixReceipt(null); setFixError("");
    try {
      const stored = access?.actor ? window.localStorage.getItem(fixRecoveryKey(access.actor, scenario)) : null;
      if (!stored) fixIntent.current = { id: "", digest: "" };
      else {
        const parsed = JSON.parse(stored) as { id?: unknown; digest?: unknown };
        fixIntent.current = typeof parsed.id === "string" && REPORT_ID_PATTERN.test(parsed.id) && typeof parsed.digest === "string" && parsed.digest.startsWith("sha256:")
          ? { id: parsed.id, digest: parsed.digest }
          : { id: "", digest: "", invalid: true };
      }
    } catch { fixIntent.current = { id: "", digest: "", invalid: true }; }
    reportStore.setValues({ title: `${title} issue`, description: "", severity: "normal" }); setReportOpen(true);
    const id = crypto.randomUUID(); screenshotRequest.current = id; setReportLoading(true);
    if (screenshotTimeout.current) clearTimeout(screenshotTimeout.current);
    screenshotTimeout.current = setTimeout(() => {
      if (screenshotRequest.current === id) { screenshotRequest.current = ""; setReportLoading(false); setReportError(t(strings.appLibrary.screenshotTimeout)); }
    }, 15_000);
    post({ v: 1, t: "CAPTURE", cmd: "SCREENSHOT", id, options: { mode: "viewport", scale: 0.5 } });
    requestLogs();
  };

  const post = useCallback((payload: Record<string, unknown>) => {
    const child = frame.current?.contentWindow;
    if (!child || !expectedOrigin) return false;
    try {
      child.postMessage({ ...payload, nonce: bridgeNonce }, expectedOrigin);
      return true;
    } catch {
      return false;
    }
  }, [expectedOrigin, bridgeNonce]);

  useEffect(() => {
    if (!expectedOrigin || failed) return;
    const receive = (event: MessageEvent) => {
      if (event.source !== frame.current?.contentWindow || event.origin !== expectedOrigin) return;
      if (byteLength(event.data) > MAX_BRIDGE_MESSAGE_BYTES || !event.data || typeof event.data !== "object") return;
      const data = event.data as Record<string, unknown>;
      if (data.v !== 1 || typeof data.t !== "string" || data.nonce !== bridgeNonce) return;
      const now = Date.now();
      const isLogEvent = data.t === "LOG_EVENT";
      const rateBucket = isLogEvent ? recentLogEvents.current : recentEvents.current;
      for (let index = rateBucket.length - 1; index >= 0; index--) if (now - (rateBucket[index] ?? now) >= 1000) rateBucket.splice(index, 1);
      if (rateBucket.length >= (isLogEvent ? 20 : 30)) return;
      rateBucket.push(now);
      if (data.t === "PONG" && typeof data.ts === "number" && data.ts === pendingPingTs.current) {
        pendingPingTs.current = 0;
        if (bridgeHandshakeTimeout.current) clearTimeout(bridgeHandshakeTimeout.current);
        setBridgeReady(true);
        if (!logStreamRequest.current) {
          logStreamRequest.current = crypto.randomUUID();
          post({ v: 1, t: "LOGS", cmd: "SET", requestId: logStreamRequest.current, enable: true, streaming: true, bufferSize: MAX_LOG_EVENTS });
        }
      } else if (data.t === "LOG_BATCH" && typeof data.requestId === "string" && data.requestId === pendingLogRequest.current && Array.isArray(data.events)) {
        const bounded = data.events.slice(0, MAX_LOG_EVENTS).flatMap(raw => {
          if (!raw || typeof raw !== "object") return [];
          const item = raw as Record<string, unknown>;
          return [ownerLog(item)];
        });
        for (const raw of data.events) if (raw && typeof raw === "object") {
          const sequence = Number((raw as Record<string, unknown>).seq);
          if (Number.isSafeInteger(sequence)) logSequence.current = Math.max(logSequence.current, sequence);
        }
        setLogs(bounded);
        pendingLogRequest.current = "";
      } else if (data.t === "LOG_EVENT" && data.requestId === logStreamRequest.current && logStreamRequest.current && data.event && typeof data.event === "object") {
        const item = data.event as Record<string, unknown>;
        const sequence = Number(item.seq);
        if (!Number.isSafeInteger(sequence) || sequence <= logSequence.current) return;
        logSequence.current = sequence;
        setLogs(current => [...current, ownerLog(item)].slice(-MAX_LOG_EVENTS));
      } else if (data.t === "SCREENSHOT_RESULT" && typeof data.id === "string" && data.id === screenshotRequest.current) {
        screenshotRequest.current = ""; if (screenshotTimeout.current) clearTimeout(screenshotTimeout.current); setReportLoading(false);
        if (data.ok === true && typeof data.data === "string" && data.data.length <= 700 * 1024) {
          try {
            const raw = atob(data.data); if (raw.length <= 512 * 1024) setReportScreenshot(Uint8Array.from(raw, char => char.charCodeAt(0))); else setReportError(t(strings.appLibrary.screenshotTooLarge));
          } catch { setReportError(t(strings.appLibrary.screenshotDecodeFailed)); }
        } else setReportError(t(strings.appLibrary.screenshotUnavailable));
      } else if (data.t === "INSPECT_RESULT") {
        setInspectResult(inspectSummary(data.payload));
        setInspect(false);
      } else if (data.t === "INSPECT_CANCEL" || data.t === "INSPECT_ERROR") {
        setInspect(false);
      }
    };
    window.addEventListener("message", receive);
    return () => window.removeEventListener("message", receive);
  }, [expectedOrigin, failed, bridgeNonce, post]);

  useEffect(() => {
    if (!fullscreen) return;
    const keydown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.preventDefault();
        setFullscreen(false);
      }
    };
    window.addEventListener("keydown", keydown);
    return () => window.removeEventListener("keydown", keydown);
  }, [fullscreen]);

  const requestLogs = () => {
    const requestId = typeof crypto.randomUUID === "function" ? crypto.randomUUID() : `${Date.now()}-${Math.random().toString(36).slice(2)}`;
    pendingLogRequest.current = requestId;
    setLogsOpen(true);
    post({ v: 1, t: "LOGS", cmd: "PULL", requestId, options: { limit: MAX_LOG_EVENTS } });
  };
  const submitReport = async (values: { severity: string; title: string; description: string }) => {
    if (!scenario || !reportScreenshot || reportBusy) return;
    if (!access?.account || access.account.expires <= Date.now()) { setReportError(t(strings.appLibrary.reportAccountRequired)); return; }
    setReportBusy(true); setReportError("");
    const id = crypto.randomUUID();
    if (!storePendingReport(access.actor, scenario, id)) {
      setReportBusy(false);
      setReportError(t(strings.appLibrary.reportRecoveryStorageUnavailable));
      return;
    }
    setReportReceipt({ id, status: "pending", notificationId: "" });
    try {
      const receipt = await submitApplicationReport({ reportId:id, scenario, ownerUrl:currentSrc, variant:currentVariant, severity:values.severity, title:values.title, description:values.description, screenshotPng:reportScreenshot, logs:logs.map(entry=>({level:entry.level,message:entry.message,timestamp:entry.timestamp??""})), selectedElement:inspectResult ? {selector:inspectResult.selector,tag:inspectResult.tag,text:inspectResult.text,width:inspectResult.width,height:inspectResult.height,fontFamily:inspectResult.fontFamily,fontSize:inspectResult.fontSize,fontWeight:inspectResult.fontWeight,color:inspectResult.color,backgroundColor:inspectResult.backgroundColor} : undefined }, access);
      setReportReceipt({id:receipt.reportId,status:receipt.status,notificationId:receipt.notificationId});
      if (receipt.status === "submitted") clearPendingReport(access.actor, scenario, id);
      else setReportError(t(strings.appLibrary.reportUnknown));
    } catch { setReportError(t(strings.appLibrary.reportUnknown)); setReportReceipt({id,status:"uncertain",notificationId:""}); }
    finally { setReportBusy(false); }
  };
  const submitFixToSwarm = async () => {
    if (!scenario || fixBusy) return;
    if (!access?.account || access.account.expires <= Date.now()) { setFixError(t(strings.appLibrary.reportAccountRequired)); return; }
    if (fixIntent.current.invalid) { setFixError(t(strings.appLibrary.fixReportRecoveryUnavailable)); return; }
    setFixBusy(true); setFixError("");
    try {
      const reportId = fixIntent.current.id || crypto.randomUUID();
      const request: SwarmFixInput = { reportId, scenario, ownerUrl: currentSrc, variant: currentVariant, severity: reportSeverity.value, title: reportTitle.value, description: reportDescription.value, logs: logs.map(entry=>({level:entry.level,message:entry.message,timestamp:entry.timestamp??""})), selectedElement: inspectResult ? {selector:inspectResult.selector,tag:inspectResult.tag,text:inspectResult.text,width:inspectResult.width,height:inspectResult.height,fontFamily:inspectResult.fontFamily,fontSize:inspectResult.fontSize,fontWeight:inspectResult.fontWeight,color:inspectResult.color,backgroundColor:inspectResult.backgroundColor} : undefined };
      const digest = await prepareSwarmFix(request, access);
      if (fixIntent.current.digest && fixIntent.current.digest !== digest) {
        setFixError(t(strings.appLibrary.fixReportIntentChanged));
        return;
      }
      if (!fixIntent.current.digest) {
        try { window.localStorage.setItem(fixRecoveryKey(access.actor, scenario), JSON.stringify({ id: reportId, digest })); }
        catch { setFixError(t(strings.appLibrary.fixReportRecoveryUnavailable)); return; }
        fixIntent.current = { id: reportId, digest };
      }
      const receipt = await submitSwarmFix({ ...request, intentDigest: digest }, access);
      setFixReceipt(receipt);
      window.localStorage.removeItem(fixRecoveryKey(access.actor, scenario));
      fixIntent.current = { id: "", digest: "" };
    } catch {
      setFixError(t(strings.appLibrary.fixReportUnknown));
    } finally { setFixBusy(false); }
  };
  const reconcileReport = async () => {
    if (!reportReceipt || reportBusy) return; setReportBusy(true); setReportError("");
    if (!access?.account || access.account.expires <= Date.now()) { setReportBusy(false); setReportError(t(strings.appLibrary.reportAccountRequired)); return; }
    try {
      const receipt = await reconcilePendingReport(access.actor, scenario ?? "", reportReceipt.id, access);
      if (receipt.status === "not_found") {
        clearPendingReport(access.actor, scenario ?? "", reportReceipt.id);
        setReportReceipt({id:receipt.reportId,status:"not_found",notificationId:""});
        setReportError("");
      } else {
        setReportReceipt({id:receipt.reportId,status:receipt.status,notificationId:receipt.notificationId});
        if (receipt.status === "submitted" && scenario) clearPendingReport(access.actor, scenario, reportReceipt.id);
      }
    }
    catch { setReportError(t(strings.appLibrary.reportStillUncertain)); }
    finally { setReportBusy(false); }
  };
  const handleFrameError = () => {
    if (frameLoadTimeout.current) clearTimeout(frameLoadTimeout.current);
    if (bridgeHandshakeTimeout.current) clearTimeout(bridgeHandshakeTimeout.current);
    setFailed(true);
  };

  if (!expected) return <div role="alert" data-testid="scenario-viewer-unavailable">{t(strings.appLibrary.frameUnavailable)}</div>;
  if (failed) return <div role="alert" data-testid="scenario-viewer-unavailable" className={className}>
    <p>{t(strings.appLibrary.frameFailed, { app: title })}</p>
    <RclButton type="button" onClick={() => { setFrameEpoch(value => value + 1); setFailed(false); }}>{t(strings.appLibrary.retryViewer)}</RclButton>
    <a data-testid={selectors.appLibrary.viewerDirectOpen} href={currentSrc} target="_blank" rel="noopener noreferrer">{t(strings.appLibrary.openDirect)}</a>
  </div>;

  return <section data-testid="scenario-viewer" aria-label={t(strings.appLibrary.featuredApp, { app: title })} className={`${fullscreen ? "fixed inset-0 z-50 flex flex-col bg-app-background p-4" : "relative flex flex-col rounded-xl border border-app-border bg-app-card p-3"} ${className}`}>
    <header className="flex min-h-11 flex-wrap items-center justify-between gap-2">
      <h2 className="min-w-0 truncate font-semibold">{title}</h2>
      <nav aria-label={t(strings.appLibrary.viewerControls, { app: title })} className="flex items-center gap-2">
        {scenario && canUseShadow ? <RclButton type="button" data-testid={selectors.appLibrary.viewerVariant} onClick={() => void changeVariant()} disabled={variantBusy} aria-label={t(currentVariant === "shadow" ? strings.appLibrary.switchToLive : strings.appLibrary.switchToShadow, { current: t(currentVariant === "shadow" ? strings.appLibrary.shadow : strings.appLibrary.live) })}><span>{t(currentVariant === "shadow" ? strings.appLibrary.shadow : strings.appLibrary.live)}</span></RclButton> : scenario && <span role="status" data-testid={selectors.appLibrary.viewerVariant} className="rounded-full border border-app-border px-3 py-1 text-xs">{t(currentVariant === "shadow" ? strings.appLibrary.shadow : strings.appLibrary.live)}</span>}
        <RclButton type="button" data-testid={selectors.appLibrary.viewerInspect} aria-pressed={inspect} disabled={!bridgeReady} onClick={() => { const next = !inspect; setInspect(next); if (next) setInspectResult(null); post({ v: 1, t: "INSPECT", cmd: next ? "START" : "STOP" }); }}><ScanSearch size={18} aria-hidden /><span className="sr-only">{t(inspect ? strings.appLibrary.stopInspect : strings.appLibrary.inspect)}</span></RclButton>
        <RclButton type="button" data-testid={selectors.appLibrary.viewerLogs} aria-expanded={logsOpen} disabled={!bridgeReady} onClick={() => logsOpen ? setLogsOpen(false) : requestLogs()}><span>{t(strings.appLibrary.logs)}</span></RclButton>
        {onTogglePin && <RclButton type="button" data-testid={selectors.appLibrary.viewerPin} aria-pressed={pinned} disabled={pinDisabled} onClick={onTogglePin}>{t(pinned ? strings.appLibrary.unpinTarget : strings.appLibrary.pinTarget,{app:title})}</RclButton>}
        <RclButton type="button" data-testid={selectors.appLibrary.viewerReport} onClick={() => void resolveReportTools()} disabled={!scenario || reportLoading || !bridgeReady && !(reportReceipt && !["submitted", "not_found"].includes(reportReceipt.status))}>{reportLoading ? t(strings.appLibrary.resolvingReportTools) : t(strings.appLibrary.reportIssue)}</RclButton>
        <a data-testid={selectors.appLibrary.viewerDirectOpen} href={currentSrc} target="_blank" rel="noopener noreferrer"><ExternalLink size={18} aria-hidden /><span className="sr-only">{t(strings.appLibrary.openDirect)}</span></a>
        <RclButton type="button" data-testid={selectors.appLibrary.viewerFullscreen} aria-label={t(fullscreen ? strings.appLibrary.exitFullscreen : strings.appLibrary.openFullscreen)} onClick={() => setFullscreen(value => !value)}>{fullscreen ? <Minimize2 size={18} aria-hidden /> : <Maximize2 size={18} aria-hidden />}</RclButton>
        {onClose && <RclButton type="button" aria-label="Close app" onClick={onClose}><X size={18} aria-hidden /></RclButton>}
      </nav>
    </header>
    {variantError && <p role="status" className="text-sm text-app-muted-foreground">{variantError}</p>}
    {inspectResult && <section data-testid={selectors.appLibrary.viewerInspectResult} aria-label={t(strings.appLibrary.inspectResult, { app: title })} className="mt-2 rounded border border-app-border p-2 text-sm">
      <h3 className="font-medium">{t(strings.appLibrary.inspectResult, { app: title })}</h3>
      <p>{t(strings.appLibrary.inspectElement, { selector: inspectResult.selector, tag: inspectResult.tag })}</p>
      {inspectResult.text && <p>{inspectResult.text}</p>}
      <p>{t(strings.appLibrary.inspectSize, { width: inspectResult.width, height: inspectResult.height })}</p>
      <dl className="grid grid-cols-[max-content_1fr] gap-x-2 text-xs"><dt>{t(strings.appLibrary.inspectFont)}</dt><dd>{inspectResult.fontFamily || "Unavailable"} / {inspectResult.fontSize || "Unavailable"} / {inspectResult.fontWeight || "Unavailable"}</dd><dt>{t(strings.appLibrary.inspectColors)}</dt><dd>Text {inspectResult.color || "Unavailable"}; background {inspectResult.backgroundColor || "Unavailable"}</dd></dl>
      <RclButton type="button" className="mt-2 min-h-11 rounded-control border border-app-border px-3" onClick={() => void resolveReportTools()}>{t(strings.appLibrary.addSelectedToReport)}</RclButton>
    </section>}
    {reportOpen && <div role="dialog" aria-modal="true" aria-labelledby="scenario-report-heading" className="fixed inset-0 z-[60] grid place-items-center bg-black/50 p-4"><RclForm store={reportStore} onSubmit={submitReport} className="w-full max-w-xl space-y-3 rounded-xl border border-app-border bg-app-card p-5 shadow-xl">
      <div className="flex items-center justify-between"><h3 id="scenario-report-heading" className="font-semibold">{t(strings.appLibrary.reportHeading,{app:title})}</h3><RclButton type="button" className="min-h-11 min-w-11" onClick={() => setReportOpen(false)} aria-label={t(strings.appLibrary.closeReport)}>×</RclButton></div>
      {reportReceipt ? <><p role="status">{reportReceipt.status === "not_found" ? t(strings.appLibrary.reportNoRecord) : reportReceipt.status === "recovering" ? t(strings.appLibrary.reportRecovering) : t(strings.appLibrary.reportStatus,{status:reportReceipt.status})}{reportReceipt.notificationId ? ` · Notification ${reportReceipt.notificationId}` : ""}</p>{reportReceipt.status === "not_found" ? <RclButton type="button" className="min-h-11 rounded-control border px-3" onClick={() => void resolveReportTools()} disabled={reportLoading || !bridgeReady}>{t(strings.appLibrary.captureNewReport)}</RclButton> : reportReceipt.status !== "submitted" && <RclButton type="button" className="min-h-11 rounded-control border px-3" onClick={() => void reconcileReport()} disabled={reportBusy}>{reportBusy ? t(strings.appLibrary.reconciling) : t(strings.appLibrary.reconcileDelivery)}</RclButton>}</> : <>
        <label className="block text-sm">{t(strings.appLibrary.reportSeverity)}<RclSelect className="mt-1 min-h-11 w-full rounded-control border bg-app-background px-3" value={reportSeverity.value} onValueChange={reportSeverity.setValue} options={[{ value: "low", label: "Low" }, { value: "normal", label: "Normal" }, { value: "high", label: "High" }, { value: "critical", label: "Critical" }]} /></label>
        <label className="block text-sm">{t(strings.appLibrary.reportTitle)}<RclInput className="mt-1 min-h-11 w-full rounded-control border bg-app-background px-3" value={reportTitle.value} onChange={e=>reportTitle.setValue(e.target.value)} minLength={3} maxLength={120} required /></label>
        <label className="block text-sm">{t(strings.appLibrary.reportDescription)}<RclTextarea className="mt-1 min-h-24 w-full rounded-control border bg-app-background p-3" value={reportDescription.value} onChange={e=>reportDescription.setValue(e.target.value)} minLength={10} maxLength={4000} required /></label>
        <p role="status">{reportLoading ? t(strings.appLibrary.capturingScreenshot) : reportScreenshot ? t(strings.appLibrary.screenshotAttached,{bytes:reportScreenshot.byteLength,count:logs.length}) : t(strings.appLibrary.screenshotUnavailable)}</p>
        {inspectResult && <p>{t(strings.appLibrary.selectedElementIncluded,{selector:inspectResult.selector})}</p>}
        <section className="space-y-2 rounded border border-app-border p-3" aria-label={t(strings.appLibrary.swarmFixHeading)}>
          <h4 className="font-medium">{t(strings.appLibrary.swarmFixHeading)}</h4>
          <p className="text-sm text-app-muted-foreground">{t(strings.appLibrary.swarmFixDescription)}</p>
          {fixReceipt && <p role="status">{t(strings.appLibrary.fixReportStatus,{status:fixReceipt.status})} · <a className="underline" href={fixReceipt.url}>{fixReceipt.kind}/{fixReceipt.name}</a></p>}
          <RclButton type="button" data-testid={selectors.appLibrary.viewerSwarmFix} className="min-h-11 rounded-control border border-app-border px-4" onClick={() => void submitFixToSwarm()} disabled={fixBusy || Boolean(fixReceipt) || reportLoading || !scenario || reportTitle.value.trim().length < 3 || reportDescription.value.trim().length < 10}>{fixBusy ? t(strings.appLibrary.fixReportSubmitting) : t(strings.appLibrary.submitSwarmFix)}</RclButton>
          {fixError && <p role="alert">{fixError}</p>}
        </section>
        <RclButton type="submit" className="min-h-11 rounded-control bg-app-accent px-4 text-white" disabled={reportBusy || reportLoading || !reportScreenshot}>{reportBusy ? t(strings.appLibrary.submittingReport) : t(strings.appLibrary.submitReport)}</RclButton>
      </>}
      {reportError && <p role="alert">{reportError}</p>}
    </RclForm></div>}
    <p className="sr-only" aria-live="polite">{t(bridgeReady ? strings.appLibrary.bridgeConnected : strings.appLibrary.bridgeUnavailable)}</p>
    <iframe
      key={`${currentSrc}:${bridgeNonce}`}
      ref={(node) => { frame.current = node; if (node) node.onerror = handleFrameError; }}
      title={title}
      src={expected.href}
      className={`min-h-72 w-full flex-1 rounded border border-app-border ${compact ? "min-h-48" : "min-h-[480px]"}`}
      sandbox="allow-forms allow-scripts allow-same-origin"
      // An embedded owner keeps its own microphone: a scenario the operator
      // opened may capture audio for its own voice control. Microphone is a
      // user-gated capability, not a native or top-level privilege, so the
      // sandbox still denies navigation and native IPC.
      allow={scenario === "web-console" && onComposerTarget ? `microphone; focus-without-user-activation ${expectedOrigin}` : "microphone"}
      // Owner bridges bind to the exact parent origin from document.referrer.
      // Origin policy shares only Portal's origin, not its route or query.
      referrerPolicy="origin"
      onLoad={() => {
        if (frameLoadTimeout.current) clearTimeout(frameLoadTimeout.current);
        frameLoadTimeout.current = null;
        setBridgeReady(false);
        // On a television, hand the remote to the application as soon as its
        // document loads; its shared spatial navigation is already initialized.
        if (displayMode === "tv") frame.current?.focus();
        const ts = Date.now();
        pendingPingTs.current = ts;
        post({ v: 1, t: "PING", ts });
        if (bridgeHandshakeTimeout.current) clearTimeout(bridgeHandshakeTimeout.current);
        bridgeHandshakeTimeout.current = setTimeout(() => {
          // An owner document that loads without completing the nonce-bound
          // handshake is not a usable embedded viewer. Hide the browser's
          // implementation-specific error/content and offer the same bounded
          // retry/direct-open recovery as a failed iframe request.
          if (pendingPingTs.current === ts) setFailed(true);
        }, 5000);
      }}
      onError={handleFrameError}
    />
    {logsOpen && <section aria-label={t(strings.appLibrary.ownerLogs, { app: title })} className="mt-2 max-h-40 overflow-auto rounded border border-app-border p-2">
      <div className="flex justify-between"><h3 className="font-medium">{t(strings.appLibrary.ownerLogs, { app: title })}</h3><RclButton type="button" aria-label={t(strings.appLibrary.closeLogs)} onClick={() => setLogsOpen(false)}>{t(strings.appLibrary.closeLogs)}</RclButton><RclButton type="button" aria-label={t(strings.appLibrary.refreshLogs)} onClick={requestLogs}><RefreshCw size={16} aria-hidden /></RclButton></div>
      {logs.length ? <ul>{logs.map((entry, index) => <li key={`${entry.timestamp}-${index}`}><span>{entry.level}: </span>{entry.message}</li>)}</ul> : <p role="status">{t(strings.appLibrary.noOwnerLogs)}</p>}
    </section>}
  </section>;
}
