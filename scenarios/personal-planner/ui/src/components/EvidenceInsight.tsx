import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { formatNumber } from "../i18n/format";

const copy = strings.review.observation;

export function EvidenceInsight({ planned, recorded }: { planned: bigint; recorded: bigint }) {
  const { t } = useTranslation();
  const difference = recorded - planned;
  const message = planned === 0n && recorded === 0n
    ? t(copy.insufficient)
    : difference === 0n
      ? t(copy.matched)
      : difference > 0n
        ? t(copy.over, { minutes: formatNumber(difference) })
        : t(copy.under, { minutes: formatNumber(-difference) });
  return (
    <section className="review-insight-card" aria-label={t(copy.region)}>
      <span className="card-kicker">{t(copy.kicker)}</span>
      <p>{message}</p>
      <small>{t(copy.compared, { planned: formatNumber(planned), recorded: formatNumber(recorded) })}</small>
    </section>
  );
}
