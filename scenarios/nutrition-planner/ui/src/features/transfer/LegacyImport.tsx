import { strings } from "../../consts/strings";
import { i18n, useTranslation } from "../../i18n";
import { useState } from "react";
import { applyRecipesImport, previewRecipesImport, type LegacyPrototypeReview } from "../../api/portability";
import { ensureWorkspace } from "../../api/workspace";
import { LegacyPlanPlacement } from "./LegacyPlanPlacement";

const copy = strings.transfer.legacy;

interface LegacyWeekTemplate {
  format: "legacy.prototype.week-template";
  plan: (string | null)[];
  completed: number[];
  checked: string[];
  recipeNames: Record<string, string>;
  profile?: {
    diet: string;
    suggestedPreset?: string;
    appliances: string[] | null;
  };
}

interface StagedImport {
  contentJson: string;
  workspaceId: string;
  workspaceRevision: bigint;
  review: LegacyPrototypeReview;
  conflictCount: number;
  idempotencyKey: string;
}

interface LegacyImportProps {
  busy: boolean;
  setBusy: (value: boolean) => void;
  onApplied: (workspaceId: string, workspaceRevision: bigint) => void;
  saveText: (filename: string, content: string, type: string) => void;
}

export function LegacyImport({ busy, setBusy, onApplied, saveText }: LegacyImportProps) {
  const { t } = useTranslation();
  const assertionValue = (value: string) => value === "unknown" ? t(copy.unknown).toLocaleLowerCase() : value;
  const [staged, setStaged] = useState<StagedImport>();
  const [template, setTemplate] = useState<LegacyWeekTemplate>();
  const [placementWorkspace, setPlacementWorkspace] = useState("");
  const [errors, setErrors] = useState<string[]>([]);
  const [notice, setNotice] = useState("");
  const [applied, setApplied] = useState(false);

  async function inspect(file?: File) {
    if (!file) return;
    setBusy(true);
    setStaged(undefined);
    setTemplate(undefined);
    setPlacementWorkspace("");
    setErrors([]);
    setNotice("");
    setApplied(false);
    try {
      const workspace = await ensureWorkspace({ fresh: true });
      if (file.size > 2 * 1024 * 1024) throw new Error(t(copy.fileTooLarge));
      const contentJson = await file.text();
      const savedTemplate = readTemplate(contentJson);
      if (savedTemplate) {
        setTemplate(savedTemplate);
        setPlacementWorkspace(workspace.id);
        return;
      }
      const preview = await previewRecipesImport({ workspaceId: workspace.id, contentJson, legacyPrototype: true });
      if (!preview.valid || !preview.legacyReview) {
        setErrors(preview.errors.length ? preview.errors : [t(copy.reviewFailed)]);
        return;
      }
      const reviewedTemplate = preview.legacyReview.weekTemplateJson ? readTemplate(preview.legacyReview.weekTemplateJson) : undefined;
      if (preview.legacyReview.weekTemplateJson && !reviewedTemplate) throw new Error(t(copy.weekReviewFailed));
      setStaged({
        contentJson, workspaceId: workspace.id, workspaceRevision: workspace.revision,
        review: preview.legacyReview, conflictCount: preview.conflictCount,
        idempotencyKey: crypto.randomUUID(),
      });
      setTemplate(reviewedTemplate);
    } catch (error) {
      setErrors([error instanceof Error ? error.message : t(copy.reviewFailed)]);
    } finally {
      setBusy(false);
    }
  }

  async function apply() {
    if (!staged || applied) return;
    setBusy(true);
    setErrors([]);
    try {
      const result = await applyRecipesImport({
        workspaceId: staged.workspaceId, expectedWorkspaceRevision: staged.workspaceRevision,
        contentJson: staged.contentJson, idempotencyKey: staged.idempotencyKey,
        conflictPolicy: "copy_incoming", legacyPrototype: true,
        legacyReviewFingerprint: staged.review.fingerprint,
      });
      if (template) {
        setTemplate(remapTemplate(template, result.remappedIds));
        setPlacementWorkspace(staged.workspaceId);
      }
      setApplied(true);
      setNotice(t(result.recipesApplied === 1 ? copy.appliedSingle : copy.appliedMultiple, { added: result.recipesApplied, skipped: result.recipesSkipped }));
      onApplied(staged.workspaceId, result.workspaceRevision);
    } catch (error) {
      setErrors([error instanceof Error ? error.message : t(copy.applyFailed)]);
    } finally {
      setBusy(false);
    }
  }

  return <section className="space-y-4 rounded-lg border border-app-border bg-app-surface p-5" aria-labelledby="legacy-import-heading">
    <div className="space-y-1">
      <h2 id="legacy-import-heading" tabIndex={-1} className="scroll-mt-20 font-semibold">{t(copy.title)}</h2>
      <p className="text-sm text-app-muted-foreground">{t(copy.description)}</p>
    </div>
    <label className="block text-sm font-medium" htmlFor="legacy-import-file">{t(copy.chooseFile)}</label>
    <input id="legacy-import-file" className="block min-h-11 max-w-full" type="file" accept="application/json,.json" disabled={busy} onChange={(event) => {
      const file = event.currentTarget.files?.[0];
      event.currentTarget.value = "";
      void inspect(file);
    }} />
    {staged && <>
      <div className="space-y-2 rounded-md border border-app-border bg-app-surface-muted p-4">
        <h3 className="font-medium">{t(copy.review)}</h3>
        <ul className="list-disc space-y-1 ps-5 text-sm text-app-muted-foreground">
          {staged.review.warnings.map((warning, index) => <li key={index}>{warning}</li>)}
          {staged.conflictCount > 0 && <li>{t(copy.conflicts, { conflicts: staged.conflictCount })}</li>}
        </ul>
      </div>
      {staged.review.recipes.length > 0 && <details className="rounded-md border border-app-border p-4">
        <summary className="cursor-pointer font-medium">{t(staged.review.recipes.length === 1 ? copy.recipeValuesSingle : copy.recipeValuesMultiple, { recipes: staged.review.recipes.length })}</summary>
        <ul className="mt-3 space-y-3 text-sm">
          {staged.review.recipes.map((item) => <li className="border-t border-app-border pt-3" key={item.id}>
            <h4 className="font-medium">{item.sample ? t(copy.sampleRecipe, { name: item.name }) : item.name}</h4>
            <dl className="mt-1 grid grid-cols-2 gap-x-3 gap-y-1 text-app-muted-foreground">
              <dt>{t(copy.reviewedFlag)}</dt><dd>{item.reviewed === undefined ? t(copy.unknown) : item.reviewed ? t(copy.yes) : t(copy.no)}</dd>
              <dt>{t(copy.servings)}</dt><dd>{assertionValue(item.servings)}</dd>
              <dt>{t(copy.calories)}</dt><dd>{assertionValue(item.caloriesPerServing)}</dd>
              <dt>{t(copy.protein)}</dt><dd>{assertionValue(item.proteinPerServing)}</dd>
              <dt>{t(copy.cost)}</dt><dd>{assertionValue(item.costPerServing)}</dd>
              <dt>{t(copy.effort)}</dt><dd>{assertionValue(item.effortMinutes)}</dd>
            </dl>
          </li>)}
        </ul>
      </details>}
    </>}
    {template && <WeekTemplate template={template} disabled={busy}
      onDownload={() => saveText("nooch-legacy-week-template.json", JSON.stringify(template, null, 2), "application/json")} />}
    {staged && staged.review.recipes.length > 0 && !applied && <button type="button"
        className="min-h-11 rounded bg-app-primary px-4 font-medium text-app-primary-foreground disabled:opacity-50"
        onClick={() => void apply()} disabled={busy}>{t(copy.addDrafts)}</button>}
    {template && placementWorkspace && template.plan.some(Boolean) && <LegacyPlanPlacement
      workspaceId={placementWorkspace} plan={template.plan} names={new Map(Object.entries(template.recipeNames))} busy={busy} setBusy={setBusy} />}
    {errors.length > 0 && <ul role="alert" className="list-disc space-y-1 ps-5 text-sm text-app-danger">
      {errors.map((error) => <li key={error}>{error}</li>)}
    </ul>}
    {notice && <p role="status" className="text-sm text-app-muted-foreground">{notice}</p>}
  </section>;
}

