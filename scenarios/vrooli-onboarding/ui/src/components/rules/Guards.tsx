import type { HostRequirement } from "@vrooli/proto-types/vrooli-onboarding/v1/host/host_pb";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Switch } from "@vrooli/react-component-library/Switch/1";
import { useState } from "react";
import { useGuards, useSetGuard } from "../../hooks/useSetup";
import { useMayChange } from "../../hooks/useLibrary";
import { t } from "../../i18n";
import { guardLine, guardName, type GuardSetting, isBig, isMade, needsALook, settingsOf } from "../../lib/guards";
import { capital, few, sentence } from "../../lib/words";
import { Act, Go, Press, Slot } from "../pieces/controls";
import { Dozen, Fold } from "../pieces/lists";
import { Back, Loaded, Note, Title, Words } from "../pieces/words";

const pathOfGuard = (name: string): string => `/rules/computer/${encodeURIComponent(name)}`;

/** What Vrooli changed on the computer itself, and what it could change. */
export function Guards() {
  return <Loaded query={useGuards()}>{(guards) => <Lists guards={guards} />}</Loaded>;
}

const GuardRow = ({ guard }: { guard: HostRequirement }) => (
  <li>
    <Go to={pathOfGuard(guard.name)} className="row">
      <Words name={guardName(guard)} note={guard.required ? t("guards.needed") : sentence(guard.reason)} />
      <span className="side">{guard.risk === "high" ? t("guards.big") : guard.risk === "low" ? t("guards.small") : ""}</span>
    </Go>
  </li>
);

function Lists({ guards }: { guards: HostRequirement[] }) {
  const look = guards.filter(needsALook);
  const made = guards.filter(isMade);
  const rest = guards.filter((guard) => !look.includes(guard) && !made.includes(guard));
  const row = (guard: HostRequirement) => <GuardRow key={guard.name} guard={guard} />;
  const names = (some: HostRequirement[]): string => few(some.map((guard) => guardName(guard)), 2);
  return (
    <>
      <Back to="/rules">{t("title.rules")}</Back>
      <Title sub={made.length ? t("guards.noWayBack") : undefined}>{t("guards.title")}</Title>
      {look.length ? <section><h2>{t("guards.look", { count: look.length })}</h2><Dozen name="guards look" className="list tight" items={look} render={row} /></section> : null}
      {made.length ? <Fold name="guards made" title={t("guards.made", { count: made.length })} note={names(made)}>{() => <Dozen name="guards made" className="list tight" items={made} render={row} />}</Fold> : null}
      {rest.length ? <Fold name="guards rest" title={t("guards.notMade")} note={t("guards.knows", { count: rest.length })}>{() => <Dozen name="guards rest" className="list tight" items={rest} render={row} />}</Fold> : null}
      {guards.length ? null : <p className="sub">{t("guards.none")}</p>}
    </>
  );
}

export function OneGuard({ name }: { name: string }) {
  return (
    <Loaded query={useGuards()}>
      {(guards) => {
        const guard = guards.find((one) => one.name === name);
        return (
          <>
            <Back to="/rules/computer">{t("title.guards")}</Back>
            {guard ? <Inside guard={guard} /> : <Title>{t("guards.unknown")}</Title>}
          </>
        );
      }}
    </Loaded>
  );
}

function Inside({ guard }: { guard: HostRequirement }) {
  const { settings, others } = settingsOf(guard);
  const look = needsALook(guard);
  const made = isMade(guard);
  return (
    <>
      <Title sub={sentence(guardLine(guard))}>{guardName(guard)}</Title>
      {look ? <Note tone="bad" icon="mind">{[guard.detail, guard.remediation].filter(Boolean).map((one) => sentence(capital(one))).join(" ") || t("guards.notAsItShould")}</Note> : null}
      <p className="sub">{t(made ? "guards.isMade" : look ? "guards.isNotRight" : "guards.isNotMade")} {guard.required ? t("guards.isNeeded") : ""} {isBig(guard) ? t("guards.isBig") : ""}</p>
      {made ? <p className="sub">{t("guards.oneNoWayBack")}</p> : null}
      {settings.length ? <GuardSettings guard={guard} /> : null}
      {others ? <p className="fine">{t("guards.others", { count: others })}</p> : null}
    </>
  );
}

/** The settings of one safeguard, shared by Changes to this computer and Advanced setup. */
export function GuardSettings({ guard }: { guard: HostRequirement }) {
  const { settings } = settingsOf(guard);
  if (!settings.length) return null;
  return (
    <>
      <h2>{t("guards.settings")}</h2>
      <ul className="settings">{settings.map((setting) => <SettingRow key={`${setting.key} ${String(setting.value)}`} guard={guard} setting={setting} />)}</ul>
      <p className="fine">{t("guards.nextTime")}</p>
    </>
  );
}

/** One setting, drawn from its own description. In a big change every new value waits for a second yes. */
function SettingRow({ guard, setting }: { guard: HostRequirement; setting: GuardSetting }) {
  const { busy, set } = useSetGuard();
  const mayChange = useMayChange();
  const [asked, setAsked] = useState<string | number | boolean>();
  const { name, note, kind, value, options } = setting;
  const choose = (next: string | number | boolean): void => {
    if (next === value) return;
    if (isBig(guard)) setAsked(next);
    else void set(guard.name, setting, next);
  };
  const off = busy || !mayChange;
  return (
    <li>
      {kind === "switch" ? <Switch className="switch" checked={value === true} disabled={off} onCheckedChange={choose} labelPlacement="end" label={name} description={note} /> : (
        <div className="setting">
          <Words name={name} note={note} />
          {kind === "choice" ? <Slot row question={name} value={typeof value === "string" ? value : ""} shown={value === undefined ? t("guards.notSet") : undefined} disabled={off} options={options.map((id) => ({ id, name: capital(id.replaceAll("-", " ")) }))} onChoose={choose} />
            : <Typed setting={setting} disabled={off} onSave={choose} />}
        </div>
      )}
      {asked === undefined ? null : (
        <div role="group" aria-label={name}>
          <Note icon="mind">{t("guards.areYouSure")}</Note>
          <div className="acts">
            <Act small onPress={() => { void set(guard.name, setting, asked).then(() => { setAsked(undefined); }); }}>{t("act.yesDoIt")}</Act>
            <Press small look="main" onClick={() => { setAsked(undefined); }}>{t("act.leaveIt")}</Press>
          </div>
        </div>
      )}
    </li>
  );
}

/** A number or a few letters. Nothing is sent before Save. */
function Typed({ setting: { name, kind, value, min, max }, disabled, onSave }: { setting: GuardSetting; disabled: boolean; onSave: (value: string | number) => void }) {
  const before = value === undefined ? "" : String(value);
  const [typed, setTyped] = useState(before);
  const number = Number(typed);
  const fits = kind === "text" || (typed.trim() !== "" && Number.isInteger(number) && (min === undefined || number >= min) && (max === undefined || number <= max));
  return (
    <form className="typed" onSubmit={(event) => { event.preventDefault(); if (fits) onSave(kind === "number" ? number : typed.trim()); }}>
      <Input aria-label={name} inputMode={kind === "number" ? "numeric" : "text"} value={typed} disabled={disabled} aria-invalid={!fits} onChange={(event) => { setTyped(event.target.value); }} />
      {typed === before ? null : fits ? <Press small type="submit" look="main" disabled={disabled}>{t("act.save")}</Press> : <span role="alert">{min !== undefined && max !== undefined ? t("guards.between", { min, max }) : t("guards.wholeNumber")}</span>}
    </form>
  );
}
