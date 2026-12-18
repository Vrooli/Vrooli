import type { LucideIcon } from "lucide-react";
import type { ReactNode } from "react";
import { Tabs, type TabsItem } from "@vrooli/react-component-library/Tabs/1";

export interface CompactTabItem<TValue extends string> {
  value: TValue;
  label: string;
  icon?: LucideIcon;
  count?: number;
  badge?: ReactNode;
}

interface CompactTabBarProps<TValue extends string> {
  items: CompactTabItem<TValue>[];
  activeValue: TValue;
  onValueChange: (value: TValue) => void;
  "aria-label": string;
  className?: string;
  tabTestIdPrefix?: string;
  "data-testid"?: string;
  /**
   * Collapse tabs to icon-only below the `sm` breakpoint. Only applies to
   * items that have an icon — a label with no icon always stays visible.
   */
  hideLabelsOnMobile?: boolean;
}

export function CompactTabBar<TValue extends string>({
  items,
  activeValue,
  onValueChange,
  "aria-label": ariaLabel,
  className,
  tabTestIdPrefix,
  "data-testid": testId,
  hideLabelsOnMobile = false,
}: CompactTabBarProps<TValue>) {
  const tabs: TabsItem[] = items.map((item) => {
    const Icon = item.icon;
    return {
      id: item.value,
      label: (
        <span className="inline-flex items-center gap-1.5">
          {Icon ? <Icon aria-hidden="true" className="h-3.5 w-3.5" /> : null}
          <span className={hideLabelsOnMobile && Icon ? "sr-only sm:not-sr-only" : undefined}>
            {item.label}
          </span>
          {typeof item.count === "number" || item.badge ? (
            <span className="sr-only">
              {typeof item.count === "number" ? item.count : null} {item.badge}
            </span>
          ) : null}
        </span>
      ),
      badge: typeof item.count === "number" || item.badge ? (
        <>
          {typeof item.count === "number" ? <span>{item.count}</span> : null}
          {item.badge}
        </>
      ) : undefined,
    };
  });

  return (
    <div className={className}>
      <Tabs
        items={tabs}
        active={activeValue}
        onChange={(value) => {
          const item = items.find(({ value: candidate }) => candidate === value);
          if (item) onValueChange(item.value);
        }}
        ariaLabel={ariaLabel}
        density="compact"
        variant="underline"
        testId={testId}
        itemTestId={(value) => tabTestIdPrefix ? `${tabTestIdPrefix}-${value}` : undefined}
      />
    </div>
  );
}
