import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { OverlayActionBar } from "@vrooli/react-component-library/OverlayActionBar/1";
import { ArrowLeft, Check, ChevronDown, ChevronRight, GitCommitHorizontal, Eye, FileSearch, Info, Loader2, MessageSquarePlus, RefreshCw, Search, Sparkles, Trash2, Undo2, X, type LucideIcon } from "lucide-react";
import { isMessageJobActive, type useMessageSuggestions } from "./useMessageSuggestions";
import { getDraftScope, isLimitedDraft, mergeSuggestionTrailers, parseMessage, serializeMessage } from "./message";
import type { StagedMessageContinuation, StagedMessageSuggestion } from "./api";
import { StagedMessageMode, WorktreeSelectionSource } from "@vrooli/proto-types/git-control-tower/v1/advisory/advisory_pb";
import { workflowExecutionLink } from "./workflowExecutionLink";
import { formatMicroUSD } from "./charge";
import { canStartQueuedSuggestion, type QueuedStageSelection } from "./stageQueue";

type Suggestions = ReturnType<typeof useMessageSuggestions>;
const actionClass = "inline-flex items-center justify-center gap-2 min-h-11 rounded-lg border border-slate-600 px-4 py-2 text-xs font-medium text-slate-200 hover:bg-app-surface-muted disabled:opacity-50";
const count = (value: number) => value.toLocaleString("en-US");

function PreviewList<T>({ items, label, pageSize = 20, children }: {
  items: readonly T[]; label: string; pageSize?: number; children: (item: T, index: number) => ReactNode;
}) {
  const [limit, setLimit] = useState(pageSize);
  if (!items.length) return null;
  return <div className="space-y-2">
    {items.length > pageSize && <p className="text-[11px] text-app-muted-foreground">Showing {count(Math.min(limit, items.length))} of {count(items.length)} {label.toLowerCase()}.</p>}
    <ul aria-label={label} className="space-y-2">{items.slice(0, limit).map((item, index) => <li key={index}>{children(item, index)}</li>)}</ul>
    {limit < items.length && <button type="button" className="inline-flex min-h-11 items-center gap-2 rounded border border-slate-600 px-3 text-xs text-cyan-200" onClick={() => setLimit(current => current + pageSize)}><ChevronDown className="h-4 w-4" aria-hidden="true" />Show {Math.min(pageSize, items.length - limit)} more {label.toLowerCase()}</button>}
  </div>;
}

function useElapsed(createdAt?: string) {
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    if (!createdAt) return;
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [createdAt]);
  const seconds = createdAt ? Math.max(0, Math.floor((now - Date.parse(createdAt)) / 1000)) : Number.NaN;
  return Number.isFinite(seconds) ? `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}` : "—";
}

function ago(iso: string) {
  const minutes = Math.max(0, Math.round((Date.now() - Date.parse(iso)) / 60000));
  if (!Number.isFinite(minutes)) return "";
  if (minutes < 60) return `${minutes}m ago`;
  if (minutes < 48 * 60) return `${Math.round(minutes / 60)}h ago`;
  return `${Math.round(minutes / 1440)}d ago`;
}

/** Git-derived predecessor commits. Linking adds the predecessor's work links
 * and a Vrooli-Continues trailer; the operator can always decline. */
function ContinuationChoice({ options, linked, onChange }: { options: StagedMessageContinuation[]; linked?: string; onChange: (commit: string | null) => void }) {
  if (!options.length) return null;
  const choice = (commit: string | null, label: ReactNode) => <label className="flex min-h-11 cursor-pointer items-start gap-2 py-1">
    <input type="radio" name="commit-continuation" className="mt-1" checked={(linked ?? null) === commit} onChange={() => onChange(commit)} />
    <span className="min-w-0">{label}</span>
  </label>;
  return <fieldset className="space-y-1 border-t border-app-border pt-3" data-testid="commit-message-continuation">
    <legend className="flex items-center gap-2 text-xs font-semibold text-slate-200"><GitCommitHorizontal className="h-4 w-4 text-cyan-300" aria-hidden="true" />Continues an earlier commit?</legend>
    {options.map(option => <div key={option.commit}>{choice(option.commit, <>
      <span className="block break-words text-slate-100"><span className="font-mono text-cyan-200">{option.commit.slice(0, 10)}</span> · {option.subject}</span>
      <span className="block text-[11px] text-app-muted-foreground">{option.reason}{option.committedAt ? ` · ${ago(option.committedAt)}` : ""} · adds {option.trailers.map(trailer => trailer.key).join(", ")}</span>
    </>)}</div>)}
    {choice(null, <span className="text-slate-300">Don&apos;t link a continuation</span>)}
  </fieldset>;
}

function SuggestionPreview({ suggestion, agent }: { suggestion: StagedMessageSuggestion; agent: boolean }) {
  const coverage = suggestion.coverage;
  const scope = getDraftScope(suggestion);
  const scoped = scope === "whole" || scope === "limited" || scope === "unknown";
  const limited = isLimitedDraft(suggestion);
  return (
    <article className="space-y-4" data-testid="commit-message-suggestion">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1"><span className={`text-[11px] font-medium ${limited || scope === "unknown" ? "text-amber-200" : "text-cyan-200"}`}>{agent ? "Agent suggestion" : limited ? "Partial reusable suggestion" : "Reusable suggestion"}</span>
        {scoped && <span className={`text-xs font-medium ${scope === "whole" ? "text-cyan-200" : "text-amber-200"}`}>{scope === "whole" ? "Whole-selection draft" : scope === "limited" ? "Limited draft" : "Draft scope unavailable"}</span>}
      </div>
      <h3 className="break-words text-base font-semibold leading-relaxed text-slate-100">{suggestion.title}</h3>
      {suggestion.body && <p className="whitespace-pre-wrap break-words text-sm leading-relaxed text-slate-300">{suggestion.body}</p>}
      {scope === "whole" && <p className="text-xs text-slate-300">Summarizes the whole staged selection.</p>}
      {scoped && !limited && suggestion.messageScopeExplanation && <p className="text-xs text-app-muted-foreground">{suggestion.messageScopeExplanation}</p>}
      {coverage && <div className="space-y-1 text-xs text-app-muted-foreground">
        {coverage.coveredPaths.length + coverage.uncoveredPaths.length > 0 && <p>{scoped ? "Detailed evidence inspected:" : "Fully describes"} {count(coverage.coveredPaths.length)} of {count(coverage.coveredPaths.length + coverage.uncoveredPaths.length)} staged files.</p>}
      </div>}
      {limited && <div className="space-y-2 rounded-lg border border-amber-800/70 bg-amber-950/20 p-3 text-xs text-amber-100" data-testid="commit-message-partial-coverage">
        {scope === "limited" ? <><h4 className="font-semibold">Why this draft is limited</h4><p>{suggestion.messageScopeExplanation || "Some themes remain unresolved. Review this draft before using it."}</p></> : <p>{agent ? "Some changes are not described by this result." : "Other changes are included as related updates."} Review them before using this draft.</p>}
      </div>}
      {scope === "unknown" && <p className="text-xs text-amber-200">The draft scope could not be interpreted. Review the message and its evidence before using it.</p>}
      {scoped && suggestion.unknowns.length > 0 && <section className="space-y-2"><h4 className="text-xs font-medium text-amber-200">Uncertainties to review</h4><PreviewList items={suggestion.unknowns} label="Synthesis uncertainties" pageSize={3}>{unknown => <span className="text-xs text-amber-200">{unknown}</span>}</PreviewList></section>}
    </article>
  );
}

