import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { useEffect, useMemo, useState, type FormEvent } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";

import { getLearningReport, startLearningRun, type LearningReportEnvelope, type LearningRunRequest } from "../api/learningReports";
import { useChatAccess } from "../features/chat/ChatAccount";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

type JsonRecord = Record<string, unknown>;
const record = (value: unknown): JsonRecord | undefined => value && typeof value === "object" && !Array.isArray(value) ? value as JsonRecord : undefined;
const asText = (value: unknown): string => {
  if (value === null || value === undefined || value === "") return "";
  if (typeof value === "string" || typeof value === "number" || typeof value === "boolean") return String(value);
  return JSON.stringify(value, null, 2);
};

function UnknownValue({ value, label }: { value: unknown; label: string }) {
  const { t } = useTranslation();
  const text = asText(value);
  return <span className={text ? "break-words" : "text-app-muted-foreground italic"}>{text || t(strings.learningReport.unknownValue, { label })}</span>;
}

function DataRows({ title, value, fields }: { title: string; value: unknown; fields?: string[] }) {
  const { t } = useTranslation();
  const data = record(value);
  const rows = [
    ...(fields?.map(key => [key, data?.[key]] as [string, unknown]) ?? []),
    ...(data ? Object.entries(data).filter(([key]) => !fields?.includes(key)) : []),
    ...(!data && value !== null && value !== undefined ? [["value", value] as [string, unknown]] : []),
  ];
  return <section className="space-y-3 rounded-xl border border-app-border bg-app-card p-4">
    <h3 className="font-semibold">{title}</h3>
    {rows.length ? <dl className="grid gap-3 sm:grid-cols-2">{rows.map(([key, item]) => <div key={key} className="min-w-0 border-b border-app-border/60 pb-2">
      <dt className="text-xs font-medium uppercase tracking-wide text-app-muted-foreground">{key.replace(/_/g, " ")}</dt>
      <dd className="mt-1 whitespace-pre-wrap break-words text-sm">{item === null || item === undefined ? <UnknownValue value={item} label={key.replace(/_/g, " ")} /> : asText(item)}</dd>
    </div>)}</dl> : <p className="text-sm text-app-muted-foreground">{t(strings.learningReport.unavailableSection, { section: title })}</p>}
  </section>;
}

function MetricRows({ measurements, baseline, current }: { measurements: unknown; baseline: JsonRecord | undefined; current: JsonRecord | undefined }) {
  const { t } = useTranslation();
  const values = record(measurements);
  const known = ["first_action_at", "tool_round_trips", "visual_reasoning_calls", "reused_workflow"];
  const keys = [...known, ...(values ? Object.keys(values).filter(key => !known.includes(key)) : [])];
  return <section className="space-y-3 rounded-xl border border-app-border bg-app-card p-4">
    <h3 className="font-semibold">{t(strings.learningReport.measurements)}</h3>
    <div className="overflow-x-auto"><table className="w-full min-w-[36rem] text-left text-sm"><thead><tr className="border-b border-app-border text-xs uppercase tracking-wide text-app-muted-foreground"><th className="py-2 pr-3">{t(strings.learningReport.measurement)}</th><th className="py-2 pr-3">{t(strings.learningReport.value)}</th><th className="py-2 pr-3">{t(strings.learningReport.baselineDenominator)}</th><th className="py-2">{t(strings.learningReport.currentDenominator)}</th></tr></thead>
      <tbody>{keys.map(key => <tr className="border-b border-app-border/60" key={key}><th scope="row" className="py-2 pr-3 font-medium">{key.replace(/_/g, " ")}</th><td className="py-2 pr-3"><UnknownValue value={values?.[key]} label={key.replace(/_/g, " ")} /></td><td className="py-2 pr-3"><UnknownValue value={record(baseline?.denominators)?.[key]} label={t(strings.learningReport.baselineDenominator)} /></td><td className="py-2"><UnknownValue value={record(current?.denominators)?.[key]} label={t(strings.learningReport.currentDenominator)} /></td></tr>)}</tbody></table></div>
  </section>;
}

function ComparisonSection({ comparison, measurements }: { comparison: unknown; measurements: unknown }) {
  const { t } = useTranslation();
  const value = record(comparison);
  const baseline = record(value?.baseline);
  const current = record(value?.current);
  return <section className="space-y-4">
    <h2 className="text-lg font-semibold">{t(strings.learningReport.comparison)}</h2>
    {value ? <div className="grid gap-4 lg:grid-cols-2">
      <DataRows title={t(strings.learningReport.baseline)} value={baseline} fields={["window", "cohorts", "denominators"]} />
      <DataRows title={t(strings.learningReport.current)} value={current} fields={["window", "cohorts", "denominators"]} />
      <DataRows title={t(strings.learningReport.baselineCohorts)} value={baseline?.cohorts} />
      <DataRows title={t(strings.learningReport.currentCohorts)} value={current?.cohorts} />
      <DataRows title={t(strings.learningReport.reliability)} value={value.reliability} fields={["status", "reliable", "reason", "sample_count"]} />
      <DataRows title={t(strings.learningReport.assertionIntegrity)} value={value.assertion_integrity} fields={["status", "baseline", "current", "regressed", "reason"]} />
      <DataRows title={t(strings.learningReport.truncation)} value={{ truncated: value.truncated }} fields={["truncated"]} />
      <MetricRows measurements={measurements} baseline={baseline} current={current} />
    </div> : <p className="rounded-xl border border-app-border bg-app-card p-4 text-sm text-app-muted-foreground">{t(strings.learningReport.comparisonUnavailable)}</p>}
  </section>;
}

