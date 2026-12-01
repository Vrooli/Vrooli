import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { create } from "@bufbuild/protobuf";
import { RecipeIngredientSchema, type RecipeIngredient } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import type { CatalogRevision } from "../../api/catalog";

function revisionKey(id: string, revision: bigint) {
  return `${id}:${revision.toString()}`;
}

export function IngredientEditor({ items, catalog, disabled, onChange, requiredIds }: {
  items: RecipeIngredient[];
  catalog: CatalogRevision[];
  disabled: boolean;
  onChange: (items: RecipeIngredient[]) => void;
  requiredIds: ReadonlySet<string>;
}) {
  const { t } = useTranslation();
  function change(id: string, fields: Partial<RecipeIngredient>) {
    onChange(items.map((item) => item.id === id ? { ...item, ...fields } : item));
  }

  return <fieldset className="capture-ingredients" disabled={disabled}>
    <legend>{t(strings.capture.ingredients)}</legend>
    {items.map((item, index) => {
      const selected = item.catalogRevisionId ? revisionKey(item.catalogRevisionId, item.catalogRevision) : "";
      const available = catalog.some((food) => revisionKey(food.id, food.revision) === selected);
      const required = requiredIds.has(item.id);
      return <div key={item.id} className="capture-ingredient-row" role="group" aria-label={t(strings.capture.ingredientNumber, { number: index + 1 })}>
        <label>{t(strings.capture.name)}<input required value={item.name} onChange={(event) => change(item.id, { name: event.target.value })} /></label>
        <label>{t(strings.capture.amount)}<input value={item.amount} inputMode="decimal" placeholder={t(strings.capture.unknown)} onChange={(event) => change(item.id, { amount: event.target.value })} /></label>
        <label>{t(strings.capture.unit)}<input value={item.unit} placeholder={t(strings.capture.unitHint)} onChange={(event) => change(item.id, { unit: event.target.value })} /></label>
        <label>{t(strings.capture.nutritionSource)}
          <select value={selected} onChange={(event) => {
            const food = catalog.find((option) => revisionKey(option.id, option.revision) === event.target.value);
            change(item.id, { catalogRevisionId: food?.id ?? "", catalogRevision: food?.revision ?? 0n });
          }}>
            <option value="">{t(strings.capture.unlinkedSource)}</option>
            {selected && !available && <option value={selected}>{t(strings.capture.missingSource)}</option>}
            {catalog.map((food) => <option key={revisionKey(food.id, food.revision)} value={revisionKey(food.id, food.revision)}>
              {t(strings.capture.catalogRevision, { name: [food.name, food.productName].filter(Boolean).join(" · "), unit: food.servingUnit, revision: food.revision.toString() })}
            </option>)}
          </select>
        </label>
        <button type="button" disabled={required} title={required ? t(strings.capture.ingredientInUse) : undefined} onClick={() => onChange(items.filter((ingredient) => ingredient.id !== item.id))} aria-label={t(strings.capture.removeIngredient, { number: index + 1 })}>{t(strings.capture.remove)}</button>
      </div>;
    })}
    <button type="button" onClick={() => onChange([...items, create(RecipeIngredientSchema, { id: crypto.randomUUID() })])}>{t(strings.capture.addIngredient)}</button>
  </fieldset>;
}