type Evidence = { patches: number; limited: number; groups: [string, number][]; reasons: [string, number][] };

function EvidencePanel({ s, candidate, evidence }: { s: Suggestions; candidate?: StagedMessageSuggestion; evidence: Evidence }) {
  const [open, setOpen] = useState(false);
  const collection = s.session.collection;
  const jobOmissions = s.job?.omissions ?? [];
  const scoped = candidate && !getDraftScope(candidate).startsWith("legacy_");
  return <details open={open} className="min-w-0 border-t border-app-border pt-2 text-xs text-app-muted-foreground lg:border-l lg:border-t-0 lg:pl-5">
    <summary className="flex min-h-11 cursor-pointer flex-wrap items-center justify-between gap-2 text-slate-300" onClick={event => { event.preventDefault(); setOpen(current => !current); }}><span className="inline-flex items-center gap-2"><FileSearch className="h-4 w-4" aria-hidden="true" />Review evidence</span><span className="text-[11px] text-app-muted-foreground">Initial patch details: {count(evidence.patches)} · {collection?.contexts.length ?? 0} {(collection?.contexts.length ?? 0) === 1 ? "source" : "sources"}</span></summary>
    {open && <div className="space-y-5 py-3">
      <div className="space-y-2">{s.job && s.job.evidenceFilesTotal > 0 && <p className="font-medium text-cyan-200">{s.job.continuationOfJobId ? "Additional detailed files read" : "Detailed files read"}: {count(s.job.evidenceFilesRead)}</p>}<p>Initial patch details: {count(evidence.patches)} {evidence.patches === 1 ? "file" : "files"}. Initial evidence limits: {count(evidence.limited)} {evidence.limited === 1 ? "file" : "files"}.</p><p>All staged paths and content identities remain bound to this suggestion. Evidence limits do not change which files will be committed.</p><p>These counts describe the initial evidence only. Further investigation can read more staged evidence; draft scope is shown separately from detailed inspection.</p></div>
      <section><h4 className="mb-2 font-medium text-slate-300">Staged file groups ({count(evidence.groups.length)})</h4><PreviewList key={s.snapshot?.digest} items={evidence.groups} label="Staged file groups" pageSize={8}>{([group, files]) => <span className="break-all font-mono">{group} · {count(files)} files</span>}</PreviewList></section>
      {candidate?.coverage?.uncoveredPaths.length ? <section><h4 className={`mb-2 font-medium ${scoped ? "text-slate-300" : "text-amber-200"}`}>{scoped ? "Files without detailed inspection" : "Changes not fully described"}</h4><PreviewList key={candidate.id} items={candidate.coverage.uncoveredPaths} label={scoped ? "Files without detailed inspection" : "Uncovered staged files"}>{path => <span className="break-all font-mono text-[11px]">{path}</span>}</PreviewList></section> : null}
      {candidate && !scoped && <PreviewList key={`unknowns-${candidate.id}`} items={candidate.unknowns} label="Suggestion unknowns">{unknown => <span className="text-amber-200">{unknown}</span>}</PreviewList>}
      {collection && <section><h4 className="mb-2 font-medium text-slate-300">Related context ({collection.contexts.length})</h4>{collection.contexts.length === 0 && <p className="mb-3">No related work context is available. Staged-diff evidence is separate and remains available where captured.</p>}<p className="mb-3">{s.session.selectedContextIDs.length} selected; up to 20. Relationships explain intent, not authorship.</p>
        <PreviewList key={collection.id} items={collection.contexts} label="Related sources" pageSize={10}>{context => <div className="space-y-2 border-b border-app-border pb-3"><label className="flex items-start gap-3">
          <input type="checkbox" checked={s.session.selectedContextIDs.includes(context.id)} disabled={Boolean(s.action) || Boolean(s.session.jobID || s.session.requestKey) || (!s.session.selectedContextIDs.includes(context.id) && s.session.selectedContextIDs.length >= 20) || ["private", "unavailable", "inaccessible"].includes(context.status)} onChange={event => s.update({ selectedContextIDs: event.target.checked ? [...s.session.selectedContextIDs, context.id] : s.session.selectedContextIDs.filter(id => id !== context.id) })} className="mt-1 h-4 w-4" />
          <span className="min-w-0"><span className="block font-medium text-slate-200">{context.title || context.kind}</span><span className="block">{context.detail || context.status}</span></span>
        </label><div className="ml-7 space-y-2"><PreviewList items={context.matchedPaths} label="Matched staged files">{path => <span className="break-all font-mono text-[11px]">{path}</span>}</PreviewList>{context.body && <p className="whitespace-pre-wrap break-words text-slate-300">{context.body.slice(0, 1200)}{context.body.length > 1200 ? "… (excerpt)" : ""}</p>}<PreviewList items={context.unknowns} label="Source unknowns">{unknown => <span className="text-amber-200">{unknown}</span>}</PreviewList></div></div>}</PreviewList>
      </section>}
      {(collection?.omissions.length || jobOmissions.length) ? <section><h4 className="mb-2 font-medium text-amber-200">Initial evidence limits ({count((collection?.omissions.length ?? 0) + jobOmissions.length)})</h4><PreviewList key={`reasons-${collection?.id ?? s.job?.id}`} items={[...evidence.reasons, ...jobOmissions.map(item => [item.reason, 1] as [string, number])]} label="Limit reasons">{([reason, total]) => <span>{reason} · {count(total)} entries</span>}</PreviewList><details className="mt-3"><summary className="flex min-h-11 cursor-pointer items-center gap-2 py-3"><FileSearch className="h-4 w-4" aria-hidden="true" />Inspect limit entries</summary><PreviewList key={s.job?.id} items={jobOmissions} label="Agent context limit entries">{omission => <span><span className="break-all font-mono">{omission.path}</span>{omission.path ? ": " : ""}{omission.reason}</span>}</PreviewList></details></section> : null}
    </div>}
  </details>;
}

