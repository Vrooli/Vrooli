import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { mealBlockURL, type MealBlock } from "./mealCalendar";

export function ScheduleMealLink({ calendarURL, ...props }: MealBlock & { calendarURL?: string }) {
  const { t } = useTranslation();
  const href = mealBlockURL(calendarURL ?? "", props);
  if (!href) return null;
  return <a href={href} target="_blank" rel="noreferrer">{t(props.kind === "cook" ? strings.mealCalendar.scheduleCooking : strings.mealCalendar.schedulePrep)}</a>;
}
