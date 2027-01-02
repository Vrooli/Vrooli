import { Trans } from "react-i18next";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { sectionsOf, useConnections, useSyncConnection, type Connection, type SourceSection } from "../../data/integrations";
import { OWN_SOURCE_LABELS, useCalendarSources, useUpdateSource, type SourceRow } from "../../data/sources";
import { isUnimplemented, reasonOf } from "../../data/rpcErrors";
import { useToast } from "../../state/toast";
import { Icon } from "../../ui/Icon";
import { LoadError, PageLoading } from "../../ui/states";
import { agoLabel } from "./labels";

const copy = strings.observatory.settings.calendars;
const GROUP_LABEL = { planner: copy.planner, app: copy.apps, machine: copy.machine } as const;
/** Connection states that need a word of their own; healthy ones show when they last synced. */
const CONNECTION_PROBLEM: Readonly<Partial<Record<string, typeof copy.stale | typeof copy.reauth | typeof copy.disconnected>>> = {
  stale: copy.stale, reauth_required: copy.reauth, disconnected: copy.disconnected,
};

/**
 * Every source with its colour and kind. "Needs me" counts against the day;
 * "Just so I know" never does. The Calendar filter reads the same list.
 */
export function CalendarsPane() {
  const { t } = useTranslation();
  const sources = useCalendarSources();
  const connections = useConnections();
  // Until the sources service answers, connected accounts still show with their sync state.
  const sourcesMissing = sources.isError && isUnimplemented(sources.error);

  if (connections.isPending || (sources.isPending && !sourcesMissing)) return <PageLoading />;
  if (connections.isError) return <LoadError error={connections.error} onRetry={() => void connections.refetch()} />;
  if (sources.isError && !sourcesMissing) return <LoadError error={sources.error} onRetry={() => void sources.refetch()} />;

  const sections = sectionsOf(sources.data ?? [], connections.data);
  return (
    <>
      <div className="muted" style={{ fontSize: 13.5, marginBottom: 6 }}>
        <Trans i18nKey={copy.intro} components={{ b: <b /> }} />
      </div>
      {sections.length ? sections.map((s) => <Section key={s.key} section={s} />) : <p className="muted" style={{ fontSize: 13.5 }}>{t(copy.none)}</p>}
      {/* Connecting accounts belongs to the deployment's credential setup, not this page. */}
      <div className="set-row"><div className="lab"><Icon name="plus" size={13} /> {t(copy.connect)}<small>{t(copy.connectHint)}</small></div></div>
    </>
  );
}

function Section({ section }: { section: SourceSection }) {
  const { t } = useTranslation();
  const label = section.group === "calendar" ? section.label : t(GROUP_LABEL[section.group]);
  return (
    <>
      <div className="label" style={{ marginTop: 16 }}>
        {label}
        {section.connection ? <SyncState connection={section.connection} /> : null}
      </div>
      {section.rows.map((row) => <SourceLine key={row.id} row={row} connection={section.connection} />)}
    </>
  );
}

function SyncState({ connection }: { connection: Connection }) {
  const { t } = useTranslation();
  const toast = useToast();
  const sync = useSyncConnection();
  const problem = CONNECTION_PROBLEM[connection.status];
  const state = problem ? t(problem) : connection.lastSync ? t(copy.synced, { ago: agoLabel(connection.lastSync) }) : t(copy.neverSynced);
  return (
    <>
      {" · "}<span title={connection.message || undefined}>{state}</span>
      <button
        type="button"
        className="link"
        style={{ marginLeft: 8 }}
        disabled={sync.isPending}
        onClick={() => sync.mutate(connection, {
          onSuccess: (c) => toast(t(copy.syncedToast, { name: c.name || connection.name })),
          onError: (error) => toast(t(copy.syncFailed, { message: reasonOf(error) })),
        })}
      >
        {t(sync.isPending ? copy.syncing : copy.syncNow)}
      </button>
    </>
  );
}

function SourceLine({ row, connection }: { row: SourceRow; connection: Connection | null }) {
  const { t } = useTranslation();
  const toast = useToast();
  const update = useUpdateSource();
  const own = OWN_SOURCE_LABELS[row.id];
  const failed = (error: unknown) => toast(t(copy.saveFailed, { message: reasonOf(error) }));
  // Planner's own rows carry their own wording; other rows describe their access and freshness.
  const hint = own ? t(own.hint) : [
    row.shared ? t(copy.sharedWithYou) : "",
    row.readOnly ? t(copy.readOnly) : "",
    connection?.lastSync && !row.shared ? t(copy.synced, { ago: agoLabel(connection.lastSync) }) : "",
  ].filter(Boolean).join(" · ");
  return (
    <div className="set-row" style={{ ["--c" as string]: row.color }}>
      <span style={{ width: 14, height: 14, borderRadius: 5, background: "var(--c)", boxShadow: "0 0 8px var(--c)" }} />
      <div className="lab">{own ? t(own.name) : row.name}{hint ? <small>{hint}</small> : null}</div>
      {row.locked ? <span className="faint" style={{ fontSize: 12 }}>{t(copy.alwaysShown)}</span> : (
        <span className="mini-seg" role="radiogroup" aria-label={t(copy.kindLabel, { name: own ? t(own.name) : row.name })}>
          {(["me", "fyi"] as const).map((k) => (
            <button key={k} type="button" role="radio" aria-checked={row.kind === k} className={row.kind === k ? "on" : ""}
              onClick={() => row.kind !== k && update.mutate({ source: row, kind: k }, { onError: failed })}>
              {t(k === "me" ? copy.needsMe : copy.fyi)}
            </button>
          ))}
        </span>
      )}
      {row.group === "app" ? (
        <select className="field" style={{ minWidth: 0 }} aria-label={t(copy.inboxLabel, { name: row.name })} value={row.muted ? "muted" : "inbox"}
          onChange={(e) => update.mutate({ source: row, muted: e.target.value === "muted" }, { onError: failed })}>
          <option value="inbox">{t(copy.toInbox)}</option>
          <option value="muted">{t(copy.muted)}</option>
        </select>
      ) : null}
    </div>
  );
}
