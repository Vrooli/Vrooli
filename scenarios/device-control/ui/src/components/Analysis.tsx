import { useId, useRef, useState } from "react";
import { ChevronDown, ChevronUp, Cpu } from "lucide-react";
import { Link } from "react-router-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  AnalysisError,
  analyze,
  previewAnalysis,
  type Finding,
  type Issue,
  type Selection,
  type Source,
} from "../api/analysis";
import { canGrant, inThisTab, studioAccount, type Permission } from "../api/studioAccount";
import { useOperatorScope } from "../app/operator";
import { strings } from "../consts/strings";
import { getCurrentLocale, useTranslation } from "../i18n";
import { Loading } from "./Feedback";
import "./analysis.css";

const words = strings.analysis;
const labels = {
  local: words.local,
  "own-key": strings.account.ownKey,
  "vrooli-credits": strings.account.credits,
};

function amount(micros: number, locale: string) {
  return new Intl.NumberFormat(locale, {
    style: "currency",
    currency: "USD",
    currencyDisplay: "code",
    maximumFractionDigits: 6,
  }).format(micros / 1_000_000);
}

function Operation({ id }: { id: string }) {
  const { t } = useTranslation();
  return (
    <small>
      {t(words.operation)} <bdi>{id}</bdi>
    </small>
  );
}

function Result({ finding, locale }: { finding: Finding; locale: string }) {
  const { t } = useTranslation();
  return (
    <div className="stack tight" role="status">
      <strong>{t(words.hypothesis)}</strong>
      <p>{finding.hypothesis}</p>
      {finding.checks.length > 0 && (
        <ol>
          {finding.checks.map((item, i) => (
            <li key={i}>{item}</li>
          ))}
        </ol>
      )}
      <small>{t(words.suggestion)}</small>
      <div className="row wrap">
        <strong>{t(labels[finding.source])}</strong>
        {finding.model && <small>{finding.model}</small>}
        {finding.cost_micros !== undefined && (
          <small>{t(words.cost, { amount: amount(finding.cost_micros, locale) })}</small>
        )}
        {finding.credits_charged !== undefined && (
          <small>{t(words.used, { amount: finding.credits_charged.toLocaleString(locale) })}</small>
        )}
      </div>
      <Operation id={finding.operation_id} />
    </div>
  );
}

function Options({ evidence, preview, scope, send }: SelectionProps) {
  const { t } = useTranslation();
  const { facts, sources } = preview;
  const group = useId();
  const [choice, setChoice] = useState<Source>("local");
  const [approved, approve] = useState<Permission>();
  const { data: account, isError } = useQuery({
    queryKey: ["studio-account", scope],
    queryFn: ({ signal }) => studioAccount(signal),
    enabled: sources.some((item) => item.source !== "local"),
    retry: false,
    gcTime: 0,
  });
  function available(source: Source) {
    if (source === "local" || !account || isError || !canGrant(account, source)) return;
    return account.grants.find((grant) => grant.source === source && inThisTab(grant));
  }
  const grant = available(choice);
  const option = sources.find((item) => item.source === choice);
  const local = choice === "local";
  const reviewed = grant && approved?.id === grant.id && approved.expires_at === grant.expires_at;
  const needsPermission = sources.some(({ source }) => source !== "local" && !available(source));
  const detail = [
    [words.action, facts.action || "—"],
    [words.issue, facts.issue.replace(/_/g, " ")],
    [words.step, facts.step],
    [words.steps, facts.steps],
    [words.time, facts.elapsed_ms.toLocaleString(facts.locale) + " ms"],
    [words.language, facts.locale],
  ] as const;
  return (
    <div className="stack">
      <div className="stack tight">
        <strong>{t(words.facts)}</strong>
        <dl className="analysis-facts">
          {detail.map(([label, value]) => (
            <div key={label}>
              <dt>{t(label)}</dt>
              <dd>
                <bdi>{value}</bdi>
              </dd>
            </div>
          ))}
        </dl>
        <small>{t(words.safe)}</small>
      </div>
      {!sources.some(({ source }) => source === "local") && <p>{t(words.noLocal)}</p>}
      {!!sources.length && (
        <fieldset className="analysis-choices">
          <legend>{t(words.choose)}</legend>
          <div className="analysis-sources">
            {sources.map(({ source, max_cost_micros }) => (
              <label className="row" key={source} htmlFor={group + source}>
                <input
                  id={group + source}
                  aria-describedby={group + source + "-price"}
                  type="radio"
                  name={group}
                  checked={choice === source}
                  disabled={source !== "local" && !available(source)}
                  onChange={() => {
                    setChoice(source);
                    approve(undefined);
                  }}
                />
                <span>
                  {t(labels[source])}
                  <small id={group + source + "-price"}>
                    {source === "local"
                      ? t(words.localFree)
                      : t(words.max, { amount: amount(max_cost_micros, facts.locale) })}
                  </small>
                </span>
              </label>
            ))}
          </div>
        </fieldset>
      )}
      {needsPermission && (
        <Link
          className="analysis-access"
          to="/settings?section=account"
          state={{ reportID: evidence.execution_id }}
        >
          {t(words.permission)}
        </Link>
      )}
      {option && (local || !!grant) && (
        <>
          {!local && (
            <>
              <p>{t(choice === "own-key" ? strings.account.keyHint : words.credits)}</p>
              <label className="row analysis-approval">
                <input
                  type="checkbox"
                  checked={!!reviewed}
                  onChange={(event) => approve(event.target.checked ? grant : undefined)}
                />
                {t(words.charge)}
              </label>
            </>
          )}
          <div className="row wrap analysis-submit">
            <small>{t(words.tokens, { count: preview.output_tokens })}</small>
            <button
              type="button"
              className="primary"
              disabled={!local && !reviewed}
              onClick={() => send({ evidence, option, preview, scope, grant })}
            >
              {t(local ? words.localRun : words.remoteRun)}
            </button>
          </div>
        </>
      )}
    </div>
  );
}

