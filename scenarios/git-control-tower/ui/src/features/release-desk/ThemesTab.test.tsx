import { renderWithProviders } from "../../test-utils/renderWithProviders";
import { create } from "@bufbuild/protobuf";
import { fireEvent, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { ReleaseDeskSchema } from "@vrooli/proto-types/git-control-tower/v1/release/release_pb";
import * as api from "./api";
import { mergeThemes, moveArea, reorder, ThemesTab } from "./ThemesTab";
import type { DeskController } from "./useReleaseDesk";

const themes = [
  { id: "one", name: "First", tagline: "", areaKeys: ["a"] },
  { id: "two", name: "Second", tagline: "", areaKeys: [] },
];

function setup(desk = create(ReleaseDeskSchema, { themes: { themes }, areas: [{ key: "a", label: "Alpha" }] }), compact = false) {
  const controller = {
    desk,
    run: vi.fn<DeskController["run"]>().mockResolvedValue(undefined),
    ref: { repositoryId: "repo", deskId: "desk" },
    busy: null, actionError: null, clearError: vi.fn(), loading: false, loadError: null,
    reload: vi.fn(),
  };
  renderWithProviders(<ThemesTab controller={controller} compact={compact} />);
  return { user: userEvent.setup(), run: controller.run };
}

describe("theme editing", () => {
  it.each([true, false])("keeps manual sections available when every area is excluded (existing sections %s)", (existing) => {
    setup(create(ReleaseDeskSchema, { areas: [{ key: "a", excluded: true }], themes: { themes: existing ? themes : [] } }));
    expect(screen.getByRole("button", { name: existing ? "Regroup" : "Propose themes" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Add section" })).toBeEnabled();
  });

  it.each([true, false])("finds and moves any area without truncating the saved sections (compact %s)", async (compact) => {
    const keys = Array.from({ length: 450 }, (_, i) => `packages/area-${i}`);
    const sections = themes.map((theme, i) => ({ ...theme, areaKeys: keys.slice(i * 150, (i + 1) * 150) }));
    const desk = create(ReleaseDeskSchema, {
      themes: { themes: sections, unassignedAreaKeys: keys.slice(300) },
      areas: keys.map((key, i) => ({ key, label: `Release area ${i}` })),
    });
    const { user, run } = setup(desk, compact);
    const save = vi.spyOn(api, "updateThemes").mockResolvedValue(desk);
    try {
      expect(screen.getAllByTestId(/^theme-chip-/)).toHaveLength(36);
      const expandUnassigned = screen.getAllByRole("button", { name: "Show 138 more areas" })[2];
      if (!expandUnassigned) throw new Error("Expected unassigned area list");
      await user.click(expandUnassigned);
      expect(screen.getByRole("button", { name: "Move Release area 449" })).toBeVisible();
      const search = screen.getByRole("searchbox", { name: "Find an area" });
      fireEvent.change(search, { target: { value: "packages/area-449" } });
      expect(screen.getByRole("status")).toHaveTextContent("1 matching area");
      const result = screen.getByRole("button", { name: "Move Release area 449" });
      result.focus();
      await user.keyboard("{ArrowDown}{End}{Enter}");
      const move = run.mock.calls[0]?.[1];
      if (!move) throw new Error("Expected a theme move");
      await move(1n);
      expect(save.mock.calls[0]?.[1]).toEqual(moveArea(sections, "packages/area-449", "two"));
      fireEvent.change(search, { target: { value: "Release area 149" } });
      expect(screen.getByRole("button", { name: "Move Release area 149" })).toBeVisible();
    } finally {
      save.mockRestore();
    }
  });

  it("preserves ordering and membership for invalid and same-section moves", () => {
    expect(moveArea(themes, "a", "one")).toBe(themes);
    expect(moveArea(themes, "a", "missing")).toBe(themes);
    expect(mergeThemes(themes, "one", "missing")).toBe(themes);
    expect(reorder(themes, -1, 0)).toBe(themes);
  });

  it("ignores foreign drops and unknown areas", () => {
    const { run } = setup();
    const card = screen.getByTestId("theme-card-two");
    for (const data of [{ "text/plain": "a" }, { "application/x-release-desk-area": "unknown" }]) {
      fireEvent.drop(card, { dataTransfer: { getData: (type: string) => Reflect.get(data, type) ?? "" } });
    }
    expect(run).not.toHaveBeenCalled();
  });

  it("supports menu keyboard navigation, dismissal and outside clicks", async () => {
    const { user } = setup();
    const trigger = screen.getByRole("button", { name: "First options" });
    trigger.focus();
    await user.keyboard("{ArrowDown}");
    expect(screen.getByRole("menuitem", { name: "Rename" })).toHaveFocus();
    await user.keyboard("{ArrowDown}");
    expect(screen.getByRole("menuitem", { name: "Move down" })).toHaveFocus();
    await user.keyboard("{Escape}");
    expect(trigger).toHaveFocus();
    expect(screen.queryByRole("menu")).toBeNull();
    await user.click(trigger);
    await user.click(screen.getByLabelText("Regroup with a note"));
    expect(screen.queryByRole("menu")).toBeNull();
  });

  it("retains the edited name after a failed save", async () => {
    const { user, run } = setup();
    await user.click(screen.getByRole("button", { name: "First" }));
    const name = screen.getByRole("textbox", { name: "Section name" });
    await user.clear(name);
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    await user.type(name, "Updated");
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(run).toHaveBeenCalledOnce();
    expect(name).toHaveValue("Updated");
  });
});
