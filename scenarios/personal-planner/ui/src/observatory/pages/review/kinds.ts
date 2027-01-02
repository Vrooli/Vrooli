import { useCallback } from "react";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import type { WorkKind } from "../../model/items";

const KIND_LABELS = strings.observatory.review.kinds;
const isKind = (k: string): k is WorkKind => k in KIND_LABELS;

/** A work kind as Review names it ("Deep work", "Errands"); unknown kinds read as "Other". */
export function useKindLabel() {
  const { t } = useTranslation();
  return useCallback((kind: string) => t(isKind(kind) ? KIND_LABELS[kind] : KIND_LABELS.other), [t]);
}
