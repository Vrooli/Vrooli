import type { Rental } from "@vrooli/proto-types/vrooli-onboarding/v1/computers/computers_pb";
import type { Attention, Past } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { SetupStanding } from "@vrooli/proto-types/vrooli-onboarding/v1/setup/setup_pb";
import type { WorldChoice } from "@vrooli/house-world";
import { useState } from "react";
import { LOCAL } from "../../api/answer";
import { useCards } from "../../hooks/useComputers";
import { useMayChange, useOverview } from "../../hooks/useLibrary";
import { useOpenApp } from "../../hooks/useOpenApp";
import { usePicture } from "../../hooks/usePicture";
import { useSetup, useUnfinished } from "../../hooks/useSetup";
import { useWorld } from "../../hooks/useWorld";
import { t } from "../../i18n";
import { canOpen } from "../../lib/apps";
import { aloneIn } from "../../lib/house";
import { isPlace } from "../../lib/router";
import { plainMomentOf, sentence } from "../../lib/words";
import { Small } from "../first/Small";
import { Balloon } from "../support/Balloon";
import { Morning } from "../support/Morning";
import { AppLine, AppRow } from "../pieces/apps";
import { Act, Go } from "../pieces/controls";
import { Loaded, Title, Words } from "../pieces/words";
import { RoomPicture } from "../house/Pictures";

/** All of them fit, or only the ones used last. */
const ALL_FIT = 9;
const LATEST = 6;

export function Home() {
  const query = useOverview();
  const { open, opening, desktop } = useOpenApp();
  const { data: setup } = useSetup();
  const unfinished = useUnfinished();
  const mayChange = useMayChange();
  const cards = useCards();
  const { wentHome, saidWentHome } = useWorld();
  // Said on one visit, and never while something needs a person.
  const [night, setNight] = useState<WorldChoice>();
  const last = night ?? wentHome;
  return (
    <Loaded query={query}>
      {(overview) => {
        const { computer, attention, recent, rooms, onCount, asleepCount } = overview;
        const elsewhere = computer && computer.target !== LOCAL;
        const needs = attention.length + (unfinished ? 1 : 0);
        if (last && !elsewhere && !needs && mayChange) return <Morning night={last} onShown={() => { setNight(last); saidWentHome(); }} onEnd={() => { setNight(undefined); }} />;
        const alone = attention.length || elsewhere ? undefined : aloneIn(overview);
        if (alone && setup?.standing !== SetupStanding.INTERRUPTED) return <Small app={alone} />;
        const onDesktop = desktop && !elsewhere && !overview.seenAt;
        const latest = onDesktop && rooms.length <= ALL_FIT ? rooms : (recent.length ? recent : rooms).slice(0, rooms.length > ALL_FIT ? LATEST : ALL_FIT);
        const title = needs ? t("home.needs", { count: needs }) : onDesktop && rooms.length ? t("apps.on", { name: computer?.name }) : t(rooms.length ? "home.quiet" : "home.empty");
        const rental = elsewhere ? cards.find((card) => card.target === computer.target)?.rental : undefined;
        const there = overview.seenAt ? t("elsewhere.was", { moment: plainMomentOf(overview.seenAt) }) : rental?.costPerHour ? t("computers.anHourOnly", { cost: rental.costPerHour }) : rooms.length ? title : t("home.noneThere");
        return (
          <>
            <Title sub={elsewhere ? there : !rooms.length ? t(onDesktop ? "home.desktopEmpty" : "home.emptyHint") : onDesktop ? t("home.saved") : undefined}>{elsewhere ? t("home.of", { name: computer.name }) : title}</Title>
            {attention.map((one, i) => <NeedRow key={one.id} need={one} app={rooms.find((app) => app.id === one.appIds[0])} first={i === 0} />)}
            {unfinished ? <Unfinished change={unfinished} /> : null}
            <Overnight />
            {elsewhere || needs || !rooms.length ? null : <Balloon />}
            {computer && rental ? <Bill target={computer.target} rental={rental} /> : null}
            {latest.length ? (
              <ul className="list tight">
                {latest.map((app) => onDesktop && app.eligibility && canOpen(app) ? (
                  <AppLine key={app.id} app={app}>
                    <Act look="main" small aria-label={t("open.named", { name: app.name })} disabled={opening} onPress={() => { void open(app); }}>
                      {t("act.open")}
                    </Act>
                  </AppLine>
                ) : <AppRow key={app.id} app={app} asleep={overview.seenAt !== undefined} />)}
              </ul>
            ) : null}
            {rooms.length > latest.length ? (
              <div className="list tight">
                <Go to="/apps" className="row">
                  <Words name={t("home.all", { count: rooms.length })} note={t(asleepCount ? "home.allNote" : "home.allOn", { on: onCount, asleep: asleepCount })} />
                  <span className="side">{t("act.see")}</span>
                </Go>
              </div>
            ) : null}
            <Go to="/apps/more" className="row add"><i aria-hidden="true">+</i><Words name={t(elsewhere ? "home.put" : "home.add")} note={elsewhere ? t("home.putNote", { name: computer.name }) : t("home.addNote")} /></Go>
            {elsewhere ? <div className="acts"><Go to={`/computers/${encodeURIComponent(computer.target)}`} target={LOCAL} className="chiplink">{t("computers.aboutThis")}</Go></div> : null}
          </>
        );
      }}
    </Loaded>
  );
}

/** With one place to go and nothing to choose, the row leads there itself. */
const wayTo = ({ id, actions: [first, ...more] }: Attention): string =>
  first?.act.case === "href" && !more.length && isPlace(first.act.value) ? first.act.value : `/needs/${encodeURIComponent(id)}`;

const NeedRow = ({ need, app, first }: { need: Attention; app?: Parameters<typeof RoomPicture>[0]["app"]; first: boolean }) => (
  <Go to={wayTo(need)} className={first ? "row first" : "row"} style={first ? undefined : { marginTop: 8 }}>
    {app ? <RoomPicture app={app} /> : null}
    <Words name={need.title} note={need.detail} />
    <span className="side">{t("act.see")}</span>
  </Go>
);

/** It is one of the things that need a person, so the title counts it. */
const Unfinished = ({ change: { changeId, sentence: said } }: { change: Past }) => (
  <div className="list">
    <Go to={`/changes/${encodeURIComponent(changeId)}`} className="row"><Words name={t("home.unfinished")} note={sentence(said)} /><span className="side">{t("home.goOn")}</span></Go>
  </div>
);

/** A rented computer says what it costs before anything else. */
function Bill({ target, rental }: { target: string; rental: Rental }) {
  return (
    <div className="row first bill">
      <Words name={rental.costSoFar ? t("computers.costSoFar", { cost: rental.costSoFar }) : t("computers.costs")} note={rental.costPerHour ? t("computers.untilBack", { cost: rental.costPerHour }) : t("computers.untilBackOnly")} />
      <Go to={`/computers/${encodeURIComponent(target)}`} className="darklink">{t("giveBack.name")}</Go>
    </div>
  );
}

function Overnight() {
  const { overnight, shown } = useWorld();
  const { house } = usePicture();
  const name = house?.houses.find((one) => one.id === shown.house)?.name.toLowerCase();
  if (!overnight || !name) return null;
  return (
    <div className="list">
      <Go to="/world" className="row"><Words name={t("world.goesHome", { name })} note={t("world.goesHomeNote")} /><span className="side">{t("act.look")}</span></Go>
    </div>
  );
}
