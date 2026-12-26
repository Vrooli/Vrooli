import { useEffect, useMemo, useRef, useState } from "react";
import { create } from "@bufbuild/protobuf";
import { RecipeIngredientSchema, RecipeMethodSchema, type Recipe } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import { Link, useLocation, useNavigate, useSearchParams } from "react-router-dom";
import { CollectionPage } from "@vrooli/react-component-library/CollectionPage/1";
import { Container } from "@vrooli/react-component-library/Container/1";
import { SearchInput } from "@vrooli/react-component-library/SearchInput/1";
import { Menu, MenuContent, MenuItem, MenuTrigger } from "@vrooli/react-component-library/Menu/2";
import { mealTime, mealTimes, recipeTimes, useMealWeek } from "./mealWeek";
import { FavoriteMeals } from "./FavoriteMeals";
import "./plates.css";
import { Ellipsis, Heart } from "lucide-react";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { createRecipe, listRecipes, setRecipeFavorite, setRecipeArchived, updateRecipe } from "../../api/recipes";
import { Plate } from "../../nooch/Plate";
import { ensureWorkspace } from "../../api/workspace";
import { exportRecipePDF } from "../../api/portability";
import { reviewRoutine, type RoutineCaptureReview } from "./routineCapture";
import { mealSlotLabel } from "./mealSlot";
import type { TFunction } from "i18next";
import { getCaptureCapabilities } from "../../api/capture";
import { listCatalogRevisions, type CatalogRevision } from "../../api/catalog";
import { AssistedCapture } from "./AssistedCapture";
import { FoodSourceCapture } from "./FoodSourceCapture";
import { IngredientEditor } from "./IngredientEditor";
import { SourceImport, type SelectedImport } from "./SourceImport";
import { forgetMealImport } from "./sourceImportState";
import { MealMediaFrame } from "../media/mealMedia";
import { CaptureMethodReview } from "./CaptureMethodReview";
import { ComposeMeal } from "./ComposeMeal";
import { isValidYield } from "../recipe/methodGraph";
import "./capture.css";

const mealFilters = [
  ["all", strings.meals.filterAll],
  ["breakfast", strings.meals.firstMeal],
  ["lunch", strings.setupWizard.mealLabels.lunch],
  ["snack", strings.setupWizard.mealLabels.snack],
  ["dinner", strings.setupWizard.mealLabels.dinner],
  ["drafts", strings.meals.filterDrafts],
  ["favorites", strings.explore.filter.favorites],
  ["archived", strings.meals.filterArchived],
] as const;

function recipeStatus(t: TFunction, { archived, status }: Recipe) {
  if (archived) return t(strings.meals.archivedStatus);
  if (!status || status === "draft") return t(strings.meals.draftStatus);
  if (status === "ready" || status === "archived") return t(strings.meals.readyStatus);
  return status.replace(/_/g, " ");
}

function routineQuestion(t: TFunction, question: RoutineCaptureReview["questions"][number]) {
  if (question.kind === "quantity") return t(strings.meals.routineQuantityQuestion, { slot: mealSlotLabel(t, question.slot) });
  return t(question.kind === "duplicate" ? strings.meals.routineDuplicateQuestion : strings.meals.routineSupplementQuestion);
}

function ingredientFromSource(line: string) {
  const match = /^(\d+(?:\.\d+)?)\s*(kg|g|mg|ml|l|tsp|tbsp|cups?|oz|lbs?)\s+(.+)$/i.exec(line);
  const id = crypto.randomUUID();
  const amount = match?.[1];
  const unit = match?.[2]?.toLowerCase();
  const name = match?.[3];
  // A second quantity may describe a range, alternative, or addition.
  const continuesAmount = name && /^(?:(?:and|or|plus|to)\s+|[+/–—−-]\s*)[\p{N}.,]/iu.test(name);
  return create(RecipeIngredientSchema, amount && unit && name && !continuesAmount ? {
    id, name, amount, unit: unit === "ml" ? "mL" : unit === "l" ? "L" : unit,
  } : { id, name: line });
}

