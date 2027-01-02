import { Button } from "@vrooli/react-component-library/Button/2";

import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { errorMessage } from "../../lib/errorMessage";
import { useAnswerAskMutation, useReceivedAccessQuery } from "./queries";

/** The first computer asks a person here to lift the limit. Hidden without a question. */
export function ReceivedAsksPanel() {
  const { t } = useTranslation();
  const query = useReceivedAccessQuery();
  const answer = useAnswerAskMutation();
  const asks = query.data?.asks ?? [];
  if (asks.length === 0) return null;

  return (
    <section
      data-testid={selectors.trust.asks.panel}
      aria-labelledby="trust-asks-heading"
      className="rounded-panel border border-app-warning/40 bg-app-warning/10 p-4"
    >
      <h3 id="trust-asks-heading" className="text-sm font-semibold text-app-foreground">
        {t(strings.trust.asks.heading)}
      </h3>
      <ul className="mt-3 flex flex-col gap-3">
        {asks.map((ask) => (
          <li
            key={ask.id}
            data-testid={selectors.trust.asks.row({ id: ask.id })}
            className="rounded-control border border-app-border bg-app-background p-3"
          >
            <p className="break-words text-sm font-medium text-app-foreground">
              {t(ask.level === "full-control" ? strings.trust.asks.anything : strings.trust.asks.jobs, { who: ask.askedBy })}
            </p>
            <p className="mt-1 break-words text-sm text-app-muted-foreground">{ask.reason}</p>
            <div className="mt-3 flex flex-wrap gap-2">
              {[true, false].map((allow) => (
                <Button
                  key={String(allow)}
                  type="button"
                  className="min-h-11"
                  variant={allow ? undefined : "secondary"}
                  data-testid={(allow ? selectors.trust.asks.allow : selectors.trust.asks.refuse)({ id: ask.id })}
                  disabled={answer.isPending}
                  onClick={() => { answer.mutate({ id: ask.id, allow }); }}
                >
                  {t(allow ? strings.trust.asks.allow : strings.trust.asks.refuse)}
                </Button>
              ))}
            </div>
            {answer.error && answer.variables.id === ask.id ? (
              <p role="alert" className="mt-2 text-xs text-app-danger">{errorMessage(answer.error, t)}</p>
            ) : null}
          </li>
        ))}
      </ul>
    </section>
  );
}
