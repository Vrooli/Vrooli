import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Cloud, ExternalLink } from "lucide-react";

import {
  browserbaseSetup,
  disconnectBrowserbase,
  surfacesKey,
  testBrowserbase,
  type BrowserbaseProject,
  type BrowserbaseView,
} from "../api/surfaces";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

const labels = strings.settings;

// The only handoff is a credential-free link to the co-installed Web Console.
function integrationsLink(href?: string) {
  if (href && /^http:\/\/(?:localhost|127\.0\.0\.1):\d+\/settings\/integrations\?setup=browserbase$/.test(href))
    return href;
}

type Update =
  | { action: "test"; project?: BrowserbaseProject }
  | { action: "disconnect"; approval: string };

export function BrowserbaseSettings({
  view,
  connect,
}: {
  view?: BrowserbaseView;
  connect: () => void;
}) {
  const { t } = useTranslation();
  const client = useQueryClient();
  const [editing, setEditing] = useState(false);
  const [confirm, setConfirm] = useState(false);
  const setup = useQuery({
    queryKey: [...surfacesKey, "browserbase"],
    queryFn: ({ signal }) => browserbaseSetup(signal),
    enabled: !!view && !view.deployment,
    retry: false,
  });
  const update = useMutation({
    mutationFn: (change: Update) =>
      change.action === "disconnect"
        ? disconnectBrowserbase(change.approval)
        : testBrowserbase(view?.approval_id, change.project),
    onSuccess: () => {
      setEditing(false);
      setConfirm(false);
    },
    onSettled: () => client.invalidateQueries({ queryKey: surfacesKey }),
  });
  const link = integrationsLink(setup.data?.integrations_url);
  const busy = update.isPending;
  const ready = view?.ready && !!view.max_seconds && !!view.approval_id;
  const prompt = view?.deployment
    ? labels.hostedManaged
    : view?.connection_id
      ? labels.hostedStale
      : labels.hosted;
  return (
    <div className="panel stack">
      <h2>{t(labels.hostedBrowser)}</h2>
      <p>{t(!view ? labels.hostedLocal : ready ? labels.hostedAvailable : prompt)}</p>
      {view && (
        <>
          {view.max_seconds && (
            <strong>
              {t(labels.hostedBudget, {
                account: view.connection_id ?? t(labels.hostedDeployment),
                seconds: view.max_seconds,
              })}
            </strong>
          )}
          {!view.deployment && link && (
            <div>
              <a className="button" href={link} target="_blank" rel="noopener noreferrer">
                <ExternalLink size={16} aria-hidden />
                {t(labels.hostedWebConsole)}
              </a>
            </div>
          )}
          {confirm && view.approval_id ? (
            <div className="stack tight">
              <p>{t(view.deployment ? labels.hostedPauseWarning : labels.hostedStopWarning)}</p>
              <div className="row wrap">
                <button disabled={busy} onClick={() => setConfirm(false)}>
                  {t(strings.common.cancel)}
                </button>
                <button
                  className="danger"
                  disabled={busy}
                  onClick={() => {
                    if (view.approval_id)
                      update.mutate({ action: "disconnect", approval: view.approval_id });
                  }}
                >
                  {t(labels.hostedEnd)}
                </button>
              </div>
            </div>
          ) : (
            <>
              {ready && !editing && (
                <div className="row wrap">
                  <button disabled={busy} onClick={connect}>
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
                  <label className="field">
                    {t(labels.hostedConnection)}
                    <input
                      required
                      name="connection"
                      autoComplete="off"
                      defaultValue={view.connection_id}
                      maxLength={128}
                      pattern="[a-zA-Z0-9][a-zA-Z0-9._\-]*"
                      disabled={busy}
                    />
                  </label>
                  <label className="field">
                    {t(labels.hostedProject)}
                    <input
                      required
                      name="project"
                      autoComplete="off"
                      defaultValue={view.project_id}
                      pattern="[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}"
                      disabled={busy}
                    />
                  </label>
                  <label className="field">
                    {t(labels.hostedLimit)}
                    <input
                      required
                      name="seconds"
                      type="number"
                      min={60}
                      max={3600}
                      defaultValue={view.max_seconds ?? 300}
                      disabled={busy}
                    />
                  </label>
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
                        setConfirm(true);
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
            <p role="alert">{t(confirm ? labels.hostedReleaseError : labels.hostedError)}</p>
          )}
          {update.isSuccess && (
            <small role="status">
              {t(
                update.variables.action === "disconnect"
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
