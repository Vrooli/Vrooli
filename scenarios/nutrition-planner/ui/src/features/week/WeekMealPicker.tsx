import type { Ref } from "react";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { mealSlotLabel } from "./weekCopy";

const copy = strings.week;

type MealOption = { id: string; name: string };

export function WeekMealPicker({ id, slot, suggested, other = [], value, onChange, disabled, pickerRef }: {
  id: string;
  slot: string;
  suggested: MealOption[];
  other?: MealOption[];
  value: string;
  onChange: (id: string) => void;
  disabled?: boolean;
  pickerRef?: Ref<HTMLSelectElement>;
}) {
  const { t } = useTranslation();
  return <>
    <label className="mt-4 block text-sm font-medium text-app-foreground" htmlFor={id}>{t(copy.replacement)}</label>
    <select ref={pickerRef} id={id} className="mt-1 min-h-11 w-full rounded border bg-app-surface px-3"
      value={value} disabled={disabled} onChange={(event) => onChange(event.target.value)}>
      <option value="">{t(copy.chooseMeal)}</option>
      {suggested.length > 0 && <optgroup label={t(copy.suggestedFor, { slot: mealSlotLabel(slot) })}>{suggested.map((recipe) => <option key={recipe.id} value={recipe.id}>{recipe.name}</option>)}</optgroup>}
      {other.length > 0 && <optgroup label={t(copy.otherMeals)}>{other.map((recipe) => <option key={recipe.id} value={recipe.id}>{recipe.name}</option>)}</optgroup>}
    </select>
  </>;
}
