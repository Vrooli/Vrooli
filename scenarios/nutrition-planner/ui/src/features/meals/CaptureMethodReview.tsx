import type { Recipe, RecipeMethod } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

export function CaptureMethodReview({ methods, importedSteps, disabled, onChange }: {
  methods?: Recipe["methods"];
  importedSteps?: string[];
  disabled?: boolean;
  onChange?: (updated: RecipeMethod) => void;
}) {
  const { t } = useTranslation();
  return <section className="capture-method" aria-labelledby="capture-method-heading">
    <h3 id="capture-method-heading">{t(strings.recipe.method)}</h3>
    {methods?.length
      ? methods.map((method, index) => <div key={method.id}>
        {method.name && <h4>{method.name}</h4>}
        {method.steps.length ? <ol>{method.steps.map((step) => <li key={step.id}>
          {step.title && <strong>{step.title}</strong>}
          {(step.instruction !== step.title || !step.title) && <p>{step.instruction}</p>}
        </li>)}</ol> : <p>{t(strings.recipe.noMethod)}</p>}
        {onChange && <details className="capture-method-batch">
          <summary>{t(strings.capture.methodBatch)}</summary>
          <label htmlFor={`method-capacity-${index}`}>{t(strings.capture.methodCapacity)}</label>
          <input id={`method-capacity-${index}`} inputMode="decimal" disabled={disabled} value={method.maxBatchServings}
            aria-describedby={`method-capacity-help-${index}`}
            onChange={(event) => onChange({ ...method, maxBatchServings: event.target.value })} />
          <p id={`method-capacity-help-${index}`} className="capture-field-hint">{t(strings.capture.methodCapacityHelp)}</p>
          <label className="capture-batch-checkbox">
            <input type="checkbox" checked={method.batchable} disabled={disabled}
              onChange={(event) => onChange({ ...method, batchable: event.target.checked })} />
            {t(strings.capture.methodLeftovers)}
          </label>
          {method.batchable && <>
            <label htmlFor={`method-serving-minutes-${index}`}>{t(strings.capture.methodServingMinutes)}</label>
            <input id={`method-serving-minutes-${index}`} type="number" min="0" max="2147483647" step="1"
              disabled={disabled} value={method.reheatMinutes ?? ""}
              onChange={(event) => onChange({ ...method, reheatMinutes: event.target.value === "" ? undefined : event.target.valueAsNumber })} />
          </>}
        </details>}
      </div>)
      : importedSteps?.length
        ? <ol>{importedSteps.map((instruction, index) => <li key={index}><p>{instruction}</p></li>)}</ol>
        : <p>{t(strings.recipe.noMethod)}</p>}
  </section>;
}
