import { useEffect, useRef, useState } from "react";
import { Trans } from "react-i18next";
import { useNavigate } from "react-router-dom";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { formatDate } from "../../../i18n/format";
import { reasonOf } from "../../data/rpcErrors";
import { sectionsOf, useConnections, type Connection } from "../../data/integrations";
import { useWorkspaceProfile } from "../../data/settings";
import { OWN_SOURCE_LABELS, sourceColor, useSourcePalette, useUpdateSource, type SourceRow } from "../../data/sources";
import { allViews, applyView, changeFilter, nextViewNumber, onlySource, resetCalendar, saveView, toggleHidden } from "../../model/calendar";
import { hm, toDate } from "../../model/time";
import { usePreferences, type CalendarPrefs, type SavedView } from "../../state/preferences";
import { useToast } from "../../state/toast";
import { MiniSeg, Switch } from "../../ui/bits";
import { Icon } from "../../ui/Icon";
import { ISeg } from "../../ui/ISeg";
import { agoLabel } from "../settings/labels";
import { useViewName } from "./Toolbar";
import { useCalendarModel, useSources } from "./useCalendar";

const copy = strings.observatory.calendar.panel;
const groups = strings.observatory.settings.calendars;
const GROUP_LABEL = { planner: groups.planner, app: groups.apps, machine: groups.machine } as const;
const SAVED_FLASH_MS = 1400;
const A_MONDAY = "2024-01-01";
const A_SUNDAY = "2024-01-07";

/** "Saved" beside a panel's title, shown for a moment after each change (v4 `flashSaved`). */
function useSavedFlash(): [boolean, () => void] {
  const [shown, setShown] = useState(false);
  const timer = useRef<number>(0);
  useEffect(() => () => window.clearTimeout(timer.current), []);
  return [shown, () => {
    setShown(true);
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setShown(false), SAVED_FLASH_MS);
  }];
}

/** Calendar preferences with the flash: every change is saved to the workspace by the preferences sync. */
function useCalendarChange() {
  const { prefs, updateCalendar } = usePreferences();
  const [saved, flash] = useSavedFlash();
  return { cal: prefs.calendar, saved, change: (patch: Partial<CalendarPrefs>) => { updateCalendar(patch); flash(); }, flash };
}

function PanelHead({ title, saved, onClose }: { title: string; saved: boolean; onClose: () => void }) {
  const { t } = useTranslation();
  return (
    <div className="ph">
      <span className="label">{title}</span>
      <span className="spacer" />
      <span className={`saved${saved ? " show" : ""}`}><Icon name="check" size={12} />{t(copy.saved)}</span>
      <button type="button" className="iconbtn sm bare" aria-label={t(strings.observatory.common.close)} onClick={onClose}><Icon name="x" /></button>
    </div>
  );
}

