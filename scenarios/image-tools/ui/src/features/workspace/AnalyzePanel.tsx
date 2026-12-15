import { useEffect, useMemo, useState } from "react";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { useQuery } from "@tanstack/react-query";
import { Check, Copy, Loader2 } from "lucide-react";

import { Button } from "@vrooli/react-component-library/Button/2";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import {
  listAnalysisOperations,
  type AnalyzeDuplicate,
  type AnalyzeCaption,
  type AnalyzeNsfw,
  type AnalyzeOcr,
  type AnalyzeProbe,
  type AnalyzeQuality,
} from "../../api/analysis";
import { listAIOperations } from "../../api/ai";
import { capabilityPresentation, familyIcon } from "./capabilityCatalog";
import { MODE_LABEL } from "./modeLabels";
import { ModelCapacityNote } from "./ModelCapacityNote";
import { isAnalyzeActive, type UseAnalyze } from "./useAnalyze";
import { cn } from "../../lib/utils";

const ANALYSIS_OPS_QUERY_KEY = ["analysis-operations"] as const;
const AI_OPS_QUERY_KEY = ["ai-operations"] as const;

/** Compact human byte size for the probe panel. */
const formatBytes = (n: number): string => {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)} MB`;
  if (n >= 1_000) return `${Math.round(n / 1_000)} KB`;
  return `${n} B`;
};

export interface AnalyzePanelProps {
  analyze: UseAnalyze;
  /** The current canvas image (base or latest output), or null. */
  input: File | null;
  /** Pre-selected analysis op (from a Home tile handoff); optional. */
  initialAction?: string;
}

/** A labeled metadata row in the probe panel. */
function MetaRow({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex justify-between gap-3 py-0.5">
      <dt className="text-app-muted-foreground">{label}</dt>
      <dd className="text-right font-medium text-app-foreground">{value}</dd>
    </div>
  );
}

/** Probe (pure-Go metadata) result: dimensions, codec facts, EXIF, palette. */
function ProbeView({ result }: { result: AnalyzeProbe }) {
  const { t } = useTranslation();
  const yes = t(strings.workspace.analyze.probe.yes);
  const no = t(strings.workspace.analyze.probe.no);
  return (
    <div data-testid={selectors.workspace.analyze.probe} className="flex flex-col gap-3">
      <dl className="rounded-control border border-app-border bg-app-surface-muted p-3 text-xs">
        <MetaRow
          label={t(strings.workspace.analyze.probe.dimensions)}
          value={`${result.width}×${result.height}`}
        />
        <MetaRow label={t(strings.workspace.analyze.probe.format)} value={result.format || "—"} />
        <MetaRow
          label={t(strings.workspace.analyze.probe.colorModel)}
          value={result.colorModel || "—"}
        />
        <MetaRow label={t(strings.workspace.analyze.probe.alpha)} value={result.hasAlpha ? yes : no} />
        <MetaRow
          label={t(strings.workspace.analyze.probe.megapixels)}
          value={`${result.megapixels}`}
        />
        <MetaRow
          label={t(strings.workspace.analyze.probe.size)}
          value={formatBytes(result.sizeBytes)}
        />
        {result.frameCount > 1 && (
          <MetaRow
            label={t(strings.workspace.analyze.probe.frames)}
            value={`${result.frameCount}`}
          />
        )}
        <MetaRow label={t(strings.workspace.analyze.probe.exif)} value={result.hasExif ? yes : no} />
        <MetaRow label={t(strings.workspace.analyze.probe.gps)} value={result.hasGps ? yes : no} />
        {result.orientation > 0 && (
          <MetaRow
            label={t(strings.workspace.analyze.probe.orientation)}
            value={`${result.orientation}`}
          />
        )}
      </dl>
      {result.dominantColors.length > 0 && (
        <div className="flex flex-col gap-1">
          <span className="text-xs text-app-muted-foreground">
            {t(strings.workspace.analyze.probe.palette)}
          </span>
          <div className="flex flex-wrap gap-1">
            {result.dominantColors.map((c, i) => (
              <span
                key={`${c.hex}-${i}`}
                title={`${c.hex} · ${Math.round(c.fraction * 100)}%`}
                className="h-6 w-6 rounded-sm border border-app-border"
                style={{ backgroundColor: c.hex }}
              />
            ))}
          </div>
        </div>
      )}
    </div>
  );
}

/** OCR result: full text with one-tap copy, language, and block count. */
function OcrView({ result }: { result: AnalyzeOcr }) {
  const { t } = useTranslation();
  const [copied, setCopied] = useState(false);

  // Reset the copied affordance whenever a fresh result arrives.
  useEffect(() => setCopied(false), [result]);

  const onCopy = () => {
    const text = result.fullText;
    if (!text) return;
    // `navigator.clipboard` is typed as always-present but is absent in some
    // contexts (insecure origin, older engines); the try/catch covers both the
    // sync access throw and the async rejection without an "unnecessary" guard.
    try {
      void navigator.clipboard.writeText(text).then(
        () => setCopied(true),
        () => setCopied(false),
      );
    } catch {
      setCopied(false);
    }
  };

  return (
    <div data-testid={selectors.workspace.analyze.ocr} className="flex flex-col gap-2">
      <div className="flex items-center justify-between gap-2">
        <span className="text-xs text-app-muted-foreground">
          {t(strings.workspace.analyze.ocr.language, { language: result.language || "—" })}
          {result.blocks.length > 0
            ? ` · ${t(strings.workspace.analyze.ocr.blocks, { count: result.blocks.length })}`
            : ""}
        </span>
        <Button
          variant="ghost"
          size="sm"
          type="button"
          data-testid={selectors.workspace.analyze.copy}
          onClick={onCopy}
          disabled={!result.fullText}
          shape="square"
          className={cn("border border-app-border text-app-foreground hover:bg-app-surface-muted")}
        >
          {copied ? (
            <Check aria-hidden="true" className="mr-1 h-3.5 w-3.5 text-app-success" />
          ) : (
            <Copy aria-hidden="true" className="mr-1 h-3.5 w-3.5" />
          )}
          {copied ? t(strings.workspace.analyze.ocr.copied) : t(strings.workspace.analyze.ocr.copy)}
        </Button>
      </div>
      {result.fullText ? (
        <pre
          data-testid={selectors.workspace.analyze.ocrText}
          className="max-h-64 overflow-auto whitespace-pre-wrap rounded-control border border-app-border bg-app-surface-muted p-3 text-xs text-app-foreground"
        >
          {result.fullText}
        </pre>
      ) : (
        <p className="text-xs text-app-muted-foreground">
          {t(strings.workspace.analyze.ocr.empty)}
        </p>
      )}
    </div>
  );
}

/** NSFW safety classification result: verdict, score, per-label categories. */
function NsfwView({ result }: { result: AnalyzeNsfw }) {
  const { t } = useTranslation();
  return (
    <div data-testid={selectors.workspace.analyze.nsfw} className="flex flex-col gap-2 text-xs">
      <span
        className={
          result.flagged
            ? "inline-flex w-fit items-center rounded-pill bg-app-danger/15 px-2 py-0.5 font-medium text-app-danger"
            : "inline-flex w-fit items-center rounded-pill bg-app-success/15 px-2 py-0.5 font-medium text-app-success"
        }
      >
        {result.flagged
          ? t(strings.workspace.analyze.nsfw.flagged)
          : t(strings.workspace.analyze.nsfw.safe)}
      </span>
      <p className="text-app-muted-foreground">
        {t(strings.workspace.analyze.nsfw.score, { score: Math.round(result.score * 100) })}
        {" · "}
        {t(strings.workspace.analyze.nsfw.threshold, {
          threshold: Math.round(result.threshold * 100),
        })}
      </p>
      {result.categories.length > 0 && (
        <dl className="flex flex-col gap-1">
          {result.categories.map((c) => (
            <div key={c.label} className="flex items-center gap-2">
              <dt className="w-20 shrink-0 truncate text-app-muted-foreground">{c.label}</dt>
              <dd className="flex-1">
                <span className="block h-1.5 w-full overflow-hidden rounded-pill bg-app-surface-muted">
                  <span
                    className="block h-full rounded-pill bg-app-accent"
                    style={{ width: `${Math.round(c.score * 100)}%` }}
                  />
                </span>
              </dd>
              <dd className="w-9 text-right tabular-nums text-app-muted-foreground">
                {Math.round(c.score * 100)}%
              </dd>
            </div>
          ))}
        </dl>
      )}
    </div>
  );
}

/** A copyable hex-fingerprint row for the duplicate view. */
function HashRow({
  label,
  value,
  testId,
}: {
  label: string;
  value: string;
  testId: string;
}) {
  const { t } = useTranslation();
  const [copied, setCopied] = useState(false);

  useEffect(() => setCopied(false), [value]);

  const onCopy = () => {
    if (!value) return;
    try {
      void navigator.clipboard.writeText(value).then(
        () => setCopied(true),
        () => setCopied(false),
      );
    } catch {
      setCopied(false);
    }
  };

  return (
    <div className="flex flex-col gap-1">
      <span className="text-xs text-app-muted-foreground">{label}</span>
      <div className="flex items-center gap-2">
        <code
          data-testid={testId}
          className="flex-1 overflow-x-auto rounded-control border border-app-border bg-app-surface-muted p-2 font-mono text-xs text-app-foreground"
        >
          {value || "—"}
        </code>
        <Button
          variant="ghost"
          size="sm"
          type="button"
          onClick={onCopy}
          disabled={!value}
          aria-label={
            copied
              ? t(strings.workspace.analyze.duplicate.copied)
              : t(strings.workspace.analyze.duplicate.copy)
          }
          shape="square"
          className={cn("border border-app-border text-app-foreground hover:bg-app-surface-muted")}
        >
          {copied ? (
            <Check aria-hidden="true" className="h-3.5 w-3.5 text-app-success" />
          ) : (
            <Copy aria-hidden="true" className="h-3.5 w-3.5" />
          )}
        </Button>
      </div>
    </div>
  );
}

/** Duplicate-detect result: perceptual fingerprints with a comparison hint. */
function DuplicateView({ result }: { result: AnalyzeDuplicate }) {
  const { t } = useTranslation();
  return (
    <div data-testid={selectors.workspace.analyze.duplicate} className="flex flex-col gap-3">
      <p className="text-xs text-app-muted-foreground">
        {t(strings.workspace.analyze.duplicate.hint)}
      </p>
      <HashRow
        label={t(strings.workspace.analyze.duplicate.phash)}
        value={result.phashHex}
        testId={selectors.workspace.analyze.duplicatePhash}
      />
      <HashRow
        label={t(strings.workspace.analyze.duplicate.ahash)}
        value={result.ahashHex}
        testId={selectors.workspace.analyze.duplicateAhash}
      />
      {result.hashBits > 0 && (
        <p className="text-xs text-app-muted-foreground">
          {t(strings.workspace.analyze.duplicate.bits, { count: result.hashBits })}
        </p>
      )}
    </div>
  );
}

/** Quality-assessment result: overall score, sharpness, exposure, notes. */
function QualityView({ result }: { result: AnalyzeQuality }) {
  const { t } = useTranslation();
  return (
    <div data-testid={selectors.workspace.analyze.quality} className="flex flex-col gap-3 text-xs">
      <dl className="rounded-control border border-app-border bg-app-surface-muted p-3">
        <MetaRow
          label={t(strings.workspace.analyze.probe.dimensions)}
          value={`${result.width}×${result.height}`}
        />
        <MetaRow
          label={t(strings.workspace.analyze.quality.overall)}
          value={`${Math.round(result.overallScore * 100)}%`}
        />
        <MetaRow
          label={t(strings.workspace.analyze.quality.sharpness)}
          value={`${result.sharpness.toFixed(2)} · ${
            result.blurry
              ? t(strings.workspace.analyze.quality.blurry)
              : t(strings.workspace.analyze.quality.sharp)
          }`}
        />
        <MetaRow
          label={t(strings.workspace.analyze.quality.brightness)}
          value={`${result.brightness.toFixed(2)} · ${t(strings.workspace.analyze.quality.exposure, {
            exposure: result.exposure || "—",
          })}`}
        />
        <MetaRow
          label={t(strings.workspace.analyze.quality.contrast)}
          value={result.contrast.toFixed(2)}
        />
      </dl>
      {result.notes.length > 0 && (
        <div className="flex flex-col gap-1">
          <span className="text-app-muted-foreground">
            {t(strings.workspace.analyze.quality.notesHeading)}
          </span>
          <ul className="list-disc pl-4 text-app-muted-foreground">
            {result.notes.map((note, i) => (
              <li key={`${i}-${note}`}>{note}</li>
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}

/** Caption result: natural-language image understanding from the durable AI lane. */
function CaptionView({ result }: { result: AnalyzeCaption }) {
  return (
    <div data-testid={selectors.workspace.analyze.caption} className="flex flex-col gap-2 rounded-control border border-app-border bg-app-surface-muted p-3">
      <p className="text-sm leading-relaxed text-app-foreground">{result.caption}</p>
      {(result.model || result.backend) && (
        <p className="text-xs text-app-muted-foreground">{[result.model, result.backend].filter(Boolean).join(" · ")}</p>
      )}
    </div>
  );
}

/**
 * Analyze combines the synchronous metadata/text checks with durable AI image
 * captioning. The model install gate is shared; caption runs on the same job,
 * cancellation, and result-blob path used by other AI capabilities.
 */
export function AnalyzePanel({ analyze, input, initialAction }: AnalyzePanelProps) {
  const { t } = useTranslation();
  const opsQuery = useQuery({
    queryKey: ANALYSIS_OPS_QUERY_KEY,
    queryFn: listAnalysisOperations,
  });
  const aiOpsQuery = useQuery({ queryKey: AI_OPS_QUERY_KEY, queryFn: listAIOperations });

  const [operation, setOperation] = useState(initialAction ?? "");

  const operations = useMemo(() => {
    if (!opsQuery.data || !aiOpsQuery.data) return [];
    const discovered = opsQuery.data.operations;
    const caption = aiOpsQuery.data.operations.find((op) => op.name === "caption");
    if (!caption || discovered.some((op) => op.name === "caption")) return discovered;
    return [...discovered, { name: caption.name, summary: caption.summary, modelBacked: true, defaultModelId: caption.defaultModelId }];
  }, [aiOpsQuery.data, opsQuery.data]);

  // Default to the first analysis op once discovery resolves.
  useEffect(() => {
    if (!operation && operations.length > 0) {
      setOperation(operations[0]?.name ?? "");
    }
  }, [operation, operations]);

  const selected = operations.find((op) => op.name === operation);
  const busy = isAnalyzeActive(analyze.phase);
  const { clear } = analyze;

  const onSelect = (name: string) => {
    if (name !== operation) {
      setOperation(name);
      clear();
    }
  };

  return (
    <section
      data-testid={selectors.workspace.analyze.panel}
      aria-label={t(MODE_LABEL.analyze)}
      className="rounded-panel border border-app-border bg-app-surface p-4"
    >
      <h3 className="text-sm font-medium text-app-muted-foreground">{t(MODE_LABEL.analyze)}</h3>
      <p
        data-testid={selectors.workspace.analyze.intro}
        className="mt-1 text-xs text-app-muted-foreground"
      >
        {t(strings.workspace.analyze.intro)}
      </p>

      {opsQuery.isLoading || aiOpsQuery.isLoading ? (
        <p
          data-testid={selectors.workspace.analyze.loading}
          className="mt-3 text-sm text-app-foreground"
        >
          {t(strings.workspace.analyze.loading)}
        </p>
      ) : opsQuery.error || aiOpsQuery.error ? (
        <p
          data-testid={selectors.workspace.analyze.error}
          className="mt-3 text-sm text-app-danger"
        >
          {t(strings.workspace.analyze.error)}
        </p>
      ) : (
        <div className="mt-3 flex flex-col gap-4">
          <div
            data-testid={selectors.workspace.analyze.actions}
            role="radiogroup"
            aria-label={t(MODE_LABEL.analyze)}
            className="flex flex-col gap-2"
          >
            {operations.map((op) => {
              const meta = capabilityPresentation(op.name);
              const Icon = meta?.Icon ?? familyIcon("extract");
              const isSelected = op.name === operation;
              return (
                <RclButton
                  key={op.name}
                  type="button"
                  role="radio"
                  aria-checked={isSelected}
                  data-testid={selectors.workspace.analyzeAction({ name: op.name })}
                  onClick={() => onSelect(op.name)}
                  disabled={busy}
                  className={
                    isSelected
                      ? "flex items-start gap-3 rounded-control border border-app-primary bg-app-primary/10 p-3 text-left disabled:opacity-60"
                      : "flex items-start gap-3 rounded-control border border-app-border bg-app-surface p-3 text-left hover:border-app-primary disabled:opacity-60"
                  }
                >
                  <Icon aria-hidden="true" className="mt-0.5 h-5 w-5 shrink-0 text-app-brand"  />
                  <span className="flex flex-col">
                    <span className="text-sm font-medium text-app-foreground">
                      {meta?.labelKey ? t(meta.labelKey) : op.summary || op.name}
                    </span>
                    <span className="text-xs text-app-muted-foreground">
                      {meta?.descKey ? t(meta.descKey) : op.summary}
                    </span>
                  </span>
                </RclButton>
              );
            })}
          </div>

          {selected?.modelBacked && (
            <p className="text-xs text-app-muted-foreground">
              {t(strings.workspace.analyze.modelNote)}
            </p>
          )}

          {selected?.modelBacked && <ModelCapacityNote model={analyze.model} />}

          {!input && (
            <p className="text-sm text-app-muted-foreground">
              {t(strings.workspace.analyze.needsImage)}
            </p>
          )}

          {analyze.phase === "needs-install" && analyze.model ? (
            <div
              data-testid={selectors.workspace.analyze.installGate}
              className="flex flex-col gap-2 rounded-control border border-app-border bg-app-surface-muted p-3"
            >
              <p className="text-sm font-medium text-app-foreground">
                {t(strings.workspace.enhance.install.title, { model: analyze.model.name })}
              </p>
              <p className="text-xs text-app-muted-foreground">
                {analyze.model.cpuCapable
                  ? t(strings.workspace.enhance.install.cpu)
                  : t(strings.workspace.enhance.install.gpu, { vram: analyze.model.minVramGb })}
                {analyze.model.sizeMb > 0
                  ? ` · ${t(strings.workspace.enhance.install.size, { size: analyze.model.sizeMb })}`
                  : ""}
              </p>
              <Button
                type="button"
                data-testid={selectors.workspace.analyze.install}
                onClick={analyze.installAndRun}
                shape="square"
              >
                {t(strings.workspace.enhance.install.run)}
              </Button>
            </div>
          ) : busy ? (
            <div
              data-testid={selectors.workspace.analyze.progress}
              className="flex items-center gap-2 rounded-control border border-app-border bg-app-surface-muted p-3 text-sm text-app-foreground"
            >
              <Loader2 aria-hidden="true" className="h-4 w-4 animate-spin text-app-brand" />
              <span>
                {analyze.phase === "installing"
                  ? t(strings.workspace.enhance.install.installing)
                  : t(strings.workspace.analyze.running)}
              </span>
              <Button
                variant="ghost"
                size="sm"
                type="button"
                data-testid={selectors.workspace.analyze.cancel}
                onClick={analyze.cancel}
                shape="square"
                className={cn("border border-app-border text-app-foreground hover:bg-app-surface-muted")}
              >
                {t(strings.workspace.analyze.cancel)}
              </Button>
            </div>
          ) : (
            <Button
              type="button"
              data-testid={selectors.workspace.analyze.run}
              disabled={!input || !operation}
              onClick={() => {
                if (input && operation) {
                  analyze.run(operation, input, selected?.modelBacked ?? false);
                }
              }}
              shape="square"
            >
              {t(strings.workspace.analyze.run)}
            </Button>
          )}

          {analyze.phase === "failed" && (
            <div className="flex flex-col gap-2">
              <p
                data-testid={selectors.workspace.analyze.failed}
                className="text-sm text-app-danger"
              >
                {analyze.error ?? t(strings.workspace.analyze.failed)}
              </p>
              <Button
                variant="ghost"
                type="button"
                data-testid={selectors.workspace.analyze.retry}
                onClick={analyze.retry}
                shape="square"
                className={cn("border border-app-border text-app-foreground hover:bg-app-surface-muted")}
              >
                {t(strings.workspace.analyze.retry)}
              </Button>
            </div>
          )}

          {analyze.phase === "done" && analyze.result && (
            <div data-testid={selectors.workspace.analyze.result} className="flex flex-col gap-2">
              {analyze.result.kind === "probe" && <ProbeView result={analyze.result} />}
              {analyze.result.kind === "ocr" && <OcrView result={analyze.result} />}
              {analyze.result.kind === "nsfw" && <NsfwView result={analyze.result} />}
              {analyze.result.kind === "duplicate" && <DuplicateView result={analyze.result} />}
              {analyze.result.kind === "quality" && <QualityView result={analyze.result} />}
              {analyze.result.kind === "caption" && <CaptionView result={analyze.result} />}
            </div>
          )}
        </div>
      )}
    </section>
  );
}
