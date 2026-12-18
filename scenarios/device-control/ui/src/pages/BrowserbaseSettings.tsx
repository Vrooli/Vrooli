import { useId, useState } from "react";
import { Link } from "react-router-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Cloud, ExternalLink } from "lucide-react";

import {
  browserbaseSetup,
  disconnectBrowserbase,
  detailPath,
  endHostedBrowser,
  surfaceKey,
  surfacesKey,
  testBrowserbase,
  type BrowserbaseProject,
  type Inventory,
} from "../api/surfaces";
import { hostedLimit } from "../api/compute";
import { scenarioOrigin } from "../api/scenarioOrigin";
import { forgetPreview } from "../app/previews";
import { usePreferences } from "../app/preferences";
import { nameOf } from "../devices/identity";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

const labels = strings.settings;

// The only handoff is a credential-free link to the co-installed Web Console.
function integrationsLink(href?: string) {
  const path = "/settings/integrations?setup=browserbase";
  if (!href?.endsWith(path)) return;
  const origin = scenarioOrigin(href.slice(0, -path.length), "web-console");
  if (origin) return new URL(path, origin).href;
}

type Review =
  | { action: "disconnect"; approval: string }
  | { action: "end"; approval: string; id: string; control: string; name: string };
type Update = { action: "test"; project?: BrowserbaseProject } | Review;

export function BrowserbaseSettings({ inventory, connect }: { inventory: Inventory; connect: () => void }) {
  const { t, i18n } = useTranslation();
  const prefs = usePreferences();
  const view = inventory.browserbase;
  const client = useQueryClient();
  const [editing, setEditing] = useState(false);
  const [review, setReview] = useState<Review>();
  const sessions = inventory.surfaces.filter(
    (s) => s.provider === "browserbase" && s.expires_at && Number.isFinite(Date.parse(s.expires_at)),
  );
  const approval = view?.approval_id;
  const confirm =
    review &&
    review.approval === approval &&
    (review.action === "disconnect" ||
      sessions.some(
        (s) => s.id === review.id && s.control_id === review.control && s.capabilities.includes("close"),
      ))
      ? review
      : undefined;
  const setup = useQuery({
    queryKey: [...surfacesKey, "browserbase"],
    queryFn: ({ signal }) => browserbaseSetup(signal),
    enabled: !!view && !view.deployment,
    retry: false,
  });
  const update = useMutation({
    mutationFn: async (change: Update) => {
      if (change.action === "end") await endHostedBrowser(change.id, change.approval, change.control);
      else if (change.action === "disconnect") await disconnectBrowserbase(change.approval);
      else await testBrowserbase(view?.approval_id, change.project);
    },
    onSuccess: () => setEditing(false),
    onSettled: (_data, _error, change) => {
      setReview(undefined);
      if (change.action === "end") {
        forgetPreview(change.id);
        void client.invalidateQueries({ queryKey: surfaceKey(change.id) });
      }
      return client.invalidateQueries({ queryKey: surfacesKey });
    },
  });
  const link = integrationsLink(setup.data?.integrations_url);
  const busy = update.isPending;
  const ready = !!hostedLimit(inventory);
  const prompt = view?.deployment
    ? labels.hostedManaged
    : view?.connection_id
      ? labels.hostedStale
      : strings.capacity.hostedSetup;
  return (
    <div className="panel stack">
      <div className="row wrap">
        <h2 className="grow">{t(labels.hostedBrowser)}</h2>
        <a
          className="button ghost"
          href="https://www.browserbase.com/pricing"
          target="_blank"
          rel="noopener noreferrer"
        >
          {t(strings.capacity.pricing)}
          <ExternalLink size={16} aria-hidden />
        </a>
      </div>
      <p>{t(!view ? labels.hostedLocal : ready ? labels.hostedAvailable : prompt)}</p>
      {view && (
        <>
          {!!view.max_seconds && (
            <strong>
              {t(labels.hostedBudget, {
                account: view.connection_id ?? t(labels.hostedDeployment),
                seconds: view.max_seconds,
              })}
            </strong>
          )}
          {ready && !editing && !confirm && (
            <div className="row wrap">
              <button className="primary" disabled={busy} onClick={connect}>
                <Cloud size={17} aria-hidden />
                {t(labels.hostedReview)}
              </button>
              {!view.deployment && (
                <button
                  disabled={busy}
                  onClick={() => {
                    update.reset();
                    setEditing(true);
                  }}
                >
                  {t(labels.hostedEdit)}
                </button>
              )}
            </div>
          )}
          {!view.deployment && (!ready || editing) && link && (
            <div>
              <a className="button" href={link} target="_blank" rel="noopener noreferrer">
                <ExternalLink size={16} aria-hidden />
                {t(labels.hostedWebConsole)}
              </a>
            </div>
          )}
          {!!sessions.length && approval && !confirm && !editing && (
            <section className="stack tight">
              <h3>{t(strings.capacity.activeSessions)}</h3>
              {sessions.map((session) => {
                const name = nameOf(session, prefs);
                const control = session.control_id;
                return (
                  <div className="capacity-session row wrap" key={session.id} role="group" aria-label={name}>
                    <Link className="grow" to={detailPath(session.id)}>
                      <strong>{name}</strong>
                      <small>
                        {t(strings.capacity.until, {
                          time: new Date(session.expires_at ?? "").toLocaleTimeString(i18n.language, {
                            hour: "numeric",
                            minute: "2-digit",
                          }),
                        })}
                      </small>
                    </Link>
                    {control && session.capabilities.includes("close") ? (
                      <button
                        className="danger"
                        disabled={busy}
                        onClick={() => {
                          update.reset();
                          setReview({ action: "end", id: session.id, approval, control, name });
                        }}
                      >
                        {t(strings.capacity.endSession)}
                      </button>
                    ) : (
                      <small>{t(strings.capacity.inUse)}</small>
                    )}
                  </div>
                );
              })}
            </section>
          )}
          {confirm ? (
            <div className="stack tight">
              <p>
                {confirm.action === "end"
                  ? t(strings.capacity.endOne, { name: confirm.name })
                  : t(view.deployment ? labels.hostedPauseWarning : labels.hostedStopWarning)}
              </p>
              <div className="row wrap">
                <button disabled={busy} onClick={() => setReview(undefined)}>
                  {t(strings.common.cancel)}
                </button>
                <button className="danger" disabled={busy} onClick={() => update.mutate(confirm)}>
                  {t(confirm.action === "end" ? strings.capacity.endSession : labels.hostedEnd)}
                </button>
              </div>
            </div>
          ) : (
            <>
              {!view.deployment && (!ready || editing) && (
                <form
                  key={view.approval_id}
                  className="stack"
                  onSubmit={(event) => {
                    event.preventDefault();
                    const data = new FormData(event.currentTarget);
                    const field = (name: string) => {
                      const value = data.get(name);
                      return typeof value === "string" ? value.trim() : "";
                    };
                    if (!busy)
                      update.mutate({
                        action: "test",
                        project: {
                          connection_id: field("connection"),
                          project_id: field("project").toLowerCase(),
                          max_seconds: Number(field("seconds")),
                        },
                      });
                  }}
                >
                  <ProjectFields view={view} busy={busy} />
                  <small>{t(view.approval_id ? labels.hostedReplace : labels.hostedHelp)}</small>
                  <div className="row wrap">
                    <button className="primary" disabled={busy}>
                      {t(labels.hostedTestSave)}
                    </button>
                    {ready && (
                      <button type="button" disabled={busy} onClick={() => setEditing(false)}>
                        {t(strings.common.cancel)}
                      </button>
                    )}
                  </div>
                </form>
              )}
              {!editing && (
                <div className="row wrap">
                  {(ready || (view.deployment && view.max_seconds)) && (
                    <button
                      disabled={busy}
                      onClick={() =>
                        update.mutate({
                          action: "test",
                          project:
                            view.connection_id && view.project_id && view.max_seconds
                              ? {
                                  connection_id: view.connection_id,
                                  project_id: view.project_id,
                                  max_seconds: view.max_seconds,
                                }
                              : undefined,
                        })
                      }
                    >
                      {t(view.paused ? labels.hostedResume : labels.hostedCheck)}
                    </button>
                  )}
                  {view.approval_id && !view.paused && (
                    <button
                      disabled={busy}
                      onClick={() => {
                        update.reset();
                        if (approval) setReview({ action: "disconnect", approval });
                      }}
                    >
                      {t(labels.hostedDisconnect)}
                    </button>
                  )}
                </div>
              )}
            </>
          )}
          {busy && <small role="status">{t(strings.common.loading)}</small>}
          {update.isError && (
            <p role="alert">
              {t(
                update.variables.action === "end"
                  ? strings.capacity.releaseFailed
                  : update.variables.action === "disconnect"
                    ? labels.hostedReleaseError
                    : labels.hostedError,
              )}
            </p>
          )}
          {update.isSuccess && (
            <small role="status">
              {t(
                update.variables.action === "end"
                  ? strings.capacity.releaseRequested
                  : update.variables.action === "disconnect"
                    ? labels.hostedStopped
                    : labels.hostedChecked,
              )}
            </small>
          )}
        </>
      )}
    </div>
  );
}

