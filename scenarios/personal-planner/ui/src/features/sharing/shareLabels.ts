import { strings } from "../../consts/strings";
import { getCurrentLocale } from "../../i18n";

export const copy = strings.pages.sharing;

export function localTimestamp(unixSeconds: bigint) {
  const date = new Date(Number(unixSeconds) * 1000);
  return Number.isNaN(date.getTime()) ? "—" : new Intl.DateTimeFormat(getCurrentLocale(), {
    dateStyle: "medium", timeStyle: "short",
  }).format(date);
}
