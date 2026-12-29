/*
 * The plate generator — public entry point.
 *
 * A pure, deterministic SVG drawing of a meal. The dish *form* (bowl, cookie,
 * burger, mug, …) is inferred from the recipe's own signals or set explicitly
 * through `art.form`, then drawn by the matching renderer in `plateForms.ts`.
 * Given the same seed and ingredients it always draws the same face, so it is
 * safe to compute during render. States: `full` (planned), `eaten` (remnants),
 * `skipped` (outline), `cooking` (steam), `box` (a prepped portion container).
 */
import { buildContext, FORMS, type FormKey } from "./plateForms";
import { boxScene, genericRemnant, skippedOutline, steam, tickMark } from "./plateCanvas";
import type { PlateInput, PlateState } from "./plateTypes";

export type { DerivedItem, FoodShape, IngredientFood, PlateArt, PlateIngredient, PlateInput, PlateState } from "./plateTypes";
export { deriveForm, FORM_KEYS, FORMS, resolveForm } from "./plateForms";
export type { FormKey } from "./plateForms";

/** Draw a plate for a meal. Returns a complete `<svg>` string (aria-hidden). */
export function renderPlate(input: PlateInput, options: { state?: PlateState; tick?: boolean } = {}): string {
  const ctx = buildContext(input, options);
  const form = ctx.form as FormKey;
  const def = FORMS[form];
  const clip = ctx.state === "box" ? '<rect x="13" y="19" width="74" height="62" rx="9"/>' : def.clip;
  const defs = `<defs><clipPath id="${ctx.id}">${clip}</clipPath><radialGradient id="${ctx.id}g" cx="50%" cy="46%" r="52%"><stop offset=".62" stop-color="#000" stop-opacity="0"/><stop offset="1" stop-color="#000" stop-opacity=".2"/></radialGradient></defs>`;
  let body: string;
  if (ctx.state === "box") body = boxScene(ctx);
  else if (ctx.state === "skipped") body = skippedOutline(def.outline);
  else {
    body = ctx.state === "eaten" ? (def.remnant ? def.remnant(ctx) : genericRemnant(ctx)) : def.scene(ctx);
    if (ctx.state === "cooking") body += steam();
    if (ctx.state === "eaten" && ctx.tick) body += tickMark();
  }
  return `<svg class="plate st-${ctx.state} form-${form}" viewBox="0 0 100 100" aria-hidden="true">${defs}${body}</svg>`;
}
