import { create } from "@bufbuild/protobuf";
import { useId } from "react";
import { RecipeIngredientAllocationSchema, type Recipe, type RecipeStep } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

function toggle(values: string[], value: string, checked: boolean) {
  return checked ? [...values, value] : values.filter((item) => item !== value);
}

export function MethodStepFields({ step, previous, following, ingredients, disabled, onChange, onRemove }: {
  step: RecipeStep;
  previous: RecipeStep[];
  following: RecipeStep[];
  ingredients: Recipe["ingredients"];
  disabled?: boolean;
  onChange: (step: RecipeStep) => void;
  onRemove: () => void;
}) {
  const { t } = useTranslation();
  const fieldId = useId();
  const outputsInUse = following.some((next) => next.inputs.some((id) => step.outputs.includes(id)));
  const stepInUse = outputsInUse || following.some((next) => next.dependsOn.includes(step.id));

  return <fieldset className="capture-step-fields" disabled={disabled}>
    <label>{t(strings.capture.stepTitle)}<input value={step.title} onChange={(event) => onChange({ ...step, title: event.target.value })} /></label>
    <label htmlFor={`${fieldId}-instructions`}>{t(strings.capture.instructions)}</label>
    <textarea id={`${fieldId}-instructions`} value={step.instruction}
      onChange={(event) => onChange({ ...step, instruction: event.target.value })} />
    <div className="capture-step-times">
      <label>{t(strings.capture.activeMinutes)}<input type="number" min="0" step="1" max="2147483647" value={step.activeMinutes ?? ""}
        onChange={(event) => onChange({ ...step, activeMinutes: event.target.value === "" ? undefined : event.target.valueAsNumber })} /></label>
      <label>{t(strings.capture.passiveMinutes)}<input type="number" min="0" step="1" max="2147483647" value={step.passiveMinutes ?? ""}
        onChange={(event) => onChange({ ...step, passiveMinutes: event.target.value === "" ? undefined : event.target.valueAsNumber })} /></label>
    </div>
    {ingredients.length > 0 && <fieldset className="capture-step-options">
      <legend>{t(strings.capture.stepIngredients)}</legend>
      {ingredients.filter((ingredient) => ingredient.name.trim()).map((ingredient) => {
        const allocation = step.allocations.find((item) => item.ingredientId === ingredient.id);
        const included = step.inputs.includes(ingredient.id) || Boolean(allocation);
        return <div key={ingredient.id}>
          <label className="capture-batch-checkbox">
            <input type="checkbox" checked={included} onChange={(event) => onChange({
              ...step, inputs: toggle(step.inputs.filter((id) => id !== ingredient.id), ingredient.id, event.target.checked),
              allocations: step.allocations.filter((item) => item.ingredientId !== ingredient.id),
            })} />
            {ingredient.name}
          </label>
          {included && <label>{t(strings.capture.amountUsed, { name: ingredient.name, unit: ingredient.unit || t(strings.capture.unit) })}
            <input inputMode="decimal" value={allocation?.amount ?? ""} placeholder={t(strings.capture.unknown)} onChange={(event) => {
              const amount = event.target.value;
              onChange({
                ...step, inputs: toggle(step.inputs.filter((id) => id !== ingredient.id), ingredient.id, !amount.trim()),
                allocations: [...step.allocations.filter((item) => item.ingredientId !== ingredient.id),
                  ...(amount.trim() ? [create(RecipeIngredientAllocationSchema, { ingredientId: ingredient.id, amount })] : [])],
              });
            }} />
          </label>}
        </div>;
      })}
    </fieldset>}
    {previous.length > 0 && <fieldset className="capture-step-options">
      <legend>{t(strings.capture.stepDependencies)}</legend>
      {previous.map((prior, index) => {
        const linkedOutput = prior.outputs.some((id) => step.inputs.includes(id));
        return <div key={prior.id}>
          <label className="capture-batch-checkbox">
            <input type="checkbox" checked={step.dependsOn.includes(prior.id)} disabled={linkedOutput} onChange={(event) =>
              onChange({ ...step, dependsOn: toggle(step.dependsOn, prior.id, event.target.checked) })} />
            {prior.title.trim() || t(strings.recipe.untitledStep, { number: index + 1 })}
          </label>
          {prior.outputs.filter((id) => id.trim()).map((output, outputIndex) => <label key={outputIndex} className="capture-batch-checkbox">
            <input type="checkbox" checked={step.inputs.includes(output)} onChange={(event) => onChange({
              ...step,
              inputs: toggle(step.inputs, output, event.target.checked),
              dependsOn: event.target.checked && !step.dependsOn.includes(prior.id) ? [...step.dependsOn, prior.id] : step.dependsOn,
            })} />
            {t(strings.capture.useOutput, { output })}
          </label>)}
        </div>;
      })}
    </fieldset>}
    <label htmlFor={`${fieldId}-outputs`}>{t(strings.capture.stepOutputs)}</label>
    <textarea id={`${fieldId}-outputs`} aria-describedby={`${fieldId}-outputs-help`} rows={2} value={step.outputs.join("\n")} readOnly={outputsInUse}
      onChange={(event) => onChange({ ...step, outputs: event.target.value.split("\n") })} />
    <p id={`${fieldId}-outputs-help`} className="capture-field-hint">{t(outputsInUse ? strings.capture.outputInUse : strings.capture.stepOutputsHelp)}</p>
    <button type="button" disabled={stepInUse} onClick={onRemove}>{t(strings.capture.removeStep)}</button>
  </fieldset>;
}
