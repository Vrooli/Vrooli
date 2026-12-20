import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { getMealTiming, updateReminderSettings, type ReminderSettings } from "../../api/timing";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatDate } from "../../i18n/format";
import { settingsKey, useDeviceTimezoneSync, usePlannerSync, useWindowExplanation } from "./plannerBlocks";

const copy = strings.mealReminders;

// One row per reminder category the server declares; keys match
// .vrooli/notifications.json.
const CATEGORY_COPY = new Map<string, keyof typeof copy.categories>([["meal-prep", "mealPrep"], ["cooking", "cooking"], ["meals", "meals"]]);
const ACTIVITY_COPY = new Map([["eat", copy.activities.eat], ["cook", copy.activities.cook], ["prep", copy.activities.prep]]);
const SLOT_COPY = new Map([
  ["breakfast", copy.activities.breakfast], ["lunch", copy.activities.lunch], ["snack", copy.activities.snack], ["dinner", copy.activities.dinner],
]);
const PLANNER_COPY = new Map([
  ["connected", copy.planner.connected], ["unreachable", copy.planner.unreachable], ["never_synced", copy.planner.neverSynced],
]);
const DELIVERY_COPY = new Map([
  ["ready", copy.delivery.ready], ["refused", copy.delivery.refused], ["unreachable", copy.delivery.unreachable], ["not_tried", copy.delivery.notTried],
]);
const MAX_LEAD_MINUTES = 240;



/** Settings → Notifications: which reminders Nooch sends and how early. */
export function NotificationSettings({ workspaceId }: { workspaceId: string }) {
  const { t } = useTranslation();
  const explain = useWindowExplanation();
  const queryClient = useQueryClient();
  const settings = useDeviceTimezoneSync(workspaceId);
  const sync = usePlannerSync(workspaceId, "", "");
  const timing = useQuery({ queryKey: ["meal-timing", workspaceId], queryFn: () => getMealTiming(workspaceId) });
  const save = useMutation({
    mutationFn: (categories: ReminderSettings["categories"]) => updateReminderSettings({
      workspaceId, categories: categories.map(({ key, enabled, leadMinutes }) => ({ key, enabled, leadMinutes })),
    }),
    onSuccess: (data) => queryClient.setQueryData(settingsKey(workspaceId), data),
  });

  function change(key: string, patch: { enabled?: boolean; leadMinutes?: number }) {
    const current = settings.data?.categories ?? [];
    save.mutate(current.map((category) => category.key === key ? { ...category, ...patch } : category));
  }

  const data = settings.data;
  const lastSent = data?.delivery?.lastSentAt ? formatDate(new Date(data.delivery.lastSentAt), { dateStyle: "medium", timeStyle: "short" }) : "";
  const windows = (timing.data?.windows ?? []).filter((window) => window.activity === "eat" || window.samples > 0);

  return <section aria-labelledby="notifications-heading" data-testid={selectors.mealTiming.settings}
    className="rounded-lg border border-app-border bg-app-surface p-5 shadow-sm">
    <h2 id="notifications-heading" className="text-lg font-semibold text-app-foreground">{t(copy.heading)}</h2>
    <p className="mt-1 text-sm text-app-muted-foreground">{t(copy.description)}</p>
    {settings.isPending && <p role="status" className="mt-3 text-sm text-app-muted-foreground">{t(copy.loading)}</p>}
    {settings.isError && <p role="alert" className="mt-3 text-sm text-app-danger">{t(copy.loadError)}</p>}
    {data && <>
      <ul className="mt-3 space-y-3">
        {data.categories.map((category) => {
          const name = CATEGORY_COPY.get(category.key);
          if (!name) return null;
          const labels = copy.categories[name];
          const leadId = `reminder-lead-${category.key}`;
          return <li key={category.key} className="flex flex-wrap items-center justify-between gap-3">
            <div>
              <label className="flex min-h-11 items-center gap-3 font-medium text-app-foreground">
                <input type="checkbox" checked={category.enabled} disabled={save.isPending}
                  onChange={(event) => change(category.key, { enabled: event.target.checked })} />
                {t(labels.label)}
              </label>
              <p className="text-sm text-app-muted-foreground">{t(labels.hint)}</p>
            </div>
            <label htmlFor={leadId} className="flex items-center gap-2 text-sm text-app-muted-foreground">
              {t(copy.leadMinutes)}
              <input id={leadId} type="number" min={0} max={MAX_LEAD_MINUTES} step={5} className="w-20" defaultValue={category.leadMinutes}
                disabled={!category.enabled || save.isPending}
                onBlur={(event) => {
                  const value = Math.round(Number(event.target.value));
                  if (Number.isFinite(value) && value >= 0 && value <= MAX_LEAD_MINUTES && value !== category.leadMinutes) {
                    change(category.key, { leadMinutes: value });
                  }
                }} />
            </label>
          </li>;
        })}
      </ul>
      {save.isError && <p role="alert" className="mt-3 text-sm text-app-danger">{t(copy.saveError)}</p>}
      <div className="row wrap between" aria-live="polite">
        <span>{t(PLANNER_COPY.get(data.planner?.state ?? "") ?? copy.planner.neverSynced)}</span>
        {data.planner?.state !== "connected" && <button type="button" className="btn line"
          disabled={sync.isPending} onClick={() => sync.mutate()} data-testid={selectors.mealTiming.retry}>
          {t(sync.isPending ? strings.mealCalendar.planner.checking : strings.mealCalendar.planner.retry)}
        </button>}
      </div>
      {sync.isError && <p role="alert">{t(copy.planner.unreachable)}</p>}
      <p className="mt-1 text-sm text-app-muted-foreground">
        {t(DELIVERY_COPY.get(data.delivery?.state ?? "") ?? copy.delivery.notTried, { time: lastSent })}
        {" "}{t(copy.timezone, { zone: data.timezone })}
      </p>
    </>}
    {windows.length > 0 && <details className="mt-4">
      <summary className="cursor-pointer text-sm font-medium text-app-muted-foreground">{t(copy.usualTimes)}</summary>
      <ul className="mt-2 space-y-1 text-sm text-app-muted-foreground">
        {windows.map((window) => <li key={`${window.slotName}:${window.activity}:${window.dayGroup}`}>
          <span className="font-medium">{t(SLOT_COPY.get(window.slotName) ?? copy.activities.dinner)} · {t(ACTIVITY_COPY.get(window.activity) ?? copy.activities.eat)}</span>
          {": "}{explain(window)}
        </li>)}
      </ul>
    </details>}
  </section>;
}
