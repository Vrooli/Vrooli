import { useContext, useState } from "react";
import { publisher } from "../../api/channelManager";
import { request } from "../request";
import { B } from "../shared";
import { ReleaseWorkspace, useChange } from "./session";
import "./publishing.css";

export function PublisherBinding({ account, index }) {
  const workspace = useContext(ReleaseWorkspace);
  const [accounts, setAccounts] = useState(null);
  const [eligibility, setEligibility] = useState(null);
  const [selected, select] = useState(account.identityId || "");
  const { busy, error, run } = useChange();
  const platform = account.p === "Website" ? "site" : account.p.toLowerCase();
  const original = accounts?.find((i) => i.id === selected);
  const binding = original?.binding;
  const normalize = (h) => h?.replace(/^@/, "").toLowerCase();
  if (platform === "instagram") return <p>Planning only. Instagram has no qualified publishing route.</p>;

  function load() {
    return run(async () => {
      if (account.identityId) setEligibility(await publisher.getEligibility({
        identityId:account.identityId, lane:"launch", route:"manual", action:"publish",
      }));
      const result = await request("/channel-manager/overview");
      const matches = Object.values(result.identities || {}).filter((i) =>
        i.platform_id === platform && normalize(i.handle) === normalize(account.h));
      setAccounts(matches);
      select(account.identityId || (matches.length === 1 ? matches[0].id : ""));
    });
  }
  function create() {
    return run(async () => {
      workspace.revision();
      const id = "publisher-" + crypto.randomUUID();
      const created = await request("/channel-manager/identities", {
        method: "POST",
        headers: {"Content-Type": "application/json"},
        body: JSON.stringify({id, platform_id: platform, handle: account.h,
          display_label: account.label || account.h, purpose: "brand", environment_ref: "manual-profile"}),
      });
      setAccounts([...accounts, created]);
      select(created.id);
    });
  }
  function activate(values, disconnect = false) {
    return run(async () => {
      workspace.revision();
      await publisher.activateIdentity({
        identityId: selected,
        expectedRevision: binding?.revision || "",
        workspaceProfileId: account.profileId || "new:" + index,
        lanes: ["launch"],
        disconnect,
        destination: values.destination,
        proofRef: values.proof,
        expiresAt: disconnect ? "" : new Date(values.expiry + "Z").toISOString(),
      });
      await workspace.refresh();
      setAccounts(null);
      setEligibility(null);
    });
  }
  return (
    <section className="cm-release">
      <h3>Manual publishing</h3>
      <small>{account.p} · {account.h} · {account.identityId || "No publisher linked"}</small>
      {!accounts && <B cls="line" disabled={busy} onClick={load}>
        {account.identityId ? "Review publisher access" : "Link a publisher"}
      </B>}
      {accounts && <>
        {eligibility && <div className="cm-proof">
          <strong>{eligibility.eligibility === "eligible" ? "Manual handoffs enabled" : eligibility.repair}</strong>
          <small>Checked {eligibility.checkedAt} · {eligibility.supportedFormats.join(", ")} · {eligibility.dailyCeiling} per day</small>
          <small>Local policy · {eligibility.descriptorCapturedAt}</small>
        </div>}
        <p>Check the public account and your right to post before confirming. This only enables handoffs in the launch lane.</p>
        {accounts.length > 0 && <label>Managed publisher
          <select disabled={!!account.identityId} value={selected} onChange={e => select(e.target.value)}>
            <option value="">Choose a matching publisher</option>
            {accounts.map(i => <option key={i.id} value={i.id}>{i.id} · {i.status}</option>)}
          </select>
        </label>}
        {!selected && <B cls="line" disabled={busy} onClick={create}>Create a publisher draft for {account.h}</B>}
        {original && <form key={selected} onSubmit={e => {
          e.preventDefault();
          activate(Object.fromEntries(new FormData(e.currentTarget)));
        }}>
          {binding && <small>{binding.disconnected ? "Disconnected" : "Access ends " + binding.expires_at}. Renewing access requires fresh review of queued posts.</small>}
          <label>Public destination or channel ID
            <input name="destination" required readOnly={!!binding} defaultValue={binding?.destination || account.url || ""} />
          </label>
          <label>Ownership evidence reference
            <input name="proof" placeholder="Reference only, no secrets" required />
          </label>
          <label>Access ends (UTC)
            <input name="expiry" type="datetime-local" required />
          </label>
          <B cls="primary" type="submit" disabled={busy}>Confirm ownership and enable manual handoffs</B>
          {binding && !binding.disconnected && <B cls="link" disabled={busy} onClick={() => activate({}, true)}>Disconnect publisher</B>}
        </form>}
      </>}
      {error && <p role="alert">{error}</p>}
    </section>
  );
}
