import type { Run } from "../../api/studio";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

export function RunReceipt({ run }: { run: Run }) {
  const { t } = useTranslation();
  const w = strings.workspace;
  const steps = run.steps ?? [];
  if (!steps.length) return null;
  const models = [...new Set(steps.map((step) => step.model).filter(Boolean))];
  return (
    <details className="claim-notes break-words">
      <summary>
        {t(w.modelReceipt)}
        {models.length > 0 && " · " + models.join(", ")}
      </summary>
      <p className="mt-2">{t(w.recordedUsage)}</p>
      <ol className="my-2 grid gap-2">
        {steps.map((step, index) => (
          <li className="grid gap-1 border-t pt-2" key={index}>
            <strong>
              {step.name} · {step.role}
            </strong>
            {(step.provider || step.model) && (
              <span>
                {[step.provider, step.model].filter(Boolean).join(" · ")}
              </span>
            )}
            <span>
              {[
                step.inputTokens > 0 &&
                  [t(w.inputTokens), step.inputTokens].join(" "),
                step.outputTokens > 0 &&
                  [t(w.outputTokens), step.outputTokens].join(" "),
                step.costMicros > 0 &&
                  (step.costMicros / 1e6).toFixed(6) + " USD",
              ]
                .filter(Boolean)
                .join(" · ")}
            </span>
          </li>
        ))}
      </ol>
    </details>
  );
}