/** v4 `calPanel`: the lens, saved views, and every source with its colour, kind and visibility. */
export function CalendarsPanel({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation();
  const toast = useToast();
  const navigate = useNavigate();
  const viewName = useViewName();
  const { cal, saved, change } = useCalendarChange();
  const { rows } = useSources();
  const connections = useConnections();
  const [swatchOpen, setSwatchOpen] = useState<string | null>(null);
  const sections = sectionsOf(rows, connections.data ?? []);

  const save = () => {
    const name = t(copy.myView, { n: nextViewNumber(cal.views) });
    change(saveView(cal, `v${Date.now().toString(36)}`, name));
    toast(t(copy.savedToast, { name }), { ms: 3000 });
  };

  return (
    <>
      <PanelHead title={t(copy.title)} saved={saved} onClose={onClose} />
      <div style={{ padding: "2px 10px 10px" }}>
        <div className="faint" style={{ fontSize: 12, marginBottom: 6 }}>{t(copy.show)}</div>
        <ISeg name="lens" text label={t(copy.show)} value={cal.lens} style={{ height: 36, width: "100%" }} buttonStyle={{ flex: 1, height: 28 }}
          onChange={(lens) => change(changeFilter({ lens }))}
          options={(["all", "me", "fyi"] as const).map((k) => ({ value: k, content: t(copy.lens[k]) }))} />
      </div>
      <div className="faint" style={{ fontSize: 12, padding: "2px 10px 0" }}>{t(copy.views)}</div>
      <div className="views">
        {allViews(cal.views).map((v) => <ViewChip key={v.id} view={v} on={cal.savedView === v.id} name={viewName(v)} onChange={change} cal={cal} />)}
        <button type="button" className="vchip add" onClick={save}><Icon name="plus" size={12} />{t(copy.saveView)}</button>
      </div>
      {sections.map((s) => (
        <div key={s.key}>
          <div className="pl">{s.group === "calendar" ? s.label : t(GROUP_LABEL[s.group])}</div>
          {s.rows.map((row) => (
            <SourceLine key={row.id} row={row} connection={s.connection} hidden={!row.locked && cal.hidden.includes(row.id)} swatch={swatchOpen === row.id}
              onSwatch={() => setSwatchOpen(swatchOpen === row.id ? null : row.id)}
              onHidden={() => change(changeFilter({ hidden: toggleHidden(cal.hidden, row.id) }))}
              onOnly={() => change(changeFilter({ hidden: onlySource(rows, row.id) }))}
              onColour={() => setSwatchOpen(null)} />
          ))}
        </div>
      ))}
      <div className="faint" style={{ fontSize: 12, padding: "12px 10px 4px" }}>
        <Trans i18nKey={copy.foot} components={{ link: <button type="button" className="link" onClick={() => { onClose(); void navigate("/settings/calendars"); }} /> }} />
      </div>
    </>
  );
}

/** A saved view. Custom views rename on double press; an emptied name removes the view. */
function ViewChip({ view, on, name, cal, onChange }: { view: SavedView; on: boolean; name: string; cal: CalendarPrefs; onChange: (p: Partial<CalendarPrefs>) => void }) {
  const { t } = useTranslation();
  const [editing, setEditing] = useState(false);
  const custom = cal.views.some((v) => v.id === view.id);
  if (editing) {
    const finish = (value: string) => {
      setEditing(false);
      const next = value.trim();
      if (next === name) return;
      onChange(next
        ? { views: cal.views.map((v) => (v.id === view.id ? { ...v, name: next } : v)) }
        : { views: cal.views.filter((v) => v.id !== view.id), savedView: on ? null : cal.savedView });
    };
    return (
      <input ref={(el) => el?.focus()} className={`vchip${on ? " on" : ""}`} defaultValue={name} aria-label={t(copy.rename, { name })} maxLength={60} style={{ width: 130 }}
        onBlur={(e) => finish(e.currentTarget.value)}
        onKeyDown={(e) => { if (e.key === "Enter") finish(e.currentTarget.value); if (e.key === "Escape") { e.stopPropagation(); setEditing(false); } }} />
    );
  }
  return (
    <button type="button" className={`vchip${on ? " on" : ""}`} title={custom ? t(copy.renameHint) : undefined}
      onClick={() => onChange(applyView(view))} onDoubleClick={custom ? () => setEditing(true) : undefined}>
      {name}
    </button>
  );
}

function SourceLine({ row, connection, hidden, swatch, onSwatch, onHidden, onOnly, onColour }: {
  row: SourceRow;
  connection: Connection | null;
  hidden: boolean;
  swatch: boolean;
  onSwatch: () => void;
  onHidden: () => void;
  onOnly: () => void;
  onColour: () => void;
}) {
  const { t } = useTranslation();
  const toast = useToast();
  const { nameOf } = useSources();
  const update = useUpdateSource();
  const palette = useSourcePalette(swatch);
  const name = nameOf(row);
  const own = OWN_SOURCE_LABELS[row.id];
  // Planner's own rows carry their own wording; others say how they are shared and when they synced.
  const hint = own ? t(own.hint) : [
    row.shared ? t(groups.sharedWithYou) : "",
    row.readOnly ? t(groups.readOnly) : "",
    connection?.lastSync && !row.shared ? t(groups.synced, { ago: agoLabel(connection.lastSync) }) : "",
  ].filter(Boolean).join(" · ");
  const failed = (error: unknown) => toast(t(groups.saveFailed, { message: reasonOf(error) }));
  return (
    <>
      <div className={`srow${hidden ? " off" : ""}`} style={{ ["--c" as string]: row.color }}>
        <button type="button" className="sw" aria-label={t(copy.colourFor, { name })} aria-expanded={swatch} onClick={onSwatch} />
        <div className="sn">{name}{hint ? <small>{hint}</small> : null}</div>
        {row.locked ? <span /> : (
          <button type="button" className={`kind k-${row.kind}`} title={t(copy.kindTip)}
            onClick={() => update.mutate({ source: row, kind: row.kind === "me" ? "fyi" : "me" }, { onError: failed })}>
            {t(row.kind === "me" ? copy.kindMe : copy.kindFyi)}
          </button>
        )}
        {row.locked ? <span className="faint" style={{ fontSize: 11 }}>{t(copy.always)}</span> : <Switch on={!hidden} label={t(copy.showSource, { name })} onChange={onHidden} />}
        {row.locked ? null : <button type="button" className="only" onClick={onOnly}>{t(copy.only)}</button>}
      </div>
      {swatch ? (
        <div className="palette-sw">
          {(palette.data ?? []).map((token) => (
            <button type="button" key={token} className={row.colorToken === token ? "on" : ""} style={{ background: sourceColor(token) }} aria-label={token}
              onClick={() => { onColour(); if (token !== row.colorToken) update.mutate({ source: row, colorToken: token }, { onError: failed }); }} />
          ))}
        </div>
      ) : null}
    </>
  );
}

/** v4 `displayPanel`. */
export function DisplayPanel({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation();
  const { cal, saved, change } = useCalendarChange();
  const { yours } = useCalendarModel();
  const profile = useWorkspaceProfile();
  const weekStart = formatDate(toDate(profile.data?.weekStart === "sunday" ? A_SUNDAY : A_MONDAY), { weekday: "long" });
  const d = copy.display;
  return (
    <>
      <PanelHead title={t(d.title)} saved={saved} onClose={onClose} />
      <div className="dispgrid">
        <div className="drow"><div className="lab">{t(d.density)}</div>
          <MiniSeg label={t(d.density)} value={cal.density} onChange={(density) => change({ density })} options={[["compact", t(d.compact)], ["comfy", t(d.comfy)]]} /></div>
        <div className="drow"><div className="lab">{t(d.hours)}<small>{t(d.hoursHint, { from: hm(yours[0] * 60), to: hm(yours[1] * 60) })}</small></div>
          <MiniSeg label={t(d.hours)} value={cal.hours} onChange={(hours) => change({ hours })} options={[["yours", t(d.yours)], ["full", t(d.full)]]} /></div>
        <div className="drow"><div className="lab">{t(d.weekends)}</div><Switch on={cal.weekends} label={t(d.weekends)} onChange={(weekends) => change({ weekends })} /></div>
        <div className="drow"><div className="lab">{t(d.fullness)}<small>{t(d.fullnessHint)}</small></div><Switch on={cal.fullness} label={t(d.fullness)} onChange={(fullness) => change({ fullness })} /></div>
        <div className="drow"><div className="lab">{t(d.fyi)}</div>
          <MiniSeg label={t(d.fyi)} value={cal.fyi} onChange={(fyi) => change({ fyi })} options={[["lane", t(d.lane)], ["blocks", t(d.blocks)], ["hidden", t(d.hide)]]} /></div>
        <div className="drow"><div className="lab">{t(d.weekStarts)}</div><span className="field" style={{ height: 28, minWidth: 0 }}>{weekStart}</span></div>
      </div>
      <div className="row" style={{ padding: "8px 10px 4px" }}>
        <span className="faint" style={{ fontSize: 12, flex: 1 }}>{t(d.foot)}</span>
        <button type="button" className="link" onClick={() => change(resetCalendar(cal))}>{t(d.reset)}</button>
      </div>
    </>
  );
}
