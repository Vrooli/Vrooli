import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { FindingList } from "@vrooli/react-component-library/FindingList/1.0.13";

const findings = [
  { id: "1", assetId: "x.y", severity: "error", message: "Missing evidence" },
  { id: "2", message: "Stale", remediation: "Rerun" },
];

describe("FindingList structure", () => {
  it("holds only list items, one per finding, each carrying its severity", () => {
    render(<FindingList findings={findings} />);
    const list = screen.getByRole("list", { name: "Gate findings" });
    const items = within(list).getAllByRole("listitem");
    expect(items).toHaveLength(2);
    expect(items[0]).toHaveAttribute("data-severity", "error");
    expect(items[1]).toHaveAttribute("data-severity", "info");
    expect(Array.from(list.children).every((child) => child.tagName === "LI")).toBe(true);
  });

  it("says there are no findings with a status outside any list", () => {
    render(<FindingList findings={[]} />);
    expect(screen.getByRole("status")).toHaveTextContent("No findings.");
    expect(screen.queryByRole("list")).toBeNull();
    expect(screen.queryByRole("listitem")).toBeNull();
  });
});
