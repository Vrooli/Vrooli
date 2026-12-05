import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { formatNumber } from "../i18n/format";

type Calibration = { avgErrorPercent: number; sampleSize: number; accuracyTrend: number[] };
const copy = strings.calibration;

export function CalibrationCard({ calibration, isLoading, unavailable = false }: {
  calibration?: Calibration;
  isLoading: boolean;
  unavailable?: boolean;
}) {
  const { t } = useTranslation();
  if (isLoading || unavailable) return (
    <section className="calibration-card" role={unavailable ? "alert" : "status"}>
      <span className="card-kicker">{t(copy.title)}</span>
      <h2>{t(unavailable ? copy.unavailable : copy.loading)}</h2>
    </section>
  );
  if (!calibration || calibration.sampleSize === 0) return (
    <section className="calibration-card">
      <span className="card-kicker">{t(copy.title)}</span>
      <h2>{t(copy.firstReading)}</h2>
      <p>{t(copy.firstDescription)}</p>
    </section>
  );

  const { avgErrorPercent, sampleSize, accuracyTrend } = calibration;
  const headline = avgErrorPercent > 0 ? copy.over : avgErrorPercent < 0 ? copy.under : copy.matched;
  const trend = Array.isArray(accuracyTrend) && accuracyTrend.length ? accuracyTrend : [avgErrorPercent];
  const minimum = Math.min(...trend);
  const spread = Math.max(1, Math.max(...trend) - minimum);
  const points = trend.map((value, index) => {
    const x = trend.length === 1 ? 50 : index * 100 / (trend.length - 1);
    const y = 88 - (value - minimum) * 76 / spread;
    return `${x},${y}`;
  }).join(" ");

  return (
    <section className="calibration-card">
      <span className="card-kicker">{t(copy.title)}</span>
      <h2>{t(headline, { percent: formatNumber(Math.abs(avgErrorPercent) / 100, { style: "percent", maximumFractionDigits: 0 }) })}</h2>
      <p>{t(copy.observation)}</p>
      <div className="calibration-sparkline" role="img" aria-label={t(copy.trend, { samples: formatNumber(sampleSize) })}>
        <svg viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden="true"><polyline points={points} /></svg>
      </div>
      <small>{t(copy.readings, { samples: formatNumber(sampleSize) })}</small>
    </section>
  );
}