function WeekTemplate({ template, disabled, onDownload }: { template: LegacyWeekTemplate; disabled: boolean; onDownload: () => void }) {
  const { t } = useTranslation();
  const { plan, completed, checked, profile, recipeNames } = template;
  return <div className="space-y-3 rounded-md border border-app-border p-4">
    <h3 className="font-medium">{t(copy.template)}</h3>
    <ol className="grid gap-2 text-sm sm:grid-cols-2 lg:grid-cols-4">
      {plan.map((id, index) => <li key={index} className="rounded bg-app-surface-muted p-2">
        <span className="block text-app-muted-foreground">{t(copy.templateDay, { day: index + 1 })}</span>
        <span>{id ? recipeName(recipeNames, id) ?? id : t(copy.openDay)}</span>
        {completed.includes(index) && <small className="block text-app-muted-foreground">{t(copy.completed)}</small>}
      </li>)}
    </ol>
    {checked.length > 0 && <p className="text-sm text-app-muted-foreground">{t(copy.checkedGroceries, { items: checked.join(", ") })}</p>}
    {profile?.diet && <p className="text-sm text-app-muted-foreground">{profile.suggestedPreset ? t(copy.dietWithPreset, { diet: profile.diet, preset: profile.suggestedPreset }) : t(copy.diet, { diet: profile.diet })}</p>}
    {profile?.appliances?.length ? <p className="text-sm text-app-muted-foreground">{t(copy.appliances, { appliances: profile.appliances.join(", ") })}</p> : null}
    <button type="button" className="min-h-11 rounded border border-app-border px-4" onClick={onDownload} disabled={disabled}>{t(copy.downloadTemplate)}</button>
  </div>;
}

