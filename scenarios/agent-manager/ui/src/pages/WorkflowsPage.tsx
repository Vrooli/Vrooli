import { useEffect, useMemo, useState } from "react";
import { EmptyState } from "@vrooli/react-component-library/EmptyState/1";
import { ArrowLeft, GitBranch, RefreshCw, ShieldCheck } from "lucide-react";
import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";
import type { WorkflowExecution } from "@vrooli/proto-types/agent-manager/v1/domain/workflow_pb";
import { WorkflowExecutionStatus } from "@vrooli/proto-types/agent-manager/v1/domain/workflow_pb";
import { useWorkflowExecutions, type WorkflowTraceView } from "../hooks/useApi";
import { Badge } from "@vrooli/react-component-library/Badge/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { DataState } from "../components/feedback/DataState";
import { ErrorNotice } from "../components/feedback/ErrorNotice";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";

const statusNames: Record<number, string> = {
  [WorkflowExecutionStatus.PENDING]: "pending",
  [WorkflowExecutionStatus.RUNNING]: "running",
  [WorkflowExecutionStatus.WAITING]: "waiting",
  [WorkflowExecutionStatus.SUCCEEDED]: "succeeded",
  [WorkflowExecutionStatus.BLOCKED]: "blocked",
  [WorkflowExecutionStatus.ABSTAINED]: "abstained",
  [WorkflowExecutionStatus.BUDGET_EXHAUSTED]: "budget exhausted",
  [WorkflowExecutionStatus.FAILED]: "failed",
  [WorkflowExecutionStatus.CANCELLED]: "cancelled",
  [WorkflowExecutionStatus.CANCELLING]: "cancelling",
};

function statusName(status: WorkflowExecution["status"]): string {
  return statusNames[status] ?? "unknown";
}

function shortId(value: string): string {
  return value ? value.slice(0, 8) : "—";
}