export function MealsPage() {
  const { t } = useTranslation();
  const { hash, pathname, search } = useLocation();
  const navigate = useNavigate();
  const captureRoute = { pathname, search, hash: "#meal-name" };
  const [searchParams, setSearchParams] = useSearchParams();
  const composing = searchParams.get("compose") === "1";
  const capturingRoutine = searchParams.get("routine") === "1";
  const query = searchParams.get("q") ?? "";
  const requestedFilter = searchParams.get("status");
  const selectedId = searchParams.get("selected");
  const statusFilter = mealFilters.find(([value]) => value === requestedFilter)?.[0] ?? "all";
  const recipeParams = new URLSearchParams();
  const requestedWorkspace = searchParams.get("workspace");
  if (requestedWorkspace) recipeParams.set("workspace", requestedWorkspace);
  if (searchParams.size) recipeParams.set("return", `/meals?${searchParams}`);
  const recipeContext = recipeParams.size ? `?${recipeParams}` : "";
  const collectionParams = new URLSearchParams(searchParams);
  collectionParams.delete("compose");
  collectionParams.delete("routine");
  const collectionRoute = { pathname, search: collectionParams.size ? `?${collectionParams}` : "" };
  const composerParams = new URLSearchParams(collectionParams);
  composerParams.set("compose", "1");
  const composerRoute = { pathname, search: `?${composerParams}` };
  const [recipes, setRecipes] = useState<Recipe[]>([]);
  const [name, setName] = useState("");
  const [notes, setNotes] = useState("");
  const [sourceUrl, setSourceUrl] = useState("");
  const [state, setState] = useState<"loading" | "ready" | "saving" | "saved" | "error">("loading");
  const [error, setError] = useState("");
  const [captureError, setCaptureError] = useState("");
  const [workspaceId, setWorkspaceId] = useState("");
  const [editingRecipe, setEditingRecipe] = useState<Recipe | undefined>();
  const [methods, setMethods] = useState<Recipe["methods"]>([]);
  const [exportingId, setExportingId] = useState("");
  const [changingArchiveId, setChangingArchiveId] = useState("");
  const [archiveNotice, setArchiveNotice] = useState("");
  const [archiveError, setArchiveError] = useState("");
  const [routineText, setRoutineText] = useState("");
  const [routineReview, setRoutineReview] = useState<RoutineCaptureReview>();
  const [routineSaving, setRoutineSaving] = useState(false);
  const [routineSaved, setRoutineSaved] = useState<Recipe[]>([]);
  const [routineError, setRoutineError] = useState("");
  const [ingredients, setIngredients] = useState<Recipe["ingredients"]>([]);
  const [canonicalYield, setCanonicalYield] = useState("");
  const [catalog, setCatalog] = useState<CatalogRevision[]>([]);
  const [capabilities, setCapabilities] = useState({ assistance: false, nutrition: false });
  const [assistedSource, setAssistedSource] = useState("");
  const [failedExtraction, setFailedExtraction] = useState<{ source: string; message: string }>();
  const [correctingSource, setCorrectingSource] = useState(false);
  const failedExtractionSource = failedExtraction?.source;
  const [importedSource, setImportedSource] = useState<SelectedImport>();
  const [captureVersion, setCaptureVersion] = useState(0);
  const draftSaveKey = useRef<string>();
  const routineSaveKeys = useRef(new Map<string, { key: string; storageKey?: string }>());
  const routineSaveInFlight = useRef(false);
  const captureHeading = useRef<HTMLHeadingElement>(null);
  const collectionHeading = useRef<HTMLHeadingElement>(null);
  const returnToCollection = useRef(false);
  const routineWasOpen = useRef(capturingRoutine);
  const collectionScrollBeforeRoutine = useRef<number>();
  const notesInput = useRef<HTMLTextAreaElement>(null);
  const savedNotice = useRef<HTMLDivElement>(null);
  const savedCardHeading = useRef<HTMLHeadingElement>(null);
  const focusedSelection = useRef<string>();
  const savedRecipe = recipes.find((recipe) => recipe.id === selectedId && !recipe.archived);
  const focusedCapture = Boolean(editingRecipe) || hash === "#meal-name";
  const editingDraft = editingRecipe?.revision === 0n;

  useEffect(() => {
    if (hash !== "#meal-name" || !workspaceId) return;
    const scrollRegion = captureHeading.current?.closest("main");
    if (scrollRegion) scrollRegion.scrollTop = 0;
    document.getElementById("meal-name")?.focus({ preventScroll: true });
  }, [hash, workspaceId]);

  useEffect(() => {
    if (editingRecipe) captureHeading.current?.focus();
  }, [editingRecipe]);

  useEffect(() => {
    if (correctingSource) notesInput.current?.focus();
  }, [correctingSource]);

  useEffect(() => {
    const wasOpen = routineWasOpen.current;
    routineWasOpen.current = capturingRoutine;
    if (!wasOpen || capturingRoutine) return;
    const frame = requestAnimationFrame(() => {
      const heading = collectionHeading.current;
      const scrollRegion = heading?.closest("main");
      if (scrollRegion && collectionScrollBeforeRoutine.current !== undefined) {
        scrollRegion.scrollTop = collectionScrollBeforeRoutine.current;
      }
      heading?.focus({ preventScroll: true });
      collectionScrollBeforeRoutine.current = undefined;
    });
    return () => cancelAnimationFrame(frame);
  }, [capturingRoutine]);

  useEffect(() => {
    if (focusedCapture) return;
    if (returnToCollection.current) {
      returnToCollection.current = false;
      collectionHeading.current?.focus();
      return;
    }
    if (!savedRecipe || focusedSelection.current === savedRecipe.id) return;
    focusedSelection.current = savedRecipe.id;
    const main = savedNotice.current?.closest("main");
    if (main) main.scrollTop = 0;
    (savedCardHeading.current ?? savedNotice.current)?.focus({ preventScroll: true });
  }, [savedRecipe, focusedCapture]);

  function updateCollectionParameter(key: "q" | "status", value: string) {
    // Keep the controlled search input in step with keystrokes in the data router.
    setSearchParams((current) => {
      const updated = new URLSearchParams(current);
      if (value) updated.set(key, value);
      else updated.delete(key);
      return updated;
    }, { replace: true, flushSync: true });
  }

  const requiredIngredients = useMemo(() => new Set(
    methods.flatMap((method) => method.steps.flatMap((step) =>
      [...step.inputs, ...step.allocations.map((allocation) => allocation.ingredientId)],
    )),
  ), [methods]);

  useEffect(() => {
    draftSaveKey.current = undefined;
  }, [name, notes, sourceUrl, ingredients, methods, canonicalYield, editingRecipe, assistedSource, failedExtractionSource, importedSource]);

  const week = useMealWeek(workspaceId);
  const [pickingFavorite, setPickingFavorite] = useState(false);
  const pickerHint = useRef<HTMLParagraphElement>(null);
  const times = useMemo(() => new Map(recipes.map((recipe) =>
    [recipe.id, recipeTimes(recipe, week.schedule?.get(recipe.id))])), [recipes, week.schedule]);
  const filteredRecipes = useMemo(() => {
    const slot = mealTime(statusFilter);
    const needle = query.trim().toLocaleLowerCase();
    return recipes.filter((recipe) => {
      const matchesQuery = !needle || [recipe.name, recipe.notes, recipe.originalText, recipe.sourceUrl,
        ...recipe.ingredients.map((ingredient) => ingredient.name), ...recipe.groups]
        .some((value) => value.toLocaleLowerCase().includes(needle));
      const matchesStatus = statusFilter === "archived" ? recipe.archived : !recipe.archived && (
        slot ? times.get(recipe.id)?.has(slot) : statusFilter === "all" || (statusFilter === "favorites" ? recipe.favorite : !recipe.status || recipe.status === "draft"));
      return matchesQuery && matchesStatus;
    });
  }, [recipes, query, statusFilter, times]);

  const activeRecipes = recipes.filter((recipe) => !recipe.archived);
  const plannedCount = activeRecipes.filter((recipe) => week.schedule?.has(recipe.id)).length;
  const showUsuals = !query && statusFilter === "all" && activeRecipes.some((recipe) => recipe.revision > 0n);
  const usuals = activeRecipes.filter((recipe) => recipe.revision > 0n &&
    (recipe.favorite || (week.schedule?.get(recipe.id)?.count ?? 0) > 1));
  const groups = [...mealTimes, "other" as const].map((slot) => ({
    slot,
    recipes: filteredRecipes.filter((recipe) => {
      const preferred = mealTime(statusFilter) ?? times.get(recipe.id)?.values().next().value ?? "other";
      return preferred === slot;
    }),
  })).filter((group) => group.recipes.length);
  const canFavorite = activeRecipes.some((recipe) => recipe.revision > 0n && !recipe.favorite);
  function startPickingFavorite() {
    setPickingFavorite(true);
    requestAnimationFrame(() => pickerHint.current?.focus());
  }

  const [favoriteBusy, setFavoriteBusy] = useState("");
  const [favoriteError, setFavoriteError] = useState(false);

  async function changeFavorite(recipe: Recipe) {
    setFavoriteBusy(recipe.id);
    setFavoriteError(false);
    try {
      const favorite = await setRecipeFavorite(workspaceId, recipe.id, !recipe.favorite);
      setRecipes((items) => items.map((item) => item.id === recipe.id ? { ...item, favorite } : item));
      if (favorite) setPickingFavorite(false);
    } catch {
      setFavoriteError(true);
    } finally {
      setFavoriteBusy("");
    }
  }

  async function changeArchive(recipe: Recipe) {
    setChangingArchiveId(recipe.id);
    setArchiveNotice("");
    setArchiveError("");
    try {
      const updated = await setRecipeArchived(workspaceId, recipe, !recipe.archived);
      setRecipes((current) => current.map((item) => item.id === updated.id ? updated : item));
      setArchiveNotice(t(updated.archived ? strings.meals.archiveSuccess : strings.meals.restoreSuccess, { name: updated.name }));
      if (selectedId === updated.id) {
        const next = new URLSearchParams(searchParams);
        next.delete("selected");
        setSearchParams(next, { replace: true });
      }
      collectionHeading.current?.focus();
    } catch {
      setArchiveError(t(strings.meals.archiveError));
    } finally {
      setChangingArchiveId("");
    }
  }

  useEffect(() => {
    let mounted = true;
    void ensureWorkspace().then((workspace) => listRecipes(workspace.id).then((items) => {
      if (mounted) { setWorkspaceId(workspace.id); setRecipes(items); setState("ready"); }
    })).catch((err: unknown) => {
      if (mounted) { setError(err instanceof Error ? err.message : t(strings.meals.loadFailed)); setState("error"); }
    });
    return () => { mounted = false; };
  }, [t]);

  useEffect(() => {
    if (!workspaceId || (!focusedCapture && !composing)) return;
    const request = new AbortController();
    void getCaptureCapabilities(workspaceId, request.signal).then((status) => {
      if (!request.signal.aborted) setCapabilities({
        assistance: status.assistance?.state === "configured",
        nutrition: status.nutrition?.state === "configured",
      });
    }).catch(() => {});
    void listCatalogRevisions(workspaceId).then((items) => {
      if (!request.signal.aborted) setCatalog((current) => [
        ...current,
        ...items.filter((item) => !current.some((food) => food.id === item.id && food.revision === item.revision)),
      ]);
    }).catch(() => {});
    return () => request.abort();
  }, [workspaceId, focusedCapture, composing]);

  function clearDraft() {
    setEditingRecipe(undefined);
    setMethods([]);
    setName("");
    setNotes("");
    setSourceUrl("");
    setCanonicalYield("");
    setIngredients([]);
    setAssistedSource("");
    setFailedExtraction(undefined);
    setCorrectingSource(false);
    setImportedSource(undefined);
    setCaptureError("");
  }

  function applyProposal(title: string, lines: string[]) {
    addProposedIngredients(title, lines);
    setAssistedSource(notes);
  }

  function addProposedIngredients(title: string, lines: string[]) {
    if (title) setName(title);
    setIngredients((current) => {
      const added = lines.map(ingredientFromSource).filter((candidate) => !current.some((ingredient) =>
        ingredient.name === candidate.name && ingredient.amount === candidate.amount && ingredient.unit === candidate.unit,
      ));
      return [...current, ...added];
    });
  }

  function applyImport(selection: SelectedImport) {
    addProposedIngredients(selection.title, selection.ingredients);
    if (selection.source.sourceKind === "url" && !sourceUrl.trim()) setSourceUrl(selection.source.sourceName);
    setImportedSource(selection);
  }

  function openEditor(recipe: Recipe) {
    setEditingRecipe(recipe);
    setMethods(recipe.methods);
    setName(recipe.name);
    setNotes(recipe.notes || "");
    setSourceUrl(recipe.sourceUrl || "");
    setCanonicalYield(recipe.canonicalYield || "");
    setIngredients(recipe.ingredients);
    setAssistedSource("");
    setFailedExtraction(undefined);
    setCorrectingSource(false);
    setImportedSource(undefined);
    setState("ready");
    setCaptureError("");
  }

  function closeCapture() {
    setCaptureVersion((current) => current + 1);
    clearDraft();
  }

  function cancelCapture() {
    returnToCollection.current = true;
    closeCapture();
    if (hash === "#meal-name") void navigate({ pathname, search }, { replace: true });
  }

  async function save(publishDraft = false) {
    const title = name.trim() || (/^https?:\/\//i.test(sourceUrl.trim()) ? t(strings.capture.sourceImport.untitledRecipe) : "");
    if (!title) { setCaptureError(t(strings.meals.nameRequired)); return; }
    if (ingredients.some((ingredient) => !ingredient.name.trim())) {
      setCaptureError(t(strings.capture.nameEveryIngredient));
      return;
    }
    if (!workspaceId) { setCaptureError(t(strings.meals.workspaceLoading)); return; }
    setState("saving");
    setCaptureError("");
    try {
      const item = {
        workspaceId, name: title, notes, sourceUrl: sourceUrl.trim(), canonicalYield: canonicalYield.trim(),
        ingredients: ingredients.map((ingredient) => ({
          ...ingredient, name: ingredient.name.trim(), amount: ingredient.amount.trim(), unit: ingredient.unit.trim(),
        })),
      };
      draftSaveKey.current ??= crypto.randomUUID();
      const recipe = editingRecipe
        ? await updateRecipe({
          ...item, id: editingRecipe.id, expectedRevision: editingRecipe.revision,
          originalText: editingRecipe.originalText, sourceType: editingRecipe.sourceType,
          methods: methods.map((method) => ({
            ...method, name: method.name.trim(), maxBatchServings: method.maxBatchServings.trim(),
            steps: method.steps.map((step) => ({
              ...step, title: step.title.trim(), instruction: step.instruction.trim(),
              outputs: step.outputs.map((output) => output.trim()).filter(Boolean),
              inputs: step.inputs.map((id) => id.trim()),
              allocations: step.allocations.map((allocation) => ({ ...allocation, amount: allocation.amount.trim() })),
            })),
          })),
          groups: editingRecipe.groups, requiredAppliances: editingRecipe.requiredAppliances,
          allergenEvidence: editingRecipe.allergenEvidence, servingUnit: editingRecipe.servingUnit,
          ...(editingDraft && {
            draftUpdatedAt: editingRecipe.updatedAt, publishDraft,
            idempotencyKey: `${draftSaveKey.current}:${publishDraft ? "publish" : "draft"}`,
          }),
        })
        : await createRecipe({
          ...item,
          saveDraft: true,
          originalText: importedSource?.source.originalText || failedExtractionSource || assistedSource || notes,
          sourceType: importedSource?.source.sourceKind || (assistedSource ? "local_assisted" : sourceUrl ? "url" : "manual"),
          ...(importedSource?.instructions.length ? { methods: [create(RecipeMethodSchema, {
            id: "imported-method", name: t(strings.capture.sourceImport.importedMethod),
            steps: importedSource.instructions.map((instruction, index) => ({
              id: `imported-step-${index + 1}`, instruction,
              dependsOn: index === 0 ? [] : [`imported-step-${index}`],
            })),
          })] } : {}),
          idempotencyKey: draftSaveKey.current,
        });
      setRecipes((current) => editingRecipe ? current.map((item) => item.id === recipe.id ? recipe : item) : [recipe, ...current]);
      if (importedSource) forgetMealImport(workspaceId);
      closeCapture();
      focusedSelection.current = undefined;
      const returned = new URLSearchParams(search);
      returned.set("selected", recipe.id);
      void navigate({ pathname, search: `?${returned}` }, { replace: true, flushSync: true });
      setState("saved");
    } catch (err: unknown) {
      setCaptureError(err instanceof Error ? err.message : t(strings.meals.saveFailed));
      setState("ready");
    }
  }

  async function downloadPDF(recipe: Recipe) {
    setExportingId(recipe.id); setError("");
    try {
      const result = await exportRecipePDF({ workspaceId, recipeId: recipe.id });
      const bytes = new Uint8Array(result.content);
      const url = URL.createObjectURL(new Blob([bytes.buffer], { type: "application/pdf" }));
      const anchor = document.createElement("a"); anchor.href = url; anchor.download = result.filename; anchor.click(); URL.revokeObjectURL(url);
    } catch (err: unknown) { setError(err instanceof Error ? err.message : t(strings.recipe.exportError)); }
    finally { setExportingId(""); }
  }

  async function saveRoutineDrafts() {
    if (!routineReview || !workspaceId || !routineReview.meals.length || routineSaveInFlight.current) return;
    routineSaveInFlight.current = true;
    setRoutineSaving(true); setRoutineError(""); setRoutineSaved([]);
    try {
      const created: Recipe[] = [];
      for (const meal of routineReview.meals) {
        const request = JSON.stringify([workspaceId, meal.id, meal.name, routineReview.sourceText]);
        let savedKey = routineSaveKeys.current.get(request);
        if (!savedKey) {
          let storageKey: string | undefined;
          let storedKey: string | null = null;
          try {
            const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(request));
            storageKey = `nooch:routine-save:${Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("")}`;
            storedKey = sessionStorage.getItem(storageKey);
          } catch {
            // Storage or Web Crypto may be unavailable; retries still work while this page is open.
          }
          savedKey = { key: storedKey || crypto.randomUUID(), storageKey };
          routineSaveKeys.current.set(request, savedKey);
          if (storageKey) {
            try { sessionStorage.setItem(storageKey, savedKey.key); } catch { /* Storage is optional. */ }
          }
        }
        created.push(await createRecipe({
          workspaceId,
          name: meal.name,
          notes: routineReview.sourceText,
          originalText: routineReview.sourceText,
          sourceType: "manual",
          idempotencyKey: savedKey.key,
        }));
      }
      const refreshed = await listRecipes(workspaceId);
      setRecipes(refreshed);
      setRoutineSaved(created);
      for (const savedKey of routineSaveKeys.current.values()) {
        if (savedKey.storageKey) {
          try { sessionStorage.removeItem(savedKey.storageKey); } catch { /* Storage is optional. */ }
        }
      }
      routineSaveKeys.current.clear();
      setState("saved");
    } catch (err: unknown) {
      setRoutineError(err instanceof Error ? err.message : t(strings.meals.routineSaveFailed));
    } finally { routineSaveInFlight.current = false; setRoutineSaving(false); }
  }

  const originalSource = editingRecipe?.originalText || importedSource?.source.originalText || failedExtractionSource || assistedSource;
  const showOriginal = Boolean(originalSource && (editingRecipe || failedExtraction || originalSource !== notes));
  const saving = state === "saving";
  const savedOutsideFilter = savedRecipe && !filteredRecipes.some((item) => item.id === savedRecipe.id);
  const savedAsDraft = savedRecipe?.revision === 0n || savedRecipe?.status === "draft";
  const invalidYield = Boolean(canonicalYield.trim()) && !isValidYield(canonicalYield.trim());
  const readyToPublish = isValidYield(canonicalYield.trim()) && methods.length > 0 && methods.every((method) =>
    (method.steps.length > 0 || method.preparationMode === "ready_to_eat") && method.steps.every((step) => step.instruction.trim()));
  const captureActions = <>
    {captureError && <p role="alert" className="capture-notice capture-notice-error">{captureError}</p>}
    <div className="meals-capture-actions capture-save">
      {editingDraft && readyToPublish && <button type="button" className="capture-publish" disabled={saving} onClick={(event) => {
        if (event.currentTarget.form?.reportValidity()) void save(true);
      }}>{t(strings.capture.publishRevision, { revision: 1 })}</button>}
      <button type="submit" className={editingDraft && readyToPublish ? "capture-save-secondary" : undefined} disabled={saving}>{saving ? t(strings.meals.saving) : editingRecipe && !editingDraft ? t(strings.meals.saveChanges) : t(strings.meals.saveDraft)}</button>
      {focusedCapture && <button type="button" disabled={saving} onClick={cancelCapture}>{t(editingRecipe ? strings.meals.cancelEdit : strings.actions.cancel)}</button>}
    </div>
  </>;
  const sourcePanel = <section className="capture-panel capture-source" aria-labelledby="capture-source-heading">
    <h2 id="capture-source-heading">{t(strings.capture.originalSource)}</h2>
    {showOriginal && <p className="capture-original-text" dir="auto">{originalSource}</p>}
    <div className="capture-source-notes" hidden={Boolean(failedExtraction) && !correctingSource}>
      <label htmlFor="meal-notes">{t(strings.meals.mealNotes)}</label>
      <textarea id="meal-notes" ref={notesInput} value={notes} disabled={saving} onChange={(event) => setNotes(event.target.value)} placeholder={t(strings.meals.mealNotesHint)} />
    </div>
    {!editingRecipe && <AssistedCapture key={captureVersion} workspaceId={workspaceId} available={capabilities.assistance} source={notes} title={name} disabled={saving} onApply={applyProposal}
      onFailure={(source, message) => { setCorrectingSource(false); setFailedExtraction((previous) => ({ source: previous?.source || source, message })); }}
      onRead={() => setFailedExtraction((previous) => previous && { ...previous, message: "" })}
      onCorrectSource={() => correctingSource ? notesInput.current?.focus() : setCorrectingSource(true)} />}
    <label htmlFor="meal-url">{t(strings.meals.sourceUrl)} <span>{t(strings.capture.optional)}</span></label>
    <input id="meal-url" value={sourceUrl} disabled={saving} readOnly={importedSource?.source.sourceKind === "url"} onChange={(event) => setSourceUrl(event.target.value)} placeholder={t(strings.meals.sourceUrlHint)} />
    {!editingRecipe && !importedSource && workspaceId && <SourceImport key={`${workspaceId}:${captureVersion}`} workspaceId={workspaceId} title={name} notes={notes} url={sourceUrl} disabled={saving} onApply={applyImport} />}
    {importedSource && <div className="capture-import-applied"><p role="status">{t(strings.capture.sourceImport.attachedToDraft, { source: importedSource.source.sourceName })}</p>
      <div className="meals-capture-actions"><button type="button" disabled={saving} onClick={() => setImportedSource(undefined)}>{t(strings.capture.sourceImport.detach)}</button></div>
    </div>}
  </section>;

  if (composing) {
    return <ComposeMeal recipes={recipes} workspaceId={workspaceId} back={collectionRoute} onSaved={(recipe) => {
      setRecipes((current) => [recipe, ...current.filter((item) => item.id !== recipe.id)]);
      const context = new URLSearchParams({ workspace: workspaceId, return: collectionRoute.pathname + collectionRoute.search });
      void navigate(`/recipes/${encodeURIComponent(recipe.id)}/revisions/${recipe.revision}?${context}`, { replace: true });
    }} />;
  }

  return <Container className="meals-page-container" width="content">
    <section aria-labelledby={focusedCapture || capturingRoutine ? undefined : "meals-heading"} className="meals-page" data-capture-selection={Boolean(savedRecipe)}>
    {!focusedCapture && !capturingRoutine && <CollectionPage regions={{
      header: <header className="meals-heading">
      <div><h1 id="meals-heading" ref={collectionHeading} tabIndex={-1}>{t(strings.meals.collectionTitle)}</h1>
        {activeRecipes.length > 0 && <p className="meals-summary" aria-live="polite">{week.schedule
          ? t(strings.meals.planSummary, { count: plannedCount, saved: activeRecipes.length })
          : t(strings.meals.savedCount, { shown: filteredRecipes.length, saved: recipes.length })}</p>}
      </div>
      <div className="meals-collection-actions">
        <Menu>
          <MenuTrigger aria-label={t(strings.meals.tools)}><Ellipsis aria-hidden="true" /></MenuTrigger>
          <MenuContent>
            <MenuItem onSelect={() => { void navigate("/meals/explore"); }}>{t(strings.meals.exploreMeals)}</MenuItem>
            <MenuItem onSelect={() => { void navigate(composerRoute); }}>{t(strings.mealComposition.title)}</MenuItem>
            <MenuItem onSelect={() => { collectionScrollBeforeRoutine.current = collectionHeading.current?.closest("main")?.scrollTop; const next = new URLSearchParams(collectionParams); next.set("routine", "1"); void navigate({ pathname, search: `?${next}` }); }}>{t(strings.meals.routineTitle)}</MenuItem>
          </MenuContent>
        </Menu>
        <Link to={captureRoute} className="meals-add-link"><span aria-hidden="true">＋</span>{t(strings.meals.addMeal)}</Link>
      </div>
    </header>,
      filters: <>
        {showUsuals && <FavoriteMeals recipes={usuals} {...week} context={recipeContext}
          onPick={canFavorite ? startPickingFavorite : undefined} />}
        <div className="meals-tools">
        <SearchInput className="meals-search" id="meal-search" appearance="toolbar" shape="rounded" aria-label={t(strings.meals.searchLabel)} value={query} onValueChange={(value) => updateCollectionParameter("q", value)} placeholder={t(strings.meals.searchHint)} />
        <div className="meals-filters" role="group" aria-label={t(strings.meals.filterLabel)}>
          {mealFilters.map(([value, label]) => <button key={value} type="button" aria-pressed={statusFilter === value} onClick={() => updateCollectionParameter("status", value === "all" ? "" : value)}>{t(label)}</button>)}
        </div>
      </div></>,
      collection: <section className="meals-collection" data-picking={pickingFavorite && canFavorite} aria-labelledby="saved-meals-heading">
      <div className={query || statusFilter !== "all" ? "meals-collection-heading" : "sr-only"}>
        <h2 id="saved-meals-heading" className="sr-only">{t(strings.meals.savedMeals)}</h2>
        <span className="meals-count" aria-live="polite">{state === "loading" ? t(strings.meals.loading) : t(strings.meals.savedCount, { shown: filteredRecipes.length, saved: recipes.length })}</span>
      </div>
      {savedRecipe && <div className="capture-notice capture-notice-saved" ref={savedNotice} tabIndex={-1}>
        <div role="status">
          <strong>{t(savedAsDraft ? strings.capture.draftSaved : strings.capture.revisionSaved)}</strong>
          <p>{savedAsDraft
            ? t(strings.capture.draftSavedHelp, { name: savedRecipe.name })
            : t(strings.capture.revisionLabel, { name: savedRecipe.name, revision: savedRecipe.revision.toString() })}</p>
        </div>
        {savedOutsideFilter && (savedAsDraft
          ? <button type="button" onClick={() => openEditor(savedRecipe)}>{t(strings.meals.editRecipe, { name: savedRecipe.name })}</button>
          : <Link to={`/recipes/${encodeURIComponent(savedRecipe.id)}/revisions/${savedRecipe.revision}${recipeContext}`}>{t(strings.capture.openRecipe)}</Link>)}
      </div>}
      {state === "loading" && <p role="status" className="meals-empty">{t(strings.meals.loadingCollection)}</p>}
      {error && <p role="alert" className="meals-empty">{error}</p>}
      {archiveError && <p role="alert" className="capture-notice capture-notice-error">{archiveError}</p>}
      {archiveNotice && <p role="status" className="capture-notice">{archiveNotice}</p>}
      {state !== "loading" && state !== "error" && recipes.length === 0 && <div className="meals-empty"><span aria-hidden="true" className="meals-empty-mark">＋</span><h3>{t(strings.meals.emptyTitle)}</h3><p>{t(strings.meals.emptyHelp)}</p><Link to={captureRoute}>{t(strings.meals.captureFirst)}</Link></div>}
      {state !== "loading" && recipes.length > 0 && filteredRecipes.length === 0 && <p role="status" className="meals-empty">{query ? t(strings.meals.noQueryResults, { query }) : t(strings.meals.noFilterResults)}</p>}
      {favoriteError && <p role="alert">{t(strings.explore.favoriteFailed)}</p>}
      {pickingFavorite && canFavorite && <p className="favorite-hint" ref={pickerHint} tabIndex={-1}>
        {t(strings.meals.favoriteHint)} <button type="button" onClick={() => setPickingFavorite(false)}>{t(strings.actions.cancel)}</button>
      </p>}
      {groups.map(({ slot, recipes: items }) => <div className="meal-time-group" key={slot}>
        <h2 id={`meal-group-${slot}`}>{slot === "other" ? t(strings.meals.other) : slot === "breakfast"
          ? t(strings.meals.firstMeal) : mealSlotLabel(t, slot, true)}
          <small>{t(strings.meals.groupCount, { count: items.length })}</small>
        </h2>
        <ul className="meals-grid" aria-labelledby={`meal-group-${slot}`}>{items.map((recipe) => <li key={recipe.id} className="plate-tile" data-recently-saved={savedRecipe?.id === recipe.id || undefined} data-pending-draft={recipe.revision === 0n || undefined}>
        {recipe.revision === 0n ? <Plate lazy seed={recipe.id} name={recipe.name} ingredients={recipe.ingredients} /> : <MealMediaFrame workspaceId={workspaceId} className="plate-photo" recipeId={recipe.id} recipeRevision={Number(recipe.revision)}
          label={recipe.name} fallbackText={t(strings.artwork.missingPhoto)} thumbnailOnly decorative showThumbnailAttribution
          fallbackContent={<Plate lazy seed={recipe.id} name={recipe.name} ingredients={recipe.ingredients} />} />}
        <div className="plate-info">
          <h3 ref={savedRecipe?.id === recipe.id ? savedCardHeading : undefined} tabIndex={savedRecipe?.id === recipe.id ? -1 : undefined}>{recipe.name}</h3>
          <div className="plate-status"><span>{recipeStatus(t, recipe)}</span>{recipe.revision > 0n && <span>{t(strings.recipe.revision, { revision: recipe.revision.toString() })}</span>}{recipe.sourceType === "starter" && <span>{t(strings.meals.starterRecipe)}</span>}</div>
          <p className={recipe.revision ? "sr-only" : "draft-summary"}>{recipe.revision > 0n
            ? recipe.notes || recipe.originalText || t(strings.recipe.noNotes)
            : [
              !recipe.canonicalYield && t(strings.capture.yieldUnknown),
              recipe.ingredients.some((item) => !item.amount) && t(strings.capture.ingredientAmountsUnknown),
              recipe.originalText && t(strings.capture.sourceRetained),
            ].filter(Boolean).join(" · ") || recipe.notes || t(strings.recipe.noNotes)}</p>
          <div className="plate-facts" aria-label={t(strings.meals.recipeDetails)}>
            <span>{recipe.ingredients.length ? t(strings.meals.ingredientCount, { amount: recipe.ingredients.length }) : t(strings.meals.noIngredients)}</span>
            {recipe.canonicalYield && <span>{t(strings.meals.yieldAmount, { amount: [recipe.canonicalYield, recipe.servingUnit].filter(Boolean).join(" ") })}</span>}
            {recipe.groups.slice(0, 2).map((group) => <span key={group}>{group}</span>)}
          </div>
          {recipe.sourceUrl && <p className="sr-only">{t(strings.meals.sourceSaved)} <span aria-hidden="true">↗</span></p>}
          {recipe.revision === 0n && !recipe.archived && <button type="button" className="plate-open"
            aria-label={t(strings.meals.editRecipe, { name: recipe.name })} onClick={() => openEditor(recipe)} />}
          {recipe.revision > 0n && <Link className="plate-open" aria-label={t(strings.meals.openRecipe)} to={`/recipes/${encodeURIComponent(recipe.id)}/revisions/${recipe.revision.toString()}${recipeContext}`} />}
          <div className="plate-actions">
            {recipe.revision > 0n && !recipe.archived && <button type="button" aria-label={t(strings.explore.favorite)} aria-pressed={recipe.favorite}
              disabled={Boolean(favoriteBusy)} onClick={() => void changeFavorite(recipe)}>
              <Heart size={16} fill={recipe.favorite ? "currentColor" : "none"} />
            </button>}
            <Menu>
              <MenuTrigger aria-label={t(strings.meals.recipeTools, { name: recipe.name })}><Ellipsis aria-hidden="true" /></MenuTrigger>
              <MenuContent>
                {!recipe.archived && <MenuItem onSelect={() => openEditor(recipe)}>{t(strings.meals.editRecipe, { name: recipe.name })}</MenuItem>}
                {recipe.revision > 0n && <MenuItem onSelect={() => void downloadPDF(recipe)} disabled={exportingId === recipe.id}>{exportingId === recipe.id ? t(strings.meals.exporting) : t(strings.meals.downloadRecipePdf, { name: recipe.name })}</MenuItem>}
                <MenuItem disabled={Boolean(changingArchiveId)} onSelect={() => void changeArchive(recipe)}>
                  {t(recipe.archived ? strings.meals.restoreRecipe : strings.meals.archiveRecipe, { name: recipe.name })}
                </MenuItem>
              </MenuContent>
            </Menu>
          </div>
        </div>
      </li>)}</ul></div>)}
    </section>,
    }} />}

    {focusedCapture && !capturingRoutine && <section className="meals-capture capture-workspace" data-review={Boolean(editingRecipe)} data-draft-review={editingDraft} aria-labelledby="capture-heading">
      <header className="capture-heading">
        <h1 id="capture-heading" tabIndex={-1} ref={captureHeading}>{t(editingRecipe ? strings.capture.reviewRecipe : strings.capture.keepRecipe)}</h1>
        <p>{editingRecipe
          ? <>{editingRecipe.name} · {editingDraft ? t(strings.meals.draftStatus) : t(strings.recipe.revision, { revision: editingRecipe.revision.toString() })}</>
          : query ? t(strings.capture.returnSearch, { query }) : t(strings.meals.quickCaptureHelp)}</p>
      </header>
      {failedExtraction?.message && <div role="alert" className="capture-notice capture-notice-error capture-extraction-notice">
        <strong>{t(strings.capture.extractionFailed)}</strong>
        <p>{t(strings.capture.sourceSafe)}</p>
        <p>{failedExtraction.message}</p>
      </div>}
      {editingDraft && originalSource && <p className="capture-notice capture-review-provenance">{t(strings.capture.sourceRetained)}</p>}
      <form onSubmit={(event) => { event.preventDefault(); void save(); }} aria-label={t(strings.meals.captureForm)}
        onInvalidCapture={(event) => {
          if (!(event.target instanceof HTMLElement)) return;
          const disclosure = event.target.closest("details:not([open])");
          if (disclosure instanceof HTMLDetailsElement) disclosure.open = true;
        }}>
        {editingDraft && <details className="capture-review-source" open={Boolean(originalSource)}>
          <summary>{t(strings.capture.sourceAndCorrections)}</summary>
          {sourcePanel}
        </details>}
        {!editingDraft && sourcePanel}
        <section className="capture-panel capture-details" aria-labelledby="capture-details-heading">
          <h2 id="capture-details-heading">{t(editingRecipe ? strings.meals.recipeDetails : strings.capture.mealDraft)}</h2>
          <label htmlFor="meal-name">{t(strings.meals.mealName)}</label>
          <input id="meal-name" value={name} disabled={saving} onChange={(event) => setName(event.target.value)} placeholder={t(strings.meals.mealNameHint)} />
          <label htmlFor="meal-yield">{t(strings.capture.yield)} <span>{t(strings.capture.optional)}</span></label>
          <input id="meal-yield" aria-describedby="capture-yield-hint" aria-invalid={editingDraft && invalidYield} value={canonicalYield} inputMode="decimal" disabled={saving} onChange={(event) => setCanonicalYield(event.target.value)} placeholder={editingRecipe?.servingUnit || t(strings.capture.servings)} />
          <p id="capture-yield-hint" className="capture-field-hint">{t(editingDraft && invalidYield ? strings.recipe.positiveYield : strings.capture.canonicalYieldHelp)}</p>
          <IngredientEditor items={ingredients} catalog={catalog} disabled={saving} onChange={setIngredients} requiredIds={requiredIngredients}
            summarized={editingDraft || Boolean(failedExtraction)} adapting={Boolean(editingRecipe?.adaptedFrom)} />
          {!editingRecipe && <>
            <CaptureMethodReview importedSteps={importedSource?.instructions} />
            {captureActions}
          </>}
        </section>
        {editingRecipe && <div className="capture-panel capture-review-method">
          <CaptureMethodReview methods={methods} ingredients={ingredients} disabled={saving}
            onAdd={() => setMethods([create(RecipeMethodSchema, { id: crypto.randomUUID(), name: t(strings.capture.cookingMethod), preparationMode: "cooking" })])}
            onChange={(updated) => setMethods((current) => current.map((method) => method.id === updated.id ? updated : method))} />
          {editingDraft && <>
            {ingredients.some((ingredient) => !ingredient.amount || !ingredient.catalogRevisionId) && <div className="capture-evidence">
              <h3>{t(strings.capture.nutritionIncomplete)}</h3>
              <p>{t(strings.capture.nutritionIncompleteHelp)}</p>
            </div>}
            {!readyToPublish && <p className="capture-field-hint">{t(strings.capture.revisionRequirements)}</p>}
          </>}
          {captureActions}
        </div>}
      </form>
    </section>}

    {focusedCapture && <FoodSourceCapture key={workspaceId} workspaceId={workspaceId} available={capabilities.nutrition}
      onSave={(food) => setCatalog((current) => [food, ...current.filter((item) => item.id !== food.id || item.revision !== food.revision)])} />
    }

    {capturingRoutine && <section className="meals-capture" aria-labelledby="routine-capture-heading">
      <Link to={collectionRoute}>{t(strings.actions.cancel)}</Link>
      <h2 id="routine-capture-heading">{t(strings.meals.routineTitle)}</h2>
      <p>{t(strings.meals.routineHelp)}</p>
      {(routineError || error) && <p role="alert" className="capture-notice capture-notice-error">{routineError || error}</p>}
      {!workspaceId && state === "loading" && <p role="status">{t(strings.meals.workspaceLoading)}</p>}
      <label htmlFor="routine-source">{t(strings.meals.routineInput)}</label>
      <textarea id="routine-source" data-testid="routine-source" value={routineText} disabled={routineSaving} onChange={(event) => { setRoutineText(event.target.value); setRoutineReview(undefined); setRoutineSaved([]); setRoutineError(""); }} placeholder={t(strings.meals.routineExample)} />
      <button type="button" data-testid="routine-review" onClick={() => { setRoutineError(""); setRoutineSaved([]); setRoutineReview(reviewRoutine(routineText)); }} disabled={routineSaving || !routineText.trim()}>{t(strings.meals.routineReviewAction)}</button>
      {routineReview && <div className="mt-4 space-y-3" data-testid="routine-review-region" aria-label={t(strings.meals.routineReviewRegion)}>
        <h3>{t(strings.meals.routineReviewTitle)}</h3>
        <p><strong>{t(strings.meals.routineOriginal)}</strong></p><pre className="whitespace-pre-wrap" data-testid="routine-source-preserved">{routineReview.sourceText}</pre>
        <ul aria-label={t(strings.meals.routineSlots)}>
          {routineReview.meals.map((meal, index) => <li key={meal.id} className="space-y-1">
            <label htmlFor={`routine-meal-${meal.id}`}>{t(strings.meals.routineSlotRecurrence, {
              slot: mealSlotLabel(t, meal.slot, true),
              recurrence: meal.recurrence || t(strings.meals.routineRecurrenceMissing),
            })}</label>
            <input id={`routine-meal-${meal.id}`} value={meal.name} disabled={routineSaving} onChange={(event) => { setRoutineSaved([]); setRoutineReview((current) => current ? ({ ...current, meals: current.meals.map((item, itemIndex) => itemIndex === index ? { ...item, name: event.target.value } : item) }) : current); }} />
            <p>{t(strings.meals.routineFoods, { foods: meal.foods.length ? meal.foods.join(", ") : t(strings.meals.routineNoFoods) })}</p>
          </li>)}
        </ul>
        {routineReview.supplements.length > 0 && <div><h4>{t(strings.meals.routineSupplements)}</h4><ul>{routineReview.supplements.map((item, index) => <li key={`${item}-${index}`}>{item} <span data-testid="routine-supplement-dose-unknown">{t(strings.meals.routineSupplementUnknown)}</span></li>)}</ul></div>}
        {routineReview.questions.length > 0 && <div><h4>{t(strings.meals.routineQuestions)}</h4><ul>{routineReview.questions.map((question, index) => <li key={index} data-testid={question.kind === "quantity" ? "routine-question-quantity" : question.kind === "supplement" ? "routine-question-supplement" : "routine-review-question"} data-question-kind={question.kind} data-question-slot={question.kind === "quantity" ? question.slot.toLowerCase() : undefined}>{routineQuestion(t, question)}</li>)}</ul></div>}
        <p>{t(strings.meals.routineSaveHelp)}</p>
        <button type="button" data-testid="routine-save" onClick={() => void saveRoutineDrafts()} disabled={!workspaceId || routineSaving || routineSaved.length > 0 || routineReview.meals.length === 0}>{routineSaving ? t(strings.meals.routineSaving) : t(strings.meals.routineSave)}</button>
      </div>}
      {routineSaved.length > 0 && <div role="status" data-testid="routine-saved" aria-label={t(strings.meals.routineSaved)}>
        <h3>{t(strings.meals.routineSavedTitle)}</h3>
        <ul>{routineSaved.map((recipe) => <li key={recipe.id}>
          <Link data-testid="routine-saved-draft" to={`/recipes/${encodeURIComponent(recipe.id)}/revisions/${recipe.revision.toString()}`}>{t(strings.meals.routineDraftRevision, { name: recipe.name, revision: recipe.revision.toString() })}</Link>
        </li>)}</ul>
      </div>}
    </section>}
    </section>
  </Container>;
}