function ProjectFields({ view, busy }: { view: Partial<BrowserbaseProject>; busy: boolean }) {
  const { t } = useTranslation();
  const [seconds, setSeconds] = useState(view.max_seconds ?? 300);
  const project = useId();
  const limit = useId();
  return (
    <>
      <label className="field">
        {t(labels.hostedConnection)}
        <input
          required
          name="connection"
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          defaultValue={view.connection_id}
          maxLength={128}
          pattern="[a-zA-Z0-9][a-zA-Z0-9._\-]*"
          disabled={busy}
        />
      </label>
      <div className="field">
        <div className="row wrap capacity-project">
          <label htmlFor={project}>{t(labels.hostedProject)}</label>
          <a href="https://www.browserbase.com/settings" target="_blank" rel="noopener noreferrer">
            {t(strings.capacity.findProject)}
            <ExternalLink size={14} aria-hidden />
          </a>
        </div>
        <input
          id={project}
          required
          name="project"
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          defaultValue={view.project_id}
          pattern="[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}"
          disabled={busy}
        />
      </div>
      <div className="field">
        <label htmlFor={limit}>{t(labels.hostedLimit)}</label>
        <div className="capacity-duration row">
          <input
            id={limit}
            required
            name="seconds"
            type="number"
            min={60}
            max={3600}
            inputMode="numeric"
            defaultValue={view.max_seconds ?? 300}
            onChange={(event) => setSeconds(event.target.valueAsNumber)}
            disabled={busy}
          />
          <output htmlFor={limit}>
            {Number.isInteger(seconds) && seconds >= 60 && seconds <= 3600
              ? t(seconds % 60 ? strings.capacity.exactDuration : strings.capacity.minutes, {
                  minutes: Math.floor(seconds / 60),
                  seconds: seconds % 60,
                })
              : null}
          </output>
        </div>
      </div>
    </>
  );
}
