// The artifact status endpoint reports file presence. Verification has its own run status.
import { useTranslation } from "../../i18n";

export type PillStatus = "fresh" | "missing" | "needs_generate";

interface Props {
  status: PillStatus;
  testId?: string;
}

function tone(status: PillStatus): string {
  switch (status) {
    case "fresh":
      return "bg-app-surface-muted text-app-foreground";
    case "missing":
    case "needs_generate":
      return "bg-app-warning/20 text-app-warning";
  }
}

function label(status: PillStatus, t: ReturnType<typeof useTranslation>["t"]): string {
  switch (status) {
    case "fresh":
      return t("artifacts.statusPresent", { defaultValue: "Files present" });
    case "missing":
      return t("artifacts.statusMissing", { defaultValue: "Needs generate" });
    case "needs_generate":
      return t("artifacts.statusNeedsGenerate", { defaultValue: "Needs generate" });
  }
}

export function ArtifactStatusPill({ status, testId }: Props) {
  const { t } = useTranslation();
  return (
    <span
      data-testid={testId ?? `artifact-status-${status}`}
      className={`inline-flex items-center rounded-pill px-2.5 py-0.5 text-xs font-medium ${tone(status)}`}
    >
      {label(status, t)}
    </span>
  );
}
