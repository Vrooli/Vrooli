import { expect, it } from "vitest";
import { archiveFilter, archiveGrouping, identifyArchive } from "./archiveInventory";
import type { ArchivedSession } from "../api/sessions";

function row(id: string, cwd?: string, group_name?: string): ArchivedSession {
  return { id, cwd, group_name, archived_at: "2026-01-02T10:00:00Z", created_at: "", agent_type: "codex",
    pane_name: id, message_count: 1, restore_state: "read_only" };
}

it("provides stable keys and qualified labels for ambiguous project names", () => {
  const project = archiveGrouping("project", "en", "Other");
  const a = project(row("a", "/one/app"));
  const b = project(row("b", "C:\\two\\app"));
  expect(a).toEqual(project(row("c", "/one/app/")));
  expect(a.label).toBe(b.label);
  expect(a.key).not.toBe(b.key);
  expect(a.qualifiedLabel).toBe("/one/app");
  expect(b.qualifiedLabel).toBe("C:\\two\\app");
  expect(project(row("d", "/one/app", "Release"))).toEqual(project(row("e", undefined, "Release")));
  expect(project(row("f")).label).toBe("Other");
});

it("groups by local calendar day and retains records with missing dates", () => {
  const day = archiveGrouping("date", "ja", "Unknown");
  expect(day(row("a"))).toEqual(day(row("b")));
  expect(day({ ...row("c"), archived_at: "" }).label).toBe("Unknown");
});

it("uses the folder for unnamed panes and keeps duplicate project names distinct across filters", () => {
  const original = [
    { ...row("session-1", "/work/site"), pane_name: "Build" },
    { ...row("session-2", "C:\\work\\mobile"), pane_name: "Build" },
    { ...row("session-3", "C:\\work\\reports\\"), pane_name: "" },
  ];
  const named = identifyArchive(original, "en");
  expect(named.map(item => item.pane_name)).toEqual(["site · Build", "mobile · Build", "reports"]);
  expect(named.filter(archiveFilter("site Build"))).toEqual([named[0]]);
  expect(original[0]?.pane_name).toBe("Build");
});

it("distinguishes simultaneous crashes by start time and keeps exact ties stable across sorting", () => {
  const session = { ...row("original", "/work/site"), pane_name: "Build", awaiting_recovery: true };
  const later = { ...session, id: "later", created_at: "2026-01-02T10:15:00Z" };
  const labels = identifyArchive([session, later], "en").map(item => item.pane_name);
  expect(new Set(labels).size).toBe(2);
  expect(labels.join(" ")).not.toMatch(/original|later|\//);
  const tomorrow = { ...later, created_at: "2026-01-03T10:15:00Z" };
  expect(identifyArchive([later, tomorrow], "en-US")[0]?.pane_name).toContain("/");
  const tied = ["shared-prefix-one-common", "shared-prefix-two-common"].map(id => ({ ...session, id }));
  const names = identifyArchive(tied, "en").map(item => item.pane_name);
  expect(new Set(names).size).toBe(2);
  expect(names.join(" ")).not.toContain("shared-prefix");
  expect(identifyArchive([...tied].reverse(), "en").map(item => item.pane_name).reverse()).toEqual(names);
});