interface SelectionProps extends Pick<Selection, "evidence" | "preview" | "scope"> {
  send: (selection: Selection) => void;
}

function Review({ evidence, scope }: Pick<Selection, "evidence" | "scope">) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const cache = useQueryClient();
  const sending = useRef(false);
  const preview = useQuery({
    queryKey: ["analysis-preview", scope, evidence],
    enabled: open,
    queryFn: ({ signal }) => previewAnalysis(evidence, signal),
    retry: false,
    gcTime: 0,
    staleTime: Infinity,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });
  const result = useMutation({
    mutationFn: analyze,
    gcTime: 0,
    retry: false,
    networkMode: "always",
    onSettled: (_value, _error, selection) => {
      sending.current = false;
      if (selection.option.source !== "local") void cache.invalidateQueries({ queryKey: ["studio-account"] });
    },
  });
  const error = result.error ?? preview.error;
  const reason = error instanceof AnalysisError ? error.reason : "unavailable";
  const Icon = open ? ChevronUp : ChevronDown;
  return (
    <section className="panel stack run-analysis">
      <div className="row wrap">
        <Cpu size={20} aria-hidden />
        <div className="grow">
          <strong>{t(words.title)}</strong>
          <small>{t(words.intro)}</small>
        </div>
        <button type="button" aria-expanded={open} onClick={() => setOpen(!open)} disabled={result.isPending}>
          {t(open ? words.hide : words.preview)}
          <Icon size={15} aria-hidden />
        </button>
      </div>
      {open &&
        (result.isPending ? (
          <Loading>{t(words.running)}</Loading>
        ) : result.isSuccess ? (
          <Result finding={result.data} locale={evidence.locale} />
        ) : result.isError || preview.isError ? (
          <div className="stack tight" role="alert">
            <p>{t(words[reason])}</p>
            {result.error instanceof AnalysisError && result.error.operation && (
              <Operation id={result.error.operation} />
            )}
            {reason !== "uncertain" && (
              <button
                type="button"
                onClick={() => {
                  result.reset();
                  void preview.refetch();
                }}
              >
                {t(words.preview)}
              </button>
            )}
          </div>
        ) : preview.isFetching || !preview.data ? (
          <Loading />
        ) : (
          <Options
            evidence={evidence}
            preview={preview.data}
            scope={scope}
            send={(selection) => {
              if (sending.current) return;
              sending.current = true;
              result.mutate(selection);
            }}
          />
        ))}
    </section>
  );
}

// Only an explicitly expanded, authenticated failure report can preview
// the request. The model call requires a separate action in every case.
export default function Analysis({ executionId, issue }: { executionId: string; issue: Issue }) {
  const scope = useOperatorScope();
  const locale = getCurrentLocale();
  if (!scope || !executionId) return null;
  return (
    <Review
      key={JSON.stringify([scope, executionId, issue, locale])}
      scope={scope}
      evidence={{ execution_id: executionId, issue, locale }}
    />
  );
}
