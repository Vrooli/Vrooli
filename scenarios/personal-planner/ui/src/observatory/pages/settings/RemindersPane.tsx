import { useState } from "react";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { useReminders, useSaveReminders } from "../../data/settings";
import { reasonOf } from "../../data/rpcErrors";
import { dur } from "../../model/format";
import {
  groupCategories, hasLead, leadOptions, modeOf, setAppOn, setChoice, withMode,
  type ReminderCategory, type ReminderChoice, type ReminderMode, type ReminderSettings, type RemindersView,
} from "../../model/reminders";
import { useToast } from "../../state/toast";
import { Chip, MiniSeg, Switch } from "../../ui/bits";
import { Icon } from "../../ui/Icon";
import { LoadError, PageLoading } from "../../ui/states";
import { agoLabel, weekdayLabel, WEEKDAYS } from "./labels";
import { TimeSelect } from "./TimeSelect";

const copy = strings.observatory.settings.reminders;
type Edit = (settings: ReminderSettings) => ReminderSettings;

/** Translated category copy by key ("calendar-events" -> calendarEvents); the server's English otherwise. */
const CATEGORY_COPY: Readonly<Record<string, (typeof copy.categories)[keyof typeof copy.categories] | undefined>> = copy.categories;
const camel = (key: string) => key.replace(/-(\w)/g, (_, c: string) => c.toUpperCase());

/**
 * Settings → Reminders, drawn from the server's category table: honest phone
 * delivery state, a pause switch, one row per category grouped as on the
 * server (where it goes, and its time when it has one), muted apps under
 * "Time apps asked for", and quiet hours.
 */
export function RemindersPane() {
  const { t } = useTranslation();
  const toast = useToast();
  const reminders = useReminders();
  const save = useSaveReminders();

  if (reminders.isPending) return <PageLoading />;
  if (reminders.isError) return <LoadError error={reminders.error} onRetry={() => void reminders.refetch()} />;

  const view = reminders.data;
  const s = view.settings;
  const edit = (change: Edit) => save.mutate(change, { onError: (error) => toast(t(copy.saveFailed, { message: reasonOf(error) })) });
  return (
    <>
      <DeliveryRow view={view} />
      <div className="set-row">
        <div className="lab">{t(copy.enabled)}<small>{t(copy.enabledHint)}</small></div>
        <Switch on={s.enabled} label={t(copy.enabled)} onChange={(enabled) => edit((x) => ({ ...x, enabled }))} />
      </div>
      {groupCategories(view.categories).map(({ group, categories }) => (
        <div key={group} className="rem-group">
          <div className="label">{t(copy.groups[group])}</div>
          {categories.map((category) => (
            <CategoryRow key={category.key} category={category} view={view} edit={edit} />
          ))}
        </div>
      ))}
      <div className="rem-group">
        <div className="label">{t(copy.groups.quiet)}</div>
        <div className="set-row">
          <div className="lab">{t(copy.quiet)}<small>{t(copy.quietHint)}</small></div>
          <TimeSelect label={t(copy.quietFrom)} value={s.quietStartMinute} onChange={(quietStartMinute) => edit((x) => ({ ...x, quietStartMinute }))} />
          <TimeSelect label={t(copy.quietUntil)} value={s.quietEndMinute} onChange={(quietEndMinute) => edit((x) => ({ ...x, quietEndMinute }))} />
        </div>
      </div>
    </>
  );
}

/** Whether phone reminders can reach the owner, in plain words; never green unless the Hub path works. */
function DeliveryRow({ view }: { view: RemindersView }) {
  const { t } = useTranslation();
  const { state, lastAcceptedAt } = view.delivery;
  const text = state === "ready" && lastAcceptedAt ? t(copy.state.readyAt, { when: agoLabel(lastAcceptedAt) }) : t(copy.state[state]);
  const badge = state === "ready" ? <Chip tone="ok">{t(copy.badge.ready)}</Chip>
    : state === "failing" ? <Chip tone="warn">{t(copy.badge.failing)}</Chip>
      : <Chip>{t(copy.badge.off)}</Chip>;
  return (
    <div className="set-row" role="status">
      <div className="lab">{t(copy.delivery)}<small>{text}</small></div>
      {badge}
    </div>
  );
}

