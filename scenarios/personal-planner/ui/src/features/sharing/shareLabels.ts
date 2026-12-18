import { SharedField } from "@vrooli/proto-types/personal-planner/v1/sharing/sharing_pb";

import { strings } from "../../consts/strings";
import { getCurrentLocale } from "../../i18n";

export const copy = strings.pages.sharing;
export const fieldLabels = {
  [SharedField.RESULT]: copy.result,
  [SharedField.PROMISED_BOUNDARY]: copy.promisedBoundary,
  [SharedField.STATUS]: copy.status,
  [SharedField.UPDATED_AT]: copy.updatedAt,
  [SharedField.FORECAST]: copy.forecast,
  [SharedField.COMPLETION_CRITERIA]: copy.criteria,
  [SharedField.REASON]: copy.reason,
  [SharedField.NOTE]: copy.note,
  [SharedField.HISTORY]: copy.history,
};
export const fields = [
  SharedField.RESULT, SharedField.PROMISED_BOUNDARY, SharedField.STATUS,
  SharedField.UPDATED_AT, SharedField.FORECAST, SharedField.COMPLETION_CRITERIA,
  SharedField.REASON, SharedField.NOTE, SharedField.HISTORY,
] as const;

export function localTimestamp(unixSeconds: bigint) {
  const date = new Date(Number(unixSeconds) * 1000);
  return Number.isNaN(date.getTime()) ? "—" : new Intl.DateTimeFormat(getCurrentLocale(), {
    dateStyle: "medium", timeStyle: "short",
  }).format(date);
}
