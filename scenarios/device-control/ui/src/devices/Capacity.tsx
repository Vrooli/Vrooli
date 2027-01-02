import { ArrowRight, Cloud } from "lucide-react";
import { Link } from "react-router-dom";

import { hostedLimit, useSurfaces } from "../api/surfaces";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import type { Kind } from "./identity";
import "./capacity.css";

const copy = strings.capacity;

interface Props {
  kind?: Kind | "all";
  close?: () => void;
}

// A hosted session is never a connected device, so it is offered beside the
// list, and only where a browser is what the person is looking for.
export function CapacityOffers({ kind, close }: Props) {
  if (kind && kind !== "all" && kind !== "browser") return null;
  return <CloudBrowser close={close} />;
}

function CloudBrowser({ close }: Pick<Props, "close">) {
  const { t } = useTranslation();
  const { data: inventory } = useSurfaces();
  const hosted = inventory?.browserbase;
  const limit = hostedLimit(inventory);
  if (!hosted) return null;
  return (
    <section className="capacity-offers" aria-label={t(copy.options)}>
      <h2>{t(copy.options)}</h2>
      <Link className="capacity-route" to="/settings?section=connections" onClick={close}>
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
    </section>
  );
}
