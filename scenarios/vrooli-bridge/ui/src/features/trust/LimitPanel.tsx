import { Select } from "@vrooli/react-component-library/Select/2";

import { LEVELS } from "../../api/access";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { errorMessage } from "../../lib/errorMessage";
import { useReceivedAccessQuery, useSetLimitMutation } from "./queries";

const words = {
  "look-only": strings.trust.limit.look,
  operate: strings.trust.limit.jobs,
  "full-control": strings.trust.limit.anything,
} as const;

/** What the first computer may do on this one. Hidden on a computer that joined no other. */
export function LimitPanel() {
  const { t } = useTranslation();
  const { data } = useReceivedAccessQuery();
  const change = useSetLimitMutation();
  if (!data?.joined) return null;

  return (
    <section
      data-testid={selectors.trust.limit.panel}
      aria-labelledby="trust-limit-heading"
      className="rounded-panel border border-app-border bg-app-surface p-4"
    >
      <h3 id="trust-limit-heading" className="text-sm font-semibold text-app-foreground">{t(strings.trust.limit.heading)}</h3>
      <Select
        aria-labelledby="trust-limit-heading"
        data-testid={selectors.trust.limit.level}
        className="mt-3 h-11 w-full rounded-control border border-app-border bg-app-background px-2 text-sm text-app-foreground"
        options={LEVELS.map((level) => ({ value: level, label: t(words[level]) }))}
        value={change.isPending ? change.variables : data.allowedLevel}
        onValueChange={(level) => { change.mutate(level); }}
        disabled={change.isPending}
      />
      {data.limitUnreadable ? (
        <p role="alert" className="mt-2 text-sm text-app-danger">{t(strings.trust.limit.unreadable)}</p>
      ) : data.limitSetBy ? (
        <p className="mt-2 break-words text-sm text-app-muted-foreground">{t(strings.trust.limit.setBy, { who: data.limitSetBy })}</p>
      ) : null}
      <p className="mt-2 text-sm text-app-muted-foreground">{t(strings.trust.limit.note)}</p>
      {change.error ? <p role="alert" className="mt-2 text-sm text-app-danger">{errorMessage(change.error, t)}</p> : null}
    </section>
  );
}
