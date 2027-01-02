import { useState, type CSSProperties } from "react";
import { strings } from "../../../consts/strings";
import { i18n, useTranslation } from "../../../i18n";
import { useAcceptPadding, useDismissPaddingOffer, useEstimates, type PadOffer } from "../../data/review";
import { reasonOf } from "../../data/rpcErrors";
import { useToast } from "../../state/toast";
import { Rich } from "../../overlays/Rich";
import { LoadError, PageLoading } from "../../ui/states";
import { ratioText, Swarm, Trend } from "./charts";
import { useKindLabel } from "./kinds";

const copy = strings.observatory.review.estimates;
const stagger = (i: number, extra: CSSProperties = {}): CSSProperties => ({ ["--i" as string]: i, ...extra });
const OFFER_BOX: CSSProperties = {
  marginTop: 12, padding: "12px 14px", borderRadius: 13, flexWrap: "wrap",
  background: "color-mix(in srgb,var(--primary) 9%,transparent)", border: "1px solid color-mix(in srgb,var(--primary) 25%,transparent)",
};

/** "Estimates": how long each kind of task really takes, and the within-±20% trend (v4 Review "insights"). */
export function EstimatesView() {
  const { t } = useTranslation();
  const estimates = useEstimates();
  const kindLabel = useKindLabel();
  if (estimates.isPending) return <PageLoading />;
  if (estimates.isError) return <LoadError error={estimates.error} onRetry={() => void estimates.refetch()} />;
  const e = estimates.data;
  const tol = Math.round(e.tolerance * 100);
  const first = e.trend[0]?.pct;
  const change = e.withinPct === null || first === undefined || e.trend.length < 2
    ? t(copy.ofTasks)
    : e.withinPct > first ? t(copy.upFrom, { pct: first }) : e.withinPct < first ? t(copy.downFrom, { pct: first }) : t(copy.sameAs, { pct: first });
  return (
    <div className="row" style={{ gap: 16, flexWrap: "wrap", marginTop: 14, alignItems: "stretch" }}>
      <div className="glass rise" style={stagger(1, { padding: "18px 20px", flex: 1.5, minWidth: 340 })}>
        <div className="label">{t(copy.reallyTake)}</div>
        <div className="muted" style={{ fontSize: 13, margin: "4px 0 12px" }}>{t(copy.reallyTakeHint, { tol })}</div>
        {e.rows.length ? <Swarm rows={e.rows} tolerance={e.tolerance} kindLabel={kindLabel} /> : <div className="faint">{t(copy.empty)}</div>}
        {e.offer ? <Offer offer={e.offer} quicker={e.quicker.map(kindLabel)} /> : null}
      </div>
      <div className="glass rise" style={stagger(2, { padding: "18px 20px", flex: 1, minWidth: 280 })}>
        <div className="label">{t(copy.within, { tol })}</div>
        <div className="statrow">
          <div className="stat">
            <div className="v">{e.withinPct ?? "—"}{e.withinPct !== null ? <small>%</small> : null}</div>
            <div className="k">{change}</div>
          </div>
        </div>
        {e.trend.length ? <Trend points={e.trend} tolerancePct={tol} /> : null}
        <div className="muted" style={{ fontSize: 13, marginTop: 8 }}>{t(copy.trendNote)}</div>
      </div>
    </div>
  );
}

/** "Deep work usually takes about 30% longer than you plan." with the padding offer. */
function Offer({ offer, quicker }: { offer: PadOffer; quicker: string[] }) {
  const { t } = useTranslation();
  const toast = useToast();
  const accept = useAcceptPadding();
  const dismiss = useDismissPaddingOffer();
  const kindLabel = useKindLabel();
  const [hidden, setHidden] = useState(false);
  const [busy, setBusy] = useState(false);
  if (hidden) return null;
  const pct = Math.round((offer.multiplier - 1) * 100);
  const list = new Intl.ListFormat(i18n.language, { type: "conjunction" }).format(quicker);
  const yes = () => {
    setBusy(true);
    accept(offer.kind)
      .then((undo) => {
        setHidden(true);
        toast(t(copy.padded, { kind: t(copy.kindNoun[offer.kind]), x: ratioText(offer.multiplier) }), { ms: 3600, undo: () => { undo().catch((error: unknown) => toast(t(copy.failed, { message: reasonOf(error) }))); } });
      })
      .catch((error: unknown) => toast(t(copy.failed, { message: reasonOf(error) })))
      .finally(() => setBusy(false));
  };
  const notNow = () => {
    setBusy(true);
    setHidden(true);
    dismiss(offer.kind)
      .then(() => toast(t(copy.notNowToast), { ms: 3000 }))
      .catch((error: unknown) => {
        setHidden(false);
        toast(t(copy.failed, { message: reasonOf(error) }));
      })
      .finally(() => setBusy(false));
  };
  return (
    <div className="row" style={OFFER_BOX}>
      <span style={{ flex: 1, minWidth: 220, fontSize: 14 }}>
        <Rich k={copy.longer} values={{ kind: kindLabel(offer.kind), pct }} />
        {quicker.length ? ` ${t(quicker.length === 1 ? copy.quickerOne : copy.quicker, { kinds: list })}` : null}
      </span>
      <button type="button" className="btn primary sm" disabled={busy} onClick={yes}>{t(copy.pad[offer.kind])}</button>
      <button type="button" className="btn ghost sm" disabled={busy} onClick={notNow}>{t(copy.notNow)}</button>
    </div>
  );
}
