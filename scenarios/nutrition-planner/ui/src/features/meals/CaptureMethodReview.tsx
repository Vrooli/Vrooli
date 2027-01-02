import { create } from "@bufbuild/protobuf";
import { RecipeStepSchema, type Recipe, type RecipeMethod } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import { useEffect, useRef, useState } from "react";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { MethodStepFields } from "./MethodStepFields";

export function CaptureMethodReview({ methods, importedSteps, ingredients = [], disabled, onChange, onAdd }: {
  methods?: Recipe["methods"];
  importedSteps?: string[];
  ingredients?: Recipe["ingredients"];
  disabled?: boolean;
  onChange?: (updated: RecipeMethod) => void;
  onAdd?: () => void;
}) {
  const { t } = useTranslation();
  const [newStep, setNewStep] = useState("");
  const newStepDetails = useRef<HTMLDetailsElement>(null);
  useEffect(() => {
    if (!newStep || !newStepDetails.current) return;
    newStepDetails.current.open = true;
    newStepDetails.current.querySelector("input")?.focus();
    setNewStep("");
  }, [newStep]);
  return <section className="capture-method" aria-labelledby="capture-method-heading">
    <h3 id="capture-method-heading">{t(strings.recipe.method)}</h3>
    {methods?.length
      ? methods.map((method, index) => <div key={method.id}>
        {method.name && <h4>{method.name}</h4>}
        {method.steps.length ? <ol>{method.steps.map((step, stepIndex) => {
          const stepName = step.title.trim() || t(strings.recipe.untitledStep, { number: stepIndex + 1 });
          const outputs = step.outputs.filter((output) => output.trim());
          return <li key={step.id}><div className="capture-step-row">
            <div>
              <strong>{stepName}</strong>
              {step.instruction !== step.title && <p>{step.instruction}</p>}
              {outputs.length > 0 && <p className="capture-field-hint">{t(strings.cook.makes, { outputs: outputs.join(", ") })}</p>}
            </div>
            {onChange && <details className="capture-step" ref={step.id === newStep ? newStepDetails : undefined}>
              <summary aria-label={t(strings.capture.editStep, { name: stepName })}>{t(strings.meals.edit)}</summary>
              <MethodStepFields step={step} previous={method.steps.slice(0, stepIndex)} following={method.steps.slice(stepIndex + 1)}
                ingredients={ingredients} disabled={disabled}
                onChange={(updated) => onChange({ ...method, steps: method.steps.map((item) => item.id === updated.id ? updated : item) })}
                onRemove={() => onChange({ ...method, steps: method.steps.filter((item) => item.id !== step.id) })} />
            </details>}
          </div></li>;
        })}</ol> : <p>{t(strings.recipe.noMethod)}</p>}
        {onChange && <div className="meals-capture-actions">
          <button type="button" disabled={disabled} onClick={() => {
            const step = create(RecipeStepSchema, { id: crypto.randomUUID() });
            setNewStep(step.id);
            onChange({ ...method, steps: [...method.steps, step] });
          }}>{t(strings.capture.addStep)}</button>
        </div>}
        {onChange && <details className="capture-method-batch">
          <summary>{t(strings.capture.methodBatch)}</summary>
          <label htmlFor={`method-name-${index}`}>{t(strings.capture.methodName)}</label>
          <input id={`method-name-${index}`} value={method.name} disabled={disabled}
            onChange={(event) => onChange({ ...method, name: event.target.value })} />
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
    {onAdd && !methods?.length && <div className="meals-capture-actions">
      <button type="button" disabled={disabled} onClick={onAdd}>{t(strings.capture.addMethod)}</button>
    </div>}
  </section>;
}
