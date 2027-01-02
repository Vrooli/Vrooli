import { beforeEach, describe, expect, it } from "vitest";
import {
  attentionPath,
  archivePath,
  clearLastWorkspaceRoute,
  loadLastWorkspaceRoute,
  parseSidePane,
  parseWorkspaceRoute,
  saveLastWorkspaceRoute,
  sessionPath,
  settingsPath,
  withSidePane,
} from "../lib/workspaceRoutes";

describe("workspace routes", () => {
  beforeEach(() => { clearLastWorkspaceRoute(); });

  it("builds and parses session routes with a view mode", () => {
    expect(sessionPath("abc", "terminal")).toBe("/sessions/abc");
    expect(sessionPath("abc", "messages")).toBe("/sessions/abc/messages");
    expect(parseWorkspaceRoute("/sessions/abc")).toEqual({ kind: "session", sessionId: "abc", view: "terminal" });
    expect(parseWorkspaceRoute("/sessions/abc/messages")).toEqual({ kind: "session", sessionId: "abc", view: "messages" });
  });

  it("parses the destination pages as first-class routes", () => {
    expect(parseWorkspaceRoute("/new")).toEqual({ kind: "new" });
    expect(parseWorkspaceRoute("/archive")).toEqual({ kind: "archive" });
    expect(parseWorkspaceRoute(archivePath("arc-1"))).toEqual({ kind: "archive", sessionId: "arc-1" });
    expect(parseWorkspaceRoute("/settings")).toEqual({ kind: "settings" });
    expect(parseWorkspaceRoute(settingsPath("voice-input"))).toEqual({ kind: "settings", section: "voice-input" });
    expect(parseWorkspaceRoute("/attention")).toEqual({ kind: "attention", filter: undefined });
    expect(parseWorkspaceRoute(attentionPath("needs-you"))).toEqual({ kind: "attention", filter: "needs-you" });
    expect(parseWorkspaceRoute("/attention/dec-1")).toEqual({ kind: "attention", filter: undefined, itemId: "dec-1" });
    expect(parseWorkspaceRoute("/devices")).toEqual({ kind: "devices" });
  });

  it("treats unknown paths as root and persists the last non-root route only", () => {
    expect(parseWorkspaceRoute("/not-a-route")).toEqual({ kind: "root" });
    saveLastWorkspaceRoute("/");
    expect(loadLastWorkspaceRoute()).toBeNull();
    saveLastWorkspaceRoute("/settings/shortcuts");
    expect(loadLastWorkspaceRoute()).toBe("/settings/shortcuts");
  });
  it("parses and writes secondary pane URL state without dropping route filters", () => {
    expect(parseSidePane("?pane=files&fileSession=s1&filePath=%2Fwork%2Freport.md&fileSource=cli&paneMax=1")).toEqual({
      kind: "files",
      sessionId: "s1",
      path: "/work/report.md",
      source: "cli",
      maximized: true,
    });
    expect(parseSidePane("?pane=temp&run=scratch-1")).toEqual({ kind: "temp", runId: "scratch-1" });
    expect(parseSidePane("?pane=chooser")).toEqual({ kind: "chooser" });
    expect(parseSidePane("?pane=files&filePath=%2Fmissing-session")).toBeNull();
    expect(withSidePane("?filter=needs-you&pane=temp&run=old", {
      kind: "files",
      sessionId: "s2",
      path: "/work/plan.md",
      source: "message_link",
    })).toBe("?filter=needs-you&pane=files&fileSession=s2&filePath=%2Fwork%2Fplan.md&fileSource=message_link");
    expect(withSidePane("?filter=needs-you&pane=files", null)).toBe("?filter=needs-you");
  });

});

it("restores side pages without carrying stale file, run or session selectors", () => {
  for (const page of [{kind:"new"}, {kind:"devices"}, {kind:"devices",sessionId:"a/b"}, {kind:"session", sessionId:"b"}] as const) {
    const query = withSidePane("?keep=yes&pane=files&filePath=private&paneSession=stale&run=old", page);
    expect(parseSidePane(query)).toEqual(page);
    expect(withSidePane(query, null)).toBe("?keep=yes");
  }
  expect(parseSidePane("?pane=session")).toBeNull();
});