function ReportView({ envelope }: { envelope: LearningReportEnvelope }) {
  const { t } = useTranslation();
  const report = record(envelope.report) ?? {};
  const run = record(report.run);
  return <div className="mx-auto w-full max-w-5xl space-y-6 p-4 sm:p-6">
    <div className="flex flex-wrap items-start justify-between gap-4"><div><p className="text-xs font-medium uppercase tracking-widest text-app-muted-foreground">{t(strings.learningReport.eyebrow)}</p><h1 className="mt-2 text-2xl font-semibold">{t(strings.learningReport.reportTitle)}</h1><p className="mt-2 text-sm text-app-muted-foreground">{t(strings.learningReport.reportStatus, { status: envelope.status })}</p></div><Link to="/reports/new" className="inline-flex min-h-11 items-center rounded-control border border-app-border px-4 text-sm">{t(strings.learningReport.newRun)}</Link></div>
    <section className="grid gap-3 rounded-xl border border-app-border bg-app-card p-4 sm:grid-cols-2"><div><p className="text-xs uppercase tracking-wide text-app-muted-foreground">{t(strings.learningReport.reportId)}</p><p className="mt-1 break-all font-mono text-sm">{envelope.report_id}</p></div><div><p className="text-xs uppercase tracking-wide text-app-muted-foreground">{t(strings.learningReport.outcome)}</p><p className="mt-1 text-sm"><UnknownValue value={run?.outcome} label={t(strings.learningReport.outcome)} /></p></div></section>
    <DataRows title={t(strings.learningReport.runIdentity)} value={run} fields={["task_id", "attempt_id", "program_id", "program_digest", "provenance", "acceptance_id", "acceptance_version", "acceptance_digest", "context_key", "identity", "outcome"]} />
    <section className="space-y-4"><h2 className="text-lg font-semibold">{t(strings.learningReport.ownerReceipts)}</h2><div className="grid gap-4 lg:grid-cols-2"><DataRows title={t(strings.learningReport.browserReceipt)} value={record(run?.owner_receipts)?.browser} fields={["execution_id", "workflow_id", "workflow_version", "status"]} /><DataRows title={t(strings.learningReport.desktopReceipt)} value={record(run?.owner_receipts)?.desktop} fields={["run_id", "flow_id", "flow_version", "device_id", "context_key", "status"]} /></div></section>
    <DataRows title={t(strings.learningReport.assertions)} value={run?.assertions} fields={["required", "completed", "passed", "results"]} />
    <DataRows title={t(strings.learningReport.errors)} value={{ errors: run?.errors }} />
    <DataRows title={t(strings.learningReport.unknowns)} value={{ unknowns: report.unknown }} />
    <ComparisonSection comparison={report.comparison} measurements={report.measurements} />
  </div>;
}

function ReportReadback() {
  const { t } = useTranslation();
  const { id = "" } = useParams();
  const access = useChatAccess();
  const [envelope, setEnvelope] = useState<LearningReportEnvelope>();
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const [polling, setPolling] = useState(false);
  const [refreshGeneration, setRefreshGeneration] = useState(0);
  useEffect(() => {
    setEnvelope(undefined); setError(""); setLoading(true);
    if (!access?.account) { setLoading(false); return; }
    let active = true;
    const controller = new AbortController();
    const deadline = Date.now() + 10 * 60 * 1000;
    let delayMs = 1500;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const cancel = () => controller.abort();
    access.signal.addEventListener("abort", cancel, { once: true });
    const load = async () => {
      try {
        const value = await getLearningReport(id, access, controller.signal);
        if (!active) return;
        setEnvelope(value);
        setError("");
        const stillReconciling = ["admitting", "running", "unknown", "processing"].includes(value.status.toLowerCase());
        if (stillReconciling && Date.now() < deadline) {
          timer = setTimeout(() => void load(), delayMs);
          delayMs = Math.min(Math.round(delayMs * 1.5), 8000);
          setPolling(true);
        } else {
          setPolling(false);
        }
      } catch (reason: unknown) {
        if (active) {
          if (!controller.signal.aborted) setError(reason instanceof Error ? reason.message : t(strings.learningReport.loadFailed));
          setPolling(false);
        }
      } finally {
        if (active) setLoading(false);
      }
    };
    setPolling(true);
    void load();
    return () => {
      active = false;
      if (timer) clearTimeout(timer);
      access.signal.removeEventListener("abort", cancel);
      controller.abort();
    };
  }, [id, access, t, refreshGeneration]);
  if (!access?.account) return <Notice title={t(strings.learningReport.accountRequired)} message={t(strings.learningReport.accountRequiredDescription)} />;
  if (loading) return <Notice title={t(strings.learningReport.loading)} />;
  if (error) return <Notice title={t(strings.learningReport.loadFailed)} message={error} action={<RclButton type="button" onClick={() => setRefreshGeneration(value => value + 1)} className="min-h-11 rounded-control border border-app-border px-4 text-sm">{t(strings.learningReport.refreshReport)}</RclButton>} />;
  return envelope ? <div className="space-y-4">
    {polling && <p role="status" className="mx-auto max-w-5xl px-4 text-sm text-app-muted-foreground">{t(strings.learningReport.reconciling)}</p>}
    <ReportView envelope={envelope} />
    {["admitting", "running", "unknown", "processing"].includes(envelope.status.toLowerCase()) && <div className="mx-auto flex max-w-5xl justify-end px-4"><RclButton type="button" onClick={() => setRefreshGeneration(value => value + 1)} className="min-h-11 rounded-control border border-app-border px-4 text-sm">{t(strings.learningReport.refreshReport)}</RclButton></div>}
  </div> : null;
}