function OptionalContext({ s, defaultOpen }: { s: Suggestions; defaultOpen: boolean }) {
  const [open, setOpen] = useState(defaultOpen);
  return <details open={open} className="text-xs text-app-muted-foreground"><summary className="flex min-h-11 cursor-pointer items-center gap-2 py-3 text-slate-300" onClick={event => { event.preventDefault(); setOpen(current => !current); }}><MessageSquarePlus className="h-4 w-4" aria-hidden="true" />Add context <span className="text-app-muted-foreground">· optional</span></summary>{open && <label className="block">Why were these changes needed?<textarea value={s.session.note} onChange={event => s.update({ note: event.target.value })} rows={2} maxLength={4000} disabled={Boolean(s.session.requestKey)} className="mt-2 w-full rounded-lg border border-slate-600 bg-app-surface-muted p-3 gct-commit-input text-slate-100 outline-none focus:border-app-primary" placeholder="Add a sentence of context for the drafting agent" /></label>}</details>;
}

export function MessageSuggestionDialog({ suggestions: s, message, disabled, onApply, stagedPaths = [], onUnstage, onQueueStagedExtras, queuedGroups = [], startingQueuedSuggestionIds = [], onStartQueuedSuggestion, onStartAllQueuedSuggestions, onShowQueue }: {
  suggestions: Suggestions; message: string; disabled: boolean; onApply: (message: string) => void;
  stagedPaths?: readonly string[]; onUnstage?: (paths: string[]) => Promise<void>;
  onQueueStagedExtras?: (paths: string[], activeCommitHeadPaths?: string[]) => Promise<boolean>;
  queuedGroups?: QueuedStageSelection[];
  startingQueuedSuggestionIds?: string[];
  onStartQueuedSuggestion?: (selection: QueuedStageSelection, mode: StagedMessageMode) => void;
  onStartAllQueuedSuggestions?: (mode: StagedMessageMode) => void;
  onShowQueue?: () => void;
}) {
  const currentMessage = useRef(message);
  currentMessage.current = message;
  const disabledRef = useRef(disabled);
  disabledRef.current = disabled;
  const applying = useRef(false);
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; };
  }, []);
  const [selectedID, setSelectedID] = useState("");
  const [comparison, setComparison] = useState<StagedMessageSuggestion>();
  const [reconnectWait, setReconnectWait] = useState(0);
  useEffect(() => {
    if (reconnectWait <= 0) return;
    const timer = window.setTimeout(() => setReconnectWait(value => Math.max(0, value - 1)), 1000);
    return () => window.clearTimeout(timer);
  }, [reconnectWait]);
  const manualReconnect = () => {
    if (reconnectWait > 0) return;
    // Give the status request time to finish and show a real change instead of
    // letting the same button be clicked into a rage burst.
    setReconnectWait(6);
    void s.reconnect();
  };
  // undefined follows the best candidate; null is an explicit "don't link".
  const [continuationChoice, setContinuationChoice] = useState<string | null>();
  const elapsed = useElapsed(s.job?.createdAt);
  const collection = s.session.collection;
  const evidence = useMemo(() => {
    const groups = new Map<string, number>();
    let patches = 0;
    let limited = 0;
    for (const file of s.snapshot?.files ?? []) {
      if (file.patch) patches++;
      if (file.omissionReason) limited++;
      const segments = file.path.split("/", 3);
      const directory = segments[0] ?? "(repository root)";
      const group = segments.length === 1 ? "(repository root)" : ["scenarios", "packages"].includes(directory) ? segments.slice(0, 2).join("/") : directory;
      groups.set(group, (groups.get(group) ?? 0) + 1);
    }
    const reasons = new Map<string, number>();
    for (const omission of collection?.omissions ?? []) reasons.set(omission.reason, (reasons.get(omission.reason) ?? 0) + 1);
    return {
      patches, limited,
      groups: [...groups].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0])),
      reasons: [...reasons].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0])),
    };
  }, [s.snapshot, collection?.omissions]);
  const active = isMessageJobActive(s.job?.status);
  const agent = s.job?.status === "succeeded" && Boolean(s.job.result);
  const resultScope = s.job?.result ? getDraftScope(s.job.result) : undefined;
  const keepPrevious = !agent || isLimitedDraft(s.job?.result) || resultScope === "unknown";
  const previous = keepPrevious ? s.previousSuggestion : undefined;
  const candidates = agent && s.job?.result ? [s.job.result] : previous ? [previous] : collection?.suggestions ?? [];
  const candidate = candidates.find(item => item.id === selectedID) ?? candidates[0];
  const continuations = s.job?.continuations.length ? s.job.continuations : collection?.continuations ?? [];
  const alreadyContinues = /^vrooli-continues[ \t]*:/im.test(parseMessage(message).trailers);
  const continuation = alreadyContinues || continuationChoice === null ? undefined
    : continuations.find(option => option.commit === continuationChoice) ?? (continuationChoice === undefined ? continuations[0] : undefined);
  const collecting = s.session.phase === "collecting";
  const waitingProvider = s.job?.status === "awaiting_provider";
  const terminalFailure = s.job?.status === "failed" || s.job?.status === "cancelled" || s.job?.status === "stale" || waitingProvider;
  const unknownStatus = Boolean(s.job && !["queued", "dispatching", "running", "awaiting_input", "awaiting_provider", "cancelling", "succeeded", "failed", "cancelled", "stale"].includes(s.job.status));
  const invalidResult = s.job?.status === "succeeded" && !s.job.result;
  const acceptSuggestion = async (suggestion: StagedMessageSuggestion, replace = false) => {
    if (disabledRef.current || active || applying.current || unknownStatus || invalidResult || ["starting", "recovering", "unknown", "not_found"].includes(s.admissionState) || s.reconnecting) return;
    const messageAtClick = currentMessage.current;
    applying.current = true;
    try {
      if (!(await s.verify()) || !s.canAdoptVerified() || disabledRef.current || !mounted.current) return;
      if (currentMessage.current !== messageAtClick || (!replace && currentMessage.current !== s.session.initialMessage && currentMessage.current.trim())) {
        setComparison(suggestion);
        return;
      }
      const existing = parseMessage(currentMessage.current);
      const linked = /^vrooli-continues[ \t]*:/im.test(existing.trailers) ? [] : continuation?.trailers ?? [];
      const rendered = serializeMessage({ title: suggestion.title, description: suggestion.body, trailers: mergeSuggestionTrailers(existing.trailers, [...suggestion.trailers, ...linked]) });
      onApply(rendered);
      s.update({ applied: true, initialMessage: rendered });
      setComparison(undefined);
      s.setOpen(false);
    } finally { applying.current = false; }
  };
  const close = () => { setComparison(undefined); s.setOpen(false); };
  const showQueue = () => { setComparison(undefined); s.setOpen(false); onShowQueue?.(); };
  const refresh = () => { setComparison(undefined); void s.collect(currentMessage.current); };
  // A suggestion for a subset of the index can be restored by unstaging what
  // was added after it. Files it describes that left the index cannot.
  const narrowing = useMemo(() => {
    const described = new Set(s.snapshot?.files.map(file => file.path) ?? []);
    const staged = new Set(stagedPaths);
    return { extra: stagedPaths.filter(path => !described.has(path)), missing: [...described].filter(path => !staged.has(path)).length };
  }, [s.snapshot, stagedPaths]);
  const [unstaging, setUnstaging] = useState(false);
  const [queueingExtras, setQueueingExtras] = useState(false);
  const unstageExtra = async () => {
    if (!onUnstage || !narrowing.extra.length) return;
    setUnstaging(true);
    try {
      await onUnstage(narrowing.extra);
      if (mounted.current) await s.recheckApplicability();
    } catch { /* The unstage error toast reports the failure; the draft is unchanged. */ }
    finally { if (mounted.current) setUnstaging(false); }
  };
  const queueExtras = async () => {
    if (!onQueueStagedExtras || !narrowing.extra.length) return;
    setQueueingExtras(true);
    try {
      if (!await onQueueStagedExtras(narrowing.extra, s.snapshot?.files.map(file => file.path)) || !candidate) return;
      // Queueing moves the extra paths out of the index. Recheck the original
      // frozen subject, then use its saved result if it still matches exactly.
      await s.recheckApplicability();
      await acceptSuggestion(candidate);
    } finally {
      if (mounted.current) setQueueingExtras(false);
    }
  };

  const starting = s.admissionState === "starting";
  const recovering = s.admissionState === "recovering" || s.reconnecting || s.action === "recheck";
  const unknownAdmission = s.admissionState === "unknown";
  const missingAdmission = s.admissionState === "not_found";
  const failedWithoutHandle = s.job?.status === "failed" && !s.job.executionId && !s.job.executionStartedKnown;
  const cancelling = s.action === "cancel" || s.job?.status === "cancelling" || Boolean(s.job?.cancelRequested);
  const confirmingLaunch = active && !s.job?.executionId;
  const detail = s.job?.error || s.session.launchError?.detail || s.error;
  const activeError = active && Boolean(s.error || s.job?.error);
  const activeStateLabel = s.job?.status === "awaiting_input" ? "Agent is waiting for input"
    : s.job?.status === "queued" || s.job?.status === "dispatching" ? "Suggestion queued"
    : "Suggestion in progress";
  const signInInstruction = "Sign in through a trusted browser session before starting a drafting agent";
  const signInRequired = detail?.endsWith(signInInstruction);
  const authorizationError = /unauthenticated|unauthorized|401/i.test(detail ?? "");
  const humanError = s.job?.errorCode === "authentication_required"
    ? s.job.executionId
      ? "Agent Manager authentication is required to reconnect to this saved execution. Restore access, then reconnect to the same job; no replacement was started."
      : "Agent Manager sign-in is required before a drafting job can start. Sign in, then retry this saved selection. The attempt used no agent work."
    : s.job?.errorCode === "policy_denied"
      ? "Agent Manager policy denied access to this saved execution. Resolve the policy, then reconnect to the same job; no replacement was started."
      : s.session.launchError?.message || (signInRequired ? `${signInInstruction}.` : authorizationError ? "Drafting could not verify your sign-in. Your message is unchanged." : "Your message is unchanged. You can review the request and try again.");
  const reportedFailure = detail?.trim();
  const ownerAuthorizationResult = s.job?.errorCode === "authentication_required" || s.job?.errorCode === "policy_denied";
  const failureReason = ownerAuthorizationResult
    ? humanError
    : s.session.launchError?.message || (reportedFailure
      ? signInRequired || authorizationError ? humanError : reportedFailure
      : "No failure explanation is available for this saved request.");
  const previousContext = s.job?.status === "failed"
    ? "The investigation failed. This earlier draft is still available."
    : s.job?.status === "cancelled" ? "The investigation was cancelled. This earlier draft is still available."
    : agent ? "This earlier draft is still available. The new draft may leave unresolved themes."
    : "This earlier draft is preserved while this request is unresolved.";
  const busy = Boolean(s.action) || disabled || queueingExtras;
  const canRecoverExtras = Boolean(s.staleReason && s.snapshot?.files.length && narrowing.extra.length && !narrowing.missing && !comparison);
  const canNarrow = Boolean(canRecoverExtras && onUnstage);
  const canQueueAndUse = Boolean(canRecoverExtras && candidate && onQueueStagedExtras);
  const unavailable = terminalFailure || unknownStatus || invalidResult || s.session.phase === "cancelled";
  let primary: { label: string; run: () => void; disabled: boolean; icon: LucideIcon } = { label: "Back to message", run: close, disabled: false, icon: ArrowLeft };
  if (collecting) primary = { label: "Cancel", run: s.cancelCollection, disabled: false, icon: X };
  else if (starting) primary = { label: "Hide while agent starts", run: close, disabled: false, icon: Eye };
  else if (recovering) primary = { label: "Hide while checking launch", run: close, disabled: false, icon: Eye };
  else if (unknownAdmission || activeError) primary = { label: reconnectWait > 0 ? `Retry in ${reconnectWait}s` : "Reconnect to job", run: manualReconnect, disabled: busy || reconnectWait > 0, icon: RefreshCw };
  else if (missingAdmission) primary = s.canRetryAdmission ? { label: "Retry same request", run: () => void s.start(), disabled: busy, icon: RefreshCw } : { label: reconnectWait > 0 ? `Retry in ${reconnectWait}s` : "Reconnect to job", run: manualReconnect, disabled: busy || reconnectWait > 0, icon: RefreshCw };
  else if (active) primary = { label: "Hide progress and keep working", run: close, disabled: false, icon: Eye };
  else if (canQueueAndUse) primary = { label: "Queue extras and use suggestion", run: () => void queueExtras(), disabled: busy || unstaging, icon: Check };
  else if (canNarrow) primary = { label: `Unstage ${count(narrowing.extra.length)} extra ${narrowing.extra.length === 1 ? "file" : "files"}`, run: () => void unstageExtra(), disabled: busy || unstaging, icon: unstaging ? Loader2 : Undo2 };
  else if (s.staleReason) primary = { label: "Refresh evidence", run: refresh, disabled: busy, icon: RefreshCw };
  else if (comparison) primary = { label: "Use replacement", run: () => void acceptSuggestion(comparison, true), disabled: busy, icon: Check };
  else if (terminalFailure && s.canRecheckAgentStart) primary = { label: s.action === "recheck" ? "Rechecking agent start…" : "Recheck whether agent started", run: () => void s.recheckAgentStart(), disabled: busy, icon: RefreshCw };
  else if (terminalFailure && s.canRetryDraft) primary = { label: s.retryDraftMode === StagedMessageMode.DEEP ? "Retry deep investigation" : "Retry quick draft", run: () => void s.retryDraft(), disabled: busy, icon: RefreshCw };
  else if (previous && terminalFailure && s.job?.status === "failed" && !s.job.retryable) primary = { label: "Back to message", run: close, disabled: false, icon: ArrowLeft };
  else if (previous && terminalFailure) primary = { label: "Use previous draft", run: () => void acceptSuggestion(previous), disabled: busy, icon: Check };
  else if (unavailable || (s.error && !collection)) primary = { label: "Recheck staged selection", run: refresh, disabled: busy, icon: RefreshCw };
  else if (candidate) primary = { label: getDraftScope(candidate) === "limited" ? "Use limited suggestion" : getDraftScope(candidate) === "legacy_partial" ? "Use partial suggestion" : "Use suggestion", run: () => void acceptSuggestion(candidate), disabled: busy, icon: Check };
  else if (collection?.snapshot?.files.length) primary = { label: "Start quick draft", run: () => void s.start(StagedMessageMode.QUICK), disabled: busy, icon: Sparkles };
  const showInvestigation = s.canInvestigate && !comparison && !s.staleReason;
  const canPrepare = !collecting && !starting && !recovering && !unknownAdmission && !missingAdmission && !active && !unavailable && !comparison && !agent;
  const canStartDeep = Boolean(collection?.snapshot?.files.length && canPrepare && !s.staleReason);
  const actionBarPrimaryLabel = queueingExtras ? "Queueing extras…" : primary.label
    .replace(" and keep working", "")
    .replace("Queue extras and use suggestion", "Queue extras + use")
    .replace("Recheck whether agent started", "Recheck agent start")
    .replace(/Unstage .* extra files?/, "Unstage extras");
  const primaryAction = { id: "primary", label: actionBarPrimaryLabel, onSelect: () => primary.run(), disabled: primary.disabled, primary: true, testId: "commit-message-primary" };
  const deepAction = { id: "start-deep", label: "Start deep investigation", onSelect: () => void s.start(StagedMessageMode.DEEP), disabled: busy, testId: "commit-message-start-deep" };
  const investigationAction = { id: "investigate", label: candidate && getDraftScope(candidate) === "limited" ? "Investigate unresolved" : "Investigate remaining", onSelect: () => void s.investigateRemaining(), disabled: busy, testId: "commit-message-investigate" };
  const footerActions = canStartDeep
    ? showInvestigation ? [primaryAction, deepAction, investigationAction] : [primaryAction, deepAction]
    : showInvestigation ? [primaryAction, investigationAction] : [primaryAction];
  return <ResponsiveDialog open={s.open} onClose={close}
    title={<span className="flex items-center gap-2 text-slate-100"><Sparkles className="h-4 w-4 text-cyan-300" aria-hidden="true" />Commit suggestions</span>}
    ariaLabel="Commit message suggestions" closeLabel="Hide suggestions" size="lg" contentPadding="comfortable" avoidKeyboard
    testId="commit-message-suggestions" panelClassName="!border-app-border !bg-app-surface !text-slate-200"
    footer={<div className="flex w-full flex-col gap-2"><span className="text-[11px] text-app-muted-foreground">Fills the editor. You commit separately.</span><div data-testid="commit-message-actions"><OverlayActionBar actions={footerActions} /></div></div>}
  >
    <div className="space-y-4 text-sm leading-relaxed">
      {active && <p className="rounded-lg border border-cyan-900/70 bg-cyan-950/30 px-3 py-2 text-xs text-cyan-100" data-testid="commit-message-work-ahead-hint">You can hide this and keep staging while the suggestion runs.</p>}
      {!active && queuedGroups.length > 0 && (() => {
        // The active staged head belongs to this composer. Only follow-up
        // selections can be started from this shortcut.
        const next = queuedGroups.find((group, index) => canStartQueuedSuggestion(group)
          && !(index === 0
            && group.source === WorktreeSelectionSource.HEAD_TO_INDEX
            && (group.state === "staged" || group.state === "commit_pending")));
        const files = new Set(queuedGroups.flatMap(group => group.paths)).size;
        const starting = Boolean(next && startingQueuedSuggestionIds.includes(next.id));
        const running = queuedGroups.filter(group => group.jobId).length;
        const summary = <span className="text-slate-300"><strong className="font-medium text-slate-100">{queuedGroups.length} queued group{queuedGroups.length === 1 ? "" : "s"}</strong> · {files} file{files === 1 ? "" : "s"} · {running > 0 ? `${running} with an agent` : "none started"}{next ? ` · next has ${next.paths.length}` : ""}</span>;
        // Keep the next-group shortcut beside bulk actions. When no group is
        // startable, the banner opens the queue instead of looking inert.
        if (next && onStartQueuedSuggestion) {
          return <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-app-border bg-app-background/50 px-3 py-2 text-xs" data-testid="dialog-queued-next"><span>{summary}</span><div className="flex flex-wrap items-center gap-2"><button type="button" onClick={() => onStartQueuedSuggestion(next, StagedMessageMode.QUICK)} disabled={starting} aria-live="polite" className="inline-flex min-h-8 items-center gap-1.5 rounded-md border border-cyan-700/70 bg-cyan-950/30 px-2.5 text-xs font-medium text-cyan-100 hover:bg-cyan-950/60 disabled:cursor-wait disabled:opacity-70">{starting ? <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden="true" /> : <Sparkles className="h-3.5 w-3.5" aria-hidden="true" />}{starting ? "Starting…" : "Start next Quick"}</button>{onStartAllQueuedSuggestions && <><button type="button" onClick={() => onStartAllQueuedSuggestions(StagedMessageMode.QUICK)} className="min-h-8 rounded-md border border-app-border px-2.5 text-xs text-slate-200 hover:bg-app-surface-muted" data-testid="dialog-start-all-quick">Start all Quick</button><button type="button" onClick={() => onStartAllQueuedSuggestions(StagedMessageMode.DEEP)} className="min-h-8 rounded-md border border-app-border px-2.5 text-xs text-slate-200 hover:bg-app-surface-muted" data-testid="dialog-start-all-deep">Start all Deep</button></>}</div></div>;
        }
        if (onShowQueue) {
          return <button type="button" onClick={showQueue} className="group flex w-full flex-wrap items-center justify-between gap-2 rounded-lg border border-app-border bg-app-background/50 px-3 py-2 text-left text-xs hover:border-cyan-800/70 hover:bg-app-surface/70" data-testid="dialog-queued-next">{summary}<span className="inline-flex min-h-8 items-center gap-1.5 rounded-md border border-slate-600 px-2.5 text-xs font-medium text-slate-300 group-hover:bg-app-surface-muted"><ChevronRight className="h-3.5 w-3.5" aria-hidden="true" />View queue</span></button>;
        }
        return <div className="px-1 text-xs text-app-muted-foreground" data-testid="dialog-queued-next">{summary}</div>;
      })()}
      <p className="text-xs text-app-muted-foreground">{s.snapshot ? `Staged selection: ${count(s.snapshot.files.length)} ${s.snapshot.files.length === 1 ? "file" : "files"}` : "Staged selection"}</p>
      <div className="grid min-w-0 gap-5 lg:grid-cols-[minmax(0,1fr)_16rem]">
        <main className="min-w-0 space-y-4" data-testid="commit-message-stage">
          {starting || recovering ? <div role="status" className="space-y-3 py-2" data-testid="commit-drafting-progress"><h3 className="flex items-center gap-2 text-base font-semibold"><Loader2 className="h-4 w-4 animate-spin text-cyan-300" aria-hidden="true" />{starting ? "Starting drafting agent…" : "Checking launch status…"}</h3><p className="text-app-muted-foreground">{starting ? "Confirming your drafting request." : "Reconnecting to the existing request without starting another agent."} Your message stays unchanged.</p></div>
            : unknownAdmission || missingAdmission ? <div role="alert" className="space-y-3"><h3 className="text-base font-semibold text-amber-200">{missingAdmission ? "No job found yet" : "Could not confirm launch"}</h3><p className="text-app-muted-foreground">{missingAdmission ? "No saved job was found at the last check. Reconnect or retry the same request; its original identity is preserved." : "Your request may have been received. Reconnect before trying another launch."}</p><p className="text-app-muted-foreground">{humanError}</p></div>
            : active ? <div role="status" className="space-y-3 py-2" data-testid="commit-drafting-progress"><h3 className="text-base font-semibold">{s.action === "cancel" ? "Requesting cancellation…" : cancelling ? "Stopping agent…" : confirmingLaunch && (s.job?.status === "queued" || s.job?.status === "dispatching") ? "Suggestion queued" : activeStateLabel}</h3><div className="flex items-baseline gap-2"><span className="font-mono text-2xl tabular-nums">{elapsed}</span><span className="text-xs text-app-muted-foreground">elapsed</span><span className="ml-2 flex items-center gap-2 text-xs text-app-muted-foreground"><Loader2 className="h-3.5 w-3.5 animate-spin text-cyan-300" aria-hidden="true" />{confirmingLaunch ? "Confirming launch" : activeError ? "Retrying status check" : s.job?.phase || "Working"}</span></div>{s.job && s.job.evidenceFilesTotal > 0 && <p className="text-xs text-app-muted-foreground">{s.job.continuationOfJobId ? "Additional detailed files read" : "Detailed files read"}: {count(s.job.evidenceFilesRead)}</p>}{activeError && <p role="status" className="text-sm text-amber-200">{s.job?.errorCode === "authentication_required" || s.job?.errorCode === "policy_denied" || signInRequired || authorizationError ? humanError : `Status refresh failed; retrying automatically. Last confirmed state: ${activeStateLabel.toLowerCase()}.`}</p>}<div className="flex flex-wrap items-center gap-3"><button type="button" className={actionClass} disabled={busy || s.job?.status === "cancelling" || s.job?.cancelRequested} onClick={() => void s.cancelAgent()}><X className="h-4 w-4" aria-hidden="true" />{confirmingLaunch ? "Cancel request" : "Cancel agent"}</button><button type="button" className="min-h-11 text-xs text-app-muted-foreground hover:text-slate-200" onClick={close}><Eye className="mr-2 inline h-4 w-4" aria-hidden="true" />Hide and keep staging</button></div>{(s.job?.executionId || s.job?.evidenceFilesTotal) && <details className="border-t border-app-border pt-2 text-xs text-app-muted-foreground"><summary className="min-h-10 cursor-pointer py-2 text-slate-300">Agent details</summary>{s.job?.executionId && <p className="py-1">Workflow execution: <code className="select-all">{s.job.executionId}</code> · <a className="text-cyan-200 underline" href={workflowExecutionLink(s.job.executionId, window.location.hostname, window.location.protocol)} target="_blank" rel="noreferrer">Open workflow execution</a></p>}{s.job?.evidenceFilesTotal ? <p className="py-1">{s.job.continuationOfJobId ? "Additional detailed files read" : "Detailed files read"}: {count(s.job.evidenceFilesRead)} of {count(s.job.evidenceFilesTotal)}</p> : null}</details>}</div>
            : waitingProvider ? <div role="status" className="space-y-3 py-2"><h3 className="text-base font-semibold text-amber-200">Waiting for provider admission</h3><p className="text-slate-200">{s.job?.error || "Workspace Sandbox is temporarily closed for lifecycle maintenance."}</p><p className="text-app-muted-foreground">No agent work started. The saved selection is preserved; retry is a new job from this same input and remains disabled until provider readiness is known open.</p>{s.job?.executionStartedKnown && !s.job.executionStarted && <p className="text-app-muted-foreground">Agent did not start.</p>}{s.job?.tokensKnown && <p className="text-app-muted-foreground">Agent tokens used: {String(s.job.tokensUsed)}.</p>}<p className="text-app-muted-foreground">{s.job?.chargeKnown ? `Marginal charge: ${formatMicroUSD(s.job.chargeMicroUsd)} USD.` : "Marginal charge is unknown; token counts are not a charge estimate."}</p>{s.job?.executionId && <p className="text-xs text-app-muted-foreground">Workflow execution: <code className="select-all">{s.job.executionId}</code> · <a className="text-cyan-200 underline" href={workflowExecutionLink(s.job.executionId, window.location.hostname, window.location.protocol)} target="_blank" rel="noreferrer">Open workflow execution</a></p>}{s.maintenancePaused ? <p className="text-xs text-app-muted-foreground">Retry remains unavailable while the provider is closed or its readiness is unknown. GCT checks again automatically. No retry is running.</p> : <p className="text-xs text-app-muted-foreground">Workspace Sandbox readiness is confirmed open. Retrying will start a new job from this saved selection.</p>}</div>
            : collecting ? <div role="status" className="space-y-3 py-2"><h3 className="flex items-center gap-2 text-base font-semibold"><Loader2 className="h-4 w-4 animate-spin text-cyan-300" aria-hidden="true" />Gathering evidence</h3><p className="text-app-muted-foreground">Checking saved messages and related activity for the staged selection.</p></div>
            : unavailable && !comparison ? <div role={s.job?.status === "cancelled" || s.session.phase === "cancelled" ? "status" : "alert"} className="space-y-3"><h3 className="text-base font-semibold text-amber-200">{unknownStatus ? "Execution status unavailable" : failedWithoutHandle ? "Drafting request failed" : s.job?.status === "failed" ? "Drafting failed" : invalidResult ? "No completed suggestion" : "Cancelled"}</h3>{s.job?.status === "failed" ? <><p className="break-words whitespace-pre-wrap text-slate-200">{failureReason}</p>{s.job.errorCode && <p className="text-app-muted-foreground">Failure: {s.job.errorCode}. {s.job.retryable ? s.maintenancePaused ? "Retry is paused until Workspace Sandbox readiness is confirmed." : s.job.errorCode === "sandbox_lifecycle_unavailable" ? "Retry starts a new job from this saved selection; the agent did not start." : "Retry starts a new job from this saved selection." : "This failure is not marked retryable."}</p>}{s.job.errorCode && !s.job.retryable && (s.canRecheckAgentStart ? <p className="text-app-muted-foreground">This saved attempt has no confirmed start receipt yet. Recheck the same workflow before deciding whether a retry is safe.</p> : <p className="text-app-muted-foreground">The saved mode and input cannot be repeated. Change the mode or selected evidence before starting a different job.</p>)}{s.job.executionStartedKnown && !s.job.executionStarted && <p className="text-app-muted-foreground">The agent did not start; no agent work was performed.</p>}{!s.job.executionStartedKnown && <p className="text-app-muted-foreground">Agent start status is unknown; no-start could not be confirmed.</p>}{s.canRecheckAgentStart && s.session.error && <p role="alert" className="text-amber-200">{s.session.error}</p>}{s.job.tokensKnown && <p className="text-app-muted-foreground">Agent tokens used: {String(s.job.tokensUsed)}.</p>}{failedWithoutHandle && <p className="text-app-muted-foreground">We could not confirm whether the agent started.</p>}<p className="text-app-muted-foreground">Your message is unchanged. {s.job.errorCode === "provider_admission_maintenance" ? s.maintenancePaused ? "Retry remains unavailable while the provider is closed or its readiness is unknown. GCT checks again automatically." : "Workspace Sandbox is ready. Retrying will use the same saved selection in a new job." : previous ? s.canInvestigate ? "Use the previous draft, or investigate again." : "You can use the previous draft." : s.canRetryDraft ? "Retry this saved selection when ready." : s.canRecheckAgentStart ? "Recheck the existing workflow; no replacement job will be started." : "Recheck the staged selection before trying again."}</p></> : <p className="text-app-muted-foreground">{unknownStatus ? `An unrecognized status was returned: ${s.job?.status}.` : invalidResult ? "The request completed without a valid commit message." : "Your original title and description are preserved."}</p>}</div>
            : comparison ? <div className="space-y-4"><h3 className="text-base font-semibold">Keep your edits in view</h3><p className="text-xs text-app-muted-foreground">You edited the message while this draft was being prepared.</p><div className="border-l-2 border-slate-600 pl-3"><p className="mb-2 text-xs text-app-muted-foreground">Your current message</p><pre className="whitespace-pre-wrap break-words font-sans text-sm">{message}</pre></div><SuggestionPreview suggestion={comparison} agent={agent || Boolean(previous)} /><button type="button" className={actionClass} onClick={() => setComparison(undefined)}><ArrowLeft className="h-4 w-4" aria-hidden="true" />Keep mine</button></div>
            : candidate ? <>{candidates.length > 1 && <label className="block text-xs text-app-muted-foreground">Reusable message<select className="mt-1 w-full rounded-lg border border-slate-600 bg-app-surface-muted p-2 gct-commit-input text-slate-100" value={candidate.id} onChange={event => setSelectedID(event.target.value)}>{candidates.map(item => <option key={item.id} value={item.id}>{item.title}</option>)}</select></label>}<SuggestionPreview suggestion={candidate} agent={agent} />{!alreadyContinues && <ContinuationChoice options={continuations} linked={continuation?.commit} onChange={setContinuationChoice} />}</>
            : collection ? <div className="space-y-2 py-2"><h3 className="text-base font-semibold">{collection.status === "empty" ? "Nothing staged" : "No reusable message found"}</h3><p className="text-app-muted-foreground">{collection.status === "empty" ? "Stage changes before asking for a message." : "No saved message matched these staged changes. An agent can draft for the whole selection using staged-diff evidence; add context if it would help."}</p></div> : s.error ? <div role="alert"><h3 className="text-base font-semibold text-amber-200">Could not gather suggestions</h3><p className="mt-2 text-app-muted-foreground">{humanError}</p></div> : null}
          {detail && <details className="text-xs text-app-muted-foreground"><summary className="flex min-h-11 cursor-pointer items-center gap-2 py-3"><Info className="h-4 w-4" aria-hidden="true" />Technical details</summary><p className="break-words whitespace-pre-wrap">{detail}</p></details>}
          {previous && !comparison && active && <details className="border-t border-app-border pt-2" data-testid="commit-message-previous-draft"><summary className="flex min-h-10 cursor-pointer items-center gap-2 py-2 text-xs text-slate-300"><FileSearch className="h-4 w-4 text-cyan-300" aria-hidden="true" />Previous draft kept</summary><div className="space-y-3 py-2"><p className="text-xs text-app-muted-foreground">{previousContext}</p><SuggestionPreview suggestion={previous} agent /></div></details>}
          {previous && !comparison && !active && (unavailable || unknownAdmission || missingAdmission || starting || recovering || agent && candidate && (isLimitedDraft(candidate) || getDraftScope(candidate) === "unknown")) && <section className="space-y-3 border-t border-app-border pt-4" data-testid="commit-message-previous-draft"><h3 className="flex items-center gap-2 text-sm font-semibold text-slate-200"><FileSearch className="h-4 w-4" aria-hidden="true" />Previous draft kept</h3><p className="text-xs text-app-muted-foreground">{previousContext}</p><SuggestionPreview suggestion={previous} agent />{(agent || terminalFailure) && <button type="button" className={actionClass} disabled={busy} onClick={() => void acceptSuggestion(previous)}><Check className="h-4 w-4" aria-hidden="true" />Use previous draft</button>}</section>}
          {terminalFailure && s.canRetryDraft && <p className="text-xs text-app-muted-foreground">Retry starts a new drafting job from this saved selection. The staged files must still match; your message stays unchanged until you choose a result.</p>}
          {s.error && candidate && !unavailable && !active && !unknownAdmission && !missingAdmission && !starting && !recovering && <p role="alert" className="text-xs text-amber-200">Could not verify this request. Your message is unchanged; try again when the service is available.</p>}
          {s.staleReason && (
            <div role="status" className="border-l-2 border-app-warning pl-3 text-xs text-amber-200" data-testid="commit-message-stale">
              {active || starting || recovering || collecting ? (
                // While the job is still running there is no result to preserve
                // and no useful recovery yet. A compact line explains why the
                // new staging is not in this draft without burying the progress.
                <p><strong>This draft covers the original selection.</strong> {s.staleReason}{/[.!?]$/.test(s.staleReason) ? "" : "."} Files staged after it started are not included. Your message is preserved.</p>
              ) : (
                <>
                  <p><strong>This suggestion covers an earlier selection.</strong> {s.staleReason}{/[.!?]$/.test(s.staleReason) ? "" : "."} {candidate ? "Your message and this result are preserved." : "Your message is preserved."}</p>
                  {canNarrow ? (
                    <>
                      <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-2">
                        <button type="button" disabled={busy || unstaging} className="inline-flex min-h-10 items-center gap-2 rounded-lg border border-cyan-700/70 px-3 font-medium text-cyan-100 hover:bg-cyan-950/40 disabled:opacity-50" onClick={refresh}><RefreshCw className="h-4 w-4" aria-hidden="true" />Refresh evidence for all staged files</button>
                        <button type="button" disabled={busy || unstaging} className="inline-flex min-h-10 items-center gap-2 font-medium text-slate-300 hover:text-slate-100 disabled:opacity-50" onClick={() => void unstageExtra()}><Undo2 className="h-4 w-4" aria-hidden="true" />Unstage extras only</button>
                      </div>
                      <details className="mt-2" open={narrowing.extra.length <= 3}>
                        <summary className="cursor-pointer text-[11px] text-app-muted-foreground">{count(narrowing.extra.length)} staged {narrowing.extra.length === 1 ? "file is" : "files are"} not part of this suggestion</summary>
                        <PreviewList items={narrowing.extra} label="Files staged after this suggestion" pageSize={5}>{path => <span className="break-all font-mono text-[11px] text-amber-100">{path}</span>}</PreviewList>
                        <p className="mt-2 text-[11px] text-app-muted-foreground">Queueing extras preserves this commit's exact file set and stages the extras in the background after the handoff. No suggestion starts for the extras until you choose one from the queue.</p>
                      </details>
                    </>
                  ) : null}
                </>
              )}
            </div>
          )}
          {canRecoverExtras && onQueueStagedExtras && !candidate && <div className="flex flex-wrap gap-2" data-testid="commit-message-queue-extras"><button type="button" disabled={busy || unstaging} className={actionClass} onClick={() => void queueExtras()}>{queueingExtras ? <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" /> : <Check className="h-4 w-4" aria-hidden="true" />}Queue extras</button></div>}
          {canPrepare && collection?.snapshot?.files.length ? <OptionalContext key={collection.id} s={s} defaultOpen={!candidate} /> : null}
          {canPrepare && candidate && !s.staleReason && <button type="button" disabled={busy} className="inline-flex min-h-11 items-center gap-2 text-xs font-medium text-cyan-200 hover:underline disabled:opacity-50" onClick={() => void s.start(StagedMessageMode.QUICK)}><Search className="h-4 w-4" aria-hidden="true" />Ask agent to complete</button>}
          {agent && !comparison && <div className="flex flex-wrap gap-4"><button type="button" className="inline-flex min-h-11 items-center gap-2 text-xs text-app-muted-foreground hover:text-slate-200" onClick={s.discard}><Trash2 className="h-4 w-4" aria-hidden="true" />Discard</button><button type="button" className="inline-flex min-h-11 items-center gap-2 text-xs text-app-muted-foreground hover:text-slate-200" onClick={refresh}><RefreshCw className="h-4 w-4" aria-hidden="true" />Recheck staged selection</button></div>}
        </main>
        {!active && !collecting && !comparison && s.snapshot && <EvidencePanel key={collection?.id ?? s.snapshot.digest} s={s} candidate={candidate} evidence={evidence} />}
      </div>
    </div>
  </ResponsiveDialog>;
}
