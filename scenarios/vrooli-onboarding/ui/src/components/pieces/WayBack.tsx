import { type WayBack, wayBackHere, wayBackLink } from "@vrooli/api-base/client/way-back";
import { type ReactNode, useState } from "react";
import { useApi } from "../../api/context";
import { reason } from "../../lib/refusal";
import { useNotice } from "../../hooks/useNotice";
import { t } from "../../i18n";

/** How it went, and nothing about the key itself. */
export type KeyAnswer = "works" | "saved" | "none";

function answered(way: WayBack, answer: KeyAnswer): WayBack {
  const { pathname, search, hash } = new URL(way.path, "http://app.invalid");
  const asked = new URLSearchParams(search);
  asked.set("key", answer);
  return { ...way, path: `${pathname}?${asked.toString()}${hash}` };
}

/**
 * The way back to whoever sent the person here. A path of this address is an
 * ordinary link, so it also leaves the frame of `/embedded/…`. Another app's
 * address is asked for at the press, the way it is opened anywhere else.
 */
export function WayBackTo({ way, answer, className, children }: { way: WayBack; answer?: KeyAnswer; className: string; children: ReactNode }) {
  const { openHere } = useApi();
  const say = useNotice();
  const [going, setGoing] = useState(false);
  const back = answer ? answered(way, answer) : way;
  if (!back.from) {
    const href = wayBackHere(back.path);
    return href ? <a className={className} href={href}>{children}</a> : null;
  }
  const leave = async (): Promise<void> => {
    setGoing(true);
    let why = t("open.badAddress");
    const link = await wayBackLink(back, async (app) => {
      try {
        return (await openHere(app)).url;
      } catch (error) {
        why = reason(error);
        return undefined;
      }
    });
    setGoing(false);
    if (link) window.open(link, "_self");
    else say({ text: t("open.noWayBack", { reason: why }) });
  };
  return <button type="button" className={className} disabled={going} onClick={() => { void leave(); }}>{children}</button>;
}
