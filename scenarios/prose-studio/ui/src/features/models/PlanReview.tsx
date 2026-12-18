import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";

import type { Preview } from "./preview";
export function PlanReview({ plan }: { plan: Preview }) {
  const { t } = useTranslation();
  const w = strings.workspace;
  const fields = [
    ["--base", w.trainingBase],
    ["--dataset-id", w.trainingCorpus],
    ["--dataset-split", w.planSplit],
    ["--recipe", w.planRecipe],
    ["--epochs", w.planEpochs],
    ["--rank", w.planRank],
  ] as const;
  return (
    <section className="mt-4 grid min-w-0 gap-3 rounded-lg border border-app-border bg-app-background p-4 text-sm">
      <h3 className="font-semibold break-all">
        {t(w.planReview)} · {plan.job_id}
      </h3>
      {plan.invocations.map(({ engine, args }, index) => (
        <div key={index}>
          <p className="mb-2 font-mono text-xs">{engine}</p>
          <dl className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
            {fields.map(([flag, label]) => {
              const i = args.indexOf(flag);
              const value = i < 0 ? undefined : args[i + 1];
              if (!value) return null;
              return (
                <div key={flag}>
                  <dt className="text-xs text-app-muted-foreground">
                    {t(label)}
                  </dt>
                  <dd className="break-all font-medium">
                    {flag === "--base"
                      ? value.split("/").filter(Boolean).at(-1)
                      : value}
                  </dd>
                </div>
              );
            })}
          </dl>
        </div>
      ))}
      <details>
        <summary className="cursor-pointer">{t(w.planDetails)}</summary>
        <pre className="mt-2 max-h-64 overflow-auto whitespace-pre-wrap break-all text-xs">
          {JSON.stringify(plan, null, 2)}
        </pre>
      </details>
    </section>
  );
}
