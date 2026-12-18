import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { ArrowRight, Search } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";

import { AdaptivePageHeader } from "../../components/AdaptivePageHeader";
import { ObservatoryScene } from "../../components/ObservatoryScene";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { resultPath, searchTitles } from "./search";
import "./search.css";

const copy = strings.plannerSearch;
const queryDelay = 180;
const sourceLabels = new Map([
  ["agent-work", copy.agentWork],
  ["agent-manager", strings.sourceIntake.agentManager],
  ["nooch", copy.nooch],
]);

export function SearchPage() {
  const { t } = useTranslation();
  const [value, setValue] = useState("");
  const [query, setQuery] = useState("");
  const normalized = value.trim().replace(/\s+/g, " ");
  const settled = query === normalized;

  useEffect(() => {
    if (!normalized) {
      setQuery("");
      return;
    }
    const timer = window.setTimeout(() => setQuery(normalized), queryDelay);
    return () => window.clearTimeout(timer);
  }, [normalized]);

  const search = useQuery({
    queryKey: ["planner-title-search", query],
    queryFn: ({ signal }) => searchTitles(query, signal),
    enabled: Boolean(query) && settled,
    gcTime: 0,
    retry: false,
    refetchInterval: 30_000,
  });

  const loading = Boolean(normalized) && (!settled || search.isPending);
  const showResults = settled && Boolean(query) && search.isSuccess;
  return <ObservatoryScene kind="plan"><section className="planner-surface planner-search" aria-labelledby="planner-search-heading">
    <AdaptivePageHeader className="planner-page-header" headingId="planner-search-heading"
      title={t(copy.title)} leading={<span className="planner-page-mark" aria-hidden="true"><Search size={21} /></span>} />
    <div className="planner-search-panel">
      <label className="planner-search-field">
        <span>{t(copy.field)}</span>
        <Input type="search" value={value} maxLength={160} autoComplete="off"
          onChange={(event) => setValue(event.target.value)} placeholder={t(copy.placeholder)} />
      </label>
      <div aria-live="polite" aria-atomic="true" className="planner-search-feedback">
        {loading && <p>{t(copy.loading)}</p>}
        {!loading && showResults && <p>{search.data.items.length === 0
          ? t(copy.empty) : search.data.has_more ? t(copy.more, { count: search.data.items.length }) : t(copy.results, { count: search.data.items.length })}</p>}
      </div>
      {settled && query && search.isError && <div className="planner-search-error">
        <p role="alert">{t(copy.unavailable)}</p>
        <Button type="button" variant="secondary" disabled={search.isFetching} onClick={() => void search.refetch()}>{t(copy.retry)}</Button>
      </div>}
      {showResults && search.data.items.length > 0 && <ul className="planner-search-results" aria-label={t(copy.resultList)}>
        {search.data.items.map((item) => {
          const source = item.source_label || t(sourceLabels.get(item.source) ?? strings.app.title);
          return <li key={`${item.kind}:${item.id}`}>
            <Link className="planner-search-result" to={resultPath(item)}>
              <span><strong>{item.title}</strong><small>{t(copy.kind[item.kind])} · {source}{item.kind === "source" && item.stale ? ` · ${t(copy.stale)}` : ""}</small></span>
              <ArrowRight aria-hidden="true" size={18} />
            </Link>
          </li>;
        })}
      </ul>}
    </div>
  </section></ObservatoryScene>;
}
