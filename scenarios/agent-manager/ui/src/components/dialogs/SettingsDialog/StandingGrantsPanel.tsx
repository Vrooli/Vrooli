import { useState, type FormEvent } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Card, CardContent } from "@vrooli/react-component-library/Card/1.3.1";
import { queryClient } from "../../../providers/QueryProvider";
import { useApiQuery } from "../../../hooks/useApiQuery";
import { apiRequest } from "../../../hooks/useApiTransport";

type StandingGrant = {
  id: string;
  subject: string;
  state: string;
  effective_state: string;
  operations?: string[];
  targets?: string[];
  max_concurrent_runs: number;
  approved_at: string;
  effective_expires_at: string;
};

type StandingGrantList = { grants: StandingGrant[]; has_more: boolean };

const GRANTS_KEY = ["standing-grants"] as const;
const MAX_LIFETIME_SECONDS = 30 * 24 * 60 * 60;

function dateLabel(value: string): string {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "Unknown" : date.toLocaleString();
}

export function StandingGrantsPanel() {
  const [subject, setSubject] = useState("");
  const [lifetime, setLifetime] = useState("24");
  const [lifetimeUnit, setLifetimeUnit] = useState<"hours" | "days">("hours");
  const [maxConcurrent, setMaxConcurrent] = useState("3");
  const [busy, setBusy] = useState(false);
  const [confirmingID, setConfirmingID] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const grants = useApiQuery<StandingGrantList>(GRANTS_KEY, (signal) =>
    apiRequest<StandingGrantList>("/standing-grants", { signal, cache: "no-store" }),
  { fallback: { grants: [], has_more: false }, refetchInterval: 30_000, staleTime: 10_000 });

  const seconds = Number(lifetime) * (lifetimeUnit === "days" ? 24 * 60 * 60 : 60 * 60);
  const concurrentRuns = Number(maxConcurrent);
  const invalid = !subject.trim() || !Number.isInteger(seconds) || seconds <= 0 || seconds > MAX_LIFETIME_SECONDS ||
    !Number.isInteger(concurrentRuns) || concurrentRuns <= 0;

  const create = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (invalid || busy) return;
    setBusy(true);
    setNotice(null);
    try {
      await apiRequest("/standing-grants", {
        method: "POST",
        body: JSON.stringify({
          subject: subject.trim(),
          ttl_seconds: seconds,
          max_concurrent_runs: concurrentRuns,
        }),
      });
      setSubject("");
      setNotice("Standing grant created.");
      await queryClient.invalidateQueries({ queryKey: GRANTS_KEY });
    } catch (error) {
      setNotice(error instanceof Error ? error.message : "Standing grant could not be created.");
    } finally {
      setBusy(false);
    }
  };

  const revoke = async (grant: StandingGrant) => {
    if (busy) return;
    setBusy(true);
    setNotice(null);
    try {
      await apiRequest(`/standing-grants/${encodeURIComponent(grant.id)}/revoke`, { method: "POST" });
      setConfirmingID(null);
      setNotice(`Grant for ${grant.subject} revoked. New runs using it will be refused.`);
      await queryClient.invalidateQueries({ queryKey: GRANTS_KEY });
    } catch (error) {
      setNotice(error instanceof Error ? error.message : "Standing grant could not be revoked.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <Card className="border-border bg-card/40">
      <CardContent className="space-y-4 py-5 text-sm">
        <div>
          <h3 className="font-semibold">Time-limited run grants</h3>
          <p className="mt-1 text-xs text-muted-foreground">
            Grant a verified service subject permission to create Agent Manager runs for a chosen time. Each grant covers only
            <code className="mx-1">run.create</code> on <code>agent-manager:*</code>. It does not grant browser access or set a spending cap.
            You can revoke a grant at any time.
          </p>
        </div>

        <form onSubmit={(event) => void create(event)} className="grid gap-3 rounded-md border border-border p-3 sm:grid-cols-2">
          <label className="space-y-1 sm:col-span-2">
            <span className="text-xs font-medium">Verified service subject</span>
            <input
              aria-label="Verified service subject"
              required
              value={subject}
              onChange={(event) => setSubject(event.target.value)}
              placeholder="for example, prompt-manager"
              autoComplete="off"
              className="w-full rounded-md border border-input bg-background px-3 py-2 text-sm"
            />
            <span className="block text-xs text-muted-foreground">Use the exact service principal subject shown in the approval request.</span>
          </label>

          <label className="space-y-1">
            <span className="text-xs font-medium">Grant lifetime</span>
            <div className="flex gap-2">
              <input
                aria-label="Grant lifetime value"
                type="number"
                min={1}
                max={lifetimeUnit === "days" ? 30 : 720}
                step={1}
                value={lifetime}
                onChange={(event) => setLifetime(event.target.value)}
                className="min-w-0 flex-1 rounded-md border border-input bg-background px-3 py-2 text-sm"
              />
              <select
                aria-label="Grant lifetime unit"
                value={lifetimeUnit}
                onChange={(event) => setLifetimeUnit(event.target.value as "hours" | "days")}
                className="rounded-md border border-input bg-background px-3 py-2 text-sm"
              >
                <option value="hours">hours</option>
                <option value="days">days</option>
              </select>
            </div>
            <span className="block text-xs text-muted-foreground">Maximum: 30 days. The grant starts when you create it.</span>
          </label>

          <label className="space-y-1">
            <span className="text-xs font-medium">Maximum concurrent runs</span>
            <input
              aria-label="Maximum concurrent runs"
              type="number"
              min={1}
              step={1}
              value={maxConcurrent}
              onChange={(event) => setMaxConcurrent(event.target.value)}
              className="w-full rounded-md border border-input bg-background px-3 py-2 text-sm"
            />
            <span className="block text-xs text-muted-foreground">Prevents this subject from starting more than this many runs at once.</span>
          </label>

          <div className="sm:col-span-2">
            <Button type="submit" disabled={busy || invalid}>{busy ? "Saving…" : "Create time-limited grant"}</Button>
          </div>
        </form>

        {notice && <p role="status" className="text-xs text-muted-foreground">{notice}</p>}
        {grants.error && <p role="alert" className="text-xs text-destructive">Could not load grants: {grants.error}</p>}
        {grants.loading && !grants.data?.grants.length ? (
          <p className="text-xs text-muted-foreground">Loading grants…</p>
        ) : grants.data?.grants.length ? (
          <div className="space-y-2">
            {grants.data.grants.map((grant) => {
              const active = grant.effective_state === "approved";
              return (
                <div key={grant.id} className="flex flex-wrap items-start gap-3 rounded-md border border-border p-3">
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="break-all font-medium">{grant.subject}</span>
                      <span className={active ? "rounded-full bg-emerald-500/10 px-2 py-0.5 text-xs text-emerald-700" : "rounded-full bg-muted px-2 py-0.5 text-xs text-muted-foreground"}>
                        {grant.effective_state}
                      </span>
                    </div>
                    <p className="mt-1 text-xs text-muted-foreground">
                      {grant.max_concurrent_runs > 0 ? `Up to ${grant.max_concurrent_runs} concurrent runs` : "No concurrent-run limit"}
                      {" · "}expires {dateLabel(grant.effective_expires_at)}
                    </p>
                    <p className="mt-1 font-mono text-[11px] text-muted-foreground">
                      {(grant.operations ?? ["run.create"]).join(", ")} · {(grant.targets ?? ["agent-manager:*"]).join(", ")}
                    </p>
                  </div>
                  {active && (confirmingID === grant.id ? (
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="text-xs text-muted-foreground">New runs will be refused.</span>
                      <Button size="sm" variant="destructive" disabled={busy} onClick={() => void revoke(grant)}>Confirm revoke</Button>
                      <Button size="sm" variant="secondary" disabled={busy} onClick={() => setConfirmingID(null)}>Keep grant</Button>
                    </div>
                  ) : (
                    <Button size="sm" variant="destructive" disabled={busy} onClick={() => setConfirmingID(grant.id)}>Revoke</Button>
                  ))}
                </div>
              );
            })}
            {grants.data.has_more && <p className="text-xs text-muted-foreground">Showing the 64 most recent grants.</p>}
          </div>
        ) : (
          <p className="text-xs text-muted-foreground">No standing grants recorded.</p>
        )}
      </CardContent>
    </Card>
  );
}
