import { basisGlyph } from "./reviewBasis";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

import { type ReviewNumber } from "../api/review";

/** How a sensor reads: the operator's, an AI critic's, a check's, or nothing. */
function basisLabel(basis: string | null | undefined): string {
  if (basis === "operator") return "you";
  if (basis === "critic") return "AI critic";
  if (basis === "check") return "check";
  return "unscored";
}

export function NumberChip({ value }: { value: ReviewNumber | null }) {
  const { t } = useTranslation();

  if (!value || value.n === null) {
    return (
      <span className="rounded-control bg-app-surface-muted px-2 py-1 text-xs text-app-muted-foreground">
        {t(strings.reviewLedger.notScored)}
      </span>
    );
  }
  return (
    <span
      className="inline-flex items-center gap-1 rounded-control bg-app-surface-muted px-2 py-1 text-xs font-medium"
      data-basis={value.basis ?? "none"}
      data-confident={value.confident}
      title={`${basisLabel(value.basis)}${value.confident ? "" : " · provisional"}`}
    >
      {basisGlyph(undefined, value.basis)} {value.n}/10 ·{" "}
      {basisLabel(value.basis)}
      {!value.confident && (
        <span className="text-app-muted-foreground">
          {" "}
          {t(strings.reviewLedger.provisional)}
        </span>
      )}
    </span>
  );
}
