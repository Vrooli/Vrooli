import { Button } from "@vrooli/react-component-library/Button/2";
import { SelectControl } from "../../components/ui/select-control";

import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import type { UseBookArtRecipe } from "./useBookArtRecipe";

const stageLabelKey = (operation: string) => {
  switch (operation) {
    case "text_to_image": return strings.workspace.create.recipe.stages.generate;
    case "upscale": return strings.workspace.create.recipe.stages.upscale;
    case "print_prep": return strings.workspace.create.recipe.stages.printPrep;
    default: return null;
  }
};

const stateLabelKey = (state: string) => {
  switch (state) {
    case "pending": return strings.workspace.create.recipe.states.pending;
    case "submitting": return strings.workspace.create.recipe.states.submitting;
    case "queued": return strings.workspace.create.recipe.states.queued;
    case "running": return strings.workspace.create.recipe.states.running;
    case "succeeded": return strings.workspace.create.recipe.states.succeeded;
    case "failed": return strings.workspace.create.recipe.states.failed;
    case "cancelled": return strings.workspace.create.recipe.states.cancelled;
    default: return null;
  }
};

export interface BookArtRecipeStatusProps {
  workflow: UseBookArtRecipe;
  presetId: string;
  onPresetSelect: (operation: string) => void;
}

export function BookArtRecipeStatus({ workflow, presetId, onPresetSelect }: BookArtRecipeStatusProps) {
  const { t } = useTranslation();
  const { activeRun, recipe, runs } = workflow;
  const showActive = !!activeRun && activeRun.request.preset_id === presetId;
  if (!showActive && runs.length < 2) return null;

  return (
    <section className="flex flex-col gap-2 rounded-control border border-app-border bg-app-surface-muted p-3" aria-label={t(strings.workspace.create.recipe.title)}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h4 className="text-sm font-medium text-app-foreground">{t(strings.workspace.create.recipe.title)}</h4>
        {showActive && recipe && <span className="text-xs text-app-muted-foreground">{t(strings.workspace.create.recipe.status[recipe.status])}</span>}
      </div>
      {runs.length > 1 && (
        <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
          <span>{t(strings.workspace.create.recipe.history)}</span>
          <SelectControl
            className="rounded-control border border-app-border bg-app-surface px-2 py-1 text-app-foreground"
            value={workflow.activeOperationId}
            onChange={(event) => {
              const selected = runs.find((run) => run.request.operation_id === event.currentTarget.value);
              if (selected) {
                workflow.select(selected.request.operation_id);
                onPresetSelect(selected.request.preset_id);
              }
            }}
          >
            {runs.map((run) => (
              <option key={run.request.operation_id} value={run.request.operation_id}>
                {run.request.preset_id.replace(/_/g, " ")} · {new Date(run.created_at).toLocaleString()}
              </option>
            ))}
          </SelectControl>
        </label>
      )}
      {showActive && workflow.isSubmitting && <p className="text-xs text-app-muted-foreground">{t(strings.workspace.create.recipe.submitting)}</p>}
      {showActive && workflow.error && (
        <div className="flex flex-col gap-2">
          <p role="alert" className="break-words text-xs text-app-danger">{workflow.error}</p>
          {!activeRun.recipe_id && (
            <Button size="sm" variant="secondary" onClick={workflow.retrySubmit} disabled={workflow.isSubmitting}>
              {t(strings.workspace.create.recipe.retrySubmit)}
            </Button>
          )}
        </div>
      )}
      {showActive && recipe?.error && <p className="break-words text-xs text-app-danger">{recipe.error}</p>}
      {showActive && recipe && (
        <ol className="flex flex-col gap-2" aria-label={t(strings.workspace.create.recipe.stagesLabel)}>
          {recipe.stages.map((stage) => {
            const stageKey = stageLabelKey(stage.operation);
            const stateKey = stateLabelKey(stage.state);
            return (
              <li key={stage.index} className="rounded border border-app-border bg-app-surface p-2">
                <div className="flex items-center justify-between gap-2 text-xs">
                  <span className="font-medium text-app-foreground">{stageKey ? t(stageKey) : stage.operation}</span>
                  <span className="text-app-muted-foreground">{stateKey ? t(stateKey) : stage.state} · {stage.progress}%</span>
                </div>
                {stage.error && <p className="mt-1 break-words text-xs text-app-danger">{stage.error}</p>}
                {stage.state === "failed" && recipe.status === "failed" && (
                  <Button className="mt-2" size="sm" variant="secondary" onClick={() => void workflow.retryStage(stage.index)}>
                    {t(strings.workspace.create.recipe.retryStage)}
                  </Button>
                )}
              </li>
            );
          })}
        </ol>
      )}
    </section>
  );
}

