import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";
import { ChevronRight, Download } from "lucide-react";
import { addManualShoppingItem, confirmShoppingPurchases, exportGroceriesPDF, getShoppingPreview, setManualShoppingItemRemoved, setShoppingAisles, setShoppingHaveThis, type GroceryPaperSize, type ShoppingLine, type ShoppingPurchaseReview } from "../../api/planning";
import { ensureWorkspace } from "../../api/workspace";
import { consumeInventoryBatchPortion, correctInventoryBatchYield, listInventoryBatches, prepareInventoryBatch, undoInventoryBatchPortion, type InventoryBatch } from "../../api/inventory";
import { listRecipes } from "../../api/recipes";
import { exportGroceriesCSV } from "../../api/portability";
import { getProfile } from "../../api/profile";
import { Link, useSearchParams } from "react-router-dom";
import { Code, ConnectError } from "@connectrpc/connect";
import { isOnline } from "../offline/actualDrafts";
import { ManualGroceries, ManualHistory } from "./ManualGroceries";
import { LeftoverReview } from "./LeftoverReview";
import { RecordedPurchase } from "./RecordedPurchase";
import { ShoppingList, type PurchaseEdit, type ShoppingMode } from "./ShoppingList";
import { PurchaseRecovery, PurchaseReview, ShoppingSummary, TripActions } from "./ShoppingTrip";
import { isOnHand } from "./shoppingLine";
import { useShoppingChecks } from "./useShoppingChecks";
import {
  clearPendingPurchase, hasPurchaseReceipt, immutablePurchase, purchaseContext, readPendingPurchase,
  readPurchaseDraft, storePendingPurchase, storePurchaseDraft, type PendingPurchase, type PurchaseDraft,
} from "./purchaseDraft";
import "./groceries.css";

const compactQuery = "(max-width: 767px)";
const isCompact = () => window.matchMedia(compactQuery).matches;
function subscribeCompact(notify: () => void) {
  const query = window.matchMedia(compactQuery);
  query.addEventListener("change", notify);
  return () => query.removeEventListener("change", notify);
}

function hasRecordedPurchase(preview?: { lines: ShoppingLine[]; latestPurchaseReview?: ShoppingPurchaseReview }) {
  return Boolean(preview?.latestPurchaseReview || preview?.lines.some((line) => line.actualQuantity || line.actualPrice || line.purchaseOmitted));
}

function defaultPurchaseUnit(line: ShoppingLine) {
  return /^(?:\d+(?:\.\d+)?)\s+(.+)$/.exec(line.need)?.[1] ?? "";
}

function isCorrectablePurchaseValidation(err: unknown): boolean {
  if (!(err instanceof ConnectError) || err.code !== Code.InvalidArgument) return false;
  return /^purchase amount for ".+":/.test(err.rawMessage)
    || /^purchase row ".+" requires a positive actual quantity$/.test(err.rawMessage)
    || err.rawMessage === "purchase review rows require unique keys, item ids, and units";
}

export function GroceriesPage() {
  const [params] = useSearchParams();
  const date = params.get("serveDate");
  const slot = params.get("serveSlot");
  const back = params.get("return");
  if (date && slot) return <LeftoverReview key={JSON.stringify([params.get("workspace"), date, slot])} date={date} slot={slot}
    returnPath={back && (back === "/today" || back.startsWith("/today?") || back === "/week" || back.startsWith("/week?") || back === "/week#prepared-shortfall") ? back : "/week?view=time-cost"} />;
  return <ShoppingWorkspace key={JSON.stringify([params.get("fromDate"), params.get("toDate")])} />;
}