function Notice({ title, message, action }: { title: string; message?: string; action?: React.ReactNode }) {
  return <section className="mx-auto mt-8 max-w-3xl space-y-3 rounded-xl border border-app-border bg-app-card p-6"><h1 className="text-xl font-semibold">{title}</h1>{message && <p className="text-sm text-app-muted-foreground">{message}</p>}{action}</section>;
}

function NewLearningRun() {
  const { t } = useTranslation();
  const access = useChatAccess();
  const navigate = useNavigate();
  const requestId = useMemo(() => crypto.randomUUID(), []);
  const [form, setForm] = useState<Omit<LearningRunRequest, "request_id">>({ target: "", workflow_id: "", workflow_version: "", device_id: "", context_key: "", flow_id: "", flow_version: "" });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [uncertain, setUncertain] = useState(false);
  const update = (key: keyof typeof form, value: string) => setForm(current => ({ ...current, [key]: value }));
  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (!access?.account || busy) return;
    setBusy(true); setError(""); setUncertain(false);
    try {
      const result = await startLearningRun({ request_id: requestId, ...form }, access);
      navigate(`/reports/${encodeURIComponent(result.report_id)}`);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : t(strings.learningReport.runFailed));
      setUncertain(true);
    } finally { setBusy(false); }
  };
  if (!access?.account) return <Notice title={t(strings.learningReport.accountRequired)} message={t(strings.learningReport.accountRequiredDescription)} />;
  const fields: Array<[keyof typeof form, string]> = [["target", t(strings.learningReport.target)], ["workflow_id", t(strings.learningReport.workflowId)], ["workflow_version", t(strings.learningReport.workflowVersion)], ["device_id", t(strings.learningReport.deviceId)], ["context_key", t(strings.learningReport.contextKey)], ["flow_id", t(strings.learningReport.flowId)], ["flow_version", t(strings.learningReport.flowVersion)]];
  return <div className="mx-auto w-full max-w-3xl space-y-6 p-4 sm:p-6">
    <div><p className="text-xs font-medium uppercase tracking-widest text-app-muted-foreground">{t(strings.learningReport.eyebrow)}</p><h1 className="mt-2 text-2xl font-semibold">{t(strings.learningReport.newRun)}</h1><p className="mt-2 text-sm text-app-muted-foreground">{t(strings.learningReport.formDescription)}</p></div>
    <form onSubmit={event => void submit(event)} className="space-y-4 rounded-xl border border-app-border bg-app-card p-4 sm:p-6">
      <label className="block space-y-1 text-sm"><span>{t(strings.learningReport.requestId)}</span><RclInput readOnly value={requestId} className="min-h-11 w-full rounded-control border border-app-border bg-app-background px-3 font-mono text-xs" /></label>
      {fields.map(([key, label]) => <label key={key} className="block space-y-1 text-sm"><span>{label}</span><RclInput required maxLength={256} value={form[key]} onChange={event => update(key, event.target.value)} className="min-h-11 w-full rounded-control border border-app-border bg-app-background px-3" /></label>)}
      {error && <div role="alert" className="space-y-1 rounded-lg border border-app-border p-3 text-sm"><p>{error}</p>{uncertain && <p className="text-app-muted-foreground">{t(strings.learningReport.uncertainRun, { requestId })}</p>}</div>}
      <div className="flex flex-wrap items-center gap-3"><RclButton type="submit" disabled={busy} className="min-h-11 rounded-control bg-app-accent px-4 text-white disabled:opacity-60">{busy ? t(strings.learningReport.starting) : t(strings.learningReport.startRun)}</RclButton><Link to="/apps" className="inline-flex min-h-11 items-center rounded-control border border-app-border px-4">{t(strings.learningReport.cancel)}</Link></div>
    </form>
  </div>;
}

export function LearningReportPage() {
  const { id } = useParams();
  return id ? <ReportReadback /> : <NewLearningRun />;
}
