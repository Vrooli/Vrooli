import { Card } from "@vrooli/react-component-library/Card/1";
import { StatusBadge, type StatusTone } from "@vrooli/react-component-library/StatusBadge/1";
import { Text } from "@vrooli/react-component-library/Text/1";

type AdminStatus = "success" | "warning" | "error" | "info";

export interface AdminStatusItem {
  label: string;
  status: AdminStatus;
  description?: string;
  testId?: string;
}

interface AdminStatusGridProps {
  items: AdminStatusItem[];
  columns?: 2 | 3 | 4;
  testId?: string;
  className?: string;
}

const TONE: Record<AdminStatus, StatusTone> = {
  success: "success",
  warning: "warning",
  error: "danger",
  info: "info",
};

const COLUMNS: Record<NonNullable<AdminStatusGridProps["columns"]>, string> = {
  2: "sm:grid-cols-2",
  3: "sm:grid-cols-2 lg:grid-cols-3",
  4: "sm:grid-cols-2 lg:grid-cols-4",
};

export function AdminStatusGrid({ items, columns = 4, testId, className }: AdminStatusGridProps) {
  return (
    <div className={`grid gap-4 ${COLUMNS[columns]} ${className ?? ""}`} data-testid={testId}>
      {items.map((item, index) => (
        <Card key={item.label} className="flex flex-col gap-2 p-4">
          <StatusBadge
            tone={TONE[item.status]}
            data-testid={item.testId ?? (testId ? `${testId}-badge-${index}` : undefined)}
          >
            {item.label}
          </StatusBadge>
          {item.description && (
            <Text as="p" textStyle="body" tone="muted">
              {item.description}
            </Text>
          )}
        </Card>
      ))}
    </div>
  );
}