function ShoppingWorkspace() {
  const { t } = useTranslation();
  const [searchParams] = useSearchParams();
  const fromDate = searchParams.get("fromDate") ?? undefined;
  const toDate = searchParams.get("toDate") ?? undefined;
  const weekScoped = Boolean(fromDate && toDate);
  const [lines, setLines] = useState<ShoppingLine[]>([]);
  const [aisles, setAisles] = useState<string[]>([]);
  const [manualHistory, setManualHistory] = useState<ShoppingLine[]>([]);
  const [savingManual, setSavingManual] = useState(false);
  const [workspaceId, setWorkspaceId] = useState("");
  const [state, setState] = useState<"loading" | "ready" | "error">("loading");
  const [error, setError] = useState("");
  const [batches, setBatches] = useState<InventoryBatch[]>([]);
  const [planRevision, setPlanRevision] = useState<bigint>(-1n);
  const [exporting, setExporting] = useState(false);
  const [recipes, setRecipes] = useState<Awaited<ReturnType<typeof listRecipes>>>([]);
  const [profile, setProfile] = useState<Awaited<ReturnType<typeof getProfile>>>();
  const [recipeId, setRecipeId] = useState("");
  const [batchAction, setBatchAction] = useState<"idle" | "working">("idle");
  const [yieldEdits, setYieldEdits] = useState<Record<string, string>>({});
  const [portionEdits, setPortionEdits] = useState<Record<string, string>>({});
  const [purchaseDraft, setPurchaseDraft] = useState<PurchaseDraft>();
  const [purchaseDraftStored, setPurchaseDraftStored] = useState(false);
  const [requiresLiveReview, setRequiresLiveReview] = useState(false);
  const [reviewedPurchaseContext, setReviewedPurchaseContext] = useState("");
  const [purchaseReviewNotice, setPurchaseReviewNotice] = useState<"" | typeof strings.groceries.purchaseListUpdated>("");
  const [pendingPurchase, setPendingPurchase] = useState<PendingPurchase>();
  const [pendingPurchaseStored, setPendingPurchaseStored] = useState(false);
  const [receiptCheck, setReceiptCheck] = useState<"unchecked" | "missing" | "conflict">("unchecked");
  const [matchedReceipt, setMatchedReceipt] = useState<ShoppingPurchaseReview>();
  const [purchasePreviewOpen, setPurchasePreviewOpen] = useState(false);
  const [tripConfirmed, setTripConfirmed] = useState(false);
  const [latestReview, setLatestReview] = useState<ShoppingPurchaseReview>();
  const [recoveryApplied, setRecoveryApplied] = useState(false);
  const [shoppingMode, setShoppingMode] = useState<ShoppingMode>(() => {
    try { return localStorage.getItem("nutrition-planner.groceries.mode") === "shop" ? "shop" : "review"; }
    catch { return "review"; }
  });
  const [searchQuery, setSearchQuery] = useState("");
  const [quickPickupKey, setQuickPickupKey] = useState<string>();
  const [pendingPickupFocus, setPendingPickupFocus] = useState<{ key: string; action: "check" | "undo" }>();

  const compact = useSyncExternalStore(subscribeCompact, isCompact, () => false);
  const heading = useRef<HTMLHeadingElement>(null);
  const matchedReceiptSummary = useRef<HTMLElement>(null);
  const workspace = useRef<HTMLDivElement>(null);
  const previousHeading = useRef(strings.groceries.heading as string);
  const purchaseBusy = useRef(false);
  const headingKey = purchasePreviewOpen
    ? pendingPurchase ? strings.groceries.recoveryHeading : strings.groceries.confirmHeading
    : strings.groceries.heading;
  const [pantrySaving, setPantrySaving] = useState<ReadonlySet<string>>(() => new Set());
  const applyCheck = useCallback((key: string, checked: boolean) => {
    setLines((current) => current.map((line) => line.key === key ? { ...line, checked } : line));
  }, []);
  const checks = useShoppingChecks(workspaceId, applyCheck);

  const applyShoppingPreview = useCallback((preview?: Awaited<ReturnType<typeof getShoppingPreview>>) => {
    setLines(preview?.lines ?? []);
    setAisles(preview?.aisleOrder ?? []);
    setManualHistory(preview?.manualHistory ?? []);
    setPlanRevision(preview?.revision ?? -1n);
    setLatestReview(preview?.latestPurchaseReview);
  }, []);

  function changeShoppingMode(mode: ShoppingMode) {
    setShoppingMode(mode);
    if (mode !== "shop") setQuickPickupKey(undefined);
    try { localStorage.setItem("nutrition-planner.groceries.mode", mode); } catch { /* Keep the current view usable without storage. */ }
  }

  useEffect(() => {
    let mounted = true;
    void ensureWorkspace().then(async (workspace) => {
      const savedPendingPurchase = readPendingPurchase(workspace.id);
      const savedDraft = readPurchaseDraft(workspace.id, fromDate, toDate);
      if (mounted && (savedPendingPurchase || savedDraft)) {
        setPendingPurchase(savedPendingPurchase);
        setPendingPurchaseStored(Boolean(savedPendingPurchase));
        setPurchaseDraft(savedDraft);
        setPurchaseDraftStored(Boolean(savedDraft));
        setRequiresLiveReview(Boolean(savedDraft) || !isOnline());
        setPurchasePreviewOpen(true);
        setShoppingMode("review");
        try { localStorage.setItem("nutrition-planner.groceries.mode", "review"); } catch { /* Recovery remains available without mode storage. */ }
      }
      const query = { workspaceId: workspace.id, expectedRevision: -1n, fromDate, toDate };
      async function loadShopping() {
        if (savedPendingPurchase && isOnline()) {
          try {
            const data = await getShoppingPreview({ ...query, purchaseReviewId: savedPendingPurchase.reviewId }, { fresh: true });
            return { data, checkedReceipt: true };
          } catch { /* Preserve the pending confirmation and load any retained shopping list. */ }
        }
        return { data: await getShoppingPreview(query), checkedReceipt: false };
      }
      const [shopping, recipeList, savedBatches, savedProfile] = await Promise.all([
        loadShopping().catch((error: unknown) => ({ error })),
        listRecipes(workspace.id).catch(() => []),
        listInventoryBatches(workspace.id).catch(() => []), getProfile(workspace.id).catch(() => undefined),
      ]);
      if ("error" in shopping && !savedPendingPurchase && !savedDraft) throw shopping.error;
      if (mounted) {
        const recoveredShopping = "data" in shopping ? shopping.data : undefined;
        const receipt = "data" in shopping && shopping.checkedReceipt
          ? (shopping.data.purchaseLookup ? shopping.data.purchaseLookup.receipt : shopping.data.latestPurchaseReview) : undefined;
        const recoveredReceipt = savedPendingPurchase && hasPurchaseReceipt(savedPendingPurchase, receipt);
        const resumeDraft = Boolean(savedDraft && savedDraft.reviewId !== savedPendingPurchase?.reviewId);
        if (recoveredReceipt) {
          setMatchedReceipt(receipt);
          clearPendingPurchase(savedPendingPurchase);
          setPendingPurchase(undefined);
          setPendingPurchaseStored(false);
          if (savedDraft?.reviewId === savedPendingPurchase.reviewId) {
            storePurchaseDraft(workspace.id, fromDate, toDate);
            setPurchaseDraft(undefined);
          }
          setPurchasePreviewOpen(resumeDraft);
        }
        setWorkspaceId(workspace.id);
        applyShoppingPreview(recoveredShopping);
        setTripConfirmed(recoveredReceipt && !resumeDraft && (!receipt?.recoveredAt || hasRecordedPurchase(recoveredShopping))
          || !savedPendingPurchase && !savedDraft && hasRecordedPurchase(recoveredShopping));
        if (!recoveredShopping && "error" in shopping) setError(shopping.error instanceof Error ? shopping.error.message : t(strings.groceries.pendingPreviewError));
        setRecipes(recipeList); setBatches(savedBatches); setProfile(savedProfile); setState("ready");
      }
    }).catch((err: unknown) => { if (mounted) { setError(err instanceof Error ? err.message : t(strings.groceries.loadError)); setState("error"); } });
    return () => { mounted = false; };
  }, [fromDate, toDate, t, applyShoppingPreview]);

  useEffect(() => {
    if (!checks.online) {
      setRequiresLiveReview(true);
      setReviewedPurchaseContext("");
      setPurchaseReviewNotice("");
      setReceiptCheck("unchecked");
    }
  }, [checks.online]);

  useEffect(() => {
    if (previousHeading.current !== headingKey) (matchedReceiptSummary.current ?? heading.current)?.focus();
    previousHeading.current = headingKey;
  }, [headingKey]);

  useEffect(() => {
    if (!pendingPickupFocus) return;
    const targets = [...(workspace.current?.querySelectorAll<HTMLElement>("[data-groceries-focus]") ?? [])]
      .filter((element) => element.dataset.lineKey === pendingPickupFocus.key && element.dataset.groceriesFocus === pendingPickupFocus.action);
    const target = targets.find((element) => element.hasAttribute("data-quick-pickup")) ?? targets[0];
    target?.focus();
    setPendingPickupFocus(undefined);
  }, [lines, pendingPickupFocus]);

  async function toggle(line: ShoppingLine, origin: HTMLElement) {
    const checked = await checks.setChecked(line.key, !line.checked);
    if (shoppingMode !== "shop" || checked === undefined || checked === line.checked) return;
    if (compact) setQuickPickupKey((current) => checked ? line.key : current === line.key ? undefined : current);
    if (document.activeElement === origin || document.activeElement === document.body) {
      setPendingPickupFocus({ key: line.key, action: checked ? "undo" : "check" });
    }
  }

  async function toggleHaveThis(line: ShoppingLine) {
    if (pantrySaving.has(line.key)) return;
    setPantrySaving((current) => new Set(current).add(line.key));
    setError("");
    try {
      const haveThis = await setShoppingHaveThis({ workspaceId, lineKey: line.key, haveThis: !line.haveThis });
      setLines((current) => current.map((item) => item.key === line.key ? { ...item, haveThis } : item));
    } catch {
      setError(t(strings.groceries.pantryError, { item: line.label }));
    } finally {
      setPantrySaving((current) => {
        const next = new Set(current);
        next.delete(line.key);
        return next;
      });
    }
  }

  function purchaseEdit(line: ShoppingLine): PurchaseEdit {
    return purchaseDraft?.rows.find((row) => row.key === line.key) ?? { amount: "", unit: defaultPurchaseUnit(line), price: "", omitted: false };
  }

  function savePurchaseDraft(draft?: PurchaseDraft) {
    setPurchaseDraft(draft?.rows.length ? draft : undefined);
    setPurchaseDraftStored(storePurchaseDraft(workspaceId, fromDate, toDate, draft));
  }

  function editPurchase(line: ShoppingLine, patch: Partial<PurchaseEdit>) {
    if (pendingPurchase) return;
    if (!isOnline()) setRequiresLiveReview(true);
    const row = { ...purchaseEdit(line), ...patch, key: line.key, label: line.label };
    const remaining = purchaseDraft?.rows.filter(({ key }) => key !== line.key) ?? [];
    savePurchaseDraft({
      reviewId: purchaseDraft?.reviewId ?? `shopping-review-${crypto.randomUUID()}`,
      baseRevision: purchaseDraft?.baseRevision ?? planRevision.toString(),
      rows: !row.amount.trim() && !row.price.trim() && !row.omitted && row.unit === defaultPurchaseUnit(line) ? remaining : [...remaining, row],
    });
    setReviewedPurchaseContext("");
  }

  function openPurchaseReview() {
    if (shoppingMode === "shop") changeShoppingMode("review");
    setError("");
    setPurchasePreviewOpen(true);
  }

  async function refreshShopping() {
    const preview = await getShoppingPreview({ workspaceId, expectedRevision: -1n, fromDate, toDate });
    applyShoppingPreview(preview);
    return preview;
  }

  async function freshPurchaseList(purchaseReviewId?: string) {
    if (!isOnline()) return;
    const selected = await ensureWorkspace({ fresh: true });
    if (selected.id !== workspaceId) throw new Error(t(strings.actualDrafts.differentWorkspace));
    const preview = await getShoppingPreview({ workspaceId, expectedRevision: -1n, fromDate, toDate, ...(purchaseReviewId && { purchaseReviewId }) }, { fresh: true });
    if (!isOnline()) return;
    applyShoppingPreview(preview);
    return preview;
  }

  async function reviewCurrentPurchases() {
    if (!purchaseDraft || purchaseBusy.current || batchAction === "working" || !checks.online) return;
    purchaseBusy.current = true;
    setBatchAction("working");
    setError("");
    try {
      const current = await freshPurchaseList();
      if (!current) return;
      setReviewedPurchaseContext(purchaseContext(current.revision, current.lines, purchaseDraft));
      setPurchaseReviewNotice(current.revision.toString() === purchaseDraft.baseRevision ? "" : strings.groceries.purchaseListUpdated);
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : t(strings.actualDrafts.workspaceUnavailable));
    } finally { purchaseBusy.current = false; setBatchAction("idle"); }
  }

  async function saveManual(update: () => Promise<void>) {
    if (savingManual || !checks.online) return false;
    setSavingManual(true);
    setError("");
    try {
      await update();
      await refreshShopping();
      return true;
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : t(strings.manualGroceries.error));
      return false;
    } finally {
      setSavingManual(false);
    }
  }

  function changeManualAvailability(line: ShoppingLine, removed: boolean) {
    void saveManual(async () => {
      await setManualShoppingItemRemoved(workspaceId, line.key, removed);
    });
  }

  async function refreshAfterRecovery() {
    const preview = await refreshShopping();
    setMatchedReceipt(undefined);
    setTripConfirmed((current) => current && hasRecordedPurchase(preview));
    setRecoveryApplied(true);
    heading.current?.focus();
  }

  function finishPurchase(request: PendingPurchase, activePurchase = true) {
    setRecoveryApplied(false);
    const nextDraft = purchaseDraft?.reviewId === request.reviewId ? undefined : purchaseDraft;
    if (!nextDraft) savePurchaseDraft();
    setPendingPurchase(undefined);
    clearPendingPurchase(request);
    setPendingPurchaseStored(false);
    setReceiptCheck("unchecked");
    setRequiresLiveReview(Boolean(nextDraft));
    setReviewedPurchaseContext("");
    setPurchaseReviewNotice("");
    setTripConfirmed(!nextDraft && activePurchase);
    setPurchasePreviewOpen(Boolean(nextDraft));
  }

  async function checkPurchaseReceipt() {
    if (!pendingPurchase || purchaseBusy.current || batchAction === "working" || !isOnline()) return;
    purchaseBusy.current = true;
    setBatchAction("working");
    setError("");
    setReceiptCheck("unchecked");
    try {
      const current = await freshPurchaseList(pendingPurchase.reviewId);
      if (!current) return;
      const receipt = current.purchaseLookup ? current.purchaseLookup.receipt : current.latestPurchaseReview;
      if (hasPurchaseReceipt(pendingPurchase, receipt)) {
        setMatchedReceipt(receipt);
        finishPurchase(pendingPurchase, !receipt?.recoveredAt || hasRecordedPurchase(current));
      } else if (receipt?.reviewId === pendingPurchase.reviewId) {
        setReceiptCheck("conflict");
      } else if (current.purchaseLookup && !receipt) {
        setReceiptCheck("missing");
      } else {
        setError(t(strings.groceries.pendingPreviewError));
      }
    } catch {
      setError(t(strings.groceries.pendingPreviewError));
    } finally {
      purchaseBusy.current = false;
      setBatchAction("idle");
    }
  }

  async function confirmTrip() {
    if (purchaseBusy.current || batchAction === "working" || !isOnline()) return;
    if (pendingPurchase && receiptCheck !== "missing") return;
    if (!pendingPurchase && requiresLiveReview && !reviewedPurchaseContext) return;
    const reviewed = (purchaseDraft?.rows ?? []).flatMap(({ key, amount, unit, price, omitted }) => {
      if (!omitted && !amount.trim()) return [];
      return [{
        lineKey: key, itemId: key.replace(/^ingredient:/, ""),
        amount: omitted ? "" : amount.trim(), unit: unit.trim() || (omitted ? "item" : ""), price: omitted ? "" : price.trim(), omitted,
      }];
    });
    if (!pendingPurchase && (!purchaseDraft || reviewed.length === 0
      || reviewed.some((row) => !row.unit || !lines.some((line) => line.key === row.lineKey)))) return;
    const request = pendingPurchase ?? immutablePurchase(workspaceId, purchaseDraft?.reviewId ?? "", reviewed);
    purchaseBusy.current = true;
    setPurchasePreviewOpen(true);
    setBatchAction("working");
    setError("");
    let submitted = false;
    let commitConfirmed = false;
    try {
      if (!pendingPurchase && requiresLiveReview && purchaseDraft) {
        const current = await freshPurchaseList();
        if (!current) return;
        if (purchaseContext(current.revision, current.lines, purchaseDraft) !== reviewedPurchaseContext) {
          setReviewedPurchaseContext("");
          setPurchaseReviewNotice(strings.groceries.purchaseListUpdated);
          return;
        }
        if (reviewed.some(({ lineKey }) => !current.lines.some((line) => line.key === lineKey))) return;
      }
      if (!isOnline()) return;
      setPendingPurchase(request);
      setReceiptCheck("unchecked");
      const stored = storePendingPurchase(request);
      setPendingPurchaseStored(stored);
      if (stored && purchaseDraft?.reviewId === request.reviewId) storePurchaseDraft(workspaceId, fromDate, toDate);
      submitted = true;
      await confirmShoppingPurchases({ workspaceId: request.workspaceId, reviewId: request.reviewId, lines: request.lines.map((line) => ({ ...line })) });
      commitConfirmed = true;
      await refreshShopping();
      finishPurchase(request);
    } catch (err: unknown) {
      const manualChanged = err instanceof ConnectError && err.code === Code.Aborted && err.rawMessage.startsWith("the manual item changed.");
      if (!commitConfirmed && (isCorrectablePurchaseValidation(err) || manualChanged)) {
        savePurchaseDraft({
          reviewId: `shopping-review-${crypto.randomUUID()}`, baseRevision: planRevision.toString(),
          rows: request.lines.map(({ lineKey, amount, unit, price, omitted, itemId }) => ({
            key: lineKey, label: lines.find((line) => line.key === lineKey)?.label ?? itemId, amount, unit, price, omitted,
          })),
        });
        setPendingPurchase(undefined);
        clearPendingPurchase(request);
        setPendingPurchaseStored(false);
        setReviewedPurchaseContext("");
        if (manualChanged) {
          try { await refreshShopping(); } catch { /* The request was rejected and the user can reload. */ }
        }
        setError(err instanceof Error ? err.message : t(strings.groceries.confirmError));
      } else if (commitConfirmed || !submitted) {
        setError(t(commitConfirmed ? strings.groceries.pendingPreviewError : strings.groceries.confirmError));
      }
    }
    finally { purchaseBusy.current = false; setBatchAction("idle"); }
  }
  async function prepareBatch() {
    const recipe = recipes.find((item) => item.id === recipeId);
    if (!recipe || !recipe.canonicalYield || !recipe.servingUnit) { setError(t(strings.groceries.batchYieldRequired)); return; }
    setBatchAction("working");
    try {
      const prepared = await prepareInventoryBatch({ workspaceId, eventId: `prepare-${crypto.randomUUID()}`, batchId: `batch-${crypto.randomUUID()}`, recipeId: recipe.id, recipeRevision: recipe.revision, yieldAmount: recipe.canonicalYield, unit: recipe.servingUnit, requirements: recipe.ingredients.map((ingredient) => ({ itemId: ingredient.id || ingredient.name, amount: ingredient.amount, unit: ingredient.unit })) });
      setBatches((current) => [prepared, ...current.filter((item) => item.id !== prepared.id)]); setError("");
    } catch (err: unknown) { setError(err instanceof Error ? err.message : t(strings.groceries.prepareBatchError)); }
    finally { setBatchAction("idle"); }
  }
  async function changeSavedBatch(item: InventoryBatch, action: "consume" | "undo") {
    const amount = portionEdits[item.id] ?? "1"; if (!amount) return; setBatchAction("working");
    try {
      const input = { workspaceId, eventId: `${action}-${crypto.randomUUID()}`, batchId: item.id, amount, unit: item.unit, recipeId: item.recipeId };
      const next = action === "consume" ? await consumeInventoryBatchPortion(input) : await undoInventoryBatchPortion(input);
      setBatches((current) => current.map((batch) => batch.id === next.id ? next : batch)); setError("");
    } catch (err: unknown) { setError(err instanceof Error ? err.message : t(action === "consume" ? strings.groceries.consumeBatchError : strings.groceries.undoBatchError)); }
    finally { setBatchAction("idle"); }
  }
  async function correctYield(item: InventoryBatch) {
    const yieldAmount = yieldEdits[item.id]?.trim(); if (!yieldAmount) return;
    setBatchAction("working");
    try {
      const corrected = await correctInventoryBatchYield({ workspaceId, eventId: `yield-correction-${crypto.randomUUID()}`, batchId: item.id, yieldAmount, unit: item.unit });
      setBatches((current) => current.map((batch) => batch.id === corrected.id ? corrected : batch));
      setError("");
    } catch (err: unknown) { setError(err instanceof Error ? err.message : t(strings.groceries.correctYieldError)); }
    finally { setBatchAction("idle"); }
  }
  async function downloadList(format: "csv" | GroceryPaperSize) {
    setExporting(true);
    setError("");
    try {
      const scope = { workspaceId, expectedRevision: planRevision };
      let filename: string;
      let blob: Blob;
      if (format === "csv") {
        const csv = await exportGroceriesCSV(scope);
        filename = csv.filename;
        blob = new Blob([csv.content], { type: "text/csv;charset=utf-8" });
      } else {
        const pdf = await exportGroceriesPDF({ ...scope, fromDate, toDate, pageSize: format });
        filename = pdf.filename;
        blob = new Blob([new Uint8Array(pdf.content).buffer], { type: "application/pdf" });
      }
      const url = URL.createObjectURL(blob);
      try {
        const anchor = document.createElement("a");
        anchor.href = url;
        anchor.download = filename;
        anchor.click();
      } finally {
        URL.revokeObjectURL(url);
      }
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : t(strings.groceries.exportError));
    } finally {
      setExporting(false);
    }
  }

  const displayedLines = lines.map((line) => ({ ...line, checked: checks.queued.get(line.key) ?? line.checked }));
  const contributionCounts = new Map<string, number>();
  for (const line of lines) {
    for (const id of line.sourceRecipeIds) contributionCounts.set(id, (contributionCounts.get(id) ?? 0) + 1);
  }
  const meals = recipes.filter((item) => contributionCounts.has(item.id))
    .sort((left, right) => (contributionCounts.get(right.id) ?? 0) - (contributionCounts.get(left.id) ?? 0));
  const picked = displayedLines.filter((line) => line.checked).length;
  const quickPickup = shoppingMode === "shop" && displayedLines.find((line) => line.checked && line.key === quickPickupKey);
  const remaining = displayedLines.filter((line) => (!line.checked || (Boolean(line.actualQuantity) && !line.manual)) && !isOnHand(line)).length;
  const missingDraftRows = purchaseDraft?.rows.filter(({ key }) => !lines.some((line) => line.key === key)) ?? [];
  const purchaseRows = pendingPurchase
    ? pendingPurchase.lines.map((purchase) => {
      const line = lines.find((item) => item.key === purchase.lineKey);
      return { ...purchase, key: purchase.lineKey, label: line?.label || manualHistory.find((item) => item.key === purchase.lineKey)?.label || purchase.itemId || purchase.lineKey, line };
    })
    : [...displayedLines.map((line) => ({ key: line.key, label: line.label, ...purchaseEdit(line), line })),
      ...missingDraftRows.map((row) => ({ ...row, line: undefined }))];
  const actions = {
    confirmed: tripConfirmed, enabled: lines.length > 0 || Boolean(purchaseDraft) || Boolean(pendingPurchase), reviewing: shoppingMode === "review",
    canPreview: Boolean(purchaseDraft?.rows.some(({ amount, omitted }) => amount.trim() || omitted)),
    pending: Boolean(pendingPurchase),
    onNewTrip: () => { setTripConfirmed(false); setMatchedReceipt(undefined); savePurchaseDraft(); },
    onPreview: openPurchaseReview,
    onShop: () => changeShoppingMode("shop"),
  };

  const kitchenTools = <div className="groceries-kitchen-panels">
    <article className="groceries-ledger-card">
      <h2>{t(strings.groceries.batches)}</h2>
      {batches.length > 0 ? <ul aria-label={t(strings.groceries.batchList)} className="mt-3 divide-y">
        {batches.map((item) => <li key={item.id} className="py-3">
          <p className="font-medium">{t(strings.groceries.batchRevision, { meal: recipes.find((recipe) => recipe.id === item.recipeId)?.name || item.recipeId, revision: item.recipeRevision.toString() })}</p>
          <p>{t(strings.groceries.batchYield, { yield: `${item.yieldAmount} ${item.unit}`, available: `${item.availableAmount} ${item.unit}` })}</p>
          <div className="groceries-ledger-actions">
            <label>{t(strings.groceries.correctYield)}
              <input aria-label={t(strings.groceries.correctBatchYield, { batch: item.id })} inputMode="decimal" value={yieldEdits[item.id] ?? item.yieldAmount}
                onChange={(event) => setYieldEdits((current) => ({ ...current, [item.id]: event.target.value }))} />
            </label>
            <button type="button" className="groceries-quiet-button" disabled={!checks.online || batchAction === "working" || (yieldEdits[item.id] ?? item.yieldAmount) === item.yieldAmount}
              onClick={() => void correctYield(item)}>{t(batchAction === "working" ? strings.groceries.saving : strings.groceries.saveYield)}</button>
            <label>{t(strings.groceries.portionAmount)}
              <input aria-label={t(strings.groceries.batchPortionAmount, { batch: item.id })} inputMode="decimal" value={portionEdits[item.id] ?? "1"}
                onChange={(event) => setPortionEdits((current) => ({ ...current, [item.id]: event.target.value }))} />
            </label>
            <button type="button" className="groceries-quiet-button" disabled={!checks.online || batchAction === "working"}
              onClick={() => void changeSavedBatch(item, "consume")}>{t(strings.groceries.consumePortion, { batch: item.id })}</button>
            <button type="button" className="groceries-quiet-button" disabled={!checks.online || batchAction === "working"}
              onClick={() => void changeSavedBatch(item, "undo")}>{t(strings.groceries.undoPortion, { batch: item.id })}</button>
          </div>
          <p>{t(strings.groceries.portionEffect)}</p>
        </li>)}
      </ul> : <p>{t(strings.groceries.noBatches)}</p>}
    </article>
    <article className="groceries-ledger-card">
      <h2>{t(strings.groceries.equipment)}</h2>
      <p>{t(strings.groceries.equipmentBody)}</p>
      {profile?.appliances.length ? <ul aria-label={t(strings.groceries.selectedEquipment)} className="mt-3 flex flex-wrap gap-2">
        {profile.appliances.map((appliance) => <li key={appliance} className="rounded-full bg-slate-100 px-3 py-1 text-sm">{appliance.split("_").join(" ")}</li>)}
      </ul> : <p>{t(strings.groceries.noEquipment)} <Link className="underline" to="/setup">{t(strings.groceries.chooseEquipment)}</Link></p>}
    </article>
    <article className="groceries-ledger-card">
      <h2>{t(strings.groceries.prepareBatch)}</h2>
      <p>{t(strings.groceries.prepareBatchBody)}</p>
      <div className="groceries-ledger-actions">
        <label>{t(strings.groceries.recipeLabel)}
          <select aria-label={t(strings.groceries.batchRecipe)} value={recipeId} onChange={(event) => setRecipeId(event.target.value)}>
            <option value="">{t(strings.groceries.chooseRecipe)}</option>
            {recipes.map((recipe) => <option key={recipe.id} value={recipe.id}>{recipe.name}</option>)}
          </select>
        </label>
        <button type="button" className="groceries-quiet-button" onClick={() => void prepareBatch()} disabled={!recipeId || !checks.online || batchAction === "working"}>
          {t(batchAction === "working" ? strings.groceries.working : strings.groceries.prepareBatch)}
        </button>
      </div>
    </article>
  </div>;

  return <section aria-labelledby="groceries-heading" className="groceries-page flex flex-col">
    <header className="groceries-heading">
      <div><h1 id="groceries-heading" ref={heading} tabIndex={-1}>{t(headingKey)}</h1>
        <p>{weekScoped ? t(strings.groceries.weekScope, { from: fromDate, to: toDate }) : t(strings.groceries.selectionScope)}</p></div>
      {!purchasePreviewOpen && <div className="groceries-heading-links">
        <Link to="/kitchen">{t(strings.groceries.kitchen)} <ChevronRight size={16} aria-hidden="true" /></Link>
        {state === "ready" && <details className="groceries-exports">
          <summary className="groceries-quiet-button"><Download size={16} aria-hidden="true" /> {t(exporting ? strings.groceries.exporting : strings.groceries.export)}</summary>
          <div>
            <button type="button" onClick={() => void downloadList("A4")} disabled={exporting || !checks.online}>{t(strings.groceries.pdfA4)}</button>
            <button type="button" onClick={() => void downloadList("LETTER")} disabled={exporting || !checks.online}>{t(strings.groceries.pdfLetter)}</button>
            <button type="button" onClick={() => void downloadList("csv")} disabled={exporting || !checks.online}>{t(weekScoped ? strings.groceries.csvAll : strings.groceries.csv)}</button>
          </div>
        </details>}
      </div>}
    </header>
    {state === "loading" && <p role="status" className="groceries-feedback">{t(strings.groceries.loading)}</p>}
    {(state === "error" || error) && <p role="alert" className="groceries-feedback groceries-feedback-error">{error || t(strings.groceries.loadError)}</p>}
    {recoveryApplied && !purchasePreviewOpen && <p className="groceries-feedback" role="status">{t(strings.groceries.recoveryApplied)}</p>}
    {!purchasePreviewOpen && !checks.online && purchaseDraft && <p className="groceries-feedback" role="status">{t(purchaseDraftStored ? strings.actualDrafts.savedOnDevice : strings.actualDrafts.saveFailed)}</p>}
    {state === "ready" && purchasePreviewOpen && (pendingPurchase ? <PurchaseRecovery
      rows={purchaseRows} working={batchAction === "working"} online={checks.online} receiptCheck={receiptCheck}
      stored={pendingPurchaseStored} onLookup={() => void checkPurchaseReceipt()} onRetry={() => void confirmTrip()}
      onBack={() => { setError(""); setReceiptCheck("unchecked"); setPurchasePreviewOpen(false); }}
    /> : <PurchaseReview rows={purchaseRows} working={batchAction === "working"} online={checks.online}
      draftText={purchaseDraft ? t(purchaseDraftStored ? strings.actualDrafts.savedOnDevice : strings.actualDrafts.saveFailed) : undefined}
      requiresLiveReview={requiresLiveReview && !reviewedPurchaseContext}
      draftConflict={(!requiresLiveReview || Boolean(reviewedPurchaseContext)) && missingDraftRows.some(({ amount, omitted }) => amount.trim() || omitted)}
      updatedList={purchaseReviewNotice ? t(purchaseReviewNotice) : undefined}
      onReview={() => void reviewCurrentPurchases()}
      onDiscard={() => { savePurchaseDraft(); setReviewedPurchaseContext(""); setPurchaseReviewNotice(""); setError(""); setPurchasePreviewOpen(false); }}
      onRemoveDraftLine={(key) => {
        if (purchaseDraft) savePurchaseDraft({ ...purchaseDraft, rows: purchaseDraft.rows.filter((row) => row.key !== key) });
        setReviewedPurchaseContext("");
      }}
      onEdit={editPurchase} onBack={() => { setError(""); setPurchasePreviewOpen(false); }} onConfirm={() => void confirmTrip()} />)}
    {state === "ready" && !purchasePreviewOpen && <div className="groceries-workspace" ref={workspace}>
      <div className="groceries-toolbar">
        <div className="groceries-modebar" role="group" aria-label={t(strings.groceries.mode)}>
          <button type="button" aria-pressed={shoppingMode === "review"} onClick={() => changeShoppingMode("review")}>{t(strings.groceries.review)}</button>
          <button type="button" aria-pressed={shoppingMode === "shop"} onClick={() => changeShoppingMode("shop")}>{t(strings.groceries.shop)}</button>
        </div>
        <p className="groceries-progress" aria-live="polite">{t(strings.groceries.progress, { remaining, picked })}</p>
      </div>
      {aisles.length > 0 && <ManualGroceries aisles={aisles} disabled={!checks.online || savingManual}
        onAdd={(item) => saveManual(() => addManualShoppingItem(workspaceId, item))}
        onOrder={(aisleOrder) => saveManual(() => setShoppingAisles(workspaceId, { aisleOrder }))} />}
      {checks.queued.size > 0 && <div className="groceries-feedback" role="status">{t(checks.queued.size === 1 ? strings.groceries.queueStatusOne : strings.groceries.queueStatus, { count: checks.queued.size, syncStatus: t(checks.online ? strings.groceries.queueWaiting : strings.groceries.queueSaved) })}
        {checks.online && checks.error && <button className="groceries-text-button" type="button" onClick={() => void checks.sync()}>{t(strings.groceries.queueRetry)}</button>}
      </div>}
      {checks.error && <p className="groceries-feedback groceries-feedback-error" role="alert">{t(checks.error)}</p>}
      {shoppingMode === "review" && matchedReceipt && matchedReceipt.reviewId !== latestReview?.reviewId &&
        <RecordedPurchase key={`earlier:${matchedReceipt.reviewId}`} review={matchedReceipt} labels={new Map(lines.map((line) => [line.key, line.label]))}
          workspaceId={workspaceId} online={checks.online} onRecovered={refreshAfterRecovery} summaryRef={matchedReceiptSummary} initiallyOpen historical />}
      {shoppingMode === "review" && latestReview &&
        <RecordedPurchase key={latestReview.reviewId} review={latestReview} labels={new Map(lines.map((line) => [line.key, line.label]))}
          workspaceId={workspaceId} online={checks.online} onRecovered={refreshAfterRecovery} initiallyOpen={matchedReceipt?.reviewId === latestReview.reviewId}
          summaryRef={matchedReceipt?.reviewId === latestReview.reviewId ? matchedReceiptSummary : undefined} />}
      <div className="groceries-columns">
        <ShoppingList mode={shoppingMode} lines={displayedLines} query={searchQuery} setQuery={setSearchQuery} saving={checks.saving}
          pantrySaving={pantrySaving} online={checks.online} onCheck={(line, origin) => void toggle(line, origin)} onPantry={(line) => void toggleHaveThis(line)}
          purchaseFor={purchaseEdit} onEdit={editPurchase} purchaseLocked={tripConfirmed || Boolean(pendingPurchase) || batchAction === "working"} aisleOrder={aisles} manualSaving={savingManual}
          onAisle={(line, aisle) => void saveManual(() => setShoppingAisles(workspaceId, { lineKey: line.key, aisle }))}
          onRemove={(line) => changeManualAvailability(line, true)} quickPickupKey={quickPickup ? quickPickup.key : undefined} />
        <ShoppingSummary meals={meals} lines={lines} actions={actions} compact={compact} />
        {compact && <div className="groceries-phone-actions">
          <TripActions {...actions} />
          {quickPickup && <button type="button" className="groceries-quiet-button groceries-quick-undo" data-quick-pickup
            data-groceries-focus="undo" data-line-key={quickPickup.key} aria-disabled={checks.saving.has(quickPickup.key)}
            aria-label={t(strings.groceries.undoLabel, { item: quickPickup.label })}
            onClick={(event) => void toggle(quickPickup, event.currentTarget)}>{t(strings.groceries.undo)}</button>}
        </div>}
      </div>
      {shoppingMode === "review" && <ManualHistory lines={manualHistory} disabled={savingManual || !checks.online}
        onRestore={(line) => changeManualAvailability(line, false)} />}
    </div>}

    {state === "ready" && !purchasePreviewOpen && (compact || shoppingMode === "shop"
      ? <details className="groceries-kitchen-tools"><summary>{t(strings.groceries.kitchenTools)}</summary>{kitchenTools}</details>
      : kitchenTools)}
  </section>;
}
