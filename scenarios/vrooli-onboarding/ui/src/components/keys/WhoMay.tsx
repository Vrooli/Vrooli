import type { Key } from "@vrooli/proto-types/vrooli-onboarding/v1/keys/keys_pb";
import type { PermissionDescriptor } from "@vrooli/proto-types/vrooli-onboarding/v1/permissions/permissions_pb";
import { type ReactNode, useState } from "react";
import { useApi } from "../../api/context";
import { selectors } from "../../consts/selectors";
import { refusal } from "../../hooks/useChange";
import { reason } from "../../lib/refusal";
import { useKeys, usePermission, usePermissions } from "../../hooks/useKeys";
import { useCards } from "../../hooks/useComputers";
import { useAppsHere, useRefresh } from "../../hooks/useLibrary";
import { useNotice } from "../../hooks/useNotice";
import { useScene } from "../../hooks/usePicture";
import { useOpenApp } from "../../hooks/useOpenApp";
import { t } from "../../i18n";
import { DOZEN } from "../../lib/apps";
import { moment, OUTSIDE, revisionOf, SEND_KEY, SENT_KEY, STANDING, STARTS, TAKE_KEY_BACK, text, texts, type Value, values, WAITS } from "../../lib/grants";
import { and, atMoment, few, plainMomentOf, sentence } from "../../lib/words";
import { isStored, keyId } from "../../lib/keys";
import { Act, Find, Press, Slot } from "../pieces/controls";
import { Dozen, Fold } from "../pieces/lists";
import { Back, Loaded, Title, Words } from "../pieces/words";

/** Who may use what, from every owner's own list. Each owner keeps its rules; this page only tells them. */
export function WhoMay() {
  useScene({ view: { at: "cellar", whole: true } });
  return (
    <>
      <Back to="/keys">{t("nav.keys")}</Back>
      <Title sub={t("who.hint")}>{t("who.title")}</Title>
      <Loaded query={usePermissions()} inside>{(all) => <Lists all={all} />}</Loaded>
    </>
  );
}

function Lists({ all }: { all: PermissionDescriptor[] }) {
  const of = (kind: string): PermissionDescriptor[] => all.filter((one) => one.subjectKind === kind);
  const waits = of(WAITS);
  const standing = of(STANDING);
  const sent = of(SENT_KEY);
  const send = of(SEND_KEY);
  const starts = of(STARTS)[0];
  const outside = of(OUTSIDE)[0];
  return (
    <>
      {waits.length ? <section><h2>{t("who.waits")}</h2><Dozen name="waits" items={waits} step={4} render={(one) => <Waiting key={one.id} one={one} />} /></section> : null}
      {standing.length ? (
        <Fold name="standing" title={t("who.standing")} note={t("who.agents", { count: standing.length })}>
          {() => <Dozen name="standing" items={standing} render={(one) => <Standing key={one.id} one={one} />} />}
        </Fold>
      ) : null}
      {sent.length || send.length ? (
        <Fold name="sent" title={t("who.sent")} note={sent.length ? t("keys.countOf", { count: sent.length }) : t("who.noneSent")}>
          {() => <><Dozen name="sent" items={sent} render={(one) => <SentKey key={one.id} one={one} back={of(TAKE_KEY_BACK).find((offer) => offer.subjectId === one.subjectId)} />} />{send.length ? <SendKey offers={send} /> : null}</>}
        </Fold>
      ) : null}
      {starts ? <Fold name="starts" title={t("who.starts")} note={t("who.startsNote")}>{() => <Starts one={starts} />}</Fold> : null}
      {outside ? <Fold name="outside" title={t("who.outside")} note={t("who.outsideNote")}>{() => <Outside one={outside} />}</Fold> : null}
      {waits.length || standing.length || sent.length || send.length || starts || outside ? null : <p className="sub">{t("who.nothing")}</p>}
    </>
  );
}

/** One line of a list whose details come from its owner. A detail that does not come is said, and the rest stands. */
function Line({ one, children }: { one: PermissionDescriptor; children: (value: Value) => ReactNode }) {
  const { data, error } = usePermission(one);
  return <li className="arow">{data ? children(data) : <Words name={error ? t("who.unreadable") : t("wait.looking")} note={error ? sentence(reason(error)) : undefined} />}</li>;
}

