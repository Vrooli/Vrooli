import { useCallback, useEffect, useState } from "react";
import { create } from "@bufbuild/protobuf";
import { MirrorOperationSchema } from "@vrooli/proto-types/git-control-tower/v1/source_mirror/source_mirror_pb";
import type { MirrorOperation } from "@vrooli/proto-types/git-control-tower/v1/source_mirror/source_mirror_pb";
import { AlertTriangle, Check, FolderSync, LoaderCircle, RotateCw } from "lucide-react";
import { fetchRepos } from "../lib/api-settings";
import { applySourceMirror, confirmSourceMirror, getSourceMirrorOperation, listSourceMirrorOperations, prepareSourceMirror } from "../lib/api-source-mirror";
import type { RepoRecord } from "../lib/api-types-repo";

interface Props {
  distributionId: string;
  targetLabel: string;
  layoutProfile?: string;
  verificationStatus: string;
  activeRepositoryId?: string | null;
}

const label = (state: string) => state.replace(/_/g, " ");
const errorMessage = (error: unknown) => error instanceof Error ? error.message : "The mirror operation could not be completed.";
const readSavedOperation = (key: string) => { try { return window.localStorage.getItem(key); } catch { return null; } };
const saveOperation = (key: string, id: string) => { try { window.localStorage.setItem(key, id); } catch { /* Server-side durability remains authoritative. */ } };
const clearSavedOperation = (key: string) => { try { window.localStorage.removeItem(key); } catch { /* Ignore unavailable browser storage. */ } };

