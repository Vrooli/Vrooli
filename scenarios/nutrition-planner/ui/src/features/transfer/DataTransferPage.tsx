import { Code, ConnectError } from "@connectrpc/connect";
import { strings } from "../../consts/strings";
import { i18n, useTranslation } from "../../i18n";
import { useEffect, useState } from "react";
import { currentPageFragment } from "../../lib/currentPageFragment";
import { ensureWorkspace } from "../../api/workspace";
import { applyRecipesImport, applyWorkspaceImport, exportGroceriesCSV, exportRecipePDF, exportRecipes, exportWeeklyPDF, exportWorkspace, getRestoreCheckpoint, recoverRestoreCheckpoint, previewRecipesImport, previewWorkspaceImport } from "../../api/portability";
import { listRecipes } from "../../api/recipes";
import { selectors } from "../../consts/selectors";
import { LegacyImport } from "./LegacyImport";

const copy = strings.transfer;

function messageFor(error: unknown, fallback: string): string {
  return error instanceof Error ? error.message : fallback;
}

const RESTORE_FAMILIES = [
  ["workspace", copy.families.workspace], ["recipe", copy.families.recipes], ["recipe_revision", copy.families.recipeHistory], ["plan", copy.families.plan],
  ["shopping_state", copy.families.shopping], ["nutrition_target", copy.families.targets], ["profile", copy.families.profile],
  ["intake_event", copy.families.intake], ["supplement_schedule", copy.families.supplements],
  ["supplement_schedule_revision", copy.families.supplementHistory],
  ["catalog_revision", copy.families.foodEvidence], ["meal_intake", copy.families.mealPortions],
  ["stock_event", copy.families.stock], ["stock_batch", copy.families.batches],
  ["stock_receipt_proposal", copy.families.receipts], ["cooking_session", copy.families.cooking],
] as const;

const latestPlanRevision = -1n;

function checkpointStorageKey(workspaceId: string) {
  return `nooch.restore-checkpoint:${workspaceId}`;
}

function readCheckpointId(workspaceId: string) {
  try { return localStorage.getItem(checkpointStorageKey(workspaceId)) ?? ""; } catch { return ""; }
}

function saveCheckpointId(workspaceId: string, checkpointId: string) {
  try { localStorage.setItem(checkpointStorageKey(workspaceId), checkpointId); } catch { /* The checkpoint can still be reviewed in this tab. */ }
}

function clearCheckpointId(workspaceId: string, checkpointId: string) {
  try {
    if (readCheckpointId(workspaceId) === checkpointId) localStorage.removeItem(checkpointStorageKey(workspaceId));
  } catch { /* Keep the recovery result available when storage is disabled. */ }
}

