import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { create } from "@bufbuild/protobuf";
import { useEffect, useRef, useState } from "react";
import { RecipeIngredientSchema, type RecipeIngredient } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import type { CatalogRevision } from "../../api/catalog";

function revisionKey(id: string, revision: bigint) {
  return `${id}:${revision.toString()}`;
}

export function IngredientEditor({ items, catalog, disabled, onChange, requiredIds, summarized, adapting }: {
  items: RecipeIngredient[];
  catalog: CatalogRevision[];
  disabled: boolean;
  onChange: (items: RecipeIngredient[]) => void;
  requiredIds: ReadonlySet<string>;
  summarized?: boolean;
  adapting?: boolean;
}) {
  const { t } = useTranslation();
  const [newItem, setNewItem] = useState("");
  const newItemDetails = useRef<HTMLDetailsElement>(null);
  useEffect(() => {
    if (!newItemDetails.current) return;
    newItemDetails.current.open = true;
    newItemDetails.current.querySelector("input")?.focus();
    setNewItem("");
  }, [newItem]);
  function change(id: string, fields: Partial<RecipeIngredient>) {
    onChange(items.map((item) => item.id === id ? { ...item, ...fields } : item));
  }

  return <fieldset className="capture-ingredients" disabled={disabled}>
    <legend>{t(strings.capture.ingredients)}</legend>
    {items.map((item, index) => {
      const selected = item.catalogRevisionId ? revisionKey(item.catalogRevisionId, item.catalogRevision) : "";
      const available = catalog.some((food) => revisionKey(food.id, food.revision) === selected);
      const required = requiredIds.has(item.id);
      const fields = <div className="capture-ingredient-row" role="group" aria-label={t(strings.capture.ingredientNumber, { number: index + 1 })}>
        <label>{t(strings.capture.name)}<input required value={item.name} onChange={(event) => {
          const name = event.target.value;
          const identityChanged = adapting && item.name.trim().toLowerCase() !== name.trim().toLowerCase();
          change(item.id, identityChanged ? { name, catalogRevisionId: "", catalogRevision: 0n } : { name });
        }} /></label>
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
      return summarized ? <details key={item.id} className="capture-ingredient" ref={item.id === newItem ? newItemDetails : undefined}>
        <summary>
          <span className="capture-ingredient-copy"><strong>{item.name || t(strings.capture.ingredientNumber, { number: index + 1 })}</strong>
            <small>{item.amount ? [item.amount, item.unit].filter(Boolean).join(" ") : t(strings.capture.unknown)}</small></span>
          <span className="capture-ingredient-edit">{t(strings.meals.edit)}</span>
        </summary>
        {fields}
      </details> : <div key={item.id}>{fields}</div>;
    })}
    <button type="button" onClick={() => {
      const item = create(RecipeIngredientSchema, { id: crypto.randomUUID() });
      if (summarized) setNewItem(item.id);
      onChange([...items, item]);
    }}>{t(strings.capture.addIngredient)}</button>
  </fieldset>;
}
