import { Activity, CalendarClock, Film, FolderOpen, Home } from "lucide-react";
import { Tabs, type TabsItem } from "@vrooli/react-component-library/Tabs/1";

export type DashboardTab = "home" | "executions" | "exports" | "projects" | "schedules";

interface TabNavigationProps {
  activeTab: DashboardTab;
  onTabChange: (tab: DashboardTab) => void;
  runningCount?: number;
}

const tabs: Array<TabsItem & { id: DashboardTab }> = [
  { id: "home", label: "Home", icon: <Home aria-hidden="true" size={16} /> },
  { id: "projects", label: "Projects", icon: <FolderOpen aria-hidden="true" size={16} /> },
  { id: "executions", label: "Executions", icon: <Activity aria-hidden="true" size={16} /> },
  { id: "schedules", label: "Schedules", icon: <CalendarClock aria-hidden="true" size={16} /> },
  { id: "exports", label: "Exports", icon: <Film aria-hidden="true" size={16} /> },
];

const isDashboardTab = (tab: string): tab is DashboardTab => tabs.some(({ id }) => id === tab);

export function TabNavigation({ activeTab, onTabChange, runningCount = 0 }: TabNavigationProps) {
  const items = tabs.map((tab) => ({
    ...tab,
    badge: tab.id === "executions" && runningCount > 0
      ? <span aria-label={`${runningCount} running`}>{runningCount > 9 ? "9+" : runningCount}</span>
      : undefined,
  }));

  return (
    <Tabs
      items={items}
      active={activeTab}
      onChange={(tab) => {
        if (isDashboardTab(tab)) onTabChange(tab);
      }}
      ariaLabel="Dashboard sections"
      testId="dashboard-tabs"
      itemTestId={(tab) => `dashboard-tab-${tab}`}
    />
  );
}

export default TabNavigation;
