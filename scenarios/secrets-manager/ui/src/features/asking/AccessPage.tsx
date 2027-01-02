import { namedRequests } from "./namedRequests";
import { Answers } from "./Answers";
import { approveWords } from "./askWords";
import { useApproval, useConfirmation } from "./confirmationContext";
import type { Duration } from "./AskQueue";
import { BrowserGrantReview } from "../../BrowserGrantReview";
import { AskQueue } from "./AskQueue";
import { browserRunId } from "../../lib/browserRun";
import { useCallback, useEffect, useMemo, useState } from "react";
import { SelectControl } from "../../components/ui/select-control";
import { Bot, Check, Lock, ShieldCheck, Users } from "lucide-react";
import { useLocation } from "react-router-dom";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Form as RclForm } from "@vrooli/react-component-library/Form/1";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import {
  getGrantEffectiveAccess,
  giveBack,
  approveAccessRequest,
  narrowRequest,
  listAccessRequests,
  listGrants,
  issueAssurance,
  denyAccessRequest,
  revokeGrant,
  type VaultItem,
} from "../../lib/passwordManagerApi";
import { getAccessSummary, exitEveryoneOut, type AccessSummary } from "../../lib/passwordManagerApi";
import { ErrorBoundaryNotice } from "../../components/ui/ErrorBoundaryNotice";

