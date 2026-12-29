import { useState, type ReactNode } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

const pageSize = 10;

// Key the page by the filters. Background refreshes retain the current page,
// while a narrower search always starts at its first result.
export function InventoryPage<T>({
  rows,
  children,
}: {
  rows: readonly T[];
  children: (visible: T[]) => ReactNode;
}) {
  const { t } = useTranslation();
  const [index, setIndex] = useState(0);
  const last = Math.max(0, Math.ceil(rows.length / pageSize) - 1);
  const current = Math.min(index, last);
  const start = current * pageSize;
  const end = Math.min(rows.length, start + pageSize);
  return (
    <>
      {last > 0 && (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <Button
            variant="outline"
            size="lg"
            disabled={current === 0}
            onClick={() => setIndex(current - 1)}
          >
            {t(strings.remote.previous)}
          </Button>
          <span role="status" className="text-sm">
            <bdi dir="ltr">
              {start + 1}–{end} / {rows.length}
            </bdi>
          </span>
          <Button
            variant="outline"
            size="lg"
            disabled={current === last}
            onClick={() => setIndex(current + 1)}
          >
            {t(strings.remote.next)}
          </Button>
        </div>
      )}
      {children(rows.slice(start, end))}
    </>
  );
}
