import { ArrowRight, Cloud, Server } from "lucide-react";
import { Link } from "react-router-dom";

import { hostedLimit, useCompute } from "../api/compute";
import { scenarioOrigin } from "../api/scenarioOrigin";
import { useSurfaces } from "../api/surfaces";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import type { Kind } from "./identity";
import "./capacity.css";

const copy = strings.capacity;

interface Props {
  kind?: Kind | "all";
  close?: () => void;
}

// A rental is never a connected device. Website checks use a browser, but
// give no interactive desktop, phone, or personal tab to the customer.
export function CapacityOffers({ kind, close }: Props) {
  if (kind && kind !== "all" && kind !== "browser") return null;
  return <BrowserOffers close={close} />;
}

function BrowserOffers({ close }: Pick<Props, "close">) {
  const { t } = useTranslation();
  const { data: inventory } = useSurfaces();
  const { data } = useCompute();
  const hosted = inventory?.browserbase;
  const limit = hostedLimit(inventory);
  const offers = data?.online && scenarioOrigin(data.manager_url, "compute-manager") ? data.offers : [];
  if (!hosted && !offers.length) return null;
  return (
    <section className="capacity-offers" aria-label={t(copy.options)}>
      <h2>{t(copy.options)}</h2>
      {hosted && (
        <Link className="capacity-route" to="/settings?section=compute&use=browserbase" onClick={close}>
          <Cloud size={21} aria-hidden />
          <span>
            <strong>{t(copy.cloudBrowser)}</strong>
            <small>{limit ? t(copy.cloudLimit, { seconds: limit }) : t(copy.cloudBilling)}</small>
          </span>
          <span>
            {t(limit ? copy.review : hosted.deployment || hosted.connection_id ? copy.manage : copy.setup)}
            <ArrowRight size={16} aria-hidden />
          </span>
        </Link>
      )}
      {offers.map((offer) => (
        <Link
          className="capacity-route"
          key={offer.provider + "/" + offer.size}
          to={
            "/settings?section=compute&use=checks&host=" +
            encodeURIComponent(offer.provider + "/" + offer.size)
          }
          onClick={close}
        >
          <Server size={21} aria-hidden />
          <span>
            <strong>{t(copy.checkHost)}</strong>
            <small>
              {t(copy.offerSummary, {
                name: offer.name,
                size: offer.label,
                minutes: offer.lease_seconds / 60,
              })}
            </small>
          </span>
          <span>
            {t(copy.compare)}
            <ArrowRight size={16} aria-hidden />
          </span>
        </Link>
      ))}
    </section>
  );
}