function CategoryRow({ category, view, edit }: { category: ReminderCategory; view: RemindersView; edit: (change: Edit) => void }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const choice = view.settings.choices[category.key];
  if (!choice) return null;
  const known = CATEGORY_COPY[camel(category.key)];
  const name = known ? t(known.name) : category.name;
  const summary = known ? t(known.summary) : category.summary;
  const choose = (next: ReminderChoice) => edit((x) => setChoice(x, category.key, next));
  const modes: [ReminderMode, string][] = [["off", t(copy.mode.off)], ["app", t(copy.mode.app)]];
  // Phone is offered once the workspace has a linked owner to send to.
  if (view.delivery.phoneAllowed || choice.phone) modes.push(["phone", t(copy.mode.phone)]);
  const leadText = choice.leadMinutes ? t(copy.leadBefore, { time: dur(choice.leadMinutes) }) : t(copy.atStart);
  const details = hasLead(category) && choice.on;
  return (
    <>
      <div className="set-row rem-row">
        <div className="lab">
          {name}
          <small>{summary}{category.workingHours ? ` ${t(copy.workingHours)}` : ""}</small>
        </div>
        {details ? (
          <button type="button" className="btn ghost sm" aria-expanded={open} aria-label={t(copy.details, { name })} onClick={() => setOpen((o) => !o)}>
            {leadText}<Icon name="chev" size={14} />
          </button>
        ) : null}
        {category.timing === "daily" && choice.on ? (
          <TimeSelect label={t(copy.timeFor, { name })} value={choice.minute} onChange={(minute) => choose({ ...choice, minute })} />
        ) : null}
        {category.timing === "weekly" && choice.on ? (
          <>
            <select className="field" aria-label={t(copy.dayFor, { name })} value={choice.weekday} onChange={(e) => choose({ ...choice, weekday: Number(e.target.value) })}>
              {WEEKDAYS.map((_, day) => <option key={day} value={day}>{weekdayLabel(day, "short")}</option>)}
            </select>
            <TimeSelect label={t(copy.timeFor, { name })} value={choice.minute} onChange={(minute) => choose({ ...choice, minute })} />
          </>
        ) : null}
        <MiniSeg value={modeOf(choice)} options={modes} label={t(copy.mode.label, { name })} onChange={(mode) => choose(withMode(choice, mode))} />
      </div>
      {details && open ? (
        <div className="set-row rem-detail">
          <div className="lab">{t(copy.lead)}</div>
          <select className="field" aria-label={t(copy.leadFor, { name })} value={choice.leadMinutes} onChange={(e) => choose({ ...choice, leadMinutes: Number(e.target.value) })}>
            {leadOptions(category, choice.leadMinutes).map((m) => (
              <option key={m} value={m}>{m ? t(copy.leadBefore, { time: dur(m) }) : t(copy.atStart)}</option>
            ))}
          </select>
        </div>
      ) : null}
      {category.group === "apps" ? <AppRows view={view} on={choice.on} edit={edit} /> : null}
    </>
  );
}

/** One row per registered app under "Time apps asked for": its reminders on or off. */
function AppRows({ view, on, edit }: { view: RemindersView; on: boolean; edit: (change: Edit) => void }) {
  const { t } = useTranslation();
  if (view.apps.length === 0) return <div className="set-row rem-detail"><div className="lab"><small>{t(copy.noApps)}</small></div></div>;
  return (
    <>
      {view.apps.map((app) => (
        <div key={app.id} className="set-row rem-detail">
          <div className="lab">{app.name}<small>{t(copy.appHint)}</small></div>
          <Switch on={app.on} disabled={!on} label={t(copy.appOn, { name: app.name })} onChange={(next) => edit((x) => setAppOn(x, app.id, next))} />
        </div>
      ))}
    </>
  );
}
