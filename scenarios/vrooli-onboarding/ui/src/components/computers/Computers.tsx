import type { ComputerCard, Phone } from "@vrooli/proto-types/vrooli-onboarding/v1/computers/computers_pb";
import { LOCAL } from "../../api/answer";
import { useApi } from "../../api/context";
import { useComputers, useKnocks, useTravel } from "../../hooks/useComputers";
import { useMayChangeHere } from "../../hooks/useLibrary";
import { useScene } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { isAsleep, isHereCard, isReachable, noteOf, sideOf } from "../../lib/computers";
import { go } from "../../lib/router";
import { momentOf, sentence } from "../../lib/words";
import { Go } from "../pieces/controls";
import { Dozen, Fold } from "../pieces/lists";
import { Loaded, Note, Title, Words } from "../pieces/words";

/** Every computer, and the way into each. */
export function Computers() {
  useScene({ view: { at: "street" } });
  const mayChange = useMayChangeHere();
  const { target } = useApi();
  return (
    <>
      <Title>{t("computers.title")}</Title>
      {mayChange ? <Knocks /> : null}
      {mayChange ? <Directions /> : null}
      <Loaded query={useComputers()} inside>
        {({ computers, unavailable, costsUnknown, phones }) => {
          const alone = computers.filter((card) => !card.group);
          const groups = [...new Set(computers.map((card) => card.group).filter(Boolean))].map((group) => ({ group, cards: computers.filter((card) => card.group === group) }));
          return (
            <>
              {[unavailable, costsUnknown].filter(Boolean).map((line) => <Note key={line} tone="bad" icon="mind">{sentence(line)}</Note>)}
              <Dozen name="computers" className="list tight" items={alone} render={(card) => <CardRow key={card.target} card={card} />} />
              {groups.map(({ group, cards }) => (
                <Fold key={group} name={`group ${group}`} title={group} note={groupNote(cards)}>{() => <Dozen name={`group ${group}`} className="list tight" items={cards} render={(card) => <CardRow key={card.target} card={card} />} />}</Fold>
              ))}
              {phones.length ? <Dozen name="phones" className="list tight" items={phones} render={(phone) => <PhoneRow key={`${phone.name} ${phone.lastUsedAt?.seconds ?? ""}`} phone={phone} />} /> : null}
              {computers.length === 1 && !unavailable ? <p className="sub">{t("computers.onlyThis")}</p> : null}
            </>
          );
        }}
      </Loaded>
      {mayChange ? <div className="acts">
        <Go to="/computers/bring" target={LOCAL} className="chiplink">{t("title.bring")}</Go>
        <Go to="/rules/copy" target={LOCAL} className="chiplink">{t("title.copy")}</Go>
        {target === LOCAL ? <Go to="/rules/platform" target={LOCAL} className="chiplink">{t("availability.link")}</Go> : null}
      </div> : null}
    </>
  );
}

/** Both ways to connect a computer, at hand even without local discovery. */
function Directions() {
  return (
    <>
      <div className="list tight">
        <Go to="/computers/new" target={LOCAL} className="row"><Words name={t("computers.add")} /></Go>
        <Go to="/computers/join" target={LOCAL} className="row"><Words name={t("computers.join")} /></Go>
      </div>
      <p className="fine">{t("computers.directions")}</p>
    </>
  );
}

const groupNote = (cards: ComputerCard[]): string => {
  const asleep = cards.filter(isAsleep).length;
  const all = t("computers.count", { count: cards.length });
  return asleep ? `${all}, ${t("computers.countAsleep", { count: asleep })}` : all;
};

/** Nothing runs on a phone, and nothing is done to it from here. */
const PhoneRow = ({ phone: { name, lastUsedAt } }: { phone: Phone }) => (
  <li className="row">
    {/* No light: nobody knows whether a phone is on. */}
    <i className="dot" data-state="unknown" aria-hidden="true" />
    <Words name={name} note={[t("phones.alerts"), lastUsedAt && t("phones.lastUsed", { moment: momentOf(lastUsedAt) })].filter(Boolean).join(". ")} />
  </li>
);

/** Pressing it goes in, or to what is known about it when there is no house to go into. */
function CardRow({ card }: { card: ComputerCard }) {
  const travel = useTravel();
  const path = card.hasHouse ? "/" : `/computers/${encodeURIComponent(card.target)}`;
  const target = card.hasHouse ? card.target : LOCAL;
  return (
    <li>
      <Go to={path} target={target} className="row" onGo={card.hasHouse && !isHereCard(card) ? () => { void travel(card.target).then(() => { go(path, { target }); }); } : undefined}>
        <i className="dot" data-state={isReachable(card) ? "on" : "asleep"} aria-hidden="true" />
        <Words name={card.name || card.target} note={noteOf(card)} />
        <span className="side">{sideOf(card)}</span>
      </Go>
    </li>
  );
}

/** Somebody stands at another computer and waits. */
export function Knocks() {
  const { data: knocks = [] } = useKnocks();
  return knocks.map((knock, at) => (
    <Go key={knock.id} to={`/computers/knock/${encodeURIComponent(knock.id)}`} target={LOCAL} className={at ? "row" : "row first"}>
      <Words name={t("knock.title", { name: knock.name })} note={t("knock.row")} />
      <span className="side">{t("act.look")}</span>
    </Go>
  ));
}