export function AccessPage({
  onChange,
  revision,
  items,
  onCreate,
  unlocked,
  addLogin,
  requestId,
  passkeysAvailable,
}: {
  passkeysAvailable?: boolean;
  onChange: () => Promise<void>;
  revision: number;
  requestId: string;
  unlocked: boolean;
  addLogin: () => void;
  items: VaultItem[];
  onCreate: (input: Record<string, unknown>) => void;
}) {
  const runId = browserRunId(useLocation().search);
  const confirm = useConfirmation();
  const approve = useApproval();
  const [principal, setPrincipal] = useState("");
  const [principalType, setPrincipalType] = useState("agent");
  const [item, setItem] = useState("");
  const [selectorMode, setSelectorMode] = useState<"current_snapshot" | "dynamic">("current_snapshot");
  const [operation, setOperation] = useState("use");
  const [target, setTarget] = useState("");
  const [durationHours, setDurationHours] = useState("24");
  const [requests, setRequests] = useState<Awaited<ReturnType<typeof listAccessRequests>>["requests"]>([]);
  const [grants, setGrants] = useState<Awaited<ReturnType<typeof listGrants>>["grants"]>([]);
  const [selectedGrant, setSelectedGrant] = useState<string | null>(null);
  const [effectiveAccess, setEffectiveAccess] = useState<Awaited<
    ReturnType<typeof getGrantEffectiveAccess>
  > | null>(null);
  const [loadError, setLoadError] = useState("");
  const [pendingDecision, setPendingDecision] = useState<string | null>(null);
  const [notice, setNotice] = useState("");
  const [summary, setSummary] = useState<AccessSummary | null>(null);
  // Login names for the places an ask names, so the card reads "GitHub", not an id.
  const names = useMemo(() => new Map(items.map((entry) => [entry.id, entry.name])), [items]);

  const refreshAccess = useCallback(async () => {
    try {
      // While the vault is locked, only the counts are read: the screen shows no
      // names, and neither does the request.
      if (!unlocked) {
        setSummary(await getAccessSummary());
        setLoadError("");
        return;
      }
      const [grantResponse, requestResponse, summaryResponse] = await Promise.all([
        listGrants(),
        namedRequests(),
        getAccessSummary(),
      ]);
      setGrants(grantResponse.grants || []);
      setRequests(requestResponse.requests || []);
      setSummary(summaryResponse);
      setLoadError("");
    } catch (caught) {
      setLoadError(
        caught instanceof Error
          ? caught.message
          : "Access records could not be loaded. Retry when the authority is available.",
      );
    }
  }, [unlocked]);

  useEffect(() => {
    void refreshAccess();
  }, [refreshAccess, revision]);

  const everyoneOut = async () => {
    setNotice("");
    try {
      const report = await exitEveryoneOut();
      setNotice(
        `Everyone out. Ended ${report.revoked_grants} permissions and ${report.closed_sessions} visits. Changed ${report.disabled_rules ?? 0} rules and ${report.restricted_items ?? 0} shared logins.`,
      );
      await refreshAccess();
    } catch (caught) {
      setLoadError(caught instanceof Error ? caught.message : "Everyone out could not reach the authority.");
    }
  };

  const inspectGrant = async (grant: Awaited<ReturnType<typeof listGrants>>["grants"][number]) => {
    setSelectedGrant(grant.id);
    try {
      setEffectiveAccess(await getGrantEffectiveAccess(grant.id, grant.item_id, operation));
      setLoadError("");
    } catch (caught) {
      setEffectiveAccess(null);
      setLoadError(caught instanceof Error ? caught.message : "Effective access could not be loaded.");
    }
  };

  const decide = async (
    request: Awaited<ReturnType<typeof listAccessRequests>>["requests"][number],
    decision: "approve" | "deny" | "give-back",
    duration: Duration = "job",
    password?: string,
    createAccount?: boolean,
  ) => {
    const requestId = request.id;
    const digest = request.request_digest;
    setPendingDecision(requestId);
    setNotice("");
    try {
      // The proof binds both the exact request and the selected duration.
      if (decision === "give-back") {
        await giveBack(
          requestId,
          digest,
          await confirm("Give back to " + (request.displayName || request.requested_by)),
        );
      } else if (decision === "approve") {
        const operation =
          "approve-access-request:" +
          requestId +
          (duration === "job" ? "" : ":" + duration) +
          (createAccount ? ":new_account" : "");
        const title = [
          createAccount ? "Open a new account" : approveWords(request),
          request.displayName || request.requested_by,
          request.proposal &&
            `${request.proposal.amount} ${request.proposal.currency} to ${request.proposal.counterparty}`,
          duration === "once" ? "One visit" : duration === "always" ? "Always" : "This job",
        ]
          .filter(Boolean)
          .join(" · ");
        const answer = await approve(title, passkeysAvailable ? { operation, digest } : undefined);
        const token =
          "token" in answer
            ? answer.token
            : (await issueAssurance(operation, digest, answer.phrase)).assurance_token;
        if (request.kind === "new_account" || request.kind === "missing_login") {
          await approveAccessRequest(requestId, digest, token, duration, {
            vault_id: "personal",
            ...(createAccount ? { login_new_account: true } : { login_password: password }),
          });
        } else await approveAccessRequest(requestId, digest, token, duration);
      } else {
        await denyAccessRequest(requestId, digest);
      }
      setNotice(
        decision === "give-back"
          ? "You gave control back."
          : decision === "approve"
            ? "You said yes."
            : "You said no.",
      );
      await onChange();
      await refreshAccess();
    } catch (caught) {
      const message = caught instanceof Error ? caught.message : "The decision could not be recorded.";
      setLoadError(
        message.toLowerCase().includes("conflict")
          ? "This request changed while it was open. Reload the review before deciding again."
          : message,
      );
    } finally {
      setPendingDecision(null);
    }
  };

  const revoke = async (grantId: string) => {
    setNotice("");
    try {
      const result = await revokeGrant(grantId);
      setNotice(
        result.remote_purge && result.remote_purge !== "not_applicable"
          ? "Authority acknowledged revocation. Remote copies: " + result.remote_purge + "."
          : "Access ended. Change any passwords that might have been copied.",
      );
      if (selectedGrant === grantId) setEffectiveAccess(null);
      await refreshAccess();
    } catch (caught) {
      setLoadError(caught instanceof Error ? caught.message : "Couldn’t end access.");
    }
  };

  const submitGrant = () => {
    const oneUse = durationHours === "once";
    const always = durationHours === "always";
    const hours = always || oneUse ? 24 : Number(durationHours);
    onCreate({
      vault_id: "personal",
      item_id: item,
      principal_type: principalType,
      principal_id: principal,
      selector_mode: selectorMode,
      operations: [operation],
      target: target || undefined,
      expires_at: new Date(Date.now() + hours * 3600000).toISOString(),
      rolling: always,
      one_use: oneUse,
    });
    setNotice("Access requested.");
    void refreshAccess();
  };

  return (
    <section
      className="single-column"
      data-experience-region="access-workspace"
      data-experience-surface="access-workspace"
      data-experience-state="ready"
    >
      <div className="section-intro">
        {notice && (
          <span className="status-chip online" role="status">
            {notice}
          </span>
        )}
      </div>
      {loadError && <ErrorBoundaryNotice message={loadError} />}
      {!runId && (
        <>
          <AskQueue
            requests={requests}
            selectedId={requestId}
            names={names}
            now={new Date()}
            pendingId={pendingDecision}
            onNarrow={async (ask, positions) => {
              setPendingDecision(ask.id);
              try {
                const replacement = await narrowRequest(ask, positions);
                await refreshAccess();
                setRequests((current) => [
                  { ...replacement, displayName: ask.displayName },
                  ...current.filter((r) => r.id !== replacement.id && r.id !== ask.id),
                  { ...ask, status: "superseded" },
                ]);
                setNotice("The job changed. Review the remaining places before letting anyone in.");
              } catch (e) {
                setLoadError(e instanceof Error ? e.message : "Couldn’t change the job.");
              } finally {
                setPendingDecision(null);
              }
            }}
            onDecide={(request, decision, duration, password, createAccount) =>
              void decide(request, decision, duration, password, createAccount)
            }
          />
        </>
      )}
      {!runId && (
        <details>
          <summary>Answered lately</summary>
          <Answers
            names={names}
            requests={requests.filter((r) => r.status !== "pending" && r.status !== "owner_turn")}
          />
        </details>
      )}
      {summary && (
        <div className="panel-card" data-testid="access-summary">
          <div className="panel-heading">
            <Lock size={18} />
            <div>
              <h3>At a glance</h3>
              <p>
                {summary.pending_asks} waiting · {summary.inside_agents ?? summary.open_sessions} inside
              </p>
            </div>
            <RclButton
              data-testid="everyone-out"
              className="button button-danger"
              onClick={() => void everyoneOut()}
            >
              Send everyone out
            </RclButton>
            <p>Always becomes Asks first. Every agent becomes Some agents.</p>
          </div>
        </div>
      )}
      {runId && (
        <BrowserGrantReview
          key={runId}
          runId={runId}
          items={items}
          unlocked={unlocked}
          addLogin={addLogin}
          refresh={refreshAccess}
        />
      )}
      {!runId && (
        <div className="access-layout">
          <RclForm
            idleStatus=""
            className="panel-card"
            onSubmit={submitGrant}
            footer={
              <RclButton type="submit" className="button button-primary" disabled={!principal || !item}>
                Allow access
              </RclButton>
            }
          >
            <div className="panel-heading">
              <Users size={18} />
              <div>
                <h3>Let someone in</h3>
                <p>Choose who, where and for how long.</p>
              </div>
            </div>
            <label>
              Principal type
              <SelectControl value={principalType} onChange={(event) => setPrincipalType(event.target.value)}>
                <option value="human">Human</option>
                <option value="agent">Agent</option>
                <option value="bot">Bot</option>
                <option value="team">Team</option>
                <option value="workload">Workload</option>
                <option value="device">Device</option>
              </SelectControl>
            </label>
            <label>
              Principal ID
              <RclInput
                required
                value={principal}
                onChange={(event) => setPrincipal(event.target.value)}
                placeholder="agent or workload identity"
              />
            </label>
            <label>
              Login or key
              <SelectControl required value={item} onChange={(event) => setItem(event.target.value)}>
                <option value="">Choose an item</option>
                {items.map((entry) => (
                  <option key={entry.id} value={entry.id}>
                    {entry.name}
                  </option>
                ))}
              </SelectControl>
            </label>
            <label>
              Membership mode
              <SelectControl
                value={selectorMode}
                onChange={(event) => setSelectorMode(event.target.value as typeof selectorMode)}
              >
                <option value="current_snapshot">Current members only</option>
                <option value="dynamic">Include future members</option>
              </SelectControl>
            </label>
            {selectorMode === "dynamic" && (
              <p className="inline-warning">
                Future members matching this principal may receive the same access until access ends.
              </p>
            )}
            <label>
              Allowed operation
              <SelectControl value={operation} onChange={(event) => setOperation(event.target.value)}>
                <option value="use">Use it</option>
                <option value="inject">Inject into a bound browser</option>
                <option value="reveal">Raw read / reveal</option>
                <option value="export">Export</option>
              </SelectControl>
            </label>
            {operation === "reveal" || operation === "export" ? (
              <p className="inline-warning">This allows reading and copying the value.</p>
            ) : (
              <p className="grant-summary">
                <Check size={15} />
                <span>This only allows use.</span>
              </p>
            )}
            <label>
              Destination or origin
              <RclInput
                value={target}
                onChange={(event) => setTarget(event.target.value)}
                placeholder="Optional origin or delivery target"
              />
            </label>
            <label>
              Duration
              <SelectControl value={durationHours} onChange={(event) => setDurationHours(event.target.value)}>
                <option value="once">Once (one protected use)</option>
                <option value="1">1 hour</option>
                <option value="24">24 hours</option>
                <option value="168">7 days</option>
                <option value="always">Always (ends after 30 quiet days)</option>
              </SelectControl>
            </label>
          </RclForm>
        </div>
      )}
      <div className="panel-card" data-testid="access-grant-list">
        <div className="panel-heading">
          <ShieldCheck size={18} />
          <div>
            <h3>Who can get in</h3>
            <p>
              Inspect effective access and revoke authority immediately. Copied values may still require
              upstream rotation.
            </p>
          </div>
        </div>
        {grants.length === 0 ? (
          <span className="empty-label">Nobody yet</span>
        ) : (
          grants.map((grant) => (
            <div className="request-row" key={grant.id}>
              <RclButton className="plain-row-button" onClick={() => void inspectGrant(grant)}>
                <strong>
                  {grant.principal_id} · {grant.principal_type}
                </strong>
                <span>
                  {grant.operations.join(", ")} ·{" "}
                  {grant.selector_mode === "dynamic" ? "includes future members" : "current snapshot"} ·{" "}
                  {grant.one_use
                    ? grant.use_count
                      ? "used once"
                      : "one use remaining"
                    : "expires " + new Date(grant.expires_at).toLocaleString()}
                </span>
                <small>{grant.target || "No destination pin"}</small>
              </RclButton>
              <div className="inline-actions">
                <RclButton className="button button-quiet" onClick={() => void inspectGrant(grant)}>
                  Explain effective access
                </RclButton>
                {grant.status === "active" && (
                  <RclButton className="button button-danger" onClick={() => void revoke(grant.id)}>
                    Revoke and inspect residuals
                  </RclButton>
                )}
              </div>
            </div>
          ))
        )}
      </div>
      {effectiveAccess && selectedGrant && (
        <div className="panel-card" data-testid="effective-access-detail">
          <div className="panel-heading">
            <ShieldCheck size={18} />
            <div>
              <h3>Effective access</h3>
              <p>Decision is evaluated from selector, operation, target, lifetime, and current membership.</p>
            </div>
          </div>
          <strong>
            {effectiveAccess.decision === "allow" ? "Allowed for this actor" : "Denied for this actor"}
          </strong>
          <span>{effectiveAccess.reason}</span>
          <span>
            Operation: {effectiveAccess.operation} · Exposure:{" "}
            {effectiveAccess.raw_read_permitted ? "raw read permitted" : "use only"}
          </span>
          {effectiveAccess.future_members && (
            <p className="inline-warning">This includes future members matching the dynamic selector.</p>
          )}
        </div>
      )}
    </section>
  );
}
