import { useState } from "react";

import type { DrawerTab } from "../component/AssetDataDrawer";

const DRAWER_TABS: readonly DrawerTab[] = [
  "overview",
  "source",
  "versions",
  "experience",
  "tests",
  "relationships",
];

function normalizeTab(value: string | null): DrawerTab {
  return DRAWER_TABS.find((tab) => tab === value) ?? "overview";
}

/**
 * The asset drawer's open state, tab and selected report, kept in step with the
 * URL so a drawer view can be linked and survives a reload. A test report is
 * only meaningful on the Tests tab, so leaving that tab drops it from the URL.
 */
export function useComponentDrawer(
  params: URLSearchParams,
  updateURL: (next: Record<string, string | undefined>) => void,
) {
  const reportId = params.get("testReport");
  const [open, setOpen] = useState(Boolean(params.get("tab") || reportId));
  const [tab, setTab] = useState<DrawerTab>(() =>
    reportId ? "tests" : normalizeTab(params.get("tab")),
  );

  const show = (next: DrawerTab, report?: string | null) => {
    setTab(next);
    setOpen(true);
    updateURL({
      tab: next,
      testReport: next === "tests" ? (report ?? reportId ?? undefined) : undefined,
    });
  };

  return {
    open,
    tab,
    reportId,
    show,
    toggle: () => setOpen((current) => !current),
    selectReport: (report: string | null) => {
      setOpen(true);
      setTab("tests");
      updateURL({ tab: "tests", testReport: report ?? undefined });
    },
  };
}