/** The name people know, for an id an owner uses. */
function useNames(): (id: string) => string {
  const { data } = useAppsHere();
  return (id) => data?.apps.find((app) => app.id === id)?.name ?? id;
}

/** The answer is given in the app that asks for it, by a person. This page only leads there. */
function Waiting({ one }: { one: PermissionDescriptor }) {
  const { data } = useAppsHere();
  const { opening, open } = useOpenApp();
  const nameOf = useNames();
  const inbox = data?.apps.find((app) => app.id === one.owner && app.hasScreen);
  return (
    <Line one={one}>
      {(value) => {
        const asked = moment(value, "created_at");
        const until = moment(value, "deadline");
        return (
          <>
            <Words name={t("who.asks", { name: nameOf(text(value, "source")) })} note={[asked && t("who.since", { moment: plainMomentOf(asked) }), until && t("who.until", { moment: plainMomentOf(until) })].filter(Boolean).join(" ")} />
            {inbox ? <Press small disabled={opening} onClick={() => { void open(inbox); }}>{t("who.answer")}</Press> : null}
          </>
        );
      }}
    </Line>
  );
}

function Standing({ one }: { one: PermissionDescriptor }) {
  return (
    <Line one={one}>
      {(value) => {
        const until = moment(value, "expires_at");
        const state = text(value, "state");
        const budget = typeof value.max_run_budget_usd === "number" ? value.max_run_budget_usd : 0;
        return (
          <>
            <Words
              name={text(value, "subject")}
              note={[
                t("who.may", { what: few(texts(value, "operations"), 2), where: few(texts(value, "targets"), 2) }),
                budget > 0 ? t("who.budget", { amount: budget.toFixed(2) }) : "",
                until ? t(state === "approved" ? "who.ends" : "who.ended", { moment: atMoment(until) }) : "",
              ].filter(Boolean).join(" ")}
            />
            <span className="side">{t(state === "approved" ? "who.allowed" : "who.over")}</span>
          </>
        );
      }}
    </Line>
  );
}

const useComputerName = (): ((one: PermissionDescriptor) => string) => {
  const cards = useCards();
  return ({ target }) => cards.find((card) => card.target === target?.nodeId || card.target === target?.machineId)?.name || t("who.anotherComputer");
};

const nameOfKey = (keys: Key[] | undefined, logicalId: string, field: string): string => keys?.find((key) => key.logicalId === logicalId && key.field === field)?.name ?? logicalId;

/** A key that was sent to another computer. Taking it back makes that computer forget it. */
function SentKey({ one, back }: { one: PermissionDescriptor; back?: PermissionDescriptor }) {
  const { data } = useKeys();
  const computer = useComputerName()(one);
  const { working, write } = useWrite();
  const [asking, setAsking] = useState(false);
  return (
    <Line one={one}>
      {(value) => {
        const name = nameOfKey(data?.keys, text(value, "logical_id"), text(value, "field"));
        if (asking && back) {
          return (
            <>
              <Words name={t("who.takeBackAsk", { name, computer })} note={t("who.takeBackNote")} />
              <Act small disabled={working} onPress={() => { void write(back, { operation: "revoke" }, t("who.tookBack", { name, computer })); }}>{t("who.takeBack")}</Act>
              <Press small look="main" onClick={() => { setAsking(false); }}>{t("act.keepIt")}</Press>
            </>
          );
        }
        return (
          <>
            <Words name={name} note={t(text(value, "status") === "delivered" ? "who.isOn" : "who.onItsWay", { computer })} />
            {back ? <Act small onPress={() => { setAsking(true); }}>{t("who.takeBack")}</Act> : null}
          </>
        );
      }}
    </Line>
  );
}

