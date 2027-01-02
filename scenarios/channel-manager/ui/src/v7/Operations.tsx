import { useEffect, useState } from "react";
import { Plus, RefreshCw, ShieldCheck } from "lucide-react";
import { describe, display, isLedger, path, type Ledger, type Save } from "./operator/ledger";
import { Commit } from "./operator/Commit";
import { ProfileForm } from "./operator/ProfileForm";
import { ProfileTools } from "./operator/ProfileTools";
import { request } from "./request";
import "./operations.css";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { i18n } from "../i18n";

export default function Operations() {
  const [data, setData] = useState<Ledger>();
  const [id, select] = useState("");
  const [adding, add] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [savedResource, setSavedResource] = useState("");
  const [notice, setNotice] = useState("");
  async function refresh() {
    setBusy(true);
    setError("");
    try {
      const result: unknown = await request(path + "/overview");
      if (!isLedger(result)) throw new Error(i18n.t(strings.operations.unableToReachChannelManager));
      setData(result);
    } catch (e) {
      setError(describe(e));
    } finally {
      setBusy(false);
    }
  }
  useEffect(() => {
    void refresh();
  }, []);
  const save: Save = async (resource, payload, message, method = "POST") => {
    if (busy) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await request(path + resource, {
        method,
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(payload),
      });
      if (resource === "/identities") {
        add(false);
        select(String(payload.id));
      }
      setSavedResource(resource);
      setNotice(message);
      await refresh();
    } catch (e) {
      setError(describe(e));
    } finally {
      setBusy(false);
    }
  };
  const profiles = Object.values(data?.identities || {});
  const current = data?.identities[id] || profiles[0];
  const policy = data?.portfolio;
  return (
    <fieldset className="ops" disabled={busy}>
      <div className="row">
        <ShieldCheck />
        <div className="grow">
          <strong>{i18n.t(strings.operations.managedProfiles)}</strong>
          <small>{i18n.t(strings.operations.reviewWorkQueuedByContentDeskAndOper)}</small>
        </div>
        <button
          type="button"
          aria-label={i18n.t(strings.operations.refreshOperatorTools)}
          className="btn"
          onClick={() => {
            setNotice("");
            void refresh();
          }}
        >
          <RefreshCw />
        </button>
      </div>
      {busy && <div role="status">{i18n.t(strings.operations.updating)}</div>}
      {error && <div role="alert">{error}</div>}
      {notice && (
        <div
          data-testid={
            savedResource === "/identities" && current?.id === id && current.status === "draft"
              ? selectors.operator.created
              : savedResource.endsWith("/observations")
              ? selectors.operator.status
              : savedResource.endsWith("/complete")
                ? selectors.operator.completed
                : undefined
          }
          role="status"
        >
          {notice}
        </div>
      )}
      {data && (
        <>
          <div className="row">
            {current && (
              <select
                aria-label={i18n.t(strings.operations.managedProfile)}
                value={current.id}
                onChange={(e) => {
                  select(e.target.value);
                  add(false);
                  setError("");
                  setNotice("");
                }}
              >
                {profiles.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.handle || p.id} · {p.platform_id}
                  </option>
                ))}
              </select>
            )}
            {current && (
              <button type="button" data-testid={selectors.operator.newProfile} className="btn line" onClick={() => add(!adding)}>
                <Plus />
                {adding ? i18n.t(strings.operations.cancel) : i18n.t(strings.operations.newProfile)}
              </button>
            )}
          </div>
          {adding || !current ? (
            <ProfileForm ledger={data} save={save} />
          ) : (
            <ProfileTools key={current.id} current={current} ledger={data} save={save} />
          )}
          {policy && (
            <details>
              <summary>{i18n.t(strings.operations.publishingLimitsAcrossManagedProfile)}</summary>
              <small>{i18n.t(strings.operations.appliesToNewlyQueuedReleasesZeroDisa)}</small>
              <Commit
                label={i18n.t(strings.operations.saveLimits)}
                submit={(d) =>
                  save(
                    "/portfolio",
                    Object.fromEntries(Array.from(d.entries(), ([k, v]) => [k, Number(v)])),
                    i18n.t(strings.operations.publishingLimitsSaved),
                  )
                }
              >
                <div className="op-grid">
                  {Object.entries(policy).map(([k, v]) => (
                    <label key={k}>
                      {display(k)}
                      <input required min="0" type="number" name={k} defaultValue={v} />
                    </label>
                  ))}
                </div>
              </Commit>
            </details>
          )}
        </>
      )}
    </fieldset>
  );
}
