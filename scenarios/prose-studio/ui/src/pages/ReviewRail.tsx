import { Search } from "lucide-react";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@vrooli/react-component-library/Card/1";
import type { ReviewItem, ReviewList } from "../api/review";
import { NumberChip } from "./ReviewNumberChip";

export function ReviewRail({
  list,
  filtered,
  query,
  onQuery,
  selectedId,
  selectedVersion,
  onSelect,
}: {
  list: ReviewList;
  filtered: ReviewItem[];
  query: string;
  onQuery: (value: string) => void;
  selectedId?: string;
  selectedVersion?: string;
  onSelect: (id: string, version: string) => void;
}) {
  const { t } = useTranslation();

  return (
    <Card className="lg:sticky lg:top-4 lg:max-h-[calc(100dvh-2rem)] lg:overflow-hidden">
      <CardHeader>
        <CardTitle>{t(strings.reviewLedger.waitingForReview)}</CardTitle>
        <CardDescription>
          {list.count} {t(strings.reviewLedger.draft)}
          {list.count === 1 ? "" : "s"}{" "}
          {t(strings.reviewLedger.copyProseStudioOwns)}
        </CardDescription>
      </CardHeader>
      <CardContent className="flex min-h-0 flex-col gap-3">
        <label className="flex items-center gap-2 rounded-control border border-app-border px-2 py-1 text-sm">
          <Search className="h-4 w-4 text-app-muted-foreground" aria-hidden />
          <input
            type="search"
            className="min-h-11 min-w-0 flex-1 bg-transparent outline-none"
            placeholder={t(strings.reviewLedger.filterDrafts)}
            value={query}
            onChange={(event) => {
              onQuery(event.target.value);
            }}
            data-testid="review-rail-search"
            aria-label={t(strings.reviewLedger.filterDrafts2)}
          />
        </label>
        <ul
          className="flex min-h-0 flex-col gap-2 overflow-auto"
          data-testid="review-list"
        >
          {filtered.map((item) => {
            const open = item.open.filter(
              (row) => row.severity === "high",
            ).length;
            return (
              <li key={item.deliverable_id + ":" + item.version}>
                <button
                  type="button"
                  className="flex w-full flex-col items-start gap-1 rounded-control border border-app-border p-3 text-left hover:bg-app-surface-muted"
                  aria-current={
                    item.deliverable_id === selectedId &&
                    (!selectedVersion || selectedVersion === item.version)
                  }
                  onClick={() => {
                    onSelect(item.deliverable_id, item.version);
                  }}
                  data-testid={`review-item-${item.deliverable_id}`}
                >
                  <span className="text-sm font-medium">{item.title}</span>
                  <span className="flex flex-wrap items-center gap-2">
                    <NumberChip value={item.number} />
                    {item.line && (
                      <span className="text-xs text-app-muted-foreground">
                        {item.line}
                      </span>
                    )}
                    {open > 0 && (
                      <span className="text-xs text-app-danger">
                        {open} {t(strings.reviewLedger.open)}
                      </span>
                    )}
                  </span>
                </button>
              </li>
            );
          })}
          {filtered.length === 0 && (
            <li>
              <p className="text-sm text-app-muted-foreground">
                {t(strings.reviewLedger.noDraftMatches)}
                {query}”.
              </p>
            </li>
          )}
        </ul>
      </CardContent>
    </Card>
  );
}
