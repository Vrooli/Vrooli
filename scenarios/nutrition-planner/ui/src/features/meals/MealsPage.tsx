import { useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import { currentPageFragment } from "../../lib/currentPageFragment";
import { create } from "@bufbuild/protobuf";
import { RecipeIngredientSchema, RecipeMethodSchema, type Recipe } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import { Link, useLocation, useSearchParams } from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { createRecipe, listRecipes, updateRecipe } from "../../api/recipes";
import { ensureWorkspace } from "../../api/workspace";
import { exportRecipePDF } from "../../api/portability";
import { reviewRoutine, type RoutineCaptureReview } from "./routineCapture";
import { getCaptureCapabilities } from "../../api/capture";
import { listCatalogRevisions, type CatalogRevision } from "../../api/catalog";
import { AssistedCapture } from "./AssistedCapture";
import { FoodSourceCapture } from "./FoodSourceCapture";
import { IngredientEditor } from "./IngredientEditor";
import { SourceImport, type SelectedImport } from "./SourceImport";
import { forgetMealImport } from "./sourceImportState";
import { MealMediaFrame } from "../media/mealMedia";
import "./capture.css";

const mealFilters = [["all", "All meals"], ["drafts", "Drafts"], ["archived", "Archived"]] as const;

function recipeStatus(recipe: Recipe) {
  return recipe.status ? recipe.status.replace(/_/g, " ") : "Draft";
}

function ingredientFromSource(line: string) {
  const match = /^(\d+(?:\.\d+)?)\s*(kg|g|mg|ml|l|tsp|tbsp|cups?|oz|lbs?)\s+(.+)$/i.exec(line);
  const id = crypto.randomUUID();
  const amount = match?.[1];
  const unit = match?.[2]?.toLowerCase();
  const name = match?.[3];
  return create(RecipeIngredientSchema, amount && unit && name ? {
    id, name, amount, unit: unit === "ml" ? "mL" : unit === "l" ? "L" : unit,
  } : { id, name: line });
}

export function MealsPage() {
  const { t } = useTranslation();
  const { hash } = useLocation();
  const [searchParams, setSearchParams] = useSearchParams();
  const query = searchParams.get("q") ?? "";
  const requestedFilter = searchParams.get("status");
  const statusFilter = mealFilters.find(([value]) => value === requestedFilter)?.[0] ?? "all";
  const recipeParams = new URLSearchParams();
  const requestedWorkspace = searchParams.get("workspace");
  if (requestedWorkspace) recipeParams.set("workspace", requestedWorkspace);
  if (searchParams.size) recipeParams.set("return", `/meals?${searchParams}`);
  const recipeContext = recipeParams.size ? `?${recipeParams}` : "";
  const [recipes, setRecipes] = useState<Recipe[]>([]);
  const [name, setName] = useState("");
  const [notes, setNotes] = useState("");
  const [sourceUrl, setSourceUrl] = useState("");
  const [state, setState] = useState<"loading" | "ready" | "saving" | "saved" | "error">("loading");
  const [error, setError] = useState("");
  const [workspaceId, setWorkspaceId] = useState("");
  const [editingRecipe, setEditingRecipe] = useState<Recipe | undefined>();
  const [exportingId, setExportingId] = useState("");
  const [routineText, setRoutineText] = useState("");
  const [routineReview, setRoutineReview] = useState<RoutineCaptureReview>();
  const [routineSaving, setRoutineSaving] = useState(false);
  const [routineSaved, setRoutineSaved] = useState<Recipe[]>([]);
  const [ingredients, setIngredients] = useState<Recipe["ingredients"]>([]);
  const [canonicalYield, setCanonicalYield] = useState("");
  const [catalog, setCatalog] = useState<CatalogRevision[]>([]);
  const [capabilities, setCapabilities] = useState({ assistance: false, nutrition: false });
  const [assistedSource, setAssistedSource] = useState("");
  const [importedSource, setImportedSource] = useState<SelectedImport>();
  const [captureVersion, setCaptureVersion] = useState(0);
  const draftSaveKey = useRef<string>();

  useEffect(() => {
    if (hash === "#meal-name" && state === "ready") document.getElementById("meal-name")?.focus();
  }, [hash, state]);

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
    editingRecipe?.methods.flatMap((method) => method.steps.flatMap((step) =>
      [...step.inputs, ...(step.allocations ?? []).map((allocation) => allocation.ingredientId)],
    )) ?? [],
  ), [editingRecipe]);

  useEffect(() => {
    draftSaveKey.current = undefined;
  }, [name, notes, sourceUrl, ingredients, canonicalYield, editingRecipe, assistedSource, importedSource]);

  const filteredRecipes = useMemo(() => {
    const needle = query.trim().toLocaleLowerCase();
    return recipes.filter((recipe) => {
      const matchesQuery = !needle || [recipe.name, recipe.notes, recipe.originalText, recipe.sourceUrl,
        ...recipe.ingredients.map((ingredient) => ingredient.name), ...recipe.groups]
        .some((value) => value.toLocaleLowerCase().includes(needle));
      const matchesStatus = statusFilter === "all" || (statusFilter === "drafts"
        ? !recipe.status || recipe.status.toLocaleLowerCase() === "draft"
        : recipe.status.toLocaleLowerCase() === statusFilter);
      return matchesQuery && matchesStatus;
    });
  }, [recipes, query, statusFilter]);

  useEffect(() => {
    let mounted = true;
    void ensureWorkspace().then((workspace) => listRecipes(workspace.id).then((items) => {
      if (mounted) { setWorkspaceId(workspace.id); setRecipes(items); setState("ready"); }
    })).catch((err: unknown) => {
      if (mounted) { setError(err instanceof Error ? err.message : "Unable to load saved meals."); setState("error"); }
    });
    return () => { mounted = false; };
  }, []);

  useEffect(() => {
    if (!workspaceId) return;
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
  }, [workspaceId]);

  function clearDraft() {
    setEditingRecipe(undefined);
    setName("");
    setNotes("");
    setSourceUrl("");
    setCanonicalYield("");
    setIngredients([]);
    setAssistedSource("");
    setImportedSource(undefined);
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
    setName(recipe.name);
    setNotes(recipe.notes || "");
    setSourceUrl(recipe.sourceUrl || "");
    setCanonicalYield(recipe.canonicalYield || "");
    setIngredients(recipe.ingredients);
    setAssistedSource("");
    setImportedSource(undefined);
    setState("ready");
    setError("");
    document.getElementById("meal-name")?.focus();
  }

  async function save(event: FormEvent) {
    event.preventDefault();
    const title = name.trim() || (/^https?:\/\//i.test(sourceUrl.trim()) ? t(strings.capture.sourceImport.untitledRecipe) : "");
    if (!title) { setError("Give this meal a name before saving."); setState("error"); return; }
    setState("saving"); setError("");
    if (!workspaceId) { setError("Your workspace is still loading. Try again in a moment."); setState("error"); return; }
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
          methods: editingRecipe.methods, groups: editingRecipe.groups, requiredAppliances: editingRecipe.requiredAppliances,
          allergenEvidence: editingRecipe.allergenEvidence, servingUnit: editingRecipe.servingUnit,
        })
        : await createRecipe({
          ...item,
          originalText: importedSource?.source.originalText || assistedSource || notes,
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
      setCaptureVersion((current) => current + 1);
      clearDraft();
      setState("saved");
    } catch (err: unknown) { setError(err instanceof Error ? err.message : "The meal was not saved. Your draft is still here."); setState("error"); }
  }

  async function downloadPDF(recipe: Recipe) {
    setExportingId(recipe.id); setError("");
    try {
      const result = await exportRecipePDF({ workspaceId, recipeId: recipe.id });
      const bytes = new Uint8Array(result.content);
      const url = URL.createObjectURL(new Blob([bytes.buffer], { type: "application/pdf" }));
      const anchor = document.createElement("a"); anchor.href = url; anchor.download = result.filename; anchor.click(); URL.revokeObjectURL(url);
    } catch (err: unknown) { setError(err instanceof Error ? err.message : "Unable to export this recipe."); }
    finally { setExportingId(""); }
  }

  async function saveRoutineDrafts() {
    if (!routineReview || !workspaceId || !routineReview.meals.length) return;
    setRoutineSaving(true); setError(""); setRoutineSaved([]);
    try {
      const created: Recipe[] = [];
      for (const meal of routineReview.meals) {
        created.push(await createRecipe({
          workspaceId,
          name: meal.name,
          notes: routineReview.sourceText,
          originalText: routineReview.sourceText,
          sourceType: "manual",
        }));
      }
      const refreshed = await listRecipes(workspaceId);
      setRecipes(refreshed);
      setRoutineSaved(created);
      setState("saved");
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : "The routine draft was not fully saved.");
      setState("error");
    } finally { setRoutineSaving(false); }
  }

  return <section aria-labelledby="meals-heading" className="meals-page">
    <header className="meals-heading">
      <div><p>Your collection, ready for the week</p><h1 id="meals-heading">Your meals</h1><span>Keep the recipes and rough notes you want close.</span></div>
      <div className="flex flex-wrap gap-2"><Link to="/meals/explore" className="inline-flex min-h-11 items-center rounded border border-app-border bg-app-surface px-4 py-2 text-app-foreground hover:bg-app-surface-muted focus-visible:outline-app-focus">Explore meals</Link><a href={currentPageFragment("meal-name")}>Add a meal <span aria-hidden="true">＋</span></a></div>
    </header>

    <section className="meals-collection" aria-labelledby="saved-meals-heading">
      <div className="meals-collection-heading">
        <div><p className="meals-eyebrow">YOUR LIBRARY</p><h2 id="saved-meals-heading">Saved meals</h2></div>
        <span className="meals-count" aria-live="polite">{state === "loading" ? "Loading…" : `${filteredRecipes.length} shown · ${recipes.length} saved`}</span>
      </div>
      <div className="meals-tools">
        <label className="meals-search" htmlFor="meal-search"><span aria-hidden="true">⌕</span><span className="sr-only">Search saved meals</span><input id="meal-search" type="search" value={query} onChange={(event) => updateCollectionParameter("q", event.target.value)} placeholder="Search meals, ingredients, or notes" /></label>
        <div className="meals-filters" role="group" aria-label="Filter saved meals">
          {mealFilters.map(([value, label]) => <button key={value} type="button" aria-pressed={statusFilter === value} onClick={() => updateCollectionParameter("status", value === "all" ? "" : value)}>{label}</button>)}
        </div>
      </div>
      {state === "loading" && <p role="status" className="meals-empty">Loading your collection…</p>}
      {error && <p role="alert" className="meals-empty">{error}</p>}
      {state !== "loading" && state !== "error" && recipes.length === 0 && <div className="meals-empty"><span aria-hidden="true" className="meals-empty-mark">＋</span><h3>Your collection starts here</h3><p>Save a meal by name or rough notes. You can fill in the details whenever you’re ready.</p><a href={currentPageFragment("meal-name")}>Capture your first meal</a></div>}
      {state !== "loading" && recipes.length > 0 && filteredRecipes.length === 0 && <p role="status" className="meals-empty">No saved meals match {query ? `“${query}”` : "this filter"}. Try another search or show all meals.</p>}
      <ul className="meals-grid">{filteredRecipes.map((recipe) => <li key={recipe.id} className="meal-card">
        <MealMediaFrame workspaceId={workspaceId} className="meal-card-art" recipeId={recipe.id} recipeRevision={Number(recipe.revision)}
          label={recipe.name} fallbackText={t(strings.artwork.missingPhoto)} thumbnailOnly decorative
          fallbackContent={<><span>{recipe.name.trim().charAt(0).toLocaleUpperCase()}</span><i /></>} />
        <div className="meal-card-body">
          <div className="meal-card-meta"><span>{recipeStatus(recipe)}</span><span>Revision {recipe.revision.toString()}</span>{recipe.sourceType === "starter" && <span>{t(strings.meals.starterRecipe)}</span>}</div>
          <h3>{recipe.name}</h3>
          <p className="meal-card-summary">{recipe.notes || recipe.originalText || "No notes added yet."}</p>
          <div className="meal-card-facts" aria-label="Recipe details">
            <span>{recipe.ingredients.length ? `${recipe.ingredients.length} ingredients` : "Ingredients not added"}</span>
            {recipe.canonicalYield && <span>Yield · {recipe.canonicalYield}{recipe.servingUnit ? ` ${recipe.servingUnit}` : ""}</span>}
            {recipe.groups.slice(0, 2).map((group) => <span key={group}>{group}</span>)}
          </div>
          {recipe.sourceUrl && <p className="meal-card-source">Source saved <span aria-hidden="true">↗</span></p>}
          <div className="meal-card-actions">
            <Link to={`/recipes/${encodeURIComponent(recipe.id)}/revisions/${recipe.revision.toString()}${recipeContext}`}>Open recipe <span aria-hidden="true">→</span></Link>
            <button type="button" aria-label={`Edit ${recipe.name}`} onClick={() => openEditor(recipe)}>Edit</button>
            <button type="button" aria-label={`Download PDF for ${recipe.name}`} onClick={() => void downloadPDF(recipe)} disabled={exportingId === recipe.id}>{exportingId === recipe.id ? "Exporting…" : "PDF"}</button>
          </div>
        </div>
      </li>)}</ul>
    </section>

    <details className="meals-capture" open>
      <summary>{editingRecipe ? "Edit captured meal" : "Quick capture a meal"}<span>{editingRecipe ? "Update your saved notes" : "Start with a name or rough notes"}</span></summary>
      <form onSubmit={save} aria-label="Quick capture meal">
        <label htmlFor="meal-name">Meal name</label><input id="meal-name" value={name} disabled={state === "saving"} onChange={(event) => setName(event.target.value)} placeholder="Name this meal" />
        <label htmlFor="meal-notes">Notes or pasted text</label><textarea id="meal-notes" value={notes} disabled={state === "saving"} onChange={(event) => setNotes(event.target.value)} placeholder="Keep the original rough notes; refine later." />
        {!editingRecipe && <AssistedCapture workspaceId={workspaceId} available={capabilities.assistance} source={notes} title={name} disabled={state === "saving"} onApply={applyProposal} />}
        <IngredientEditor items={ingredients} catalog={catalog} disabled={state === "saving"} onChange={setIngredients} requiredIds={requiredIngredients} />
        <label htmlFor="meal-yield">{t(strings.capture.yield)} <span>{t(strings.capture.optional)}</span></label><input id="meal-yield" value={canonicalYield} inputMode="decimal" disabled={state === "saving"} onChange={(event) => setCanonicalYield(event.target.value)} placeholder={editingRecipe?.servingUnit || t(strings.capture.servings)} />
        <label htmlFor="meal-url">Source URL <span>(optional)</span></label><input id="meal-url" value={sourceUrl} disabled={state === "saving"} readOnly={importedSource?.source.sourceKind === "url"} onChange={(event) => setSourceUrl(event.target.value)} placeholder="https://…" />
        {!editingRecipe && !importedSource && workspaceId && <SourceImport key={`${workspaceId}:${captureVersion}`} workspaceId={workspaceId} title={name} notes={notes} url={sourceUrl} disabled={state === "saving"} onApply={applyImport} />}
        {importedSource && <div className="capture-import-applied"><p role="status">{t(strings.capture.sourceImport.attachedToDraft, { source: importedSource.source.sourceName })}</p>
          <div className="meals-capture-actions"><button type="button" disabled={state === "saving"} onClick={() => setImportedSource(undefined)}>{t(strings.capture.sourceImport.detach)}</button></div>
        </div>}
        {state === "saved" && <p role="status">Saved to your workspace.</p>}
        <div className="meals-capture-actions"><button type="submit" disabled={state === "saving"}>{state === "saving" ? "Saving…" : editingRecipe ? "Save changes" : "Save draft"}</button>{editingRecipe && <button type="button" disabled={state === "saving"} onClick={() => { clearDraft(); setError(""); }}>Cancel edit</button>}</div>
      </form>
    </details>

    <FoodSourceCapture key={workspaceId} workspaceId={workspaceId} available={capabilities.nutrition}
      onSave={(food) => setCatalog((current) => [food, ...current.filter((item) => item.id !== food.id || item.revision !== food.revision)])} />

    <section className="meals-capture" aria-labelledby="routine-capture-heading">
      <h2 id="routine-capture-heading">Capture an existing routine</h2>
      <p>Paste meal names with a slot label, such as “Breakfast (daily): smoothie”. Review the result before saving. Missing amounts and supplement details stay unknown.</p>
      <label htmlFor="routine-source">Your rough routine</label>
      <textarea id="routine-source" value={routineText} onChange={(event) => { setRoutineText(event.target.value); setRoutineReview(undefined); setRoutineSaved([]); }} placeholder={'Breakfast (daily): smoothie\nLunch (weekdays): tofu meal\nSnack (most afternoons): crunchy snacks\nSupplement: recurring, product and dose not recorded'} />
      <button type="button" onClick={() => { setError(""); setRoutineSaved([]); setRoutineReview(reviewRoutine(routineText)); }} disabled={!routineText.trim()}>Review routine</button>
      {routineReview && <div className="mt-4 space-y-3" aria-label="Routine review">
        <h3>Review the captured details</h3>
        <p><strong>Original text</strong></p><pre className="whitespace-pre-wrap" data-testid="routine-source-preserved">{routineReview.sourceText}</pre>
        <ul aria-label="Detected meals and recurring slots">
          {routineReview.meals.map((meal, index) => <li key={meal.id} className="space-y-1">
            <label htmlFor={`routine-meal-${meal.id}`}>{meal.slot} · {meal.recurrence}</label>
            <input id={`routine-meal-${meal.id}`} value={meal.name} onChange={(event) => setRoutineReview((current) => current ? ({ ...current, meals: current.meals.map((item, itemIndex) => itemIndex === index ? { ...item, name: event.target.value } : item) }) : current)} />
            <p>Foods explicitly mentioned: {meal.foods.length ? meal.foods.join(", ") : "none identified"}</p>
          </li>)}
        </ul>
        {routineReview.supplements.length > 0 && <div><h4>Supplement mentions</h4><ul>{routineReview.supplements.map((item, index) => <li key={`${item}-${index}`}>{item} <span>(product and dose unknown)</span></li>)}</ul></div>}
        {routineReview.questions.length > 0 && <div><h4>Questions that affect the saved routine</h4><ul>{routineReview.questions.map((question) => <li key={question}>{question}</li>)}</ul></div>}
        <p>Saving keeps these as meal drafts. A recurring template needs a reviewed quantity and basis; no amount or supplement dose is inferred here.</p>
        <button type="button" onClick={() => void saveRoutineDrafts()} disabled={routineSaving || routineReview.meals.length === 0}>{routineSaving ? "Saving drafts…" : "Save reviewed meal drafts"}</button>
      </div>}
      {routineSaved.length > 0 && <div role="status" aria-label="Persisted routine drafts">
        <h3>Saved draft revisions</h3>
        <ul>{routineSaved.map((recipe) => <li key={recipe.id}>
          <Link to={`/recipes/${encodeURIComponent(recipe.id)}/revisions/${recipe.revision.toString()}`}>{recipe.name} · revision {recipe.revision.toString()}</Link>
        </li>)}</ul>
      </div>}
    </section>
  </section>;
}
