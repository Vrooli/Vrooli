import { act, fireEvent, render as renderWithoutAccount, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";
import type { ReactNode } from "react";
import { ScenarioViewerFrame } from "./ScenarioViewerFrame";
import { i18n } from "../../i18n";
import { ChatAccountProvider } from "../chat/ChatAccount";

const target = "http://localhost:4201/";
const scenarioTools = vi.hoisted(() => ({ resolve: vi.fn() }));
const reportTools = vi.hoisted(() => ({ submit: vi.fn(), reconcile: vi.fn(), submitFix: vi.fn(), prepareFix: vi.fn() }));

vi.mock("../../api/applications", async importOriginal => {
  const actual = await importOriginal<typeof import("../../api/applications")>();
  return { ...actual, resolveApplication: scenarioTools.resolve };
});

vi.mock("../../api/applicationReports", () => ({ submitApplicationReport: reportTools.submit, reconcileApplicationReport: reportTools.reconcile, submitSwarmFix: reportTools.submitFix, prepareSwarmFix: reportTools.prepareFix }));
function render(ui: ReactNode) { return renderWithoutAccount(<ChatAccountProvider account={{id:"test-actor",realm:"test",token:"test-token",expires:Date.now()+60_000}}>{ui}</ChatAccountProvider>); }

function nonceFor(frame: HTMLIFrameElement) { return new URL(frame.src).searchParams.get("__vrooli_bridge_nonce") ?? ""; }
function send(frame: HTMLIFrameElement, data: Record<string, unknown>) {
  act(() => window.dispatchEvent(new MessageEvent("message", { origin: new URL(target).origin, source: frame.contentWindow, data: { ...data, nonce: nonceFor(frame) } })));
}
function ready(frame: HTMLIFrameElement) {
  const post = vi.spyOn(frame.contentWindow!, "postMessage");
  fireEvent.load(frame);
  const ping = post.mock.calls.map(call => call[0] as Record<string, unknown>).find(message => message.t === "PING");
  send(frame, { v: 1, t: "PONG", ts: ping?.ts });
  return post;
}

beforeEach(async () => {
  scenarioTools.resolve.mockReset();
  reportTools.submit.mockReset(); reportTools.reconcile.mockReset(); reportTools.submitFix.mockReset(); reportTools.prepareFix.mockReset(); reportTools.prepareFix.mockResolvedValue("sha256:test-intent");
  window.localStorage.clear();
  await i18n.changeLanguage("en");
});

it("[REQ:PORTAL-EVERYWHERE-EMB-02] renders the owner UI in a sandboxed frame on a distinct origin and limits navigation/native privileges", () => {
  render(<ScenarioViewerFrame src={target} title="Notes" />);
  const frame = screen.getByTitle("Notes");
  expect(frame).toHaveAttribute("sandbox", "allow-forms allow-scripts allow-same-origin");
  expect(frame).toHaveAttribute("referrerpolicy", "origin");
  expect(frame).toHaveAttribute("allow", "microphone");
  expect(frame).not.toHaveAttribute("allowfullscreen");
  expect(new URL((frame as HTMLIFrameElement).src).searchParams.get("__vrooli_bridge_require_nonce")).toBe("1");
});

it("rejects a same-origin frame target so scripts cannot escape sandboxing", () => {
  render(<ScenarioViewerFrame src="/apps/notes/proxy/" title="Notes" />);
  expect(screen.getByRole("alert")).toHaveTextContent("cannot be embedded");
  expect(screen.queryByTitle("Notes")).not.toBeInTheDocument();
});

it("[REQ:PORTAL-TV-INPUT] moves remote focus into the embedded owner on a television so the D-pad drives the app", () => {
  window.history.replaceState({}, "", "/apps/notes?display=tv");
  try {
    render(<ScenarioViewerFrame src={target} title="Notes" />);
    const frame = screen.getByTitle("Notes") as HTMLIFrameElement;
    expect(document.activeElement).not.toBe(frame);
    // Focus arrives as soon as the owner document loads, before the bridge
    // handshake, so the remote controls the app immediately.
    fireEvent.load(frame);
    expect(document.activeElement).toBe(frame);
  } finally {
    window.history.replaceState({}, "", "/");
  }
});

it("leaves focus on the Portal chrome on a desktop", () => {
  render(<ScenarioViewerFrame src={target} title="Notes" />);
  const frame = screen.getByTitle("Notes") as HTMLIFrameElement;
  ready(frame);
  expect(document.activeElement).not.toBe(frame);
});

it("[REQ:PORTAL-EVERYWHERE-EMB-01] accepts messages only from the current frame and exact owner origin", () => {
  render(<ScenarioViewerFrame src={target} title="Notes" />);
  const frame = screen.getByTitle("Notes") as HTMLIFrameElement;
  const button = screen.getByRole("button", { name: "Inspect app" });
  expect(button).toBeDisabled();

  const forged = new MessageEvent("message", { origin: "http://attacker.test", source: frame.contentWindow, data: { v: 1, t: "PONG", nonce: nonceFor(frame) } });
  act(() => window.dispatchEvent(forged));
  expect(button).toBeDisabled();

  const wrongSource = new MessageEvent("message", { origin: new URL(target).origin, source: window, data: { v: 1, t: "PONG", nonce: nonceFor(frame) } });
  act(() => window.dispatchEvent(wrongSource));
  expect(button).toBeDisabled();

  const post = vi.spyOn(frame.contentWindow!, "postMessage");
  fireEvent.load(frame);
  const ping = post.mock.calls.map(call => call[0] as Record<string, unknown>).find(message => message.t === "PING");
  const accepted = new MessageEvent("message", { origin: new URL(target).origin, source: frame.contentWindow, data: { v: 1, t: "PONG", ts: ping?.ts, nonce: nonceFor(frame) } });
  expect(accepted.source).toBe(frame.contentWindow);
  act(() => window.dispatchEvent(accepted));
  expect(button).toBeEnabled();
});

it("[REQ:PORTAL-EVERYWHERE-EMB-05] shows bounded owner-unavailable recovery when the frame never completes its bridge handshake", () => {
  vi.useFakeTimers();
  try {
    render(<ScenarioViewerFrame src={target} title="Notes" />);
    let frame = screen.getByTitle("Notes") as HTMLIFrameElement;
    fireEvent.load(frame);
    act(() => vi.advanceTimersByTime(5_000));
    expect(screen.getByRole("alert")).toHaveTextContent("could not be embedded");
    expect(screen.getByRole("button", { name: "Retry" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Open app directly" })).toHaveAttribute("href", target);

    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    frame = screen.getByTitle("Notes") as HTMLIFrameElement;
    expect(new URL(frame.src).searchParams.get("__vrooli_bridge_nonce")).not.toBe("");
    ready(frame);
    expect(screen.getByRole("button", { name: "Inspect app" })).toBeEnabled();
  } finally {
    vi.useRealTimers();
  }
});

it("renders the selected element details returned by the owner inspect bridge", () => {
  render(<ScenarioViewerFrame src={target} title="Notes" />);
  const frame = screen.getByTitle("Notes") as HTMLIFrameElement;
  ready(frame);
  fireEvent.click(screen.getByRole("button", { name: "Inspect app" }));
  act(() => window.dispatchEvent(new MessageEvent("message", {
    origin: new URL(target).origin,
    source: frame.contentWindow,
    data: { v: 1, t: "INSPECT_RESULT", nonce: nonceFor(frame), payload: { method: "pointer", rect: { x: 0, y: 0, width: 125, height: 34 }, documentRect: { x: 0, y: 0, width: 125, height: 34 }, meta: { tag: "button", selector: "button.primary", text: "Save", fontFamily:"Manrope",fontSize:"14px",fontWeight:"600",color:"rgb(1, 2, 3)",backgroundColor:"rgb(4, 5, 6)" } } },
  })));
  expect(screen.getByTestId("scenario-viewer-inspect-result")).toHaveTextContent("button.primary (button)");
  expect(screen.getByTestId("scenario-viewer-inspect-result")).toHaveTextContent("Save");
  expect(screen.getByTestId("scenario-viewer-inspect-result")).toHaveTextContent("125 by 34 pixels");
  expect(screen.getByTestId("scenario-viewer-inspect-result")).toHaveTextContent("Manrope");
  expect(screen.getByTestId("scenario-viewer-inspect-result")).toHaveTextContent("rgb(1, 2, 3)");
});

it("accepts streamed log events only for the active log request correlation", () => {
  render(<ScenarioViewerFrame src={target} title="Notes" />);
  const frame=screen.getByTitle("Notes") as HTMLIFrameElement;
  const post=ready(frame);
  const set=post.mock.calls.map(call=>call[0] as Record<string,unknown>).find(message=>message.t==="LOGS"&&message.cmd==="SET");
  fireEvent.click(screen.getByRole("button",{name:"Logs"}));
  send(frame,{v:1,t:"LOG_EVENT",requestId:"stale-stream",event:{seq:1,level:"error",message:"forged"}});
  send(frame,{v:1,t:"LOG_EVENT",requestId:set?.requestId,event:{seq:2,level:"error",message:"owner stream event"}});
  expect(screen.queryByText("forged")).not.toBeInTheDocument();
  expect(screen.getByText("owner stream event")).toBeInTheDocument();
});

it("rate-limits owner log events without unbounding the conversation", () => {
  render(<><ScenarioViewerFrame src={target} title="Notes" /><textarea aria-label="Chat draft" defaultValue="Still usable" /></>);
  const frame=screen.getByTitle("Notes") as HTMLIFrameElement;
  const post=ready(frame);
  const set=post.mock.calls.map(call=>call[0] as Record<string,unknown>).find(message=>message.t==="LOGS"&&message.cmd==="SET");
  fireEvent.click(screen.getByRole("button",{name:"Logs"}));
  for(let index=0;index<25;index++) send(frame,{v:1,t:"LOG_EVENT",requestId:set?.requestId,event:{seq:index+1,level:"info",message:`stream ${index}`}});
  expect(screen.getByText("stream 0")).toBeInTheDocument();
  expect(screen.queryByText("stream 24")).not.toBeInTheDocument();
  expect(screen.getByRole("textbox",{name:"Chat draft"})).toHaveValue("Still usable");
});

it("[REQ:PORTAL-EVERYWHERE-EMB-04] rejects a delayed message from the previous owner frame after switching targets", () => {
  const { rerender } = render(<ScenarioViewerFrame src={target} title="Notes" />);
  const oldFrame = screen.getByTitle("Notes") as HTMLIFrameElement;
  const oldSource = oldFrame.contentWindow;
  rerender(<ScenarioViewerFrame src="http://localhost:4202/" title="Calendar" />);
  expect(screen.getByTitle("Calendar")).toBeInTheDocument();
  act(() => window.dispatchEvent(new MessageEvent("message", { origin: new URL(target).origin, source: oldSource, data: { v: 1, t: "PONG", nonce:nonceFor(oldFrame) } })));
  expect(screen.getByRole("button", { name: "Inspect app" })).toBeDisabled();
});

it("[REQ:PORTAL-EVERYWHERE-EMB-03] ignores oversized bridge payloads and bounds owner log results", () => {
  render(<ScenarioViewerFrame src={target} title="Notes" />);
  const frame = screen.getByTitle("Notes") as HTMLIFrameElement;
  const huge = new MessageEvent("message", { origin: new URL(target).origin, source: frame.contentWindow, data: { v: 1, t: "LOG_BATCH", events: [{ message: "x".repeat(20_000) }] } });
  act(() => window.dispatchEvent(huge));
  expect(screen.queryByText(/x{100}/)).not.toBeInTheDocument();

  const post = ready(frame);
  fireEvent.click(screen.getByRole("button", { name: "Logs" }));
  fireEvent.click(screen.getByRole("button", { name: "Refresh logs" }));
  const requestMessage = post.mock.calls.map(call => call[0] as Record<string, unknown>).filter(message => message.t === "LOGS").at(-1);
  expect(requestMessage).toEqual(expect.objectContaining({ v: 1, t: "LOGS", cmd: "PULL", nonce:nonceFor(frame), options: { limit: 100 } }));

  send(frame, { v: 1, t: "LOG_BATCH", requestId:requestMessage?.requestId, events: Array.from({ length: 140 }, (_, index) => ({ level: "info", message: `entry ${index}` })) });
  expect(screen.getByText("entry 0")).toBeInTheDocument();
  expect(screen.queryByText("entry 139")).not.toBeInTheDocument();
});

it("opens and exits fullscreen on Escape", () => {
  render(<ScenarioViewerFrame src={target} title="Notes" />);
  fireEvent.click(screen.getByRole("button", { name: "Open fullscreen" }));
  expect(screen.getByRole("button", { name: "Exit fullscreen" })).toBeInTheDocument();
  fireEvent.keyDown(window, { key: "Escape" });
  expect(screen.getByRole("button", { name: "Open fullscreen" })).toBeInTheDocument();
});

it("switches to an explicitly resolved shadow instance and keeps the current frame when unavailable", async () => {
  scenarioTools.resolve.mockResolvedValueOnce({ application: { scenario: "notes" }, url: "http://localhost:4302/", variant: "shadow", shadowAvailable:true });
  const onTargetChange = vi.fn();
  render(<ScenarioViewerFrame scenario="notes" src={target} title="Notes" variant="live" shadowAvailable onTargetChange={onTargetChange} />);
  fireEvent.click(screen.getByRole("button", { name: "Switch from Live to shadow" }));
  await waitFor(() => expect(new URL((screen.getByTitle("Notes") as HTMLIFrameElement).src).origin).toBe("http://localhost:4302"));
  expect(scenarioTools.resolve).toHaveBeenCalledWith("notes", expect.any(AbortSignal), "direct", "shadow");
  expect(onTargetChange).toHaveBeenCalledWith(expect.objectContaining({ url: "http://localhost:4302/", variant: "shadow" }));

  scenarioTools.resolve.mockRejectedValueOnce(new Error("shadow instance stopped"));
  fireEvent.click(screen.getByRole("button", { name: "Switch from Shadow to live" }));
  expect(await screen.findByText("Live app instance is unavailable.")).toBeInTheDocument();
  expect(new URL((screen.getByTitle("Notes") as HTMLIFrameElement).src).origin).toBe("http://localhost:4302");
});

it("shows the current live identity without offering shadow when the owner has no shadow target",()=>{
  render(<ScenarioViewerFrame scenario="notes" src={target} title="Notes" variant="live" shadowAvailable={false} />);
  expect(screen.getByTestId("scenario-viewer-variant")).toHaveTextContent("Live");
  expect(screen.queryByRole("button",{name:/switch .* shadow/i})).not.toBeInTheDocument();
});

it("opens Portal's explicit report form and never routes report entry to App Monitor", async () => {
  render(<ScenarioViewerFrame scenario="notes" src={target} title="Notes" variant="live" />);
  const frame = screen.getByTitle("Notes") as HTMLIFrameElement;
  ready(frame);
  fireEvent.click(screen.getByRole("button", { name: "Report issue" }));
  expect(await screen.findByRole("dialog")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Severity" })).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Submit report to Notification Hub" })).toBeDisabled();
  expect(scenarioTools.resolve).not.toHaveBeenCalledWith("app-monitor", expect.anything(), expect.anything(), expect.anything());
});

it("submits the explicit report context with the owner screenshot and correlated log batch", async () => {
  reportTools.submit.mockResolvedValue({reportId:"123e4567-e89b-12d3-a456-426614174000",status:"submitted",notificationId:"notification-123"});
  render(<ScenarioViewerFrame scenario="notes" src={target} title="Notes" variant="live" />);
  const frame = screen.getByTitle("Notes") as HTMLIFrameElement;
  const post = ready(frame);
  fireEvent.click(screen.getByRole("button", { name: "Report issue" }));
  await screen.findByRole("dialog");
  const capture = post.mock.calls.map(call=>call[0] as Record<string,unknown>).find(message=>message.t==="CAPTURE");
  const pull = post.mock.calls.map(call=>call[0] as Record<string,unknown>).filter(message=>message.t==="LOGS").at(-1);
  send(frame,{v:1,t:"SCREENSHOT_RESULT",id:capture?.id,ok:true,data:"iVBORw0KGgo="});
  send(frame,{v:1,t:"LOG_BATCH",requestId:pull?.requestId,events:[{seq:4,level:"error",message:"save failed",timestamp:"now"}]});
  fireEvent.change(screen.getByLabelText("Severity", { selector: "select" }), { target: { value: "high" } });
  fireEvent.change(screen.getByLabelText("Title"),{target:{value:"Save fails"}});
  fireEvent.change(screen.getByLabelText("Description"),{target:{value:"Saving an item reports an error."}});
  fireEvent.click(screen.getByRole("button",{name:"Submit report to Notification Hub"}));
  await waitFor(()=>expect(reportTools.submit).toHaveBeenCalledWith(expect.objectContaining({scenario:"notes",ownerUrl:target,variant:"live",severity:"high",title:"Save fails",description:"Saving an item reports an error.",screenshotPng:expect.any(Uint8Array),logs:[expect.objectContaining({message:"save failed"})]}),expect.objectContaining({account:expect.objectContaining({token:"test-token"})})));
  expect(await within(screen.getByRole("dialog")).findByText(/Report status: submitted/)).toHaveAttribute("role", "status");
});

it("[REQ:OT-P0-007] offers a separate Swarm fix action with inspector/log evidence and retries with the same request identity", async () => {
  reportTools.submitFix.mockRejectedValueOnce(new Error("reply lost")).mockResolvedValueOnce({ report_id:"123e4567-e89b-12d3-a456-426614174000", kind:"fix", name:"portal-report-123e4567e89b12d3a456426614174000", status:"created", url:"/apps/swarm-manager/proxy/backlog/fix/portal-report-123e4567e89b12d3a456426614174000" });
  render(<ScenarioViewerFrame scenario="notes" src={target} title="Notes" variant="live" />);
  const frame = screen.getByTitle("Notes") as HTMLIFrameElement;
  const post = ready(frame);
  fireEvent.click(screen.getByRole("button", { name: "Report issue" }));
  await screen.findByRole("dialog");
  const capture = post.mock.calls.map(call=>call[0] as Record<string,unknown>).find(message=>message.t==="CAPTURE");
  const pull = post.mock.calls.map(call=>call[0] as Record<string,unknown>).filter(message=>message.t==="LOGS").at(-1);
  send(frame,{v:1,t:"SCREENSHOT_RESULT",id:capture?.id,ok:true,data:"iVBORw0KGgo="});
  send(frame,{v:1,t:"LOG_BATCH",requestId:pull?.requestId,events:[{seq:4,level:"error",message:"save failed",timestamp:"now"}]});
  fireEvent.change(screen.getByLabelText("Severity", { selector: "select" }), { target: { value: "high" } });
  fireEvent.change(screen.getByLabelText("Title"),{target:{value:"Save fails"}});
  fireEvent.change(screen.getByLabelText("Description"),{target:{value:"Saving an item reports an error."}});
  const submitFix = screen.getByTestId("scenario-viewer-swarm-fix");
  fireEvent.click(submitFix);
  await waitFor(()=>expect(reportTools.submitFix).toHaveBeenCalledTimes(1));
  expect(reportTools.submit).not.toHaveBeenCalled();
  expect(await within(screen.getByRole("dialog")).findByRole("alert")).toHaveTextContent("did not confirm the outcome");
  const recoveryKey = `portal.application-fix-recovery.v1:${encodeURIComponent(JSON.stringify(["test", "test-actor"]))}:notes`;
  const recoveryId = window.localStorage.getItem(recoveryKey);
  expect(JSON.parse(recoveryId || "null")).toEqual({id:expect.stringMatching(/^[0-9a-f-]{36}$/i),digest:"sha256:test-intent"});
  fireEvent.click(submitFix);
  await waitFor(()=>expect(reportTools.submitFix).toHaveBeenCalledTimes(2));
  const first = reportTools.submitFix.mock.calls[0]?.[0];
  const second = reportTools.submitFix.mock.calls[1]?.[0];
  expect(first).toEqual(expect.objectContaining({scenario:"notes",ownerUrl:target,variant:"live",severity:"high",title:"Save fails",description:"Saving an item reports an error.",logs:[expect.objectContaining({message:"save failed"})]}));
  expect(first.reportId).toBe(second.reportId);
  expect(second.reportId).toBe(JSON.parse(recoveryId || "{}").id);
  expect(second.intentDigest).toBe("sha256:test-intent");
  expect(window.localStorage.getItem(recoveryKey)).toBeNull();
  expect(first).not.toHaveProperty("screenshotPng");
  expect(await within(screen.getByRole("dialog")).findByText(/Swarm fix status: created/)).toBeInTheDocument();
  expect(screen.getByTestId("scenario-viewer-swarm-fix")).toBeDisabled();
  expect(screen.getByRole("link", { name: /fix\/portal-report-/ })).toHaveAttribute("href", "/apps/swarm-manager/proxy/backlog/fix/portal-report-123e4567e89b12d3a456426614174000");
});

it("does not report prior success after a lost reply and changed form content", async () => {
  reportTools.prepareFix.mockResolvedValueOnce("sha256:original").mockResolvedValueOnce("sha256:changed");
  reportTools.submitFix.mockRejectedValueOnce(new Error("reply lost"));
  render(<ScenarioViewerFrame scenario="notes" src={target} title="Notes" variant="live" />);
  const frame = screen.getByTitle("Notes") as HTMLIFrameElement; const post = ready(frame);
  fireEvent.click(screen.getByRole("button", { name: "Report issue" })); await screen.findByRole("dialog");
  const capture = post.mock.calls.map(call=>call[0] as Record<string,unknown>).find(message=>message.t==="CAPTURE");
  send(frame,{v:1,t:"SCREENSHOT_RESULT",id:capture?.id,ok:true,data:"iVBORw0KGgo="});
  fireEvent.change(screen.getByLabelText("Title"), {target:{value:"Save fails"}});
  fireEvent.change(screen.getByLabelText("Description"), {target:{value:"Saving an item reports an error."}});
  fireEvent.click(screen.getByTestId("scenario-viewer-swarm-fix"));
  await waitFor(()=>expect(reportTools.submitFix).toHaveBeenCalledTimes(1));
  fireEvent.change(screen.getByLabelText("Description"), {target:{value:"Changed after the lost reply."}});
  fireEvent.click(screen.getByTestId("scenario-viewer-swarm-fix"));
  expect(await screen.findByRole("alert")).toHaveTextContent("bound to its original target and evidence");
  expect(reportTools.submitFix).toHaveBeenCalledTimes(1);
});

it("recovers the same report ID after a lost reply and clears its locator after reconciliation", async () => {
  reportTools.submit.mockRejectedValueOnce(new Error("reply lost"));
  const first = render(<ScenarioViewerFrame scenario="notes" src={target} title="Notes" variant="live" />);
  const frame = screen.getByTitle("Notes") as HTMLIFrameElement;
  const post = ready(frame);
  fireEvent.click(screen.getByRole("button", { name: "Report issue" }));
  await screen.findByRole("dialog");
  const capture = post.mock.calls.map(call=>call[0] as Record<string,unknown>).find(message=>message.t==="CAPTURE");
  const pull = post.mock.calls.map(call=>call[0] as Record<string,unknown>).filter(message=>message.t==="LOGS").at(-1);
  send(frame,{v:1,t:"SCREENSHOT_RESULT",id:capture?.id,ok:true,data:"iVBORw0KGgo="});
  send(frame,{v:1,t:"LOG_BATCH",requestId:pull?.requestId,events:[]});
  fireEvent.change(screen.getByLabelText("Title"),{target:{value:"Save fails"}});
  fireEvent.change(screen.getByLabelText("Description"),{target:{value:"Saving an item reports an error."}});
  fireEvent.click(screen.getByRole("button",{name:"Submit report to Notification Hub"}));
  await screen.findByText("Report status: uncertain");

  const actor = JSON.stringify(["test", "test-actor"]);
  const key = `portal.application-report-recovery.v1:${encodeURIComponent(actor)}:notes`;
  const saved = JSON.parse(window.localStorage.getItem(key) || "null") as { id?: string } | null;
  expect(saved?.id).toMatch(/^[0-9a-f-]{36}$/i);
  expect(Object.keys(saved ?? {}).sort()).toEqual(["id"]);
  const reportId = saved!.id!;

  first.unmount();
  reportTools.reconcile.mockResolvedValueOnce({reportId,status:"submitted",notificationId:"notification-recovered"});
  render(<ScenarioViewerFrame scenario="notes" src={target} title="Notes" variant="live" />);
  expect(await within(screen.getByRole("dialog")).findByText(/Report status: submitted/)).toHaveAttribute("role", "status");
  expect(reportTools.reconcile).toHaveBeenCalledTimes(1);
  expect(reportTools.reconcile).toHaveBeenCalledWith(reportId, expect.objectContaining({account:expect.objectContaining({token:"test-token"})}));
  expect(reportTools.submit).toHaveBeenCalledTimes(1);
  expect(window.localStorage.getItem(key)).toBeNull();
});

it("closes an absent recovered ID, explains no-row recovery, and captures a fresh request", async () => {
  const actor = JSON.stringify(["test", "test-actor"]);
  const key = `portal.application-report-recovery.v1:${encodeURIComponent(actor)}:notes`;
  const lostId = "123e4567-e89b-12d3-a456-426614174000";
  window.localStorage.setItem(key, JSON.stringify({id:lostId}));
  reportTools.reconcile.mockResolvedValueOnce({reportId:lostId,status:"not_found",notificationId:""});
  reportTools.submit.mockResolvedValueOnce({reportId:"223e4567-e89b-12d3-a456-426614174001",status:"submitted",notificationId:"notification-new"});

  render(<ScenarioViewerFrame scenario="notes" src={target} title="Notes" variant="live" />);
  const frame = screen.getByTitle("Notes") as HTMLIFrameElement;
  const post = ready(frame);
  expect(await within(screen.getByRole("dialog")).findByText(/No report was recorded/)).toHaveAttribute("role", "status");
  expect(screen.getByRole("button",{name:"Capture a new report"})).toBeEnabled();
  expect(window.localStorage.getItem(key)).toBeNull();
  expect(reportTools.submit).not.toHaveBeenCalled();

  fireEvent.click(screen.getByRole("button",{name:"Capture a new report"}));
  await waitFor(()=>expect(post.mock.calls.some(call=>(call[0] as Record<string,unknown>).t==="CAPTURE")).toBe(true));
  const capture = post.mock.calls.map(call=>call[0] as Record<string,unknown>).find(message=>message.t==="CAPTURE");
  const pull = post.mock.calls.map(call=>call[0] as Record<string,unknown>).filter(message=>message.t==="LOGS").at(-1);
  send(frame,{v:1,t:"SCREENSHOT_RESULT",id:capture?.id,ok:true,data:"iVBORw0KGgo="});
  send(frame,{v:1,t:"LOG_BATCH",requestId:pull?.requestId,events:[]});
  fireEvent.change(screen.getByLabelText("Title"),{target:{value:"Fresh report"}});
  fireEvent.change(screen.getByLabelText("Description"),{target:{value:"This is a newly captured issue."}});
  fireEvent.click(screen.getByRole("button",{name:"Submit report to Notification Hub"}));
  await waitFor(()=>expect(reportTools.submit).toHaveBeenCalledTimes(1));
  expect(reportTools.submit.mock.calls[0]?.[0].reportId).not.toBe(lostId);
  expect(await within(screen.getByRole("dialog")).findByText(/Report status: submitted/)).toHaveAttribute("role", "status");
});

it("fails closed before report submission when the recovery locator cannot be persisted", async () => {
  reportTools.submit.mockResolvedValue({reportId:"323e4567-e89b-12d3-a456-426614174002",status:"submitted",notificationId:"notification-should-not-exist"});
  const storageWrite = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new DOMException("blocked", "QuotaExceededError"); });
  try {
    render(<ScenarioViewerFrame scenario="notes" src={target} title="Notes" variant="live" />);
    const frame = screen.getByTitle("Notes") as HTMLIFrameElement;
    const post = ready(frame);
    fireEvent.click(screen.getByRole("button", { name: "Report issue" }));
    await screen.findByRole("dialog");
    const capture = post.mock.calls.map(call=>call[0] as Record<string,unknown>).find(message=>message.t==="CAPTURE");
    const pull = post.mock.calls.map(call=>call[0] as Record<string,unknown>).filter(message=>message.t==="LOGS").at(-1);
    send(frame,{v:1,t:"SCREENSHOT_RESULT",id:capture?.id,ok:true,data:"iVBORw0KGgo="});
    send(frame,{v:1,t:"LOG_BATCH",requestId:pull?.requestId,events:[]});
    fireEvent.change(screen.getByLabelText("Title"),{target:{value:"Save fails"}});
    fireEvent.change(screen.getByLabelText("Description"),{target:{value:"Saving an item reports an error."}});
    fireEvent.click(screen.getByRole("button",{name:"Submit report to Notification Hub"}));
    expect(await screen.findByRole("alert")).toHaveTextContent("Portal cannot save a report recovery ID");
    expect(reportTools.submit).not.toHaveBeenCalled();
  } finally {
    storageWrite.mockRestore();
  }
});

it("[REQ:PORTAL-EVERYWHERE-EMB-05] contains owner frame failure and offers an explicit direct-open recovery", () => {
  render(<><ScenarioViewerFrame src={target} title="Notes" /><textarea aria-label="Chat draft" defaultValue="Keep this" /></>);
  fireEvent.error(screen.getByTitle("Notes"));
  expect(screen.getByRole("alert")).toHaveTextContent("Your conversation remains available");
  expect(screen.getByRole("link", { name: "Open app directly" })).toHaveAttribute("href", target);
  expect(screen.getByRole("textbox", { name: "Chat draft" })).toHaveValue("Keep this");
});
