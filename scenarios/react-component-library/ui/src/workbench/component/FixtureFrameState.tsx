import { useTranslation } from "../../i18n";
import type { FixtureStatus } from "./FixtureFrame";

/**
 * The loading and failure chrome of one fixture frame. A failure sits over the
 * last ready frame when there is one (`covering`), so a failed reload never
 * blanks a specimen that was already on screen.
 */
export function FixtureFrameState({
  status,
  message,
  covering,
  onRetry,
}: {
  status: FixtureStatus;
  message: string;
  covering: boolean;
  onRetry?: () => void;
}) {
  const { t } = useTranslation();
  if (status === "error") {
    return (
      <span
        className="wb-fixture-state is-error"
        role="alert"
        style={
          covering
            ? {
                position: "absolute",
                inset: "auto 6px 6px",
                zIndex: 1,
                height: "auto",
                borderRadius: 6,
              }
            : undefined
        }
      >
        <span>
          {message ||
            t("workbench.component.fixtureError", { defaultValue: "The specimen did not render." })}
        </span>
        {onRetry ? (
          <button
            type="button"
            className="wb-btn ghost sm"
            data-testid="fixture-retry"
            onClick={onRetry}
          >
            {t("workbench.component.fixtureRetry", { defaultValue: "Try again" })}
          </button>
        ) : null}
      </span>
    );
  }
  if (!covering && status === "loading") {
    return (
      <span className="wb-fixture-state" role="status">
        <span>
          {t("workbench.component.fixtureLoading", { defaultValue: "Loading specimen…" })}
        </span>
      </span>
    );
  }
  return null;
}
