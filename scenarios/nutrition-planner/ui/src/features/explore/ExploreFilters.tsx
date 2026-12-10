import { SlidersHorizontal, X } from "lucide-react";
import { useState } from "react";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { SearchInput } from "@vrooli/react-component-library/SearchInput/1.2.4";

import { exploreFilterNames, type ExploreFilter } from "./exploreFilters";

export function ExploreFilters({ query, active, hasIngredients, quickMinutes, onSearch, onToggle }: {
  query: string;
  active: ReadonlySet<ExploreFilter>;
  hasIngredients: boolean;
  quickMinutes: number;
  onSearch: (query: string) => void;
  onToggle: (filter: ExploreFilter) => void;
}) {
  const { t } = useTranslation();
  const [expanded, setExpanded] = useState(false);
  const filters = exploreFilterNames.filter((filter) => filter !== "ingredients" || hasIngredients);
  return <div className="explore-gallery-controls">
    <div className="explore-tools">
      <SearchInput className="explore-search" inputClassName="explore-search-field" id="explore-search"
        label={t(strings.explore.searchLabel)} labelVisibility="hidden" appearance="toolbar" shape="rounded"
        value={query} onValueChange={onSearch} clearLabel={t(strings.explore.clearSearch)} placeholder={t(strings.explore.searchHint)} />
      <button type="button" className="explore-filter-toggle" aria-controls="explore-filters" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
        <SlidersHorizontal size={16} aria-hidden="true" />{t(strings.explore.filters)}{active.size > 0 && ` (${active.size})`}
      </button>
    </div>
    <div id="explore-filters" className="explore-filter-chips" role="group" aria-label={t(strings.explore.filters)} hidden={!expanded}>
      {filters.map((filter) => <button key={filter} type="button" className="explore-filter-chip" aria-pressed={active.has(filter)} onClick={() => onToggle(filter)}>
        {t(strings.explore.filter[filter], filter === "quick" ? { minutes: quickMinutes } : undefined)}
      </button>)}
    </div>
    {!expanded && active.size > 0 && <div className="explore-filter-chips" role="group" aria-label={t(strings.explore.activeFilters)}>
      {filters.filter((filter) => active.has(filter)).map((filter) => <button key={filter} type="button" className="explore-filter-chip" aria-pressed onClick={() => onToggle(filter)}>
        {t(strings.explore.filter[filter], filter === "quick" ? { minutes: quickMinutes } : undefined)}<X size={14} aria-hidden="true" />
      </button>)}
    </div>}
  </div>;
}
