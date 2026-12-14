import { useState, type ChangeEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { Card, CardContent, CardHeader, CardTitle } from "@vrooli/react-component-library/Card/1";
import { ExperienceSurface } from "../components/experience/ExperienceSurface";
import { FormSection } from "@vrooli/react-component-library/FormSection/1";
import { DirtyStateGuard } from "@vrooli/react-component-library/DirtyStateGuard/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Select } from "@vrooli/react-component-library/Select/2";
import { useSurfaceState } from "../hooks/useSurfaceState";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { configuredBookId, fetchAdapters, fetchBooks, fetchOperatorInputStatus, importFile, importOperatorInputsJSON, registerAdapter, runAdapter } from "../api/ledger";
import { AdapterKind } from "@vrooli/proto-types/money-ledger/v1/ingest/ingest_pb";
import { formatDate } from "../i18n/format";
import { errorMessage } from "../lib/errorMessage";
import { WriteFieldset } from "../features/access/WriteFieldset";
import { useCanWrite } from "../features/access/useWriteAccess";
import { Table } from "@vrooli/react-component-library/Table/1";

const timestampLabel = (timestamp?: { seconds: bigint | number; nanos?: number }) => timestamp ? formatDate(new Date(Number(timestamp.seconds) * 1000 + Math.floor((timestamp.nanos ?? 0) / 1_000_000))) : "—";
const operatorFields = [
  ["cash", "Cash", "monetary"],
  ["monthlyBurn.aiApi", "Monthly burn · AI API", "monetary"],
  ["monthlyBurn.infrastructure", "Monthly burn · infrastructure", "monetary"],
  ["monthlyBurn.saas", "Monthly burn · SaaS", "monetary"],
  ["monthlyBurn.tooling", "Monthly burn · tooling", "monetary"],
  ["timeAllocation.product", "Time allocation · product", "measure"],
  ["timeAllocation.services", "Time allocation · services", "measure"],
  ["timeAllocation.ops", "Time allocation · operations", "measure"],
  ["servicesRevenue.leadGen", "Services revenue · lead generation", "monetary"],
  ["servicesRevenue.doneForYou", "Services revenue · done for you", "monetary"],
  ["servicesRevenue.consulting", "Services revenue · consulting", "monetary"],
  ["servicesTime.hoursThisWindow", "Services time · hours this window", "measure"],
  ["subscriptions.mrr", "Subscriptions · MRR", "derived-rate"],
] as const;

export function AdaptersPage() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const canWrite = useCanWrite();
  const adapters = useQuery({ queryKey: ["adapters"], queryFn: fetchAdapters, retry: false });
  const books = useQuery({ queryKey: ["operator-books"], queryFn: fetchBooks, retry: false });
  const operatorBookId = configuredBookId() || books.data?.books[0]?.id || "";
  const operatorStatus = useQuery({ queryKey: ["operator-input-status", operatorBookId], queryFn: () => fetchOperatorInputStatus(operatorBookId), retry: false, enabled: Boolean(operatorBookId) });
  const unavailable = Boolean(adapters.data?.adapters.some((adapter) => !adapter.enabled || adapter.availabilityReason));
  const surface = useSurfaceState({
    query: { isLoading: adapters.isLoading, isFetching: adapters.isFetching, isError: adapters.isError, error: adapters.error },
    availability: { partial: unavailable },
    empty: Boolean(adapters.data && adapters.data.adapters.length === 0),
  });
  const [form, setForm] = useState({ id: "", name: "", kind: String(AdapterKind.FILE) });
  const [fileAdapterId, setFileAdapterId] = useState("");
  const [message, setMessage] = useState("");
  const [error, setError] = useState<unknown>(null);
  const [operatorValues, setOperatorValues] = useState<Record<string, string>>({});
  const [operatorReport, setOperatorReport] = useState<{ fields: Array<{ path: string; status: string; written: boolean; reason: string; kind: string }> } | null>(null);
  const complete = async () => { await queryClient.invalidateQueries({ queryKey: ["adapters"] }); setError(null); setMessage(t(strings.pages.adapters.savedNotice)); };
  const registerMutation = useMutation({ mutationFn: () => registerAdapter({ id: form.id.trim(), name: form.name.trim(), kind: Number(form.kind) }), onSuccess: async () => { await complete(); setForm({ id: "", name: "", kind: String(AdapterKind.FILE) }); }, onError: setError });
  const runMutation = useMutation({ mutationFn: (adapterId: string) => runAdapter(adapterId), onSuccess: complete, onError: setError });
  const importMutation = useMutation({ mutationFn: async (input: { adapterId: string; file: File }) => importFile(input.adapterId, new Uint8Array(await input.file.arrayBuffer())), onSuccess: complete, onError: setError });
  const operatorMutation = useMutation({
    mutationFn: (apply: boolean) => {
      const field = (path: string) => {
        const raw = operatorValues[path] ?? "";
        return { value: raw.trim() === "" ? null : Number(raw), status: raw.trim() === "" ? "pending-operator" : "current", updatedAt: raw.trim() === "" ? null : new Date().toISOString() };
      };
      const payload = { cash: field("cash"), monthlyBurn: { aiApi: field("monthlyBurn.aiApi"), infrastructure: field("monthlyBurn.infrastructure"), saas: field("monthlyBurn.saas"), tooling: field("monthlyBurn.tooling") }, timeAllocation: { product: field("timeAllocation.product"), services: field("timeAllocation.services"), ops: field("timeAllocation.ops") }, servicesRevenue: { leadGen: field("servicesRevenue.leadGen"), doneForYou: field("servicesRevenue.doneForYou"), consulting: field("servicesRevenue.consulting") }, servicesTime: { hoursThisWindow: field("servicesTime.hoursThisWindow") }, subscriptions: { mrr: field("subscriptions.mrr") } };
      // accountId is deliberately empty: the API routes each field to the account
      // kind position actually reads (cash -> ASSET, monthlyBurn.* -> EXPENSE,
      // servicesRevenue.* -> REVENUE). Passing accounts[0] posted every figure
      // into one asset account, so position reported revenue=0 and burn=0 no
      // matter what was typed here.
      return importOperatorInputsJSON({ bookId: operatorBookId, accountId: "", adapterId: "operator-console", sourceJson: new TextEncoder().encode(JSON.stringify(payload)), apply });
    },
    onSuccess: async (report, apply) => {
      setOperatorReport(report);
      setError(null);
      setMessage(apply ? t(strings.pages.adapters.operatorApplied) : t(strings.pages.adapters.operatorRehearsed));
      if (apply) await queryClient.invalidateQueries({ queryKey: ["operator-input-status", operatorBookId] });
    },
    onError: setError,
  });
  const submitRegistration = (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setMessage("");
    if (!form.id.trim() || !form.name.trim()) { setError(new Error(t(strings.pages.adapters.registrationIncomplete))); return; }
    registerMutation.mutate();
  };
  const submitImport = (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const input = event.currentTarget.elements.namedItem("adapter-file") as HTMLInputElement;
    const file = input.files?.[0];
    setMessage("");
    if (!fileAdapterId || !file) { setError(new Error(t(strings.pages.adapters.importIncomplete))); return; }
    importMutation.mutate({ adapterId: fileAdapterId, file });
  };

  return (
    <ExperienceSurface surfaceId="adapters" state={surface.state} statusMessage={surface.reason} data-testid={selectors.pages.adapters} aria-labelledby="adapters-heading" className="flex flex-col gap-4">
      <h2 id="adapters-heading" className="text-2xl font-semibold">{t(strings.pages.adapters.title)}</h2>
      <Card>
        <CardHeader><CardTitle>{t(strings.pages.adapters.cardTitle)}</CardTitle></CardHeader>
        <CardContent>
          <p className="text-app-muted-foreground">{t(strings.pages.adapters.description)}</p>
          <ul data-testid={selectors.pages.adapterList} aria-label={t(strings.pages.adapters.cardTitle)} className="mt-4 grid gap-3">
            <li data-testid={selectors.pages.manualAdapterEntry} className="rounded-md border p-3">{t(strings.pages.adapters.manualAdapter)}</li>
            {adapters.data?.adapters.map((adapter) => <li key={adapter.id} className="rounded-md border p-3">
              <div className="flex flex-wrap items-center justify-between gap-3"><span className="font-medium">{adapter.name} · {adapter.id}</span><span>{!adapter.enabled || adapter.availabilityReason ? t(strings.pages.adapters.unavailable) : !adapter.lastSuccessAt ? t(strings.pages.adapters.neverRun) : t(strings.pages.adapters.available)}</span></div>
              <p className="text-sm text-app-muted-foreground">{t(strings.pages.adapters.lastSuccess)}: {timestampLabel(adapter.lastSuccessAt)}</p>
              {adapter.availabilityReason && <p role="alert" className="text-sm text-app-danger">{t(strings.pages.adapters.availabilityReason)}: {adapter.availabilityReason}</p>}
              <Button type="button" className="mt-2" disabled={!canWrite || runMutation.isPending || !adapter.enabled} onClick={() => runMutation.mutate(adapter.id)}>{t(strings.pages.adapters.runAction)}</Button>
            </li>)}
          </ul>
          <p data-testid={selectors.pages.adapterAvailability} role="status" className="mt-3">{unavailable ? t(strings.pages.adapters.unavailable) : t(strings.pages.adapters.available)}</p>
          <p data-testid={selectors.pages.failureReason} role="note" className="text-sm text-app-muted-foreground">{t(strings.pages.adapters.failureReason)}</p>
          <p data-testid={selectors.pages.lastSuccessAge} role="status" className="text-sm text-app-muted-foreground">{t(strings.pages.adapters.lastSuccessAge)}</p>
          <p data-testid={selectors.pages.missingImpact} role="note" className="text-sm text-app-muted-foreground">{t(strings.pages.adapters.missingImpact)}</p>
          <p data-testid={selectors.pages.credentialGap} role="alert" className="text-sm text-app-muted-foreground">{t(strings.pages.adapters.credentialGap)}</p>
          <p data-testid={selectors.pages.adaptersEmptyGuidance} role="note" className={surface.state === "empty" ? "mt-3 rounded-md border border-dashed p-3 text-app-muted-foreground" : "sr-only"}>{t(strings.pages.adapters.emptyGuidance)}</p>
        </CardContent>
      </Card>
      <div className="grid gap-4 lg:grid-cols-2">
        <DirtyStateGuard isDirty={Boolean(form.id || form.name)} protectUnload title={t(strings.pages.adapters.registerTitle)} description={t(strings.pages.adapters.description)}>
          <FormSection title={t(strings.pages.adapters.registerTitle)}>
            <WriteFieldset>
            <form className="grid gap-3" onSubmit={submitRegistration}>
              <label className="grid gap-1" htmlFor="adapter-id"><span>{t(strings.pages.adapters.adapterIdLabel)}</span><Input id="adapter-id" value={form.id} onChange={(event) => setForm({ ...form, id: event.target.value })} /></label>
              <label className="grid gap-1" htmlFor="adapter-name"><span>{t(strings.pages.adapters.adapterNameLabel)}</span><Input id="adapter-name" value={form.name} onChange={(event) => setForm({ ...form, name: event.target.value })} /></label>
              <label className="grid gap-1" htmlFor="adapter-kind"><span id="adapter-kind-label">{t(strings.pages.adapters.adapterKindLabel)}</span><Select id="adapter-kind" aria-labelledby="adapter-kind-label" value={form.kind} onChange={(event: ChangeEvent<HTMLSelectElement>) => setForm({ ...form, kind: event.target.value })} options={[{ value: String(AdapterKind.FILE), label: t(strings.pages.adapters.fileKind) }, { value: String(AdapterKind.AGGREGATOR), label: t(strings.pages.adapters.aggregatorKind) }]} /></label>
              <Button type="submit" disabled={registerMutation.isPending}>{t(strings.pages.adapters.registerAction)}</Button>
            </form>
            </WriteFieldset>
          </FormSection>
        </DirtyStateGuard>
        <DirtyStateGuard isDirty={Boolean(fileAdapterId)} protectUnload title={t(strings.pages.adapters.importTitle)} description={t(strings.pages.adapters.description)}>
          <FormSection title={t(strings.pages.adapters.importTitle)}>
            <WriteFieldset>
            <form className="grid gap-3" onSubmit={submitImport}>
              <label className="grid gap-1" htmlFor="import-adapter"><span id="import-adapter-label">{t(strings.pages.adapters.adapterIdLabel)}</span><Select id="import-adapter" aria-labelledby="import-adapter-label" value={fileAdapterId} onChange={(event: ChangeEvent<HTMLSelectElement>) => setFileAdapterId(event.target.value)} options={(adapters.data?.adapters ?? []).filter((adapter) => adapter.kind === AdapterKind.FILE).map((adapter) => ({ value: adapter.id, label: adapter.name }))} placeholder={t(strings.pages.adapters.adapterIdLabel)} /></label>
              <label className="grid gap-1" htmlFor="adapter-file"><span>{t(strings.pages.adapters.fileLabel)}</span><Input id="adapter-file" name="adapter-file" type="file" accept=".csv,text/csv" /></label>
              <Button type="submit" disabled={importMutation.isPending}>{t(strings.pages.adapters.importTitle)}</Button>
            </form>
            </WriteFieldset>
          </FormSection>
        </DirtyStateGuard>
      </div>
      <Card data-testid="operator-input-surface" role="region" aria-labelledby="operator-input-heading">
        <CardHeader><CardTitle id="operator-input-heading">{t(strings.pages.adapters.operatorInputTitle)}</CardTitle></CardHeader>
        <CardContent className="grid gap-4">
          <p className="text-sm text-app-muted-foreground">{t(strings.pages.adapters.operatorInputDescription)}</p>
          <div className="overflow-x-auto rounded border">
            <Table mode="semantic" data-testid="operator-input-status" className="w-full text-left text-sm"><caption className="sr-only">{t(strings.pages.adapters.operatorInputStatusCaption)}</caption><thead><tr><th className="p-2">{t(strings.pages.adapters.field)}</th><th className="p-2">{t(strings.pages.adapters.status)}</th><th className="p-2">{t(strings.pages.adapters.observed)}</th><th className="p-2">{t(strings.pages.adapters.reason)}</th></tr></thead><tbody>
              {(operatorStatus.data?.fields ?? operatorFields.map(([path, , kind]) => ({ path, status: kind === "derived-rate" ? "rejected" : "absent", observedAt: undefined, reason: kind === "derived-rate" ? "Derived rate; not a journal input." : "" }))).map((field) => <tr key={field.path}><td className="p-2 font-medium">{field.path}</td><td className="p-2">{field.status}</td><td className="p-2">{timestampLabel(field.observedAt)}</td><td className="p-2">{field.reason || "—"}</td></tr>)}
            </tbody></Table>
          </div>
          <WriteFieldset>
          <form className="grid gap-3 sm:grid-cols-2" onSubmit={(event) => { event.preventDefault(); operatorMutation.mutate(false); }}>
            {operatorFields.filter(([, , kind]) => kind !== "derived-rate").map(([path, label, kind]) => <label key={path} className="grid gap-1" htmlFor={`operator-${path.replace(/\./g, "-")}`}><span>{label} <small className="text-app-muted-foreground">({kind})</small></span><Input id={`operator-${path.replace(/\./g, "-")}`} type="number" value={operatorValues[path] ?? ""} onChange={(event) => setOperatorValues({ ...operatorValues, [path]: event.target.value })} placeholder={t(strings.pages.adapters.absentUntilSupplied)} /></label>)}
            <p id="operator-input-derived-rate-refusal" data-testid="operator-input-derived-rate-refusal" role="note" className="rounded border p-2 text-sm text-app-muted-foreground">{t(strings.pages.adapters.derivedRateRefusal)}</p>
            <div className="flex flex-wrap gap-2 sm:col-span-2"><Button type="submit" disabled={operatorMutation.isPending || !operatorBookId}>{t(strings.pages.adapters.previewImport)}</Button><Button type="button" variant="secondary" disabled={operatorMutation.isPending || !operatorReport || !operatorBookId} onClick={() => operatorMutation.mutate(true)}>{t(strings.pages.adapters.applyReviewedImport)}</Button></div>
          </form>
          </WriteFieldset>
          {operatorReport && <div data-testid="operator-input-report" role="status" className="rounded border p-3 text-sm"><p className="font-medium">{t(strings.pages.adapters.reportTitle)}</p><ul className="mt-2 grid gap-1">{operatorReport.fields.map((field) => <li key={field.path}>{field.path}: {field.status}{field.written ? ` · ${t(strings.pages.adapters.written)}` : ""}{field.reason ? ` · ${field.reason}` : ""}</li>)}</ul></div>}
        </CardContent>
      </Card>
      {error !== null && <p role="alert" className="text-sm text-app-danger">{errorMessage(error, t)}</p>}
      {message && <p role="status" className="text-sm text-app-success">{message}</p>}
    </ExperienceSurface>
  );
}
