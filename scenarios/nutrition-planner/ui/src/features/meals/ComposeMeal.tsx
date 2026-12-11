import { useEffect, useId, useRef, useState } from "react";
import { ArrowLeft, Layers3 } from "lucide-react";
import { Link, type To } from "react-router-dom";
import { ConnectError } from "@connectrpc/connect";
import type { Recipe } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import { createRecipe } from "../../api/recipes";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import "./composition.css";

const text = strings.mealComposition;
const families = {
  grain_bowl: { label: text.grainBowl, slots: ["protein", "grain", "vegetable"] },
  plate: { label: text.plate, slots: ["protein", "vegetable", "side"] },
  component: { label: text.component, slots: ["base", "addition"] },
} as const;
type Family = keyof typeof families;
type Slot = (typeof families)[Family]["slots"][number];
type Selection = { recipe?: Recipe; methodId: string; servings: string };

const emptyChoice: Selection = { methodId: "", servings: "1" };

function usableMethods(recipe: Recipe) {
  return recipe.methods.filter((method) => method.id && (method.steps.length > 0 || method.preparationMode === "ready_to_eat") &&
    method.steps.every((step) => step.instruction.trim()));
}

function versionKey(recipe: Recipe) {
  return JSON.stringify([recipe.id, recipe.revision.toString()]);
}