export function SourceMirrorAction({ distributionId, targetLabel, layoutProfile = "vrooli_workspace_slice_v1", verificationStatus, activeRepositoryId }: Props) {
  const [repos, setRepos] = useState<RepoRecord[]>([]);
  const [repositoryId, setRepositoryId] = useState(activeRepositoryId ?? "");
  const [destinationPrefix, setDestinationPrefix] = useState("");
  const [operation, setOperation] = useState<MirrorOperation | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [history, setHistory] = useState<Awaited<ReturnType<typeof listSourceMirrorOperations>>["operations"]>([]);
  const [historyPageToken, setHistoryPageToken] = useState("");
  const [historyBusy, setHistoryBusy] = useState(false);
  const [historyError, setHistoryError] = useState("");
  const storageKey = `gct.sourceMirror.${distributionId}`;

  const refreshHistory = useCallback(async (pageToken = "") => {
    setHistoryBusy(true);
    setHistoryError("");
    try {
      const result = await listSourceMirrorOperations(distributionId, "", 25, pageToken);
      setHistory((current) => pageToken ? [...current, ...result.operations] : result.operations);
      setHistoryPageToken(result.nextPageToken);
    } catch (reason) {
      setHistoryError(`Destination history is unavailable: ${errorMessage(reason)}`);
    } finally {
      setHistoryBusy(false);
    }
  }, [distributionId]);

  const openHistoryOperation = async (operationId: string) => {
    setBusy(true); setError(""); setNotice("");
    try {
      const result = await getSourceMirrorOperation(operationId);
      setOperation(create(MirrorOperationSchema, result));
      setNotice(`Loaded durable destination operation: ${label(result.state)}.`);
    } catch (reason) {
      setError(errorMessage(reason));
    } finally { setBusy(false); }
  };

  useEffect(() => { void refreshHistory(); }, [refreshHistory]);

  useEffect(() => {
    let mounted = true;
    void fetchRepos().then((result) => {
      if (!mounted) return;
      setRepos(result.repos);
      setRepositoryId((current) => current || (result.active_id ? String(result.active_id) : ""));
    }).catch((reason: unknown) => {
      if (mounted) setError(`Could not load configured repositories: ${errorMessage(reason)}`);
    });
    return () => { mounted = false; };
  }, []);

  useEffect(() => {
    const operationId = readSavedOperation(storageKey);
    if (!operationId) return;
    let mounted = true;
    void getSourceMirrorOperation(operationId).then((result) => {
      if (!mounted) return;
      setOperation(create(MirrorOperationSchema, result));
      setNotice(`Restored durable mirror operation: ${label(result.state)}.`);
    }).catch(() => {
      if (mounted) setNotice("A prior mirror operation is saved in this browser, but its current status is unavailable.");
    });
    return () => { mounted = false; };
  }, [storageKey]);

  useEffect(() => {
    if (operation?.operationId) saveOperation(storageKey, operation.operationId);
  }, [operation?.operationId, storageKey]);

  const eligible = verificationStatus.toLowerCase() === "passed";
  const supportedLayout = !layoutProfile || layoutProfile === "vrooli_workspace_slice_v1";
  const layoutLabel = layoutProfile === "vrooli_workspace_slice_v1" || !layoutProfile
    ? "Vrooli workspace slice (canonical paths under the selected folder)"
    : `Unsupported profile: ${layoutProfile}`;

  const prepare = async () => {
    setBusy(true); setError(""); setNotice(""); setOperation(null);
    try {
      const result = await prepareSourceMirror(distributionId, repositoryId, destinationPrefix.trim());
      setOperation(create(MirrorOperationSchema, result));
      void refreshHistory();
      if (result.state !== "prepared") setNotice(`Plan state: ${label(result.state)}. Review the status before continuing.`);
    } catch (reason) {
      setError(errorMessage(reason));
    } finally { setBusy(false); }
  };

  const confirmAndApply = async () => {
    if (!operation) return;
    setBusy(true); setError(""); setNotice("");
    try {
      const intent = await confirmSourceMirror(operation.operationId);
      const result = await applySourceMirror(operation.operationId, intent.intentId);
      setOperation(create(MirrorOperationSchema, result));
      void refreshHistory();
      if (result.state === "applied") setNotice(`Verified ${result.appliedPaths.length} destination paths.`);
      else setNotice(`Operation state: ${label(result.state)}. Review status and reconcile before retrying.`);
    } catch (reason) {
      setError(errorMessage(reason));
      try {
        const current = await getSourceMirrorOperation(operation.operationId);
        setOperation(create(MirrorOperationSchema, current));
        void refreshHistory();
        setNotice(`Latest durable operation state: ${label(current.state)}.`);
      } catch { /* Keep the original failure visible if status is unavailable. */ }
    } finally { setBusy(false); }
  };

  const refresh = async () => {
    if (!operation) return;
    setBusy(true); setError("");
    try {
      const current = await getSourceMirrorOperation(operation.operationId);
      setOperation(create(MirrorOperationSchema, current));
      void refreshHistory();
      setNotice(`Latest durable operation state: ${label(current.state)}.`);
    } catch (reason) { setError(errorMessage(reason)); }
    finally { setBusy(false); }
  };

  const prepareAnotherCopy = () => {
    if (operation?.state !== "applied") return;
    clearSavedOperation(storageKey);
    setOperation(null);
    setNotice("");
    setError("");
  };

  return <section className="rounded-xl border border-cyan-900/70 bg-cyan-950/20 p-4" aria-label="Mirror source target">
    <div className="flex items-start gap-3">
      <FolderSync className="mt-0.5 h-5 w-5 shrink-0 text-cyan-300" aria-hidden="true" />
      <div className="min-w-0 flex-1">
        <h4 className="font-medium text-slate-100">Copy {targetLabel}</h4>
        <p className="mt-1 text-xs leading-relaxed text-app-muted-foreground">GCT will preview the dependency-complete file set. Nothing is written until you review and confirm the exact plan.</p>
        <p className="mt-2 text-xs leading-relaxed text-app-muted-foreground"><span className="font-medium text-slate-300">Layout: {layoutLabel}.</span> Source paths and file contents stay canonical so local dependencies remain at their expected paths. This does not convert the export into a standalone language project.</p>
        {!supportedLayout && <p role="alert" className="mt-3 text-sm text-amber-300">GCT cannot copy this layout safely. Choose an export with a supported profile.</p>}
        {!eligible && <p role="status" className="mt-3 text-sm text-amber-300">This export is not verified, so it cannot be copied.</p>}
        {eligible && supportedLayout && !operation && <div className="mt-4 grid gap-3 sm:grid-cols-[minmax(12rem,1fr)_minmax(12rem,1fr)_auto] sm:items-end">
          <label className="block text-xs text-app-muted-foreground">Destination repository
            <select value={repositoryId} onChange={(event) => setRepositoryId(event.target.value)} disabled={busy || repos.length === 0} className="mt-1 block w-full rounded-lg border border-app-border bg-app-background px-3 py-2 text-sm text-slate-100 focus:border-cyan-500 focus:outline-none">
              <option value="">Choose a configured repository</option>
              {repos.map((repo) => <option key={repo.id} value={String(repo.id)}>{repo.name} — {repo.path}</option>)}
            </select>
          </label>
          <label className="block text-xs text-app-muted-foreground">Destination folder (optional)
            <input value={destinationPrefix} onChange={(event) => setDestinationPrefix(event.target.value)} disabled={busy} placeholder="e.g. mirrors/demo" className="mt-1 block w-full rounded-lg border border-app-border bg-app-background px-3 py-2 text-sm text-slate-100 placeholder:text-slate-600 focus:border-cyan-500 focus:outline-none" />
          </label>
          <p className="text-xs text-app-muted-foreground">The folder becomes the workspace root; every canonical path stays together beneath it.</p>
          <button onClick={() => void prepare()} disabled={busy || !repositoryId} className="inline-flex min-h-10 items-center justify-center gap-2 rounded-lg bg-cyan-700 px-4 py-2 text-sm font-medium text-white hover:bg-cyan-600 disabled:cursor-not-allowed disabled:opacity-50">
            {busy ? <LoaderCircle className="h-4 w-4 animate-spin" /> : null} Preview files
          </button>
        </div>}
        {error && <p role="alert" className="mt-3 rounded-lg border border-rose-900/70 bg-rose-950/30 p-3 text-sm text-rose-200">{error}</p>}
        {notice && <p role="status" className="mt-3 text-sm text-cyan-200">{notice}</p>}
        <section className="mt-4 rounded-lg border border-slate-800 bg-app-background/30 p-3" aria-label="Destination copy history">
          <div className="flex items-center justify-between gap-3"><h5 className="text-xs font-medium uppercase tracking-wide text-app-muted-foreground">Destination history</h5><button type="button" onClick={() => void refreshHistory()} disabled={historyBusy} className="text-xs text-cyan-300 hover:text-cyan-200 disabled:opacity-50">Refresh</button></div>
          {historyError && <p className="mt-2 text-xs text-amber-300" role="alert">{historyError}</p>}
          {!historyError && history.length === 0 && !historyBusy && <p className="mt-2 text-xs text-slate-500">No prior copy operations for this source.</p>}
          {history.length > 0 && <div className="mt-2 space-y-1">{history.map((item) => {
            const destination = repos.find((repo) => String(repo.id) === item.repositoryId)?.name ?? `Repository ${item.repositoryId}`;
            return <button type="button" key={item.operationId} onClick={() => void openHistoryOperation(item.operationId)} disabled={busy} className={`flex w-full items-center justify-between gap-3 rounded-md border px-3 py-2 text-left text-xs disabled:opacity-50 ${operation?.operationId === item.operationId ? "border-cyan-700 bg-cyan-950/30" : "border-slate-800 hover:bg-app-surface"}`} aria-label={`View copy to ${destination}`}>
              <span className="min-w-0"><span className="block truncate text-slate-200">{destination}{item.destinationPrefix ? ` · ${item.destinationPrefix}` : ""}</span><span className="block truncate font-mono text-[10px] text-slate-500">{item.sourceTargetKind || "scenario"}: {item.sourceTargetId || targetLabel}</span></span>
              <span className="shrink-0 text-app-muted-foreground">{label(item.state)}</span>
            </button>;
          })}</div>}
          {historyPageToken && <button type="button" onClick={() => void refreshHistory(historyPageToken)} disabled={historyBusy} className="mt-2 text-xs text-cyan-300 hover:text-cyan-200 disabled:opacity-50">{historyBusy ? "Loading…" : "Load older operations"}</button>}
        </section>
        {operation && <div className="mt-4 space-y-3" aria-live="polite">
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-slate-800 bg-app-background/60 p-3">
            <div><p className="text-sm font-medium text-slate-100">{operation.sourceTargetKind || "scenario"}: {operation.sourceTargetId || operation.sourceScenario} → {repos.find((repo) => String(repo.id) === operation.repositoryId)?.name ?? "destination repository"}</p><p className="mt-1 break-all font-mono text-[11px] text-app-muted-foreground">{repos.find((repo) => String(repo.id) === operation.repositoryId)?.path ?? operation.targetIdentity}{operation.destinationPrefix ? `/${operation.destinationPrefix}` : ""}</p><p className="mt-1 break-all font-mono text-[11px] text-slate-500">plan {operation.planDigest} · source artifact {operation.artifactDigest}</p><p className="mt-1 text-[11px] text-slate-500">operation state: {label(operation.state)}</p></div>
            <button onClick={() => void refresh()} disabled={busy} className="inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs text-slate-300 hover:bg-app-surface-muted disabled:opacity-50"><RotateCw className={`h-3.5 w-3.5 ${busy ? "animate-spin" : ""}`} />Refresh status</button>
          </div>
          {operation.runtimeRequirements.length > 0 && <div className="rounded-lg border border-app-border bg-app-surface/50 p-3 text-sm text-slate-300"><p className="font-medium text-slate-200">External runtime requirements</p><p className="mt-1 text-xs text-app-muted-foreground">These requirements are reported by the source closure and are separate from the files in this copy plan.</p><ul className="mt-2 list-disc space-y-1 pl-5">{operation.runtimeRequirements.map((item) => <li key={item}>{item}</li>)}</ul></div>}
          {operation.unresolvedObligations.length > 0 && <div className="rounded-lg border border-amber-900/70 bg-amber-950/30 p-3 text-sm text-amber-200"><p className="flex items-center gap-2 font-medium"><AlertTriangle className="h-4 w-4" />Unresolved source obligations</p><ul className="mt-2 list-disc space-y-1 pl-5">{operation.unresolvedObligations.map((item) => <li key={item}>{item}</li>)}</ul></div>}
          {operation.conflictCount > 0 && <p role="alert" className="rounded-lg border border-rose-900/70 bg-rose-950/30 p-3 text-sm text-rose-200">{operation.conflictCount} destination conflict(s). No files can be copied until the destination is reviewed.</p>}
          <div className="max-h-64 overflow-auto rounded-lg border border-slate-800">
            <table className="w-full text-left text-xs"><thead className="sticky top-0 bg-app-surface text-app-muted-foreground"><tr><th className="px-3 py-2">Change</th><th className="px-3 py-2">Path</th><th className="px-3 py-2">Size</th></tr></thead><tbody>{operation.files.map((file) => <tr key={file.path} className="border-t border-slate-800"><td className={`whitespace-nowrap px-3 py-2 ${file.change === "conflict" ? "text-rose-300" : file.change === "add" ? "text-cyan-300" : "text-emerald-300"}`}>{file.change}</td><td className="break-all px-3 py-2 font-mono text-slate-300">{file.path}</td><td className="whitespace-nowrap px-3 py-2 text-slate-500">{file.sizeBytes.toLocaleString()} B</td></tr>)}</tbody></table>
            {operation.files.length === 0 && <p className="p-4 text-sm text-app-muted-foreground">The plan contains no files.</p>}
          </div>
          <div className="flex flex-wrap items-center justify-between gap-3 border-t border-slate-800 pt-3">
            <p className="text-xs text-app-muted-foreground">{operation.addCount} new · {operation.identicalCount} already identical · {operation.conflictCount} conflicts</p>
            {operation.state === "applied" ? <div className="flex flex-wrap items-center gap-3"><p className="inline-flex items-center gap-2 text-sm text-emerald-300"><Check className="h-4 w-4" />Copied and verified</p><button type="button" onClick={prepareAnotherCopy} className="rounded-lg border border-app-border px-3 py-2 text-sm text-slate-200 hover:bg-app-surface-muted">Plan another copy</button></div> : <div className="flex gap-2">
              <button onClick={() => { setOperation(null); clearSavedOperation(storageKey); }} disabled={busy} className="rounded-lg border border-app-border px-3 py-2 text-sm text-slate-300 hover:bg-app-surface-muted disabled:opacity-50">Cancel plan</button>
              <button onClick={() => void confirmAndApply()} disabled={busy || (operation.state !== "prepared" && operation.state !== "unknown") || operation.conflictCount > 0 || operation.addCount === 0 || operation.unresolvedObligations.length > 0} className="inline-flex items-center gap-2 rounded-lg bg-emerald-700 px-4 py-2 text-sm font-semibold text-white hover:bg-emerald-600 disabled:cursor-not-allowed disabled:opacity-50">
                {busy ? <LoaderCircle className="h-4 w-4 animate-spin" /> : null}{operation.state === "unknown" ? "Review recovery and resume" : `Confirm and copy ${operation.addCount} ${operation.addCount === 1 ? "file" : "files"}`}
              </button>
            </div>}
          </div>
          {operation.unresolvedObligations.length > 0 && <p role="alert" className="text-sm text-amber-200">Resolve the source dependency closure and create a new verified export before copying. These obligations cannot be waived at the destination.</p>}
          {operation.safeError && <p role="alert" className="text-sm text-amber-300">{operation.safeError}</p>}
        </div>}
      </div>
    </div>
  </section>;
}
