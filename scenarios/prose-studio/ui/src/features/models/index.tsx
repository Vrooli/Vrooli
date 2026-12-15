import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useCallback, useEffect, useState } from "react";
import { request, type DatasetReply } from "./client";
import { SamplePicker, type ReviewedSample } from "./SamplePicker";
import { TrainingJob } from "./TrainingJob";

type Role = {
  id: string;
  label: string;
  description: string;
  local?: {
    provider: string;
    model: string;
    status: string;
    resourceRole: string;
  }[];
};
type Base = { id: string; model: string };
type Props = { model: string; onChange: (model: string) => void };

/** Models lets the writer choose a governed gateway role and manage Forge-owned corpora. */
export function Models({ model, onChange }: Props) {
  const { t } = useTranslation();
  const [corpusId, setCorpusId] = useState("");
  const [samples, setSamples] = useState<File[]>([]);
  const [reviewed, setReviewed] = useState<ReviewedSample[]>([]);
  const [reading, setReading] = useState(false);
  const [authorized, setAuthorized] = useState(false);
  const [datasets, setDatasets] = useState<string[]>([]);
  const [inventoryComplete, setInventoryComplete] = useState<boolean>();
  const [roles, setRoles] = useState<Role[]>([]);
  const selectedRole = roles.find((role) => role.id === model);
  const [report, setReport] = useState<DatasetReply | null>(null);
  const [manifestPath, setManifestPath] = useState("");
  const [specPath, setSpecPath] = useState("");
  const [build, setBuild] = useState(false);
  const [licenseReviewed, setLicenseReviewed] = useState(false);
  const [scrub, setScrub] = useState<"reject" | "redact">("reject");
  const [bases, setBases] = useState<Base[]>([]);
  const [base, setBase] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");

  const refresh = useCallback(async () => {
    setError("");
    try {
      const catalog = await request<{
        roles: Role[];
        inventoryComplete?: boolean;
        datasets?: string[];
        bases?: Base[];
      }>("/api/v1/models/roles");
      setInventoryComplete(catalog.inventoryComplete);
      setRoles(catalog.roles);
      setBases(catalog.bases ?? []);
      setBase((current) =>
        catalog.bases?.some((b) => b.id === current)
          ? current
          : (catalog.bases?.[0]?.id ?? ""),
      );
      setDatasets(catalog.datasets ?? []);
      setReport(await request<DatasetReply>("/api/v1/models/report"));
    } catch (cause) {
      setError(
        cause instanceof Error
          ? cause.message
          : "Could not load model information.",
      );
    }
  }, []);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  async function run(action: () => Promise<DatasetReply>, success: string) {
    setBusy(true);
    setError("");
    setMessage("");
    try {
      setReport(await action());
      setMessage(success);
    } catch (cause) {
      setError(
        cause instanceof Error
          ? cause.message
          : "Model Forge operation failed.",
      );
    } finally {
      setBusy(false);
    }
  }

  const buildSamples = () =>
    run(async () => {
      const extra = reviewed.map((item) => item.text);
      if (
        samples.reduce((size, f) => size + f.size, 0) +
          extra.reduce(
            (n, text) => n + new TextEncoder().encode(text).length,
            0,
          ) >
        950000
      )
        throw new Error(t(strings.workspace.sampleTooLarge));
      const docs = [
        ...(await Promise.all(samples.map((f) => f.text()))),
        ...extra,
      ];
      const body = JSON.stringify({
        id: corpusId,
        reviewed: authorized,
        samples: docs,
      });
      if (new TextEncoder().encode(body).length > 1 << 20)
        throw new Error(t(strings.workspace.sampleTooLarge));
      const result = await request<DatasetReply & { file: string }>(
        "/api/v1/models/datasets/build",
        {
          method: "POST",
          body,
        },
      );
      setManifestPath(result.file);
      setDatasets((prev) => [...prev, result.file]);
      setAuthorized(false);
      return result;
    }, "Model Forge verified the training and held-out samples. No training has started.");

  const inspect = (verify = false) =>
    run(
      () =>
        request(`/api/v1/models/datasets/${verify ? "verify" : "inspect"}`, {
          method: "POST",
          body: JSON.stringify({ file: manifestPath }),
        }),
      verify
        ? "Corpus verified: split bytes and rights receipt passed."
        : "Corpus manifest loaded.",
    );

  const ingest = () =>
    run(
      () =>
        request("/api/v1/models/datasets/ingest", {
          method: "POST",
          body: JSON.stringify({
            spec: specPath,
            build,
            licenseReviewed,
            scrub,
          }),
        }),
      build
        ? "Corpus ingested and dataset build requested."
        : "Corpus rows ingested.",
    );

  return (
    <section
      className="mx-auto flex w-full max-w-5xl flex-col gap-6 text-app-foreground"
      aria-labelledby="models-heading"
    >
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <p className="text-xs font-semibold uppercase tracking-[0.18em] text-app-muted-foreground">
            {t(strings.workspace.writingSystem)}{" "}
          </p>
          <h1 id="models-heading" className="mt-1 text-3xl font-semibold">
            {t(strings.workspace.modelsCorpora)}{" "}
          </h1>
          <p className="mt-2 max-w-2xl text-sm text-app-muted-foreground">
            {t(strings.workspace.chooseAGovernedWritingRoleInspectA)}{" "}
          </p>
        </div>
        <button
          className="rounded-lg border border-app-border px-3 py-2 text-sm hover:bg-app-muted"
          onClick={() => void refresh()}
          type="button"
        >
          {t(strings.workspace.refreshStatus)}{" "}
        </button>
      </header>

      {error && (
        <div
          className="rounded-lg border border-red-500/40 bg-red-500/10 p-3 text-sm"
          role="alert"
        >
          {error}
        </div>
      )}
      {message && (
        <div
          className="rounded-lg border border-emerald-500/40 bg-emerald-500/10 p-3 text-sm"
          role="status"
        >
          {message}
        </div>
      )}

      <div className="grid grid-cols-1 gap-5 lg:grid-cols-2">
        <section
          className="rounded-2xl border border-app-border bg-app-card p-5"
          aria-labelledby="selection-heading"
        >
          <h2 id="selection-heading" className="text-lg font-semibold">
            {t(strings.workspace.writingModel)}{" "}
          </h2>
          <p className="mt-1 text-sm text-app-muted-foreground">
            {t(strings.workspace.proseStudioSelectsAGatewayRoleProvider)}{" "}
          </p>
          <label
            className="mt-5 block text-sm font-medium"
            htmlFor="writing-role"
          >
            {t(strings.workspace.gatewayRole)}{" "}
          </label>
          <select
            id="writing-role"
            className="mt-2 w-full rounded-lg border border-app-border bg-app-background px-3 py-2"
            value={model}
            onChange={(event) => onChange(event.target.value)}
          >
            <option value="">{t(strings.workspace.chooseARole)}</option>
            {model && !selectedRole && (
              <option value={model} disabled>
                {model}
              </option>
            )}
            {roles.map((role) => (
              <option key={role.id} value={role.id}>
                {role.label} · {role.id}
              </option>
            ))}
          </select>
          {selectedRole && (
            <p className="mt-2 text-sm text-app-muted-foreground">
              {selectedRole.description}
            </p>
          )}
          {roles.length > 0 && model && !selectedRole && (
            <p role="alert">{t(strings.workspace.unsupportedRole)}</p>
          )}
          {selectedRole?.local?.map((item) => (
            <div
              key={item.provider + item.resourceRole}
              className="mt-4 grid gap-1 rounded-lg border border-app-border p-3 text-sm break-words"
            >
              <span>{t(strings.workspace.localCandidate)}</span>
              <strong>{item.model}</strong>
              <span>
                {item.provider} · {item.resourceRole} · {item.status}
              </span>
              <p className="text-xs">{t(strings.workspace.candidateHint)}</p>
            </div>
          ))}
          {inventoryComplete === false && (
            <p className="mt-2 text-sm" role="status">
              {t(strings.workspace.inventoryUnavailable)}
            </p>
          )}
          {inventoryComplete && selectedRole && !selectedRole.local?.length && (
            <p>{t(strings.workspace.noLocalCandidate)}</p>
          )}
        </section>

        <section
          className="rounded-2xl border border-app-border bg-app-card p-5"
          aria-labelledby="corpus-heading"
        >
          <h2 id="corpus-heading" className="text-lg font-semibold">
            {t(strings.workspace.corpusWorkspace)}{" "}
          </h2>
          <p className="mt-1 text-sm text-app-muted-foreground">
            {t(strings.workspace.modelForgeOwnsCorpusFilesRightsReceipts)}{" "}
          </p>
          <details className="my-4 rounded-lg border p-3">
            <summary className="cursor-pointer font-medium">
              {t(strings.workspace.buildACorpusFromMyWriting)}{" "}
            </summary>
            <fieldset
              disabled={busy}
              className="mt-3 grid min-w-0 gap-3 text-sm"
            >
              <label>
                {t(strings.workspace.collectionId)}{" "}
                <input
                  className="block w-full border rounded p-2"
                  value={corpusId}
                  onChange={(e) => {
                    setCorpusId(e.target.value);
                    setAuthorized(false);
                  }}
                  placeholder={t(strings.workspace.myVoiceV1)}
                />
              </label>
              <label>
                {t(strings.workspace.writingSamples)}{" "}
                <input
                  type="file"
                  className="block w-full min-w-0"
                  accept=".md,.txt"
                  multiple
                  onChange={(e) => {
                    setSamples(Array.from(e.target.files ?? []));
                    setAuthorized(false);
                  }}
                />
              </label>
              <SamplePicker
                items={reviewed}
                change={(items) => {
                  setReviewed(items);
                  setAuthorized(false);
                }}
                loading={reading}
                setLoading={setReading}
              />
              <p>
                {t(
                  strings.workspace
                    .selectDistinctIndependentDocumentsUnder950Kb,
                )}{" "}
              </p>
              <label>
                <input
                  type="checkbox"
                  disabled={reading}
                  checked={authorized}
                  onChange={(e) => setAuthorized(e.target.checked)}
                />{" "}
                {t(strings.workspace.iHaveTheRightsToUseThese)}{" "}
              </label>
              <button
                type="button"
                disabled={
                  !authorized ||
                  busy ||
                  reading ||
                  reviewed.some((item) => !item.text.trim()) ||
                  samples.length + reviewed.length < 2 ||
                  !corpusId
                }
                onClick={() => void buildSamples()}
              >
                {t(strings.workspace.buildAndVerifyCorpus)}{" "}
              </button>
            </fieldset>
          </details>
          <label
            className="mt-4 block text-sm font-medium"
            htmlFor="manifest-path"
          >
            {t(strings.workspace.datasetManifestPath)}{" "}
          </label>
          <datalist id="forge-datasets">
            {datasets.map((path) => (
              <option key={path} value={path}>
                {path.split("/").at(-2)}
              </option>
            ))}
          </datalist>
          <input
            list="forge-datasets"
            id="manifest-path"
            disabled={busy}
            className="mt-2 w-full rounded-lg border border-app-border bg-app-background px-3 py-2"
            placeholder={t(strings.workspace.pathToDatasetJson)}
            value={manifestPath}
            onChange={(event) => {
              setManifestPath(event.target.value);
            }}
          />
          <div className="mt-3 flex flex-wrap gap-2">
            <button
              type="button"
              disabled={busy || !manifestPath}
              onClick={() => void inspect()}
              className="rounded-lg border border-app-border px-3 py-2 text-sm disabled:opacity-50"
            >
              {t(strings.workspace.inspectCorpus)}{" "}
            </button>
            <button
              type="button"
              disabled={busy || !manifestPath}
              onClick={() => void inspect(true)}
              className="rounded-lg bg-app-primary px-3 py-2 text-sm text-app-primary-foreground disabled:opacity-50"
            >
              {t(strings.workspace.verifyRightsFiles)}{" "}
            </button>
          </div>
          <div className="mt-5 border-t border-app-border pt-4">
            <label className="block text-sm font-medium" htmlFor="ingest-spec">
              {t(strings.workspace.ingestSpecPath)}{" "}
            </label>
            <input
              id="ingest-spec"
              className="mt-2 w-full rounded-lg border border-app-border bg-app-background px-3 py-2"
              placeholder={t(strings.workspace.pathToIngestSpecJson)}
              value={specPath}
              onChange={(event) => setSpecPath(event.target.value)}
            />
            <label className="mt-3 flex items-center gap-2 text-sm">
              <input
                type="checkbox"
                checked={licenseReviewed}
                onChange={(event) => setLicenseReviewed(event.target.checked)}
              />
              {t(strings.workspace.iReviewedSourceRightsForModelTraining)}{" "}
            </label>
            <label className="mt-3 flex items-center gap-2 text-sm">
              {t(strings.workspace.scrubMode)}{" "}
              <select
                className="rounded border border-app-border bg-app-background px-2 py-1"
                value={scrub}
                onChange={(event) =>
                  setScrub(event.target.value as "reject" | "redact")
                }
              >
                <option value="reject">
                  {t(strings.workspace.rejectSensitiveRows)}
                </option>
                <option value="redact">
                  {t(strings.workspace.redactSensitiveData)}
                </option>
              </select>
            </label>
            <label className="mt-3 flex items-center gap-2 text-sm">
              <input
                type="checkbox"
                checked={build}
                onChange={(event) => setBuild(event.target.checked)}
              />
              {t(strings.workspace.buildImmutableDatasetAfterIngestion)}{" "}
            </label>
            <button
              type="button"
              disabled={busy || !specPath || (build && !licenseReviewed)}
              onClick={() => void ingest()}
              className="mt-3 rounded-lg bg-app-primary px-3 py-2 text-sm text-app-primary-foreground disabled:opacity-50"
            >
              {busy ? "Working…" : "Ingest corpus"}
            </button>
            {build && !licenseReviewed && (
              <p className="mt-2 text-xs text-amber-700">
                {t(
                  strings.workspace.confirmTrainingRightsReviewBeforeBuildingA,
                )}{" "}
              </p>
            )}
          </div>
        </section>
      </div>

      <section
        className="rounded-2xl border border-app-border bg-app-card p-5"
        aria-labelledby="training-heading"
      >
        <h2 id="training-heading" className="text-lg font-semibold">
          {t(strings.workspace.trainingReadiness)}{" "}
        </h2>
        <p className="mt-1 text-sm text-app-muted-foreground">
          {t(strings.workspace.modelForgeQueuesQualifiedPlansWithA)}{" "}
        </p>
        <label
          className="mt-4 block text-sm font-medium"
          htmlFor="training-corpus"
        >
          {t(strings.workspace.trainingCorpus)}
        </label>
        <select
          id="training-corpus"
          className="mt-2 w-full rounded-lg border border-app-border bg-app-background p-2 text-sm"
          disabled={busy}
          value={manifestPath}
          onChange={(e) => {
            setManifestPath(e.target.value);
          }}
        >
          <option value="">{t(strings.workspace.pickCorpus)}</option>
          {datasets
            .filter((path) =>
              /\/prose-[^/]+\/dataset\/dataset\.json$/.test(path),
            )
            .map((path) => (
              <option key={path} value={path}>
                {path.split("/").at(-3)?.slice(6)}
              </option>
            ))}
        </select>
        <label
          className="mt-3 block text-sm font-medium"
          htmlFor="training-base"
        >
          {t(strings.workspace.trainingBase)}
        </label>
        <select
          id="training-base"
          className="mt-2 w-full rounded-lg border border-app-border bg-app-background p-2 text-sm"
          value={base}
          disabled={busy || !bases.length}
          onChange={(e) => {
            setBase(e.target.value);
          }}
        >
          {!bases.length && (
            <option value="">{t(strings.workspace.noBase)}</option>
          )}
          {bases.map((item) => (
            <option key={item.id} value={item.id}>
              {item.model}
            </option>
          ))}
        </select>
        <p className="my-2 text-sm text-app-muted-foreground">
          {t(strings.workspace.loraDescription)}
        </p>

        {/* Changing the dataset or base invalidates the reviewed plan and closes the previous job stream. */}
        <TrainingJob
          key={JSON.stringify([manifestPath, base])}
          {...{ manifestPath, base, datasets, busy, report, error, run }}
        />
      </section>
    </section>
  );
}

export default Models;
