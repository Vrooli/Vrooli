import type { Want } from "@vrooli/proto-types/vrooli-onboarding/v1/setup/setup_pb";
import { houseOf } from "../../lib/house";
import { useEffect, useId, useRef, useState } from "react";
import { selectors } from "../../consts/selectors";
import { useKept } from "../../hooks/useKept";
import { useScene } from "../../hooks/usePicture";
import { useWants } from "../../hooks/useSetup";
import { useWorld } from "../../hooks/useWorld";
import { t } from "../../i18n";
import { go } from "../../lib/router";
import { sentence } from "../../lib/words";
import { ShapePicture, WantPicture } from "../house/Pictures";
import { Go, Press } from "../pieces/controls";
import { hasList } from "../../lib/catalog";
import { CatalogCheck, CatalogExit } from "../pieces/Catalog";
import { Tick } from "../pieces/icons";
import { Awaiting, Facts, Loaded, Note, Title, Words } from "../pieces/words";

/** What the step after this one gets. It survives a reload. */
export interface Picked {
  wants: string[];
}

export function Wants() {
  const query = useWants();
  return <Loaded query={query}>{(wants) => wants.some((want) => want.available)
    ? <Choose wants={wants} site={query.site} />
    : <NoSuggestions wants={wants} query={query} />}</Loaded>;
}

function NoSuggestions({ wants, query }: { wants: Want[]; query: ReturnType<typeof useWants> }) {
  useScene({});
  if (query.error) return <Awaiting query={query} />;
  const known = hasList(query.site);
  return (
    <>
      <Title sub={known ? t(query.site?.viewOnly ? "want.viewOnly" : "want.emptyHint") : undefined}>{t(query.site?.viewOnly ? "want.preview" : known ? "want.empty" : "catalog.unconfirmed")}</Title>
      {query.site?.viewOnly ? null : <CatalogCheck site={query.site} />}
      <div className="acts">
        <Go to="/apps/more" className="mainlink">{t("want.all")}</Go>
        {query.site?.desktop ? <CatalogExit /> : <Go to="/" className="textbutton">{t("act.notNow")}</Go>}
      </div>
      {wants.length ? (
        <details className="more">
          <summary>{t("want.explain")}</summary>
          {query.site?.desktop ? <Unavailable wants={wants} /> : (
            <Facts facts={wants.map((want) => [want.sentence, sentence(want.whyNot) || t("want.unavailable")])} />
          )}
        </details>
      ) : null}
    </>
  );
}

function Choose({ wants, site }: { wants: Want[]; site: ReturnType<typeof useWants>["site"] }) {
  const desktop = site?.desktop;
  const other = wants.filter((want) => !want.available);
  const choices = desktop ? wants.filter((want) => want.available) : wants;
  const title = t(desktop ? "want.local" : "want.title");
  const [ids, setIds] = useKept("wants", []);
  const { shown } = useWorld();
  const picked = wants.filter((want) => want.available && ids.includes(want.id));
  const house = houseOf(picked);
  useScene({ house, ...(desktop && !picked.length ? { closed: true, stars: true } : {}) });
  const works = picked.find((want) => want.needsToStayOn);
  const [why, setWhy] = useState<string>();
  const reason = useRef<HTMLDivElement>(null);
  const reasonId = useId();
  const refused = wants.find((want) => !want.available && want.id === why);
  useEffect(() => {
    if (refused) reason.current?.scrollIntoView({ block: "nearest" });
  }, [refused]);
  const press = (id: string): void => { setIds(ids.includes(id) ? ids.filter((one) => one !== id) : [...ids, id]); };
  return (
    <>
      <Title sub={desktop ? t("want.localHint") : undefined}>{title}</Title>
      <div className={desktop ? "local-tasks" : "tiles"} role="group" aria-label={title}>
        {choices.map((want) => (
          <button
            key={want.id}
            type="button"
            className="tile"
            aria-pressed={want.available ? ids.includes(want.id) : undefined}
            aria-expanded={want.available ? undefined : refused === want}
            aria-controls={want.available ? undefined : reasonId}
            onClick={() => {
              setWhy(want.available || refused === want ? undefined : want.id);
              if (want.available) press(want.id);
            }}
          >
            <WantPicture want={want} />
            <i aria-hidden="true"><Tick /></i>
            <Words name={want.sentence} note={!want.available ? t("want.whyNot") : desktop && want.downloadBytes === 0n ? t("want.localApp", { name: want.appName }) : want.appName} />
          </button>
        ))}
      </div>
      <div hidden={desktop} className="shape" id={reasonId} ref={reason} aria-live="polite">
        {refused ? <Note icon="mind"><b>{refused.sentence}</b> {sentence(refused.whyNot) || t("want.unavailable")}</Note> : (
          <div className="need">
            <ShapePicture shape={house.shape} world={shown} />
            <span>{!picked.length ? t("want.none") : works ? t("want.house", { name: works.appName }) : t("want.cabin")}</span>
          </div>
        )}
      </div>
      <div className="acts">
        <Press look="main" disabled={!picked.length} data-testid={selectors.first.next} onClick={() => { go("/welcome/plan", { data: { wants: picked.map((want) => want.id) } satisfies Picked }); }}>{t(desktop ? "want.review" : "want.next")}</Press>
        <Go to="/apps/more" className="textbutton">{t("want.all")}</Go>
      </div>
      {desktop && other.length ? (
        <details className="more">
          <summary>{t("want.otherTasks")}</summary>
          <Unavailable wants={other} />
        </details>
      ) : null}
      {site?.canRefresh || site?.refusedReason ? <CatalogCheck site={site} /> : null}
    </>
  );
}

/** An unmet requirement can be explored or left out without ever entering
 * the selection. The app list can be checked again later from Get more. */
function Unavailable({ wants }: { wants: Want[] }) {
  const [deferred, setDeferred] = useKept("deferred", []);
  return (
    <>
      {wants.map((want) => (
        <div key={want.id} className="task-choice">
          <details>
            <summary>{want.sentence}</summary>
            <p>{sentence(want.whyNot) || t("want.unavailable")}</p>
            <button type="button" className="textbutton" aria-label={t("want.deferNamed", { task: want.sentence })} onClick={({ currentTarget }) => {
              const details = currentTarget.closest("details");
              if (details) {
                details.open = false;
                details.querySelector("summary")?.focus();
              }
              if (!deferred.includes(want.id)) setDeferred([...deferred, want.id]);
            }}>{t("want.defer")}</button>
          </details>
          <div role="status">{deferred.includes(want.id) ? <p className="fine">{t("want.deferred")}</p> : null}</div>
        </div>
      ))}
    </>
  );
}
