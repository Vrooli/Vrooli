import { offlineAtFailure } from "./conditions";
import { BrowserNetworkMode as Mode } from "@vrooli/proto-types/browser-automation-studio/v1/base/browser_profile_pb";
import { create } from "@bufbuild/protobuf";
import { beforeEach, describe, expect, it } from "vitest";
import { ActionType, WaitState } from "@vrooli/proto-types/browser-automation-studio/v1/actions/action_pb";
import { TimelineEntrySchema } from "@vrooli/proto-types/browser-automation-studio/v1/timeline/entry_pb";
import { setLocale } from "@/i18n";
import { browserNode } from "./model";
import { StepStatus } from "@vrooli/proto-types/browser-automation-studio/v1/base/shared_pb";
import { elapsedTime, failedTimelineEntry, failureSummary, reportTitle, stepTarget } from "./failure";

const observed = "step 1 failed: page.click: Timeout 30000ms exceeded. Call log: - waiting for locator('#observe')";
const failed = {number:2,entry:create(TimelineEntrySchema,{stepIndex:1,action:{type:ActionType.CLICK}})};

describe("failed browser step", () => {
  beforeEach(async () => { await setLocale("en"); });
  it("distinguishes a requested outage from an unconfirmed browser and an ordinary navigation failure",()=>{
    const sim={network:Mode.INTERRUPT,offlineNodeId:"queue",onlineNodeId:"retry"};
    const ids=["open","queue","queued","retry"];
    expect(ids.map((_,index)=>offlineAtFailure(sim,ids,index))).toEqual([false,true,true,false]);
    expect(offlineAtFailure(sim,["other","queued"],1)).toBe(false);
    expect(offlineAtFailure(sim,["queue","queued"],1)).toBe(true);
    const failedOpen={number:1,entry:create(TimelineEntrySchema,{stepIndex:0,action:{type:ActionType.NAVIGATE}})};
    expect(failureSummary("ERR_INTERNET_DISCONNECTED","en",failedOpen,undefined,true).hint).toContain("offline");
    expect(failureSummary("ERR_INTERNET_DISCONNECTED","en",failedOpen).hint).not.toContain("offline");
    const result=failureSummary("SIMULATION_UNAVAILABLE","en",failedOpen,undefined,true);
    expect(result.issue).toBe("unavailable");
    expect(result.hint).toContain("confirm");
  });
  it("uses the one-based timeline and the timeout budget, without exposing the engine trace", () => {
    const result = failureSummary(observed,"en",failed);
    expect(result.issue).toBe("missing_element");
    expect(result.title).toBe("Step 2 couldn’t find “#observe” within 30 seconds.");
    expect(result.target).toBe("#observe");
    expect(result.hint).toContain("selector");
    expect(JSON.stringify(result)).not.toContain("page.click");
  });
  it.each([
    ["element is not visible", "hidden", "layout"],
    ["another dialog intercepts pointer events","obstructed","dialog"],
    ["element is disabled","disabled","required"],
    ["strict mode violation: resolved to 2 elements","ambiguous","unique"],
  ])("explains %s locally", (diagnostic, issue, detail) => {
    const result = failureSummary(observed + " - " + diagnostic, "en", failed);
    expect(result.issue).toBe(issue);
    expect(result.hint).toContain(detail);
    expect(result.title).not.toContain("couldn’t find");
  });
  it("keeps account context and driver output out of a local diagnosis", () => {
    const result = failureSummary("browser unavailable • private error value","en");
    expect(result.issue).toBe("unavailable");
    expect(JSON.stringify(result)).not.toContain("private error value");
    expect(failureSummary("unidentified","en").issue).toBe("unknown");
  });
  it("does not misclassify a hidden or disabled target as absent", () => {
    const result = failureSummary(observed + " - locator resolved to button. Element is not enabled","en",failed);
    expect(result.title).toBe("Step 2 timed out after 30 seconds.");
    expect(result.target).toBe("#observe");
  });
  it("distinguishes a timeout waiting for an element to disappear and shows the required state", () => {
    const wait = browserNode("wait");
    if (wait.action?.params.case !== "wait") throw new Error("missing wait");
    wait.action.params.value.waitFor = {case:"selector",value:"#observe"};
    wait.action.params.value.state = WaitState.HIDDEN;
    const entry = create(TimelineEntrySchema,{stepIndex:1,action:{type:ActionType.WAIT},context:{error:observed}});
    const result = failureSummary("","en",{number:2,entry},wait);
    expect(result.title).toBe("Step 2 timed out after 30 seconds.");
    expect(result.expected).toBe("Hidden");
    expect(result.hint).toContain("state");
  });
  it("selects the failed step the engine identifies after a continued error", () => {
    const rows = [0,1].map(stepIndex => create(TimelineEntrySchema,{stepIndex,aggregates:{status:StepStatus.FAILED}}));
    expect(failedTimelineEntry(rows,observed)).toBe(rows[1]);
    expect(failedTimelineEntry(rows,"execution failed")).toBe(rows[0]);
    expect(failedTimelineEntry([],observed)).toBeUndefined();
  });
  it("keeps entry text and URL credentials out of target details", () => {
    const input = browserNode("input"), navigation = browserNode("navigate");
    if (input.action?.params.case === "input") {
      input.action.params.value.selector = "#field";
      input.action.params.value.value = "private";
    }
    if (navigation.action?.params.case === "navigate") navigation.action.params.value.url = "https://person:private@example.invalid/open?key=private#private";
    expect(stepTarget(input)).toBe("#field");
    expect(stepTarget(navigation)).toBe("https://example.invalid/open");
  });
  it("summarizes generated recording dates and avoids raw milliseconds for long steps", () => {
    expect(reportTitle("Recording · 12/17/2026, 3:25:00 AM")).toBe("Recorded browser flow");
    expect(reportTitle("Recording · 12/17/2026, 3:25:00 AM", "device")).toBe("Recorded device flow");
    expect(reportTitle("Recording · Customer portal")).toBe("Recording · Customer portal");
    expect(elapsedTime(30243,"en")).toBe("30.2 sec");
    expect(elapsedTime(224,"en")).toBe("224 ms");
  });
});