/** Lets another computer use one of your keys. The value goes from the key store to that computer, sealed, and not through this page. */
function SendKey({ offers }: { offers: PermissionDescriptor[] }) {
  const { data } = useKeys();
  const nameOf = useComputerName();
  const { working, write } = useWrite();
  const stored = (data?.keys ?? []).filter(isStored);
  const [picked, setPicked] = useState("");
  const [to, setTo] = useState("");
  const key = stored.find((one) => keyId(one) === picked) ?? stored[0];
  const offer = offers.find((one) => one.id === to) ?? offers[0];
  if (!key || !offer) return null;
  return (
    <div className="pin">
      <p className="ask small">
        {t("who.let")} <Slot question={t("who.whichComputer")} value={offer.id} options={offers.map((one) => ({ id: one.id, name: nameOf(one) }))} onChoose={setTo} /> {t("who.use")}{" "}
        <Slot question={t("who.whichKey")} value={keyId(key)} options={stored.map((one) => ({ id: keyId(one), name: one.name }))} onChoose={setPicked} />
      </p>
      <div className="acts">
        <Act small disabled={working} onPress={() => { void write(offer, { operation: "create", logical_id: key.logicalId, field: key.field, class: "user_prompt", retention: "durable", generation: 1 }, t("who.didSend", { name: key.name, computer: nameOf(offer) })); }}>{t("who.send")}</Act>
      </div>
    </div>
  );
}

function useWrite() {
  const { keys } = useApi();
  const say = useNotice();
  const refresh = useRefresh();
  const [working, setWorking] = useState(false);
  const write = async (one: PermissionDescriptor, value: Value, done: string): Promise<void> => {
    setWorking(true);
    try {
      await keys.setPermission(one, revisionOf(one), value);
      say({ text: done });
    } catch (error) {
      say(refusal(error));
    } finally {
      await refresh();
      setWorking(false);
    }
  };
  return { working, write };
}

/** What each app says its own commands do. A statement of the app, not a permission. */
function Starts({ one }: { one: PermissionDescriptor }) {
  const nameOf = useNames();
  const [find, setFind] = useState("");
  return (
    <Loaded query={usePermission(one)} inside>
      {(value) => {
        const apps = new Map<string, { starts: number; deletes: number }>();
        for (const command of values(value, "declarations")) {
          const id = text(command, "scenario");
          const sum = apps.get(id) ?? { starts: 0, deletes: 0 };
          if (command.process_spawn_declared === true) sum.starts += 1;
          if (text(command, "declared_effect") === "destructive") sum.deletes += 1;
          apps.set(id, sum);
        }
        const rows = [...apps].map(([id, sum]) => ({ id, name: nameOf(id), ...sum })).filter((row) => (row.starts || row.deletes) && row.name.toLowerCase().includes(find.trim().toLowerCase())).sort((a, b) => a.name.localeCompare(b.name));
        return (
          <>
            {apps.size > DOZEN ? <Find testId={selectors.keys.starts} label={t("who.findApp")} value={find} onChange={setFind} /> : null}
            {rows.length ? (
              <Dozen name="starts" items={rows} render={(row) => (
                <li key={row.id} className="arow"><Words name={row.name} note={and([row.starts ? t("who.startsOthers", { count: row.starts }) : "", row.deletes ? t("who.canDelete", { count: row.deletes }) : ""].filter(Boolean))} /></li>
              )} />
            ) : <p className="sub">{t("apps.noMatch")}</p>}
          </>
        );
      }}
    </Loaded>
  );
}

/** Code by other people that Vrooli's builders let in. */
function Outside({ one }: { one: PermissionDescriptor }) {
  const [find, setFind] = useState("");
  return (
    <Loaded query={usePermission(one)} inside>
      {(value) => {
        const records = values(value, "records");
        const needle = find.trim().toLowerCase();
        const shown = records.filter((record) => `${text(record, "package_name")} ${text(record, "rationale")}`.toLowerCase().includes(needle));
        return (
          <>
            <Find testId={selectors.keys.outside} label={t("apps.find", { count: records.length })} value={find} onChange={setFind} />
            {shown.length ? (
              <Dozen name="outside" items={shown} render={(record) => (
                <li key={`${text(record, "ecosystem")} ${text(record, "package_name")} ${text(record, "version_range")}`}>
                  <details className="why">
                    <summary><Words name={text(record, "package_name")} note={`${text(record, "ecosystem")} ${text(record, "version_range")}`} />{text(record, "state") === "approved" ? null : <span className="side">{t("who.withLimits")}</span>}</summary>
                    <p>{sentence(text(record, "rationale")) || t("who.noReason")}</p>
                    {text(record, "approved_by") ? <p>{t("who.approvedBy", { name: text(record, "approved_by") })}</p> : null}
                  </details>
                </li>
              )} />
            ) : <p className="sub">{t("apps.noMatch")}</p>}
          </>
        );
      }}
    </Loaded>
  );
}