export function WorkflowsPage() {
  const workflows = useWorkflowExecutions();
  const getTrace = workflows.getTrace;
  const [selectedId, setSelectedId] = useState<string>(() => new URLSearchParams(window.location.search).get("executionId") ?? "");
  const [trace, setTrace] = useState<WorkflowTraceView | null>(null);
  const [detailError, setDetailError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [signalName, setSignalName] = useState("");
  const [signalPayload, setSignalPayload] = useState("{}");
  const [confirmCancel, setConfirmCancel] = useState(false);
  const isDesktop = useMediaQuery("(min-width: 1024px)");
  // Desktop shows list and detail side by side and opens the newest execution;
  // a phone shows one at a time, so detail opens only on an explicit tap.
  const [phoneDetailOpen, setPhoneDetailOpen] = useState(Boolean(selectedId));
  const showDetail = isDesktop || phoneDetailOpen;

  const selected = useMemo(
    () => workflows.data?.find((execution) => execution.id === selectedId) ?? (selectedId ? undefined : workflows.data?.[0]),
    [selectedId, workflows.data],
  );

  const showList = isDesktop || !phoneDetailOpen || !selected;

  useEffect(() => {
    setTrace(null);
    if (!selected) return;
    let active = true;
    setSelectedId(selected.id);
    setDetailError(null);
    void getTrace(selected.id).then((result) => {
      if (active) setTrace(result);
    }).catch((error: unknown) => {
      if (!active) return;
      setDetailError(error instanceof Error ? error.message : "Failed to load workflow trace");
    });
    return () => { active = false; };
  }, [selected, getTrace]);

  const runControl = async (operation: "cancel" | "retry" | "resume") => {
    if (!selected) return;
    setBusy(true);
    setDetailError(null);
    try {
      await workflows.control(selected, operation);
      setTrace(await workflows.getTrace(selected.id));
    } catch (error) {
      setDetailError(error instanceof Error ? error.message : `Failed to ${operation} workflow`);
    } finally {
      setBusy(false);
    }
  };

  const sendSignal = async () => {
    if (!selected || signalName.trim() === "") return;
    setBusy(true);
    setDetailError(null);
    try {
      const payload: unknown = JSON.parse(signalPayload);
      await workflows.signal(selected, signalName.trim(), payload);
      setTrace(await workflows.getTrace(selected.id));
      setSignalName("");
      setSignalPayload("{}");
    } catch (error) {
      setDetailError(error instanceof Error ? error.message : "Failed to signal workflow");
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="h-full overflow-auto" aria-labelledby="workflow-console-title">
      <div className="mx-auto max-w-7xl space-y-4">
        <header className="flex items-start justify-between gap-3">
          <div className="min-w-0">
            <h1 id="workflow-console-title" className="flex items-center gap-2 text-xl font-semibold">
              <GitBranch className="h-5 w-5 text-primary" /> Workflow executions
            </h1>
            <p className="mt-1 text-sm text-muted-foreground">Pinned revisions, independent attempts, durable waits, child lineage, and budget usage.</p>
          </div>
          <Button variant="secondary" size="sm" onClick={() => void workflows.refetch()} disabled={workflows.loading} aria-label="Refresh">
            <RefreshCw className="h-4 w-4 sm:mr-2" /> <span className="hidden sm:inline">Refresh</span>
          </Button>
        </header>

        <div className="flex items-center gap-2 rounded-md border border-border bg-muted/30 px-3 py-2 text-xs text-muted-foreground">
          <ShieldCheck className="h-4 w-4 shrink-0 text-success" /> Routine inspection is metadata-only. Inputs, prompts, journal payloads, and results are redacted.
        </div>

        <DataState
          subject="Workflow history"
          loading={workflows.loading}
          error={workflows.error}
          isEmpty={!workflows.data?.length}
          onRetry={workflows.refetch}
          empty={<EmptyState icon={<GitBranch aria-hidden="true" />} title="No workflow executions yet" description="Start one through the generated API or CLI." />}
        >
          <div className="grid min-h-[32rem] gap-4 lg:grid-cols-[minmax(18rem,0.8fr)_minmax(0,1.7fr)]">
            {showList ? (
            <div className="min-w-0 overflow-hidden rounded-md border border-border bg-card" aria-label="Workflow execution history">
              {workflows.data?.map((execution) => (
                <button
                  key={execution.id}
                  disabled={busy}
                  type="button"
                  onClick={() => {
                    setSelectedId(execution.id);
                    setPhoneDetailOpen(true);
                  }}
                  aria-pressed={selected?.id === execution.id}
                  className={`block w-full min-w-0 border-b border-border px-3 py-3 text-left text-sm transition-colors last:border-b-0 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring ${isDesktop && selected?.id === execution.id ? "bg-accent text-accent-foreground" : "hover:bg-muted/50"}`}
                >
                  <div className="flex min-w-0 items-center justify-between gap-2">
                    <span className="min-w-0 truncate font-medium">{execution.workflowKey}</span>
                    <Badge variant="outline" className="shrink-0 whitespace-nowrap">{statusName(execution.status)}</Badge>
                  </div>
                  <div className="mt-1 flex flex-wrap gap-x-3 text-xs opacity-80">
                    <span className="font-mono">{shortId(execution.id)}</span><span>node {execution.currentNodeId || "—"}</span><span>v{execution.version.toString()}</span><span>depth {execution.depth}</span>
                  </div>
                </button>
              ))}
            </div>
            ) : null}

            {showDetail && selected ? (
              <article className="min-w-0 space-y-4 rounded-md border border-border bg-card p-4" aria-label={`Workflow ${selected.workflowKey} details`}>
                {!isDesktop ? (
                  <Button variant="ghost" size="sm" className="-ml-2" onClick={() => setPhoneDetailOpen(false)}>
                    <ArrowLeft className="mr-1 h-4 w-4" /> All executions
                  </Button>
                ) : null}
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div className="min-w-0">
                    <h2 className="font-semibold">{selected.workflowKey}</h2>
                    <p className="break-all font-mono text-xs text-muted-foreground">{selected.id}</p>
                    <p className="mt-1 text-xs text-muted-foreground">digest {selected.definitionDigest} · parent {shortId(selected.parentExecutionId)} · parent attempt {shortId(selected.parentAttemptId)}</p>
                  </div>
                  <div className="flex flex-wrap gap-2">
                    <Button size="sm" variant="secondary" onClick={() => void runControl("resume")} disabled={busy}>Resume</Button>
                    <Button size="sm" variant="secondary" onClick={() => void runControl("retry")} disabled={busy}>Retry</Button>
                    <Button size="sm" variant="danger" onClick={() => setConfirmCancel(true)} disabled={busy}>Cancel</Button>
                  </div>
                </div>

                {detailError ? <ErrorNotice compact error={detailError} subject="Workflow" /> : null}

                <dl className="grid gap-2 text-sm sm:grid-cols-3">
                  <div className="rounded bg-muted/40 p-2"><dt className="text-xs text-muted-foreground">Turns / tokens</dt><dd>{selected.budgetUsage?.turns ?? 0} / {selected.budgetUsage?.tokens ?? 0}</dd></div>
                  <div className="rounded bg-muted/40 p-2"><dt className="text-xs text-muted-foreground">Cost / attempts</dt><dd>${(selected.budgetUsage?.costUsd ?? 0).toFixed(4)} / {selected.budgetUsage?.nodeAttempts ?? 0}</dd></div>
                  <div className="rounded bg-muted/40 p-2"><dt className="text-xs text-muted-foreground">Children / retries</dt><dd>{selected.budgetUsage?.children ?? 0} / {selected.budgetUsage?.retries ?? 0}</dd></div>
                </dl>

                {selected.status === WorkflowExecutionStatus.WAITING ? (
                  <div className="grid gap-2 rounded-md border border-border p-3 sm:grid-cols-[1fr_1.3fr_auto]">
                    <label className="text-xs text-muted-foreground">Signal name<Input value={signalName} onChange={(event) => setSignalName(event.target.value)} className="mt-1" /></label>
                    <label className="text-xs text-muted-foreground">JSON payload<Input value={signalPayload} onChange={(event) => setSignalPayload(event.target.value)} className="mt-1 font-mono" /></label>
                    <Button size="sm" className="self-end" onClick={() => void sendSignal()} disabled={busy || signalName.trim() === ""}>Signal</Button>
                  </div>
                ) : null}

                <section aria-labelledby="attempts-title">
                  <h3 id="attempts-title" className="mb-2 text-sm font-semibold">Attempts and identity</h3>
                  {!trace ? <p className="text-sm text-muted-foreground">{detailError ? "Trace unavailable." : "Loading trace…"}</p> : trace.attempts.length === 0 ? <p className="text-sm text-muted-foreground">No node attempts recorded.</p> : (
                    <div className="overflow-x-auto"><table className="w-full text-left text-xs"><thead className="text-muted-foreground"><tr><th className="p-2">Node / identity</th><th className="p-2">Strategy</th><th className="p-2">Status</th><th className="p-2">Run / conversation</th><th className="p-2">Continuation / child</th><th className="p-2">Bound input</th></tr></thead><tbody>{trace.attempts.map((attempt) => <tr key={attempt.id} className="border-t border-border"><td className="p-2">{attempt.nodeId} #{attempt.ordinal}<span className="block text-muted-foreground">{attempt.profileIdentity || "—"}</span></td><td className="p-2">{attempt.strategy}</td><td className="p-2">{attempt.status}</td><td className="p-2 font-mono">{shortId(attempt.runId)} / {shortId(attempt.conversationId)}</td><td className="p-2 font-mono">{shortId(attempt.sourceAttemptId)} / {shortId(attempt.childExecutionId)}</td><td className="p-2 font-mono">{attempt.inputSnapshotSizeBytes.toString()} B · {shortId(attempt.inputSnapshotDigest.replace("sha256:", ""))}</td></tr>)}</tbody></table></div>
                  )}
                </section>

                <section aria-labelledby="journal-title">
                  <h3 id="journal-title" className="mb-2 text-sm font-semibold">Lifecycle journal</h3>
                  {!trace ? null : trace.journal.length ? <ol className="max-h-64 space-y-1 overflow-auto text-xs">{trace.journal.map((entry) => <li key={entry.id} className="grid grid-cols-[3rem_1fr_auto] gap-2 rounded bg-muted/30 p-2"><span>#{entry.sequence.toString()}</span><span>{entry.kind} · node {entry.nodeId || "—"} · attempt {shortId(entry.attemptId)}</span><span className="text-muted-foreground">{entry.payloadSizeBytes.toString()} B</span></li>)}</ol> : <p className="text-sm text-muted-foreground">No journal events recorded.</p>}
                </section>
              </article>
            ) : null}
          </div>
        </DataState>
      </div>
      <AlertDialog
        open={confirmCancel}
        destructive
        title="Cancel workflow?"
        description="Running nodes stop and the execution ends as cancelled. Completed attempts and the journal are kept."
        confirmLabel="Cancel workflow"
        cancelLabel="Keep running"
        busyLabel="Cancelling…"
        onConfirm={async () => {
          setConfirmCancel(false);
          await runControl("cancel");
        }}
        onCancel={() => setConfirmCancel(false)}
        testIdPrefix="workflow-cancel"
      />
    </section>
  );
}
