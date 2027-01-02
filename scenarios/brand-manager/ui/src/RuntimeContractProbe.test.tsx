import { renderWithProviders } from "./test-utils/renderWithProviders";
import { RuntimeContractProbe } from "../dev-probes/RuntimeContractProbe";
import { fireEvent, screen, within } from "@testing-library/react";
import fs from "node:fs";
import path from "node:path";
import { spawnSync } from "node:child_process";
import { describe, expect, it, vi } from "vitest";
import { fileURLToPath } from "node:url";

vi.mock("@vrooli/react-component-library/StyleSheet/1", () => ({
  useLibraryStyleSheet: () => undefined,
  StyleSheet: () => null,
}));

describe("Brand Manager's real drawer contract probe", () => {
  it("warns on five long German actions and keeps them in one row with overflow", () => {
    // FullPageDrawer locks scroll; jsdom does not implement scrollTo.
    window.scrollTo = vi.fn();
    const warning = vi.spyOn(console, "warn").mockImplementation(() => undefined);
    const view = renderWithProviders(<RuntimeContractProbe />);

    const drawer = screen.getByRole("dialog", { name: "Vollständige Wiederherstellung der archivierten Sitzung starten" });
    const group = within(drawer).getByRole("group", { name: "Actions" });
    expect(warning).toHaveBeenCalledWith(
      expect.stringContaining("maximum is 4"),
      expect.objectContaining({ component: "OverlayActionBar", count: 5 }),
    );
    expect(within(group).getAllByRole("button")).toHaveLength(3);
    const more = within(group).getByRole("button", { name: "More 3 actions" });
    expect(more).toBeInTheDocument();
    expect(group).toHaveAttribute("data-rcl-overlay-action-bar");
    expect(group.querySelectorAll("[data-overflow]")).toHaveLength(1);
    fireEvent.click(more);
    expect(screen.getAllByRole("menuitem")).toHaveLength(3);
    expect(screen.getByRole("menuitem", { name: "Vollständigen Gesprächsverlauf sicher exportieren" })).toBeInTheDocument();

    warning.mockClear();
    view.unmount();
  });
});


describe("Brand Manager static contract enforcement", () => {
  it("flags the five-action consumer call site through the RCL-owned checker", () => {
    let repo = path.dirname(fileURLToPath(import.meta.url));
    const checkerRelative = "scenarios/react-component-library/ui/scripts/check-usage-contracts.mjs";
    while (repo !== path.dirname(repo) && !fs.existsSync(path.join(repo, checkerRelative)))
      repo = path.dirname(repo);
    const checker = path.join(repo, checkerRelative);
    expect(fs.existsSync(checker)).toBe(true);

    const result = spawnSync(
      process.execPath,
      [checker, "--roots", "scenarios/brand-manager/ui/dev-probes", "--json"],
      { cwd: repo, encoding: "utf8" },
    );
    expect(result.status).toBe(1);
    const report = JSON.parse(result.stdout);
    expect(report.findings).toHaveLength(4);
    expect(report.findings.every((finding: { file: string }) => finding.file.endsWith("RuntimeContractProbe.tsx"))).toBe(true);
    expect(report.findings.some((finding: { code: string; message: string }) => finding.code === "tooMany" && /FullPageDrawer has 5 actions/.test(finding.message))).toBe(true);
    expect(report.findings.filter((finding: { code: string }) => finding.code === "longLabel")).toHaveLength(3);
  });
});