export function DataTransferPage() {
  const { t } = useTranslation();
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [preview, setPreview] = useState<{ kind: "workspace" | "recipes"; valid: boolean; format: string; schemaVersion: number; recordCount: number; recordKinds: string[]; recipeCount: number; duplicateCount: number; conflictCount: number; omissions: string[]; errors: string[]; currentCounts?: Record<string, number>; incomingCounts?: Record<string, number>; declarations?: string[]; comparisonError?: string; snapshotToken?: string } | null>(null);
  const [pendingContent, setPendingContent] = useState("");
  const [importKey, setImportKey] = useState("");
  const [conflictPolicy, setConflictPolicy] = useState("copy_incoming");
  const [workspace, setWorkspace] = useState<{ id: string; revision: bigint } | null>(null);
  const [recipes, setRecipes] = useState<{ id: string; name: string }[]>([]);
  const [recipeId, setRecipeId] = useState("");
  const [pageSize, setPageSize] = useState("A4");
  const [checkpoint, setCheckpoint] = useState<Awaited<ReturnType<typeof getRestoreCheckpoint>> | null>(null);
  const [checkpointId, setCheckpointId] = useState("");
  const [recoveryConfirmed, setRecoveryConfirmed] = useState(false);
  const [recoveryKey, setRecoveryKey] = useState("");

  useEffect(() => {
    void ensureWorkspace().then(async (current) => {
      setWorkspace(current);
      setCheckpointId(readCheckpointId(current.id));
      const available = await listRecipes(current.id);
      setRecipes(available.map((recipe) => ({ id: recipe.id, name: recipe.name })));
    }).catch((error: unknown) => setMessage(messageFor(error, i18n.t(copy.page.loadFailed))));
  }, []);

  function saveText(filename: string, content: string, type: string) {
    const url = URL.createObjectURL(new Blob([content], { type }));
    const anchor = document.createElement("a"); anchor.href = url; anchor.download = filename; anchor.click(); URL.revokeObjectURL(url);
  }

  function saveBytes(filename: string, content: Uint8Array, type: string) {
    const url = URL.createObjectURL(new Blob([content.buffer as ArrayBuffer], { type }));
    const anchor = document.createElement("a"); anchor.href = url; anchor.download = filename; anchor.click(); URL.revokeObjectURL(url);
  }

  async function exportRecipeCollection() {
    setBusy(true);
    try { const current = await ensureWorkspace(); const result = await exportRecipes(current.id); saveText(result.filename, result.content, "application/json"); setMessage(t(copy.export.recipesReady, { omissions: result.omissions.length })); }
    catch (error) { setMessage(messageFor(error, t(copy.export.recipesFailed))); }
    finally { setBusy(false); }
  }

  async function exportGroceries() {
    setBusy(true);
    try { const current = await ensureWorkspace(); const result = await exportGroceriesCSV({ workspaceId: current.id, expectedRevision: latestPlanRevision }); saveText(result.filename, result.content, "text/csv"); setMessage(t(copy.export.groceriesReady)); }
    catch (error) { setMessage(messageFor(error, t(copy.export.groceriesFailed))); }
    finally { setBusy(false); }
  }

  async function exportWeek() {
    setBusy(true);
    try { const current = await ensureWorkspace(); const result = await exportWeeklyPDF({ workspaceId: current.id, expectedRevision: latestPlanRevision, pageSize }); saveBytes(result.filename, result.content, "application/pdf"); setMessage(t(copy.export.weekReady)); }
    catch (error) { setMessage(messageFor(error, t(copy.export.weekFailed))); }
    finally { setBusy(false); }
  }

  async function exportRecipe() {
    if (!recipeId) { setMessage(t(copy.export.recipeRequired)); return; }
    setBusy(true);
    try { const current = await ensureWorkspace(); const result = await exportRecipePDF({ workspaceId: current.id, recipeId, pageSize }); saveBytes(result.filename, result.content, "application/pdf"); setMessage(t(copy.export.recipeReady)); }
    catch (error) { setMessage(messageFor(error, t(copy.export.recipeFailed))); }
    finally { setBusy(false); }
  }

  async function downloadBackup() {
    setBusy(true);
    try {
      const workspace = await ensureWorkspace();
      const result = await exportWorkspace(workspace.id);
      const url = URL.createObjectURL(new Blob([result.content], { type: "application/json" }));
      const anchor = document.createElement("a");
      anchor.href = url;
      anchor.download = result.filename;
      anchor.click();
      URL.revokeObjectURL(url);
      setMessage(t(copy.export.workspaceReady, { omissions: result.omissions.length }));
    } catch (error) {
      setMessage(messageFor(error, t(copy.export.workspaceFailed)));
    } finally {
      setBusy(false);
    }
  }

  async function inspectFile(file: File | undefined) {
    if (!file) return;
    setBusy(true);
    setPreview(null);
    setMessage("");
    setImportKey(crypto.randomUUID());
    try {
      const workspace = await ensureWorkspace({ fresh: true });
      const contentJson = await file.text();
      setWorkspace({ id: workspace.id, revision: workspace.revision });
      setPendingContent(contentJson);
      let format = "";
      try { format = (JSON.parse(contentJson) as { format?: string }).format ?? ""; } catch { /* server returns the authoritative validation error */ }
      if (format === "daily.recipes") {
        const result = await previewRecipesImport({ workspaceId: workspace.id, contentJson });
        setPreview({ kind: "recipes", ...result, recordCount: result.recipeCount, recordKinds: [], omissions: [] });
      } else {
        const result = await previewWorkspaceImport({ workspaceId: workspace.id, contentJson });
        if (!result.valid) {
          setPreview({ kind: "workspace", ...result, recipeCount: 0, duplicateCount: 0, conflictCount: 0 });
          return;
        }
        if (!result.snapshotToken) {
          setPreview({ kind: "workspace", ...result, recipeCount: 0, duplicateCount: 0, conflictCount: 0, comparisonError: t(copy.restore.compareFailed, { reason: t(copy.restore.compareUnavailable) }) });
          return;
        }
        const staged = JSON.parse(contentJson) as { records?: { kind?: string }[] };
        const kinds = RESTORE_FAMILIES.map(([kind]) => kind);
        const count = (kind: string) => staged.records?.filter((record) => record.kind === kind).length ?? 0;
        setWorkspace({ id: workspace.id, revision: result.workspaceRevision });
        setPreview({
          kind: "workspace", ...result, recipeCount: 0, duplicateCount: 0, conflictCount: 0,
          incomingCounts: Object.fromEntries(kinds.map((kind) => [kind, count(kind)])), declarations: result.recordKinds,
        });
      }
    } catch (error) {
      setMessage(messageFor(error, t(copy.restore.inspectFailed)));
    } finally {
      setBusy(false);
    }
  }

  async function restore() {
    if (!workspace || !preview?.valid || preview.comparisonError || !pendingContent || !importKey) return;
    setBusy(true);
    try {
      if (preview.kind === "recipes") {
        const result = await applyRecipesImport({ workspaceId: workspace.id, expectedWorkspaceRevision: workspace.revision, contentJson: pendingContent, idempotencyKey: importKey, conflictPolicy });
        setMessage(t(copy.restore.recipesApplied, { added: result.recipesApplied, skipped: result.recipesSkipped }));
      } else if (preview.snapshotToken) {
        const result = await applyWorkspaceImport({
          workspaceId: workspace.id, expectedWorkspaceRevision: workspace.revision, contentJson: pendingContent,
          idempotencyKey: importKey, expectedSnapshotToken: preview.snapshotToken,
        });
        saveCheckpointId(workspace.id, result.checkpointId);
        setCheckpointId(result.checkpointId);
        setWorkspace({ id: workspace.id, revision: result.workspaceRevision });
        try {
          const summary = await getRestoreCheckpoint({ workspaceId: workspace.id, checkpointId: result.checkpointId });
          setCheckpoint(summary);
          setRecoveryConfirmed(false);
          setRecoveryKey("");
          setMessage(t(copy.restore.applied, { revision: String(result.workspaceRevision) }));
        } catch (error) {
          setCheckpoint(null);
          setMessage(t(copy.restore.appliedWithoutCheckpointDetails, { revision: String(result.workspaceRevision), reason: messageFor(error, t(copy.checkpoint.inspectionUnavailable)) }));
        }
      }
      setPreview(null);
    } catch (error) {
      if (error instanceof ConnectError && error.code === Code.Aborted) {
        setPreview(null);
        setMessage(t(copy.restore.stale));
      } else {
        setMessage(messageFor(error, t(copy.restore.applyFailed)));
      }
    } finally {
      setBusy(false);
    }
  }

  async function reviewCheckpoint() {
    if (!workspace || !checkpointId) return;
    setBusy(true);
    try { setCheckpoint(await getRestoreCheckpoint({ workspaceId: workspace.id, checkpointId })); setMessage(t(copy.checkpoint.loaded)); }
    catch (error) { setMessage(t(copy.checkpoint.reviewFailed, { reason: messageFor(error, t(copy.checkpoint.inspectionUnavailable)) })); }
    finally { setBusy(false); }
  }

  async function recoverCheckpoint() {
    if (!workspace || !checkpoint?.snapshotToken || !recoveryConfirmed) return;
    setBusy(true);
    const key = recoveryKey || crypto.randomUUID();
    setRecoveryKey(key);
    try {
      const result = await recoverRestoreCheckpoint({
        workspaceId: workspace.id, checkpointId: checkpoint.checkpointId,
        expectedWorkspaceRevision: checkpoint.workspaceRevision, expectedSnapshotToken: checkpoint.snapshotToken, idempotencyKey: key,
      });
      setWorkspace({ id: workspace.id, revision: result.workspaceRevision });
      setMessage(t(result.planRestored ? copy.checkpoint.recoveredWithPlan : copy.checkpoint.recoveredWithoutPlan, {
        revision: String(result.workspaceRevision), recipes: result.recipesRestored, omissions: result.omissions.join(", "),
      }));
      clearCheckpointId(workspace.id, checkpoint.checkpointId);
      setCheckpoint(null);
      setCheckpointId("");
      setRecoveryConfirmed(false);
      setRecoveryKey("");
    } catch (error) {
      const text = messageFor(error, t(copy.checkpoint.recoverFailed));
      if (error instanceof ConnectError && error.code === Code.Aborted) {
        setCheckpoint(null);
        setRecoveryConfirmed(false);
        setRecoveryKey("");
        setMessage(t(copy.checkpoint.stale));
      } else {
        setMessage(t(copy.checkpoint.retry, { reason: text }));
      }
    } finally { setBusy(false); }
  }

  return <section data-testid={selectors.pages.transfer} aria-labelledby="transfer-heading" className="flex flex-col gap-6">
    <header>
      <p className="text-sm font-medium uppercase tracking-wide text-app-muted-foreground">{t(copy.page.eyebrow)}</p>
      <h1 id="transfer-heading" className="text-3xl font-semibold text-app-foreground">{t(copy.page.title)}</h1>
      <p className="mt-2 text-app-muted-foreground">{t(copy.page.intro)}</p>
      <nav aria-label={t(copy.page.shortcuts)} className="mt-2 flex flex-wrap gap-x-5">
        <a href={currentPageFragment("workspace-import-heading")} className="inline-flex min-h-11 items-center text-sm font-medium text-app-primary underline">{t(copy.page.importNative)}</a>
        <a href={currentPageFragment("legacy-import-heading")} className="inline-flex min-h-11 items-center text-sm font-medium text-app-primary underline">{t(copy.page.importLegacy)}</a>
      </nav>
    </header>
    <div className="grid gap-4 md:grid-cols-2">
      <article className="rounded-lg border border-app-border bg-app-surface p-5">
        <h2 className="font-semibold">{t(copy.export.recipesTitle)}</h2>
        <p className="mt-2 text-sm text-app-muted-foreground">{t(copy.export.recipesDescription)}</p>
        <button type="button" className="mt-4 min-h-11 rounded border px-4 disabled:opacity-50" onClick={() => void exportRecipeCollection()} disabled={busy}>{t(copy.export.recipes)}</button>
      </article>
      <article className="rounded-lg border border-app-border bg-app-surface p-5">
        <h2 className="font-semibold">{t(copy.export.workspaceTitle)}</h2>
        <p className="mt-2 text-sm text-app-muted-foreground">{t(copy.export.workspaceDescription)}</p>
        <button type="button" className="mt-4 min-h-11 rounded bg-app-primary px-4 font-medium text-app-primary-foreground disabled:opacity-50" onClick={() => void downloadBackup()} disabled={busy}>{busy ? t(copy.export.working) : t(copy.export.workspace)}</button>
      </article>
      <article className="rounded-lg border border-app-border bg-app-surface p-5">
        <h2 className="font-semibold">{t(copy.export.weekTitle)}</h2>
        <p className="mt-2 text-sm text-app-muted-foreground">{t(copy.export.weekDescription)}</p>
        <label className="mt-4 block text-sm font-medium text-app-muted-foreground" htmlFor="pdf-page-size">{t(copy.export.paperSize)}</label>
        <select id="pdf-page-size" aria-label={t(copy.export.pdfPaperSize)} className="mt-2 min-h-11 rounded border border-app-border bg-app-surface px-3" value={pageSize} onChange={(event) => setPageSize(event.target.value)} disabled={busy}><option value="A4">{t(copy.export.a4)}</option><option value="LETTER">{t(copy.export.usLetter)}</option></select>
        <button type="button" className="mt-4 min-h-11 rounded border px-4 disabled:opacity-50" onClick={() => void exportWeek()} disabled={busy}>{t(copy.export.week)}</button>
      </article>
      <article className="rounded-lg border border-app-border bg-app-surface p-5">
        <h2 className="font-semibold">{t(copy.export.groceriesTitle)}</h2>
        <p className="mt-2 text-sm text-app-muted-foreground">{t(copy.export.groceriesDescription)}</p>
        <button type="button" className="mt-4 min-h-11 rounded border px-4 disabled:opacity-50" onClick={() => void exportGroceries()} disabled={busy}>{t(copy.export.groceries)}</button>
      </article>
      <article className="rounded-lg border border-app-border bg-app-surface p-5 md:col-span-2">
        <h2 className="font-semibold">{t(copy.export.recipeTitle)}</h2>
        <p className="mt-2 text-sm text-app-muted-foreground">{t(copy.export.recipeDescription)}</p>
        <div className="mt-4 flex flex-wrap gap-3"><select aria-label={t(copy.export.recipeSelect)} className="min-h-11 rounded border border-app-border bg-app-surface px-3" value={recipeId} onChange={(event) => setRecipeId(event.target.value)} disabled={busy}><option value="">{t(copy.export.chooseRecipe)}</option>{recipes.map((recipe) => <option key={recipe.id} value={recipe.id}>{recipe.name}</option>)}</select>
        <button type="button" className="min-h-11 rounded border px-4 disabled:opacity-50" onClick={() => void exportRecipe()} disabled={busy}>{t(copy.export.recipe)}</button></div>
      </article>
    </div>
    {checkpointId && <section className="rounded-lg border border-app-warning bg-app-surface-muted p-5" aria-labelledby="restore-checkpoint-heading">
      <h2 id="restore-checkpoint-heading" className="font-semibold">{t(copy.checkpoint.title)}</h2>
      {!checkpoint && <><p className="mt-2 text-sm text-app-muted-foreground">{t(copy.checkpoint.summaryPending, { id: checkpointId })}</p><button type="button" className="mt-3 min-h-11 rounded border px-4 disabled:opacity-50" onClick={() => void reviewCheckpoint()} disabled={busy}>{t(copy.checkpoint.review)}</button></>}
      {checkpoint && <>
      <p className="mt-2 text-sm text-app-muted-foreground">{t(checkpoint.planIncluded ? copy.checkpoint.summaryWithPlan : copy.checkpoint.summaryWithoutPlan, { date: checkpoint.createdAt, revision: String(checkpoint.restoreRevision), recipes: checkpoint.recipeCount })}</p>
      <p className="mt-2 text-sm text-app-muted-foreground">{t(copy.checkpoint.scope, { omissions: checkpoint.omissions.join(", ") })}</p>
      <label className="mt-3 flex min-h-11 items-center gap-2 text-sm font-medium"><input type="checkbox" checked={recoveryConfirmed} onChange={(event) => setRecoveryConfirmed(event.target.checked)} disabled={busy} />{t(copy.checkpoint.confirm)}</label>
      <button type="button" className="mt-3 min-h-11 rounded bg-app-danger px-4 font-medium text-app-primary-foreground disabled:opacity-50" onClick={() => void recoverCheckpoint()} disabled={busy || !recoveryConfirmed || !checkpoint.snapshotToken}>{t(copy.checkpoint.recover)}</button>
      </>}
    </section>}
    <section className="rounded-lg border border-app-border bg-app-surface p-5" aria-labelledby="workspace-import-heading">
      <h2 id="workspace-import-heading" tabIndex={-1} className="scroll-mt-20 font-semibold">{t(copy.restore.inspect)}</h2>
      <label className="mt-4 block text-sm font-medium text-app-muted-foreground" htmlFor="workspace-import">{t(copy.restore.chooseFile)}</label>
      <input id="workspace-import" data-testid={selectors.transfer.importInput} className="mt-2 block min-h-11"
        type="file" accept="application/json,.json" onChange={(event) => {
          const file = event.target.files?.[0];
          event.target.value = "";
          void inspectFile(file);
        }} disabled={busy} />
      {preview && <div className="mt-4 rounded border p-4" role={preview.valid ? "status" : "alert"}>
        <p className="font-medium">{preview.valid ? t(copy.restore.staged) : t(copy.restore.invalid)}</p>
        {preview.valid && <>
          <p className="mt-2 text-sm text-app-muted-foreground">
            {preview.kind === "recipes"
              ? t(copy.restore.recipeSummary, {
                format: preview.format, version: preview.schemaVersion, recipes: preview.recipeCount,
                duplicates: preview.duplicateCount, conflicts: preview.conflictCount,
              })
              : t(copy.restore.workspaceSummary, { format: preview.format, version: preview.schemaVersion, records: preview.recordCount })}
          </p>
          {preview.kind === "workspace" && preview.currentCounts && preview.incomingCounts && <>
            <h3 className="mt-3 font-medium">{t(copy.restore.impact)}</h3>
            <div className="mt-2 grid grid-cols-[1fr_auto_auto_1fr] gap-x-3 text-sm">
              <span>{t(copy.restore.recordFamily)}</span>
              <span>{t(copy.restore.current)}</span>
              <span>{t(copy.restore.incoming)}</span>
              <span>{t(copy.restore.action)}</span>
              {RESTORE_FAMILIES.map(([kind, label]) => {
                const declared = preview.declarations?.includes(kind);
                const incoming = preview.incomingCounts?.[kind];
                const action = declared ? incoming === 0 ? copy.restore.clear : copy.restore.replace : copy.restore.preserve;
                return <div key={kind} className="contents">
                  <span>{t(label)}</span>
                  <span>{preview.currentCounts?.[kind] ?? "—"}</span>
                  <span>{declared ? incoming ?? 0 : "—"}</span>
                  <span>{t(action)}</span>
                </div>;
              })}
            </div>
            <p className="mt-2 text-sm text-app-muted-foreground">
              {t(copy.restore.olderBackup, { omissions: preview.omissions.join(", ") || t(copy.restore.noOmissions) })}
            </p>
            {preview.declarations?.includes("cooking_session") && <p className="mt-2 text-sm text-app-muted-foreground">{t(copy.restore.pausedTimers)}</p>}
          </>}
          {preview.kind === "recipes" && <label className="mt-3 block text-sm font-medium text-app-muted-foreground" htmlFor="recipe-conflict-policy">
            {t(copy.restore.conflictPolicy)}
            <select id="recipe-conflict-policy" className="mt-2 block min-h-11 rounded border border-app-border bg-app-surface px-3"
              value={conflictPolicy} onChange={(event) => {
                setConflictPolicy(event.target.value);
                setImportKey(crypto.randomUUID());
              }} disabled={busy}>
              <option value="copy_incoming">{t(copy.restore.copyIncoming)}</option>
              <option value="keep_existing">{t(copy.restore.keepExisting)}</option>
              <option value="replace">{t(copy.restore.replaceRevision)}</option>
            </select>
          </label>}
          <button type="button" className="mt-4 min-h-11 rounded bg-app-primary px-4 font-medium text-app-primary-foreground disabled:opacity-50"
            onClick={() => void restore()} disabled={busy || Boolean(preview.comparisonError) || (preview.kind === "workspace" && !preview.snapshotToken)}>
            {preview.kind === "recipes" ? t(copy.restore.applyRecipes) : t(copy.restore.applyWorkspace)}
          </button>
        </>}
        {preview.comparisonError && <p role="alert" className="mt-2 text-sm text-app-danger">{preview.comparisonError}</p>}
        {preview.omissions.length > 0 && <p className="mt-2 text-sm text-app-muted-foreground">
          {t(copy.restore.omissions, { omissions: preview.omissions.join(", ") })}
        </p>}
        {preview.errors.length > 0 && <ul className="mt-2 list-disc ps-5 text-sm text-app-danger">
          {preview.errors.map((error) => <li key={error}>{error}</li>)}
        </ul>}
      </div>}
      {message && <p className="mt-4 text-sm text-app-muted-foreground" role="status">{message}</p>}
    </section>
    <LegacyImport busy={busy} setBusy={setBusy} saveText={saveText} onApplied={(id, revision) => {
      setWorkspace({ id, revision });
      setPreview(null);
      void listRecipes(id).then((items) => setRecipes(items.map(({ id, name }) => ({ id, name })))).catch((error: unknown) => setMessage(messageFor(error, t(copy.page.refreshRecipesFailed))));
    }} />
  </section>;
}
