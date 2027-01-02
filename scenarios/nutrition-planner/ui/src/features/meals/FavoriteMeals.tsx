import { Plus } from "lucide-react";
import { Link } from "react-router-dom";
import type { Recipe } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import type { useMealWeek } from "./mealWeek";
import { strings } from "../../consts/strings";
import { getCurrentLocale, useTranslation } from "../../i18n";
import { Plate } from "../../nooch/Plate";

export function FavoriteMeals({ recipes, schedule, days, context, onPick }: {
  recipes: Recipe[];
  onPick?: () => void;
  context: string;
} & ReturnType<typeof useMealWeek>) {
  const { t } = useTranslation();
  const first = days[0];
  const last = days[6];
  const format = new Intl.DateTimeFormat(getCurrentLocale(), { weekday: "short", month: "short", day: "numeric" });
  const label = (date: string) => format.format(new Date(`${date}T12:00:00`));
  return <section className="favorite-meals" aria-labelledby="favorite-heading">
    <header>
      <h2 id="favorite-heading">{t(strings.meals.usuals)}</h2>
      {schedule && <Link to={`/week?date=${first}`}>{t(strings.meals.usualsHelp)} {label(first)} – {label(last)}</Link>}
    </header>
    <div className="favorite-plates">
      {recipes.map((recipe) => {
        const planned = schedule?.get(recipe.id);
        return <Link className="plate-tile" key={recipe.id} to={`/recipes/${encodeURIComponent(recipe.id)}/revisions/${recipe.revision}${context}`}>
          <Plate seed={recipe.id} name={recipe.name} ingredients={recipe.ingredients} />
          <strong>{recipe.name}</strong>
          {schedule && <span className="meal-days">{days.map((date) =>
            <i key={date} title={label(date)} data-planned={planned?.dates.has(date) ?? false}>{planned?.dates.has(date) && <span className="sr-only">{label(date)}</span>}</i>
          )}</span>}
          {schedule && <small>{t(strings.meals.weekCount, { count: planned?.count ?? 0 })}</small>}
        </Link>;
      })}
      {onPick && <button type="button" className="plate-tile favorite-add" onClick={onPick}>
        <span><Plus size={26} aria-hidden="true" /></span>
        <strong>{t(strings.meals.makeUsual)}</strong>
      </button>}
    </div>
  </section>;
}