function remapTemplate(template: LegacyWeekTemplate, remappedIds: string[]): LegacyWeekTemplate {
  const remaps = new Map(remappedIds.map((entry) => {
    const separator = entry.lastIndexOf("=");
    return [entry.slice(0, separator), entry.slice(separator + 1)];
  }));
  return {
    ...template,
    plan: template.plan.map((id) => id === null ? null : remaps.get(id) ?? id),
    recipeNames: Object.fromEntries(Object.entries(template.recipeNames).map(([id, name]) => [remaps.get(id) ?? id, name])),
  };
}

function readTemplate(content: string): LegacyWeekTemplate | undefined {
  let result: unknown;
  try {
    result = JSON.parse(content);
  } catch {
    // The server provides the authoritative legacy JSON validation error.
    return undefined;
  }
  if (!result || typeof result !== "object" || !("format" in result) || result.format !== "legacy.prototype.week-template") return;
  if (isWeekTemplate(result)) return result;
  throw new Error(i18n.t(copy.invalidTemplate));
}

function isWeekTemplate(value: object): value is LegacyWeekTemplate {
  if (!("plan" in value && "completed" in value && "checked" in value && "recipeNames" in value)) return false;
  return Array.isArray(value.plan) && value.plan.length === 7 &&
    value.plan.every((choice: unknown) => choice === null || typeof choice === "string") &&
    Array.isArray(value.completed) && value.completed.every((day: unknown) => typeof day === "number" && Number.isInteger(day) && day >= 0 && day < 7) &&
    Array.isArray(value.checked) && value.checked.every((key: unknown) => typeof key === "string") &&
    value.recipeNames !== null && typeof value.recipeNames === "object" && !Array.isArray(value.recipeNames) &&
    Object.values(value.recipeNames).every((name: unknown) => typeof name === "string") &&
    (!("profile" in value) || isReviewableProfile(value.profile));
}

function isReviewableProfile(value: unknown): boolean {
  if (!value || typeof value !== "object" || !("diet" in value) || typeof value.diet !== "string") return false;
  return (!("suggestedPreset" in value) || typeof value.suggestedPreset === "string") &&
    ("appliances" in value) && (value.appliances === null || (Array.isArray(value.appliances) &&
      value.appliances.every((item: unknown) => typeof item === "string")));
}

function recipeName(names: Readonly<Record<string, string>>, id: string): string | undefined {
  return Object.prototype.hasOwnProperty.call(names, id) ? names[id] : undefined;
}