export function ComposeMeal({ recipes, workspaceId, back, onSaved }: {
  recipes: Recipe[]; workspaceId: string; back: To; onSaved: (recipe: Recipe) => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const heading = useRef<HTMLHeadingElement>(null);
  const idempotencyKey = useRef<string>();
  const [family, setFamily] = useState<Family>("grain_bowl");
  const [selection, setSelection] = useState<Partial<Record<Slot, Selection>>>({});
  const [name, setName] = useState("");
  const [canonicalYield, setCanonicalYield] = useState("1");
  const [instruction, setInstruction] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const options = recipes.filter((recipe) => !recipe.archived && recipe.revision > 0n &&
    Number(recipe.canonicalYield) > 0 && recipe.ingredients.length > 0 && usableMethods(recipe).length > 0);
  const slots = families[family].slots;
  const canChoose = options.length >= slots.length;

  useEffect(() => {
    heading.current?.focus();
    const main = heading.current?.closest("main");
    if (main) main.scrollTop = 0;
  }, []);

  function updateChoice(slot: Slot, choice: Selection) {
    setSelection((previous) => ({ ...previous, [slot]: choice }));
  }

  async function save() {
    if (saving || !workspaceId || !canChoose) return;
    const choices = slots.flatMap((slot) => {
      const choice = selection[slot];
      if (!choice?.recipe) return [];
      return [{
        slot, servings: choice.servings, methodId: choice.methodId,
        source: { recipeId: choice.recipe.id, revision: choice.recipe.revision },
      }];
    });
    if (choices.length !== slots.length) return;
    setError("");
    setSaving(true);
    const key = idempotencyKey.current ??= crypto.randomUUID();
    try {
      const recipe = await createRecipe({
        workspaceId, name, canonicalYield, idempotencyKey: key,
        composition: { family, choices, assemblyInstruction: instruction.trim() || t(text.defaultInstruction) },
      });
      onSaved(recipe);
    } catch (reason) {
      setError(ConnectError.from(reason).rawMessage || t(text.saveError));
    } finally {
      setSaving(false);
    }
  }

  return <section className="meal-composer" aria-labelledby={id + "-title"}>
    <header className="capture-heading">
      <Link className="recipe-back" to={back}><ArrowLeft size={16} aria-hidden /> {t(text.back)}</Link>
      <h1 id={id + "-title"} ref={heading} tabIndex={-1}>{t(text.title)}</h1>
      <p>{t(text.intro)}</p>
    </header>
    <form className="meal-composer-form" aria-label={t(text.title)} onSubmit={(event) => { event.preventDefault(); void save(); }}
      onChange={() => { idempotencyKey.current = undefined; setError(""); }}>
      <div className="capture-panel meal-composer-details">
        <h2><Layers3 size={20} aria-hidden /> {t(text.family)}</h2>
        <label htmlFor={id + "-family"}>{t(text.template)}</label>
        <select id={id + "-family"} value={family} disabled={saving} onChange={(event) => {
          const next = Object.keys(families).find((key): key is Family => key === event.target.value);
          if (next) { setFamily(next); setSelection({}); }
        }}>
          {Object.entries(families).map(([key, value]) => <option key={key} value={key}>{t(value.label)}</option>)}
        </select>
        <label htmlFor={id + "-name"}>{t(strings.meals.mealName)}</label>
        <input id={id + "-name"} required maxLength={160} disabled={saving} value={name} onChange={(event) => setName(event.target.value)} />
        <label htmlFor={id + "-yield"}>{t(text.mealServings)}</label>
        <input id={id + "-yield"} type="number" step="any" min="0.01" required disabled={saving} value={canonicalYield} onChange={(event) => setCanonicalYield(event.target.value)} />
      </div>
      <div className="capture-panel meal-composer-choices">
        <h2>{t(text.components)}</h2>
        <p className="capture-field-hint">{t(text.portionHelp)}</p>
        {workspaceId && !canChoose && <p className="capture-notice" role="status">{t(text.needsRecipes, { count: slots.length })}</p>}
        {slots.map((slot) => {
          const current = selection[slot] ?? emptyChoice;
          const methods = current.recipe ? usableMethods(current.recipe) : [];
          const fieldId = id + "-" + slot;
          return <fieldset className="meal-composer-choice" key={slot}>
            <legend>{t(text.slot[slot])}</legend>
            <div className="meal-composer-choice-field">
              <label htmlFor={fieldId}>{t(text.savedRecipe)}</label>
              <select id={fieldId} required disabled={saving || !canChoose} value={current.recipe ? versionKey(current.recipe) : ""}
                onChange={(event) => {
                  const recipe = options.find((item) => versionKey(item) === event.target.value);
                  updateChoice(slot, { ...current, recipe, methodId: recipe ? (usableMethods(recipe)[0]?.id ?? "") : "" });
                }}>
                <option value="">{t(text.chooseRecipe)}</option>
                {options.map((recipe) => <option key={recipe.id} value={versionKey(recipe)}
                  disabled={slots.some((other) => other !== slot && selection[other]?.recipe?.id === recipe.id)}>
                  {t(text.revisionOption, { name: recipe.name, revision: recipe.revision.toString() })}
                </option>)}
              </select>
            </div>
            <div className="meal-composer-choice-field">
              <label htmlFor={fieldId + "-servings"}>{t(text.componentServings)}</label>
              <input id={fieldId + "-servings"} type="number" required step="any" min="0.01" disabled={saving || !current.recipe}
                value={current.servings} onChange={(event) => updateChoice(slot, { ...current, servings: event.target.value })} />
            </div>
            {methods.length > 1 && <div className="meal-composer-choice-field meal-composer-method">
              <label htmlFor={fieldId + "-method"}>{t(strings.recipe.preparationMethod)}</label>
              <select id={fieldId + "-method"} value={current.methodId} disabled={saving} onChange={(event) => updateChoice(slot, { ...current, methodId: event.target.value })}>
                {methods.map((method) => <option key={method.id} value={method.id}>{method.name || method.id}</option>)}
              </select>
            </div>}
          </fieldset>;
        })}
        <label htmlFor={id + "-instruction"}>{t(text.instruction)}</label>
        <textarea id={id + "-instruction"} rows={2} maxLength={2000} disabled={saving} value={instruction}
          placeholder={t(text.defaultInstruction)} onChange={(event) => setInstruction(event.target.value)} />
        {error && <p className="capture-notice capture-notice-error" role="alert">{error}</p>}
        <div className="meals-capture-actions">
          <button type="submit" className="recipe-control recipe-primary" disabled={saving || !workspaceId || !canChoose}>
            {t(saving ? text.saving : text.save)}
          </button>
        </div>
      </div>
    </form>
  </section>;
}
