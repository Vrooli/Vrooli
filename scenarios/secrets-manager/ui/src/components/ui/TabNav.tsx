import { Link } from "react-router-dom";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { cn } from "../../lib/utils";

interface TabNavItem {
  id: string;
  label: string;
  badgeCount?: number;
}

interface TabNavProps {
  tabs: TabNavItem[];
  activeTab: string;
  onChange: (id: string) => void;
  /** Base path for generating links. If not provided, uses button behavior without links. */
  basePath?: string;
}

export const TabNav = ({ tabs, activeTab, onChange, basePath }: TabNavProps) => {
  return (
    <nav className="flex flex-wrap gap-2">
      {tabs.map((tab) => {
        const isActive = tab.id === activeTab;
        const className = cn(
          "flex items-center gap-2 rounded-full border px-4 py-2 text-sm transition",
          isActive
            ? "border-app-success bg-app-success/20 text-app-foreground shadow-[0_10px_40px_-15px_rgba(16,185,129,0.4)]"
            : "border-app-foreground/20 text-app-foreground/70 hover:border-app-foreground/40 hover:text-app-foreground"
        );

        const content = (
          <>
            <span>{tab.label}</span>
            {typeof tab.badgeCount === "number" && tab.badgeCount > 0 ? (
              <span className="flex h-6 w-6 items-center justify-center rounded-full bg-app-success/80 text-[11px] font-semibold text-app-muted-foreground">
                {tab.badgeCount}
              </span>
            ) : null}
          </>
        );

        // Use Link if basePath is provided, otherwise use button
        if (basePath) {
          const to = tab.id === "dashboard" ? "/" : `/${basePath}/${tab.id}`.replace(/\/+/g, "/");
          return (
            <Link
              key={tab.id}
              to={to}
              onClick={() => onChange(tab.id)}
              className={className}
            >
              {content}
            </Link>
          );
        }

        return (
          <RclButton
            key={tab.id}
            type="button"
            onClick={() => onChange(tab.id)}
            className={className}
          >
            {content}
          </RclButton>
        );
      })}
    </nav>
  );
};
